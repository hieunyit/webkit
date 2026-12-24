package pluginiso_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3/lock"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// spyTx captures the core-signed core_api.audit_append call (re-review PoC TestPSR2_AuditReplayStallsQueue).
type spyTx struct {
	pgx.Tx
	sql  string
	args []any
}

func (s *spyTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.Contains(sql, "audit_append") {
		s.sql, s.args = sql, args
	}
	return s.Tx.Exec(ctx, sql, args...)
}

func pendingCount(t *testing.T, e *env) int {
	t.Helper()
	var n int
	if err := e.core.QueryRow(context.Background(), `SELECT count(*) FROM core.audit_plugin_pending WHERE plugin_id = $1`, pid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestP_7_AuditReplayCannotStallQueue (re-review, HIGH): the PoC replays a captured, core-signed audit_append after
// the drain. It is refused at append time (the id is single-use); a duplicate that reaches the queue anyway (copied
// in by hand here) is quarantined, never retried, and a legitimate entry queued after it is still chained.
func TestP_7_AuditReplayCannotStallQueue(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	_, _ = e.core.Exec(ctx, `DELETE FROM core.audit_plugin_pending`)
	spy := &spyTx{}
	target := uuid.New()
	if err := pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
		spy.Tx = tx
		return e.deps.Audit.InTx(ctx, spy, module.AuditEntry{Action: pid + ".item.note", TargetType: "item", TargetID: target})
	}); err != nil {
		t.Fatal(err)
	}
	if spy.sql == "" {
		t.Fatal("no audit_append captured")
	}
	drain(t, e)
	_, err := e.deps.DB.Exec(ctx, spy.sql, spy.args...)
	if pgCode(err) != "23505" {
		t.Fatalf("replay after the drain: %v, want 23505", err)
	}
	// A duplicate that is already queued (bypassing the append-time check) and a legitimate entry after it.
	// (the exact signed row, as if the append-time check had been raced)
	evID := spy.args[0].(uuid.UUID)
	if _, err := e.core.Exec(ctx, `INSERT INTO core.audit_plugin_pending (id, plugin_id, occurred_at, actor_type, actor_id,
		session_id_hash, action, target_type, target_id, scope_module, scope_kind, scope_id, result, changes, reason, batch_id,
		request_id, pii_digest, ip, user_agent, actor_name, actor_email, forward, entry_mac)
		VALUES ($1, '`+pid+`', $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13::jsonb, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23)`,
		spy.args...); err != nil {
		t.Fatal(err)
	}
	legit := uuid.New()
	if err := pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
		return e.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.note", TargetType: "item", TargetID: legit})
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := e.audit.DrainPlugin(ctx); err != nil {
			t.Fatalf("drain %d: %v", i, err)
		}
	}
	if n := pendingCount(t, e); n != 0 {
		t.Fatalf("queue stalled: %d pending", n)
	}
	var chained int
	var reason string
	_ = e.core.QueryRow(ctx, `SELECT count(*) FROM core.audit_events WHERE target_id = $1`, legit).Scan(&chained)
	_ = e.core.QueryRow(ctx, `SELECT quarantine_reason FROM core.audit_plugin_quarantine WHERE id = $1`, evID).Scan(&reason)
	if chained != 1 || reason != "duplicate" {
		t.Fatalf("legit chained=%d, duplicate quarantine reason=%q", chained, reason)
	}
	// Double submit inside the plugin (same entry twice in one transaction): refused at append time.
	err = pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, spy.sql, spy.args...); err != nil {
			return err
		}
		return nil
	})
	if pgCode(err) != "23505" {
		t.Fatalf("double submit: %v", err)
	}
}

