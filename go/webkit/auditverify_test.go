package webkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// avDB creates a database of its own (<WEBKIT_TEST_DB name>_auditverify), points WEBKIT_DB_URL at it and returns a pool
// on it: these tests break the audit chain, which other tests of WEBKIT_TEST_DB share.
func avDB(t *testing.T, migrate bool) (*pgxpool.Pool, string) {
	t.Helper()
	dsn := testdb.URL(t)
	ctx := context.Background()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimPrefix(u.Path, "/") + "_auditverify"
	drop := `DROP DATABASE IF EXISTS ` + pgx.Identifier{name}.Sanitize() + ` WITH (FORCE)`
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{drop, `CREATE DATABASE ` + pgx.Identifier{name}.Sanitize()} {
		if _, err := admin.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	_ = admin.Close(ctx)
	t.Cleanup(func() { // registered first: runs after the pools closed
		if c, err := pgx.Connect(context.Background(), dsn); err == nil {
			_, _ = c.Exec(context.Background(), drop)
			_ = c.Close(context.Background())
		}
	})
	u.Path = "/" + name
	p5Keys(t)
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS", "")
	t.Setenv("WEBKIT_DB_URL", u.String())
	if migrate {
		if err := cor03App(t).RunCommand(ctx, "migrate", nil); err != nil {
			t.Fatal(err)
		}
	}
	pool, err := db.Connect(ctx, u.String(), 3)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, u.String()
}

// avWrite writes n events through the audit component, keys and settings from the environment, as the app would.
func avWrite(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	avWriteAt(t, pool, time.Now(), n)
}

// avWriteAt is avWrite with the events stamped at.
func avWriteAt(t *testing.T, pool *pgxpool.Pool, at time.Time, n int) {
	t.Helper()
	ctx := context.Background()
	mod := audit.New()
	clock := module.ClockFunc(func() time.Time { return at })
	if err := mod.Init(ctx, module.Deps{DB: pool, Config: cor03App(t).cfg.Section("audit"), Clock: clock}); err != nil {
		t.Fatal(err)
	}
	for range n {
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return mod.Service().InTx(ctx, tx, module.AuditEntry{Action: "user.update", TargetType: "user", TargetID: uuid.New()})
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// avTamper runs sql as someone who gets past the append-only trigger (table owner or superuser).
func avTamper(t *testing.T, pool *pgxpool.Pool, sql ...string) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Skipf("cannot bypass the append-only trigger here: %v", err)
	}
	for _, s := range sql {
		if _, err := tx.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func avReset(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	avTamper(t, pool, `TRUNCATE core.audit_pii, core.audit_events CASCADE`,
		`UPDATE core.audit_chain_head SET last_seq=0, last_hash='\x'::bytea WHERE id=1`)
}

// avRun runs `audit-verify --json args...` and returns the decoded object (stdout must hold exactly one) and the exit
// status Run would use.
func avRun(t *testing.T, args ...string) (auditVerifyReport, int) {
	t.Helper()
	out, err := avStdout(t, append([]string{"--json"}, args...)...)
	var rep auditVerifyReport
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if derr := dec.Decode(&rep); derr != nil {
		t.Fatalf("stdout is not the JSON report: %v: %q (err %v)", derr, out, err)
	}
	if _, derr := dec.Token(); !errors.Is(derr, io.EOF) {
		t.Fatalf("more than one JSON object on stdout: %q", out)
	}
	if err == nil {
		return rep, 0
	}
	return rep, exitStatus(err)
}

func avStdout(t *testing.T, args ...string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	read := make(chan []byte)
	go func() { b, _ := io.ReadAll(r); read <- b }()
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()
	app := cor03App(t)
	cmdErr := app.RunCommand(context.Background(), "audit-verify", args)
	_ = w.Close()
	os.Stdout = orig
	out := string(<-read)
	_ = r.Close()
	return out, cmdErr
}

func avReasons(rep auditVerifyReport) string {
	var s []string
	for _, m := range rep.Mismatches {
		s = append(s, fmt.Sprintf("%d:%s", m.Seq, m.Reason))
	}
	return strings.Join(s, " ")
}

func TestAuditVerifyCommand(t *testing.T) {
	pool, _ := avDB(t, true)
	check := func(t *testing.T, result string, status int, args ...string) auditVerifyReport {
		t.Helper()
		rep, got := avRun(t, args...)
		if rep.Result != result || got != status {
			t.Fatalf("result=%q status=%d, want %q %d: %+v", rep.Result, got, result, status, rep)
		}
		return rep
	}
	fresh := func(t *testing.T, n int) string {
		t.Helper()
		avReset(t, pool)
		avWrite(t, pool, n)
		rep := check(t, "valid", 0)
		if rep.Checked != n || rep.HeadSeq != int64(n) || rep.TamperEvidence != "hash_chain" || rep.MismatchCount != 0 ||
			rep.NextAnchor != fmt.Sprintf("%d:%s", n, rep.HeadHash) || len(rep.HeadHash) != 64 {
			t.Fatalf("%+v", rep)
		}
		return rep.NextAnchor
	}

	t.Run("empty", func(t *testing.T) {
		avReset(t, pool)
		// nothing was verified: a scheduled check must not look successful, chain on or off
		if rep := check(t, "empty", 1); rep.Checked != 0 || rep.NextAnchor != "" {
			t.Fatalf("%+v", rep)
		}
		if out, err := avStdout(t); err == nil || !strings.Contains(out, "audit chain: NOT VERIFIED (empty)") {
			t.Fatalf("%v %q", err, out)
		}
		t.Setenv("WEBKIT_AUDIT_TAMPER_EVIDENCE", "none")
		check(t, "empty", 1)
	})
	t.Run("altered row", func(t *testing.T) {
		fresh(t, 4)
		avTamper(t, pool, `UPDATE core.audit_events SET reason='forged' WHERE seq=2`)
		rep := check(t, "invalid", auditVerifyInvalidStatus)
		if avReasons(rep) != "2:event_hash_mismatch" || rep.NextAnchor != "" || rep.Hint != auditVerifyKeyHint {
			t.Fatalf("%q %+v", avReasons(rep), rep)
		}
		out, err := avStdout(t)
		if err == nil || !strings.Contains(out, "audit chain: INVALID") || !strings.Contains(out, "seq=2 ") || strings.Contains(out, "--anchor") ||
			!strings.Contains(out, "head (not an anchor): ") || !strings.Contains(out, auditVerifyKeyHint) {
			t.Fatalf("%v %q", err, out)
		}
	})
	t.Run("deleted middle row", func(t *testing.T) {
		fresh(t, 4)
		avTamper(t, pool, `DELETE FROM core.audit_pii WHERE audit_event_id IN (SELECT id FROM core.audit_events WHERE seq=2)`,
			`DELETE FROM core.audit_events WHERE seq=2`)
		if rep := check(t, "invalid", auditVerifyInvalidStatus); avReasons(rep) != "3:prev_hash_mismatch" || rep.RetentionGaps != 0 || rep.Hint != "" {
			t.Fatalf("%q %+v", avReasons(rep), rep)
		}
	})
	t.Run("deleted tail", func(t *testing.T) {
		anchor := fresh(t, 4)
		avTamper(t, pool, `DELETE FROM core.audit_pii WHERE audit_event_id IN (SELECT id FROM core.audit_events WHERE seq=4)`,
			`DELETE FROM core.audit_events WHERE seq=4`)
		if rep := check(t, "invalid", auditVerifyInvalidStatus); avReasons(rep) != "4:chain_head_mismatch" {
			t.Fatalf("%q", avReasons(rep))
		}
		// The head table rewritten too: only the anchor kept outside notices.
		avTamper(t, pool, `UPDATE core.audit_chain_head h SET last_seq=e.seq, last_hash=e.event_hash FROM core.audit_events e WHERE e.seq=3`)
		check(t, "valid", 0)
		rep := check(t, "invalid", auditVerifyInvalidStatus, "--anchor", anchor)
		if avReasons(rep) != "4:anchor_head_behind" || len(rep.Anchors) != 1 || rep.Anchors[0].Status != audit.AnchorHeadBehind {
			t.Fatalf("%q %+v", avReasons(rep), rep)
		}
	})
	t.Run("anchor and full rewrite", func(t *testing.T) {
		anchor := fresh(t, 3)
		avWrite(t, pool, 2) // the chain grows past the anchor
		rep := check(t, "valid", 0, "--anchor", anchor)
		if len(rep.Anchors) != 1 || rep.Anchors[0].Status != audit.AnchorOK {
			t.Fatalf("%+v", rep)
		}
		later := rep.NextAnchor
		// Someone holding the key replaces the history with another, correctly signed.
		avReset(t, pool)
		avWrite(t, pool, 6)
		check(t, "valid", 0)
		rep = check(t, "invalid", auditVerifyInvalidStatus, "--anchor", anchor, "--anchor="+later)
		if avReasons(rep) != "3:anchor_mismatch 5:anchor_mismatch" {
			t.Fatalf("%q", avReasons(rep))
		}
	})
	// Events of expiredAt have passed a 12 month retention and not a 24 month one.
	now := time.Now().UTC()
	b := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -14, 0)
	remove := func(t *testing.T, seq int) {
		t.Helper()
		avTamper(t, pool, fmt.Sprintf(`DELETE FROM core.audit_pii WHERE audit_event_id IN (SELECT id FROM core.audit_events WHERE seq=%d)`, seq),
			fmt.Sprintf(`DELETE FROM core.audit_events WHERE seq=%d`, seq))
	}
	t.Run("prefix missing and anchor retired", func(t *testing.T) {
		avReset(t, pool)
		avWriteAt(t, pool, b.AddDate(0, -1, 0), 1)
		anchor := check(t, "valid", 0).NextAnchor
		avWriteAt(t, pool, b, 1)
		avWrite(t, pool, 1)
		remove(t, 1)
		// the retention of the config reaches the check
		rep := check(t, "anchor_retired", 1, "--anchor", anchor)
		if rep.NextAnchor == "" || rep.FirstSeq != 2 || rep.RetentionMonths != 12 || rep.RetentionSource != "config" {
			t.Fatalf("%+v", rep)
		}
		t.Setenv("WEBKIT_AUDIT_RETENTION_MONTHS", "24")
		rep = check(t, "prefix_missing", 1)
		if rep.NextAnchor != "" || rep.FirstSeq != 2 || rep.OldestOccurredAt == nil || !rep.OldestOccurredAt.Equal(b) ||
			rep.RetentionMonths != 24 || !slices.Equal(rep.NotProven, []string{"prefix_missing"}) {
			t.Fatalf("%+v", rep)
		}
		if out, err := avStdout(t); err == nil || !strings.Contains(out, "head (not an anchor): ") || strings.Contains(out, "--anchor") {
			t.Fatalf("%v %q", err, out)
		}
		check(t, "invalid", auditVerifyInvalidStatus, "--anchor", anchor)
	})
	t.Run("unexplained gap", func(t *testing.T) {
		avReset(t, pool)
		avWriteAt(t, pool, b.Add(time.Minute), 2)
		avWriteAt(t, pool, b.Add(3*time.Hour), 1)
		remove(t, 2)
		rep := check(t, "unexplained_gap", 1)
		if rep.NextAnchor != "" || !slices.Equal(rep.UnexplainedGaps, []audit.ChainGap{{PrevSeq: 1, NextSeq: 3, Missing: 1}}) {
			t.Fatalf("%+v", rep)
		}
		if out, _ := avStdout(t); !strings.Contains(out, "unexplained gap: after seq 1, before seq 3, 1 missing") {
			t.Fatalf("%q", out)
		}
	})
	t.Run("unkeyed legacy epoch", func(t *testing.T) {
		fresh(t, 3)
		// The table owner raises the epoch and rebuilds the history with the unkeyed hash: no key needed.
		rows, err := pool.Query(context.Background(), `SELECT seq, occurred_at, actor_type, actor_id, action, target_type, target_id,
			result, pii_digest FROM core.audit_events ORDER BY seq`)
		if err != nil {
			t.Fatal(err)
		}
		prev := []byte{}
		var forged []string
		var seq int64
		var at time.Time
		var actorType, action, targetType, result string
		var actorID, targetID *uuid.UUID
		var digest []byte
		if _, err := pgx.ForEachRow(rows, []any{&seq, &at, &actorType, &actorID, &action, &targetType, &targetID, &result, &digest}, func() error {
			h := audit.ComputeEventHash(prev, seq, at, actorType, actorID, action, targetType, targetID, result, []byte(`{}`), digest)
			forged = append(forged, fmt.Sprintf(`UPDATE core.audit_events SET prev_hash='\x%x', event_hash='\x%x' WHERE seq=%d`, prev, h, seq))
			prev = h
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { avTamper(t, pool, `UPDATE core.audit_hash_epoch SET hmac_from_seq=1`) })
		avTamper(t, pool, append(forged, `UPDATE core.audit_hash_epoch SET hmac_from_seq=4`,
			fmt.Sprintf(`UPDATE core.audit_chain_head SET last_hash='\x%x'`, prev))...)
		rep := check(t, "legacy_unconfirmed", 1)
		if rep.LegacyUnkeyed != 3 || rep.HMACFromSeq != 4 || rep.NextAnchor != "" {
			t.Fatalf("%+v", rep)
		}
		if out, _ := avStdout(t); !strings.Contains(out, "below seq 4, rows accepted by the unkeyed hash: 3") {
			t.Fatalf("%q", out)
		}
		for _, before := range []string{"4", "1000"} {
			if rep := check(t, "valid", 0, "--legacy-before", before); rep.LegacyUnkeyed != 3 || rep.NextAnchor == "" {
				t.Fatalf("%+v", rep)
			}
		}
		if rep := check(t, "invalid", auditVerifyInvalidStatus, "--legacy-before", "3"); avReasons(rep) != "4:epoch_above_confirmed" {
			t.Fatalf("%q", avReasons(rep))
		}
	})
	t.Run("key rotation", func(t *testing.T) {
		fresh(t, 2)
		const old = "p5-audit-hmac-key-0123456789abcdef0123"
		t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "av-new-audit-hmac-key-0123456789abcdef")
		if rep := check(t, "invalid", auditVerifyInvalidStatus); rep.MismatchCount == 0 {
			t.Fatalf("%+v", rep)
		}
		t.Setenv("WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS", "av-unrelated-key-0123456789abcdef, "+old)
		avWrite(t, pool, 1)
		if rep := check(t, "valid", 0); rep.Checked != 3 {
			t.Fatalf("%+v", rep)
		}
	})
	t.Run("mismatches are bounded and counted", func(t *testing.T) {
		fresh(t, auditVerifyMaxMismatches+5)
		avTamper(t, pool, `UPDATE core.audit_events SET reason='forged'`)
		rep := check(t, "invalid", auditVerifyInvalidStatus)
		if len(rep.Mismatches) != auditVerifyMaxMismatches || rep.MismatchCount != auditVerifyMaxMismatches+5 {
			t.Fatalf("kept %d, counted %d", len(rep.Mismatches), rep.MismatchCount)
		}
	})
	t.Run("not checked", func(t *testing.T) {
		fresh(t, 1)
		for _, args := range [][]string{{"--anchor", "1:zz"}, {"--anchor", "0:" + strings.Repeat("0", 64)}, {"--nope"}, {"extra"},
			{"--legacy-before", "0"}, {"--legacy-before", "-1"}} {
			_, err := avStdout(t, args...)
			if err == nil || exitStatus(err) != 1 {
				t.Errorf("%v: %v", args, err)
			}
		}
		t.Run("no key", func(t *testing.T) {
			// deploy_env=dev: the component would make up a random key and report every event as forged.
			t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "")
			t.Setenv("WEBKIT_AUDIT_TAMPER_EVIDENCE", "none")
			if rep := check(t, "error", 1); !strings.Contains(rep.Error, "HMAC key missing") {
				t.Fatalf("%+v", rep)
			}
		})
		t.Run("database down", func(t *testing.T) {
			t.Setenv("WEBKIT_DB_URL", "postgres://webkit@127.0.0.1:1/none?sslmode=disable&connect_timeout=2")
			check(t, "error", 1)
		})
	})
	t.Run("key from the loaded config", func(t *testing.T) {
		fresh(t, 1)
		app := cor03App(t)
		app.cfg.Keys.AuditHMAC = "p5-audit-hmac-key-0123456789abcdef0123"
		t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "")
		if rep, err := app.verifyAuditChain(context.Background(), audit.VerifyOptions{}, 0); err != nil || rep.Result != "valid" || rep.Checked != 1 {
			t.Fatalf("%+v %v", rep, err)
		}
	})
	// The check runs in one REPEATABLE READ, read-only transaction without statement or idle timeouts: the epoch read
	// inside it is a view that answers 1 only then.
	t.Run("transaction of the check", func(t *testing.T) {
		fresh(t, 2)
		var name string
		if err := pool.QueryRow(context.Background(), `SELECT current_database()`).Scan(&name); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			avTamper(t, pool, `DROP VIEW core.audit_hash_epoch`, `ALTER TABLE core.audit_hash_epoch_kept RENAME TO audit_hash_epoch`,
				`ALTER DATABASE `+pgx.Identifier{name}.Sanitize()+` RESET idle_in_transaction_session_timeout`)
		})
		avTamper(t, pool, `ALTER DATABASE `+pgx.Identifier{name}.Sanitize()+` SET idle_in_transaction_session_timeout = '10min'`,
			`ALTER TABLE core.audit_hash_epoch RENAME TO audit_hash_epoch_kept`,
			`CREATE VIEW core.audit_hash_epoch AS SELECT 1 AS id, (CASE WHEN current_setting('transaction_read_only') = 'on'
				AND current_setting('transaction_isolation') = 'repeatable read'
				AND current_setting('idle_in_transaction_session_timeout') = '0'
				AND current_setting('statement_timeout') = '0' THEN 1 ELSE 1000 END)::bigint AS hmac_from_seq`)
		check(t, "valid", 0)
	})
	t.Run("statement timeout does not cut the check", func(t *testing.T) {
		fresh(t, 1)
		ctx := context.Background()
		tx, err := pool.Begin(ctx) // holds the check's first read of the events for longer than db.statement_timeout
		if err != nil {
			t.Fatal(err)
		}
		unlock := sync.OnceFunc(func() { _ = tx.Rollback(ctx) }) // the timer and the defer may both run; a pgx.Tx is not safe for that
		defer unlock()
		if _, err := tx.Exec(ctx, `LOCK TABLE core.audit_events IN ACCESS EXCLUSIVE MODE`); err != nil {
			t.Fatal(err)
		}
		release := time.AfterFunc(1500*time.Millisecond, unlock)
		defer release.Stop()
		t.Setenv("WEBKIT_DB_STATEMENT_TIMEOUT", "500ms")
		check(t, "valid", 0)
	})
}

