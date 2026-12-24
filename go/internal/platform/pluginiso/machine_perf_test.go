package pluginiso_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

// Measurement harness for docs/PERF.md ("Xác thực máy: khoá, WAL và commit"). Skipped unless WEBKIT_MACHINE_PERF is
// set; point WEBKIT_TEST_DB at a perf database. It prints, per variant, ms per request, commits per request
// (pg_stat_database of this database only) and the WAL range plus the plugin transaction ids, so pg_waldump can
// attribute WAL records to these transactions alone on a shared server.

func perfN(def int) int {
	if n, err := strconv.Atoi(os.Getenv("WEBKIT_MACHINE_PERF_N")); err == nil && n > 0 {
		return n
	}
	return def
}

type perfCounters struct {
	lsn     string
	commits int64
}

func (g *gateEnv) perfSnapshot(t *testing.T) perfCounters {
	t.Helper()
	ctx := t.Context()
	// Backends flush their transaction counters at most once a second (and when idle): wait for that before reading.
	time.Sleep(1500 * time.Millisecond)
	var c perfCounters
	if _, err := g.core.Exec(ctx, `SELECT pg_stat_clear_snapshot()`); err != nil {
		t.Fatal(err)
	}
	if err := g.core.QueryRow(ctx, `SELECT pg_current_wal_insert_lsn()::text,
		(SELECT xact_commit FROM pg_stat_database WHERE datname = current_database())`).Scan(&c.lsn, &c.commits); err != nil {
		t.Fatal(err)
	}
	return c
}

// TestMachinePerfSequential: sequential runner requests over HTTPS, one RequireInTx per transaction (as PR #159), and
// a variant that also queues one plugin audit entry per request (a CronHub runner endpoint).
func TestMachinePerfSequential(t *testing.T) {
	if os.Getenv("WEBKIT_MACHINE_PERF") == "" {
		t.Skip("measurement only: run with WEBKIT_MACHINE_PERF=1 against a perf database")
	}
	for _, withAudit := range []bool{false, true} {
		t.Run(fmt.Sprintf("audit=%v", withAudit), func(t *testing.T) {
			m := newMachineHarness(t)
			m.g.mgr.SetAuditDrain(m.g.audit.DrainPlugin) // as webkit wires it: chain queued entries after a Deps.Tx commit
			cred := m.exchange(t, false)
			var mu sync.Mutex
			var xids []string
			m.inTx = func(ctx context.Context, tx pgx.Tx) error {
				var x int64
				if err := tx.QueryRow(ctx, `SELECT txid_current()`).Scan(&x); err != nil {
					return err
				}
				mu.Lock()
				xids = append(xids, strconv.FormatInt(x, 10))
				mu.Unlock()
				if !withAudit {
					return nil
				}
				return m.g.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.note", TargetType: "runner"})
			}
			for range 30 { // warm the plan caches of every pooled connection
				if code := m.status(t, "p2iso/claim", cred.token, &cred.cert, nil); code != 200 {
					t.Fatalf("warmup: %d", code)
				}
			}
			mu.Lock()
			xids = nil
			mu.Unlock()
			n := perfN(480)
			before := m.g.perfSnapshot(t)
			start := time.Now()
			for range n {
				if code := m.status(t, "p2iso/claim", cred.token, &cred.cert, nil); code != 200 {
					t.Fatalf("request: %d", code)
				}
			}
			elapsed := time.Since(start)
			after := m.g.perfSnapshot(t)
			t.Logf("PERF sequential audit=%v n=%d ms/req=%.2f commits/req=%.2f lsn=%s..%s",
				withAudit, n, float64(elapsed.Microseconds())/1000/float64(n),
				float64(after.commits-before.commits)/float64(n), before.lsn, after.lsn)
			t.Logf("PERFXIDS %s", strings.Join(xids, ","))
		})
	}
}