// TestP_7_AuditQuarantineAndKeyRotation (re-review): an entry whose MAC does not verify is quarantined (kept, with the
// reason), not deleted; an entry signed with the previous key during a rotation is still chained.
func TestP_7_AuditQuarantineAndKeyRotation(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	_, _ = e.core.Exec(ctx, `DELETE FROM core.audit_plugin_pending`)
	forged := uuid.New()
	if err := pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT core_api.audit_append($1,now(),'user',NULL,NULL,$2,'item',$3,NULL,NULL,NULL,
			'success','{}'::jsonb,'',NULL,'',NULL,'','','','',false,$4)`, uuid.New(), pid+".item.note", forged, make([]byte, 32))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Signed with the old key, chained by a pod that already has the new one.
	old := e.audit.HMACKey
	rotated := uuid.New()
	if err := pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
		return e.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.note", TargetType: "item", TargetID: rotated})
	}); err != nil {
		t.Fatal(err)
	}
	e.audit.HMACKey, e.audit.PrevHMACKeys = []byte("p7-rotated-audit-hmac-key-0123456789"), [][]byte{old}
	defer func() { e.audit.HMACKey, e.audit.PrevHMACKeys = old, nil }()
	drain(t, e)
	var reason string
	if err := e.core.QueryRow(ctx, `SELECT quarantine_reason FROM core.audit_plugin_quarantine WHERE target_id = $1`, forged).Scan(&reason); err != nil || reason != "mac" {
		t.Fatalf("forged entry not quarantined: %q %v", reason, err)
	}
	var n int
	if err := e.core.QueryRow(ctx, `SELECT count(*) FROM core.audit_events WHERE target_id = $1`, rotated).Scan(&n); err != nil || n != 1 {
		t.Fatalf("entry signed with the previous key lost during the rotation: %d %v", n, err)
	}
}

// TestP_7_AuditQueueDepthLimit (re-review): a plugin cannot queue more than audit_max_pending entries.
func TestP_7_AuditQueueDepthLimit(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	_, _ = e.core.Exec(ctx, `DELETE FROM core.audit_plugin_pending`)
	if _, err := e.core.Exec(ctx, `UPDATE core.plugin_grants SET audit_max_pending = 2 WHERE plugin_id = $1`, pid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = e.core.Exec(context.Background(), `UPDATE core.plugin_grants SET audit_max_pending = 10000 WHERE plugin_id = $1`, pid)
		_, _ = e.core.Exec(context.Background(), `DELETE FROM core.audit_plugin_pending`)
	})
	var err error
	for i := 0; i < 3 && err == nil; i++ {
		err = pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
			return e.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.note", TargetType: "item", TargetID: uuid.New()})
		})
	}
	if pgCode(err) != "54000" {
		t.Fatalf("third queued entry: %v, want 54000", err)
	}
}

// TestP_7_WatchdogTransactionAge (re-review): a plugin that keeps a transaction open with short statements (pg_sleep
// loops, never idle, never one long statement) is terminated once the transaction is older than MaxXact.
func TestP_7_WatchdogTransactionAge(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	m := plugins.New(plugins.Config{}, slog.Default())
	m.SetDB(e.core)
	var killed []string
	wd := m.NewWatchdog(plugins.WatchdogConfig{MaxXact: 500 * time.Millisecond, Statement: time.Hour, IdleInTx: time.Hour,
		OnTermination: func(_, reason string) { killed = append(killed, reason) }})
	conn, err := e.deps.DB.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		var err error
		for i := 0; i < 20 && err == nil; i++ {
			_, err = conn.Exec(ctx, `SELECT pg_sleep(0.2)`)
		}
		done <- err
	}()
	checkUntilTerminated(t, wd, &killed)
	if err := <-done; err == nil || len(killed) == 0 || killed[0] != plugins.WatchdogXactAge {
		t.Fatalf("long transaction survived: %v %v", err, killed)
	}
	conn.Conn().Close(ctx)
}

// TestP_7_WatchdogLockPassedBetweenConnections (re-review): two connections of the same plugin taking turns on an
// advisory lock, each under the limit, are one continuous hold for the watchdog. A stale core.plugin_migrating row
// for a reused pid does not exempt the new backend.
func TestP_7_WatchdogLockPassedBetweenConnections(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	role := pluginiso.RoleName(pid)
	// The test cluster's migrate role is a superuser, so provisioning revoked advisory locks from PUBLIC; give them
	// back to this plugin to exercise the non-superuser case.
	if _, err := e.core.Exec(ctx, `GRANT EXECUTE ON FUNCTION pg_advisory_lock(bigint), pg_advisory_unlock(bigint) TO `+role); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = e.core.Exec(context.Background(), `REVOKE EXECUTE ON FUNCTION pg_advisory_lock(bigint), pg_advisory_unlock(bigint) FROM `+role)
	})
	m := plugins.New(plugins.Config{}, slog.Default())
	m.SetDB(e.core)
	now := time.Now() // the watchdog measures advisory holds with the manager's clock
	m.SetClock(func() time.Time { return now })
	var killed []string
	wd := m.NewWatchdog(plugins.WatchdogConfig{AdvisoryHold: 400 * time.Millisecond,
		OnTermination: func(_, reason string) { killed = append(killed, reason) }})
	a, err := e.deps.DB.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Release()
	b, err := e.deps.DB.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Release()
	// Stale exemption: a plugin_migrating row with b's pid but another backend_start.
	if _, err := e.core.Exec(ctx, `INSERT INTO core.plugin_migrating (pid, plugin_id, backend_start)
		VALUES ($1, $2, now() - interval '1 day') ON CONFLICT (pid) DO UPDATE SET backend_start = EXCLUDED.backend_start`,
		b.Conn().PgConn().PID(), pid); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = e.core.Exec(context.Background(), `DELETE FROM core.plugin_migrating WHERE plugin_id = $1`, pid)
	}()
	if _, err := a.Exec(ctx, `SELECT pg_advisory_lock(7007)`); err != nil {
		t.Fatal(err)
	}
	if _, err := wd.Check(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.Add(250 * time.Millisecond)
	if _, err := a.Exec(ctx, `SELECT pg_advisory_unlock(7007)`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Exec(ctx, `SELECT pg_advisory_lock(7007)`); err != nil {
		t.Fatal(err)
	}
	if _, err := wd.Check(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.Add(250 * time.Millisecond)
	if _, err := wd.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if len(killed) == 0 || killed[0] != plugins.WatchdogAdvisory {
		t.Fatalf("lock passed between connections not terminated: %v", killed)
	}
	if _, err := b.Exec(ctx, `SELECT 1`); err == nil {
		t.Fatal("the holder survived")
	}
	b.Conn().Close(ctx)
}

// TestP_7_CoreMigrationsIgnoreAdvisoryLock (re-review, non-superuser migrate role): migrations take a row of
// core.locks, so a session holding goose's default advisory key (what a plugin role could do when the migrate role
// cannot revoke pg_advisory_lock) does not block them.
func TestP_7_CoreMigrationsIgnoreAdvisoryLock(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	conn, err := e.core.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock_all()`) }()
	sdb := stdlib.OpenDBFromPool(e.core)
	defer func() { _ = sdb.Close() }()
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := migrations.Up(cctx, sdb, "core", migrations.Core()); err != nil {
		t.Fatalf("core migrations blocked by goose's advisory key: %v", err)
	}
}