// The command reads only: it works on a database that refuses every write outside an explicit READ WRITE transaction,
// leaves the rows as they are, and does not migrate an empty database.
func TestAuditVerifyWritesNothing(t *testing.T) {
	t.Run("migrated", func(t *testing.T) {
		pool, _ := avDB(t, true)
		ctx := context.Background()
		avWrite(t, pool, 3)
		fingerprint := func() (s string) {
			if err := pool.QueryRow(ctx, `SELECT concat_ws(' ',
				(SELECT md5(string_agg(e::text || e.xmin::text, ',' ORDER BY seq)) FROM core.audit_events e),
				(SELECT xmin::text FROM core.audit_chain_head), (SELECT count(*) FROM core.plugins),
				(SELECT count(*) FROM core.outbox_events), (SELECT count(*) FROM core.jobs),
				(SELECT count(*) FROM core.goose_db_version))`).Scan(&s); err != nil {
				t.Fatal(err)
			}
			return s
		}
		before := fingerprint()
		var name string
		if err := pool.QueryRow(ctx, `SELECT current_database()`).Scan(&name); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `ALTER DATABASE `+pgx.Identifier{name}.Sanitize()+` SET default_transaction_read_only = on`); err != nil {
			t.Fatal(err)
		}
		if rep, status := avRun(t); status != 0 || rep.Checked != 3 {
			t.Fatalf("%d %+v", status, rep)
		}
		if after := fingerprint(); after != before {
			t.Fatalf("the database changed: %q -> %q", before, after)
		}
	})
	t.Run("not migrated", func(t *testing.T) {
		pool, _ := avDB(t, false)
		if rep, status := avRun(t); status != 1 || rep.Result != "error" {
			t.Fatalf("%d %+v", status, rep)
		}
		var core bool
		if err := pool.QueryRow(context.Background(), `SELECT to_regnamespace('core') IS NOT NULL`).Scan(&core); err != nil || core {
			t.Fatalf("schema core created: %v %v", core, err)
		}
	})
}