// TestMachinePerfConcurrent: the database work of RequireInTx (host proof insert + machine_require in a plugin
// transaction) from many runners at once. Runners share the owner, the role and the plugin rows, as in a CronHub
// deployment, so the rows every call used to lock FOR SHARE are the same for all of them.
func TestMachinePerfConcurrent(t *testing.T) {
	if os.Getenv("WEBKIT_MACHINE_PERF") == "" {
		t.Skip("measurement only: run with WEBKIT_MACHINE_PERF=1 against a perf database")
	}
	g := newGate(t)
	ctx := t.Context()
	g.exec(t, `DELETE FROM core.machine_credentials WHERE plugin_id=$1`, pid)
	const runners = 200
	type runner struct{ id, sa uuid.UUID }
	rs := make([]runner, runners)
	owner := uuid.Nil
	if err := g.core.QueryRow(ctx, `SELECT owner_user_id FROM core.service_accounts WHERE id=$1`, g.intent.ServiceAccountID).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	scope := g.intent.Human.Scope.ID
	for i := range rs {
		rs[i] = runner{id: uuid.New(), sa: uuid.New()}
		tok, cert := make([]byte, 32), make([]byte, 32)
		_, _ = rand.Read(tok)
		_, _ = rand.Read(cert)
		g.exec(t, `INSERT INTO core.service_accounts(id,name,owner_user_id) VALUES($1,$2,$3)`, rs[i].sa, rs[i].sa.String(), owner)
		g.exec(t, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id,scope_module,scope_kind,scope_id)
			VALUES('service_account',$1,$2,'p2iso','group',$3)`, rs[i].sa, g.role, scope)
		g.exec(t, `INSERT INTO core.machine_credentials(plugin_id,runner_id,service_account_id,owner_user_id,scope_kind,scope_id,
			env,protocol,generation,token_hash,certificate_hash,expires_at)
			VALUES($1,$2,$3,$4,'group',$5,'prod','1',nextval('core.machine_generation'),$6,$7,now()+interval '1 day')`,
			pid, rs[i].id, rs[i].sa, owner, scope, tok, cert)
	}
	call := func(r runner, xid *int64) error {
		return g.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT txid_current()`).Scan(xid); err != nil {
				return err
			}
			proof := uuid.New()
			if _, err := g.svc.DB.Exec(ctx, `INSERT INTO core.machine_tx_proofs
 (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,expires_at)
 SELECT $1,$2,$3,'require',c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation,
        clock_timestamp()+interval '15 seconds' FROM core.machine_credentials c WHERE c.plugin_id=$2 AND c.runner_id=$4`,
				proof, pid, *xid, r.id); err != nil {
				return err
			}
			var got uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT core_api.machine_require($1)`, proof).Scan(&got); err != nil {
				return err
			}
			if got != r.id {
				return module.ErrPermissionDenied
			}
			return nil
		})
	}
	var xid int64
	for _, r := range rs[:20] {
		if err := call(r, &xid); err != nil {
			t.Fatal(err)
		}
	}
	workers := perfN(4)
	perWorker := 600
	before := g.perfSnapshot(t)
	var failed atomic.Int64
	var mu sync.Mutex
	var xids []string
	var wg sync.WaitGroup
	start := time.Now()
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]string, 0, perWorker)
			for i := range perWorker {
				var x int64
				if err := call(rs[(w*perWorker+i)%runners], &x); err != nil {
					failed.Add(1)
					continue
				}
				local = append(local, strconv.FormatInt(x, 10))
			}
			mu.Lock()
			xids = append(xids, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	after := g.perfSnapshot(t)
	n := workers * perWorker
	if failed.Load() > 0 {
		t.Fatalf("%d of %d calls failed", failed.Load(), n)
	}
	t.Logf("PERF concurrent workers=%d n=%d calls/s=%.0f ms/call=%.2f commits/call=%.2f lsn=%s..%s",
		workers, n, float64(n)/elapsed.Seconds(), float64(elapsed.Microseconds())/1000/float64(n)*float64(workers),
		float64(after.commits-before.commits)/float64(n), before.lsn, after.lsn)
	t.Logf("PERFXIDS %s", strings.Join(xids, ","))
}