// The process exit status, through App.Run: 0 valid, 3 invalid, 1 not checked.
func TestAuditVerifyExitStatus(t *testing.T) {
	if os.Getenv("AUDIT_VERIFY_CHILD") == "1" {
		os.Args = []string{"webkit", "audit-verify"}
		cor03App(t).Run()
		os.Exit(0)
	}
	pool, _ := avDB(t, true)
	avWrite(t, pool, 2)
	run := func(want int, env ...string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestAuditVerifyExitStatus$") // #nosec G204 -- the test binary itself
		cmd.Env = append(append(os.Environ(), "AUDIT_VERIFY_CHILD=1"), env...)
		out, err := cmd.CombinedOutput()
		got := 0
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			got = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("exit status %d, want %d: %s", got, want, out)
		}
	}
	run(0)
	run(1, "WEBKIT_DB_URL=postgres://webkit@127.0.0.1:1/none?sslmode=disable&connect_timeout=2")
	avTamper(t, pool, `UPDATE core.audit_events SET reason='forged' WHERE seq=1`)
	run(3)
}

// The flags that accept what the operator confirmed, and what a wipe looks like without an anchor.
func TestAuditVerifyOperatorFlags(t *testing.T) {
	pool, _ := avDB(t, true)
	check := func(t *testing.T, result string, status int, args ...string) auditVerifyReport {
		t.Helper()
		rep, got := avRun(t, args...)
		if rep.Result != result || got != status {
			t.Fatalf("result=%q status=%d, want %q %d: %+v", rep.Result, got, result, status, rep)
		}
		return rep
	}
	has := func(t *testing.T, want string, args ...string) {
		t.Helper()
		if out, _ := avStdout(t, args...); !strings.Contains(out, want) {
			t.Fatalf("%v: no %q in %q", args, want, out)
		}
	}
	remove := func(t *testing.T, seqs string) {
		t.Helper()
		avTamper(t, pool, `DELETE FROM core.audit_pii WHERE audit_event_id IN (SELECT id FROM core.audit_events WHERE seq IN (`+seqs+`))`,
			`DELETE FROM core.audit_events WHERE seq IN (`+seqs+`)`)
	}
	now := time.Now().UTC()
	b := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -14, 0)

	t.Run("first-seq", func(t *testing.T) {
		avReset(t, pool)
		avWrite(t, pool, 3)
		remove(t, "1")
		check(t, "prefix_missing", 1)
		has(t, "--first-seq")
		check(t, "prefix_missing", 1, "--first-seq", "1")
		rep := check(t, "valid", 0, "--first-seq", "2")
		if !rep.PrefixAccepted || rep.FirstSeqConfirmed != 2 || rep.FirstSeq != 2 || rep.NextAnchor == "" {
			t.Fatalf("%+v", rep)
		}
		has(t, "accepted by --first-seq 2: the events before seq 2 are gone", "--first-seq=2")
		check(t, "prefix_missing", 1, "--first-seq", "4") // above the head
	})
	t.Run("accept-gap", func(t *testing.T) {
		avReset(t, pool)
		avWrite(t, pool, 5)
		remove(t, "2,4")
		rep := check(t, "invalid", auditVerifyInvalidStatus)
		if rep.Mismatches[0].PrevSeq != 1 || rep.Mismatches[1].PrevSeq != 3 {
			t.Fatalf("%+v", rep.Mismatches)
		}
		has(t, "prev_hash_mismatch (after seq 1)")
		check(t, "invalid", auditVerifyInvalidStatus, "--accept-gap", "1:3")
		rep = check(t, "valid", 0, "--accept-gap", "1:3", "--accept-gap=3:5")
		if len(rep.AcceptedGaps) != 2 {
			t.Fatalf("%+v", rep)
		}
		has(t, "accepted by --accept-gap: after seq 3, before seq 5, 1 missing", "--accept-gap", "1:3", "--accept-gap", "3:5")
	})
	// An event without event_hash is not verified and its date proves nothing: it refuses "valid" until the operator
	// confirms how many there are, and one more refuses it again.
	t.Run("accept-unchained", func(t *testing.T) {
		avReset(t, pool)
		avWrite(t, pool, 2)
		unchained := func(at string) {
			t.Helper()
			avTamper(t, pool, `INSERT INTO core.audit_events (id, occurred_at, action) VALUES (gen_random_uuid(), `+at+`, 'x.forged')`)
		}
		unchained("now()")
		rep := check(t, "unchained_unconfirmed", 1)
		if rep.UnchainedTotal != 1 || rep.UnchainedAfterStart != 1 || rep.MismatchCount != 0 || rep.NextAnchor != "" {
			t.Fatalf("%+v", rep)
		}
		has(t, "--accept-unchained")
		has(t, "events without event_hash (not verified): 1, accepted by --accept-unchained: 0")
		check(t, "unchained_unconfirmed", 1, "--accept-unchained", "0")
		rep = check(t, "valid", 0, "--accept-unchained", "1")
		if rep.UnchainedAccepted != 1 || rep.NextAnchor == "" {
			t.Fatalf("%+v", rep)
		}
		check(t, "valid", 0, "--accept-unchained=5") // retention may since have removed some
		unchained("now() - interval '10 years'")     // backdated before the chain: still counted
		if rep := check(t, "unchained_unconfirmed", 1, "--accept-unchained", "1"); rep.UnchainedTotal != 2 || rep.UnchainedAfterStart != 1 {
			t.Fatalf("%+v", rep)
		}
		check(t, "valid", 0, "--accept-unchained", "2")
	})
	t.Run("flag syntax", func(t *testing.T) {
		avReset(t, pool)
		avWrite(t, pool, 1)
		for _, args := range [][]string{{"--first-seq", "0"}, {"--first-seq", "-3"}, {"--first-seq", "x"}, {"--first-seq"},
			{"--accept-gap", "1"}, {"--accept-gap", "1:2"}, {"--accept-gap", "3:3"}, {"--accept-gap", "0:5"}, {"--accept-gap", "5:1"},
			{"--accept-gap", "a:3"}, {"--accept-gap", "1:b"}, {"--accept-gap", "1:3:5"}, {"--accept-gap"},
			{"--accept-unchained", "-1"}, {"--accept-unchained", "x"}, {"--accept-unchained"}} {
			out, err := avStdout(t, args...)
			if err == nil || exitStatus(err) != 1 || out != "" {
				t.Errorf("%v: %v %q", args, err, out)
			}
		}
		check(t, "valid", 0, "--accept-gap", "1:3") // naming a hole that is not there changes nothing
	})
	// The events and the head wiped: "empty" only until the app writes again; then only an anchor can tell.
	t.Run("wiped chain", func(t *testing.T) {
		avReset(t, pool)
		avWrite(t, pool, 3)
		anchor := check(t, "valid", 0).NextAnchor
		avReset(t, pool)
		check(t, "empty", 1)
		avWrite(t, pool, 1)
		if rep := check(t, "valid", 0); rep.FirstSeq != 1 {
			t.Fatalf("%+v", rep)
		}
		check(t, "invalid", auditVerifyInvalidStatus, "--anchor", anchor)
	})
	// The recipe of the guide for old rows in the default partition, run as written.
	t.Run("default partition recipe", func(t *testing.T) {
		recipe := func(lang string) string {
			doc, err := os.ReadFile("../../docs/" + lang + "/guides/audit-hash-chain.md")
			if err != nil {
				t.Fatal(err)
			}
			_, rest, ok := strings.Cut(string(doc), "<!-- default-partition-cleanup -->\n```sql\n")
			sql, _, closed := strings.Cut(rest, "```")
			if !ok || !closed {
				t.Fatalf("docs/%s: no recipe", lang)
			}
			return sql
		}
		en := recipe("en")
		if recipe("vi") != en {
			t.Fatal("the recipes of the two languages differ")
		}
		ctx := context.Background()
		run := func() error {
			conn, err := pool.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Release()
			_, err = conn.Exec(ctx, en)
			if err != nil {
				_, _ = conn.Exec(ctx, `ROLLBACK`)
			}
			return err
		}
		mod := audit.New()
		if err := mod.Init(ctx, module.Deps{DB: pool, Config: cor03App(t).cfg.Section("audit"), Clock: module.ClockFunc(time.Now)}); err != nil {
			t.Fatal(err)
		}
		dropped, kept := b.AddDate(0, -1, 0), b.AddDate(0, 2, 0) // 15 months old and 12: the second starts before the cutoff
		for _, m := range []time.Time{dropped, kept} {
			if err := mod.Service().EnsurePartition(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
		avReset(t, pool)
		avWriteAt(t, pool, b.AddDate(0, -6, 0), 2) // no partition: audit_events_default
		avWriteAt(t, pool, dropped, 2)
		avWriteAt(t, pool, kept, 1)
		avWrite(t, pool, 1)
		if n, err := mod.Service().RunRetention(ctx, pool, 12, true); err != nil || n < 1 {
			t.Fatalf("retention: %d %v", n, err)
		}
		if rep := check(t, "invalid", auditVerifyInvalidStatus); avReasons(rep) != "5:prev_hash_mismatch" {
			t.Fatalf("%q", avReasons(rep))
		}
		check(t, "valid", 0, "--accept-gap", "2:5")
		if err := run(); err != nil {
			t.Fatalf("recipe: %v", err)
		}
		if rep := check(t, "valid", 0); rep.FirstSeq != 5 || rep.Checked != 2 {
			t.Fatalf("%+v", rep)
		}
		var trigger string
		if err := pool.QueryRow(ctx, `SELECT tgenabled::text FROM pg_trigger WHERE tgrelid = 'core.audit_events_default'::regclass
			AND tgname = 'audit_events_append_only'`).Scan(&trigger); err != nil || trigger != "O" {
			t.Fatalf("append-only trigger: %q %v", trigger, err)
		}
		// An old stamp chained after newer events is not the start of the chain: the recipe refuses and deletes nothing.
		avWriteAt(t, pool, b.AddDate(0, -6, 0), 1)
		if err := run(); err == nil || !strings.Contains(err.Error(), "not the start of the chain") {
			t.Fatalf("recipe on a late row: %v", err)
		}
		if rep := check(t, "valid", 0); rep.Checked != 3 {
			t.Fatalf("%+v", rep)
		}
	})
}
