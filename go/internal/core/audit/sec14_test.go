package audit_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

func newSvc(t *testing.T, pool *pgxpool.Pool) *audit.Service {
	t.Helper()
	mod := audit.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(mod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{global: map[string]bool{"audit:read": true}}
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatalf("build: %v", err)
	}
	return mod.Service()
}

func seedEvent(t *testing.T, svc *audit.Service, pool *pgxpool.Pool) {
	t.Helper()
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New(), IP: "10.0.0.1"})
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return svc.InTx(ctx, tx, module.AuditEntry{Action: "user.update", TargetType: "user", TargetID: uuid.New()})
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// asRole runs sql under SET LOCAL ROLE role in a tx that is always rolled back.
func asRole(t *testing.T, pool *pgxpool.Pool, role, sql string) error {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+role); err != nil {
		t.Fatalf("set role %s: %v", role, err)
	}
	_, err = tx.Exec(ctx, sql)
	return err
}

func TestSEC14_AppRoleCannotMutateOrDropAudit(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	svc := newSvc(t, pool)
	seedEvent(t, svc, pool)
	if err := svc.EnsurePartitions(context.Background(), pool); err != nil {
		t.Fatal(err)
	}

	denied := []string{
		`UPDATE core.audit_events SET action='x'`,
		`DELETE FROM core.audit_events`,
		`TRUNCATE core.audit_events`,
		`DROP TABLE core.audit_events`,
		`DROP TABLE core.audit_events_default`,
		fmt.Sprintf(`DROP TABLE core.audit_events_%s`, time.Now().UTC().Format("2006_01")),
		fmt.Sprintf(`UPDATE core.audit_events_%s SET action='x'`, time.Now().UTC().Format("2006_01")),
		`UPDATE core.audit_pii SET ip='1.1.1.1'`,
		`DELETE FROM core.audit_pii`,
		`ALTER TABLE core.audit_events DETACH PARTITION core.audit_events_default`,
	}
	for _, q := range denied {
		err := asRole(t, pool, "webkit_app", q)
		if err == nil || !strings.Contains(err.Error(), "permission denied") && !strings.Contains(err.Error(), "must be owner") {
			t.Errorf("webkit_app must be denied %q, got %v", q, err)
		}
	}
	// the app can still read audit and normal tables
	if err := asRole(t, pool, "webkit_app", `SELECT count(*) FROM core.audit_events`); err != nil {
		t.Errorf("app select audit: %v", err)
	}
	if err := asRole(t, pool, "webkit_app", `SELECT count(*) FROM core.audit_pii`); err != nil {
		t.Errorf("app select pii: %v", err)
	}
	if err := asRole(t, pool, "webkit_app", `UPDATE core.audit_chain_head SET last_seq=last_seq`); err != nil {
		t.Errorf("app chain head: %v", err)
	}

	// webkit_privacy: scrub audit_pii columns only.
	if err := asRole(t, pool, "webkit_privacy", `UPDATE core.audit_pii SET ip='10.0.0.0', user_agent='', anonymized_at=now()`); err != nil {
		t.Errorf("privacy role must update audit_pii: %v", err)
	}
	for _, q := range []string{`UPDATE core.audit_events SET action='x'`, `DELETE FROM core.audit_pii`, `DELETE FROM core.audit_events`, `INSERT INTO core.audit_pii(audit_event_id,occurred_at) VALUES (gen_random_uuid(), now())`} {
		if err := asRole(t, pool, "webkit_privacy", q); err == nil {
			t.Errorf("webkit_privacy must be denied %q", q)
		}
	}
}

func TestAUD05_PartitionsCreatedAndRetention(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	svc := newSvc(t, pool)

	for i := 0; i <= audit.PartitionsAhead; i++ {
		m := time.Now().UTC().AddDate(0, i, 0)
		name := "audit_events_" + m.Format("2006_01")
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM pg_inherits i JOIN pg_class c ON c.oid=i.inhrelid WHERE c.relname=$1`, name).Scan(&n)
		if n != 1 {
			t.Errorf("partition %s must exist after startup (Init)", name)
		}
	}
	// idempotent
	if err := svc.EnsurePartitions(ctx, pool); err != nil {
		t.Fatalf("second ensure: %v", err)
	}

	// An old partition with data: retention must remove it; current data survives.
	old := time.Now().UTC().AddDate(-3, 0, 0)
	if err := svc.EnsurePartition(ctx, old); err != nil {
		t.Fatal(err)
	}
	oldAt := time.Date(old.Year(), old.Month(), 10, 12, 0, 0, 0, time.UTC)
	id := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.audit_events(id, occurred_at, action) VALUES ($1,$2,'user.update')`, id, oldAt); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.audit_pii(audit_event_id, occurred_at, ip) VALUES ($1,$2,'1.2.3.4')`, id, oldAt); err != nil {
		t.Fatal(err)
	}
	seedEvent(t, svc, pool)

	// The app pool must never be used for retention.
	if _, err := svc.RunRetention(ctx, nil, 12, true); err == nil {
		t.Fatal("retention without migrate-role pool must fail")
	}
	n, err := svc.RunRetention(ctx, pool, 12, true)
	if err != nil || n != 1 {
		t.Fatalf("retention: n=%d err=%v", n, err)
	}
	oldName := "audit_events_" + old.Format("2006_01")
	var exists bool
	_ = pool.QueryRow(ctx, `SELECT to_regclass('core.'||$1) IS NOT NULL`, oldName).Scan(&exists)
	if exists {
		t.Errorf("old partition %s must be gone", oldName)
	}
	var cnt int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM core.audit_events`).Scan(&cnt)
	if cnt != 1 {
		t.Errorf("current events must survive retention, have %d", cnt)
	}

	// Detach mode keeps the table for archiving.
	if err := svc.EnsurePartition(ctx, old); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.RunRetention(ctx, pool, 12, false); err != nil || n != 1 {
		t.Fatalf("detach retention: n=%d err=%v", n, err)
	}
	_ = pool.QueryRow(ctx, `SELECT to_regclass('core.'||$1) IS NOT NULL`, oldName).Scan(&exists)
	if !exists {
		t.Errorf("detached partition must remain as a standalone table")
	}
	_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS core.`+oldName)
}

func TestAUD07_MissingHMACKeyRefusesStartup(t *testing.T) {
	if _, err := audit.ResolveHMACKey("", "", "production", true); err == nil {
		t.Fatal("production without key must fail")
	}
	if _, err := audit.ResolveHMACKey("", "", "", true); err == nil {
		t.Fatal("unset deploy env is production and must fail")
	}
	for _, env := range []string{"prod", "Production", " PROD ", "prd"} { // B1: alias, any case, unknown -> production
		if _, err := audit.ResolveHMACKey("", "", env, true); err == nil {
			t.Fatalf("deploy env %q must count as production", env)
		}
	}
	if k, err := audit.ResolveHMACKey("", "", "staging", true); err != nil || len(k) == 0 {
		t.Fatalf("staging may use ephemeral key: %v", err)
	}
	if k, err := audit.ResolveHMACKey("0123456789abcdef0123", "", "production", true); err != nil || len(k) == 0 {
		t.Fatalf("env key: %v", err)
	}
	if _, err := audit.ResolveHMACKey("short", "", "production", true); err == nil {
		t.Fatal("short key must fail")
	}

	// Module Init fails in production when env key absent.
	pool := testPool(t)
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "")
	// Bare config: the unset deploy_env counts as production for the audit key (B1: read from config, not the env var).
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(audit.New()).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
	})
	if err := app.Build(context.Background()); err == nil || !strings.Contains(err.Error(), "HMAC") {
		t.Fatalf("Build must fail without audit HMAC key, got %v", err)
	}

	// InTx never falls back to a built-in key.
	svc := &audit.Service{DB: pool}
	err := db.WithTx(context.Background(), pool, func(tx pgx.Tx) error {
		return svc.InTx(context.Background(), tx, module.AuditEntry{Action: "user.update"})
	})
	if !errors.Is(err, audit.ErrNoHMACKey) {
		t.Fatalf("want ErrNoHMACKey, got %v", err)
	}
}

func TestAUD02_03_06_RecordOutcomeFailureDeniedWithUAScopeBatch(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	svc := newSvc(t, pool)

	uid := uuid.New()
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uid, IP: "10.9.9.9"})
	actx = audit.WithUserAgent(actx, "Mozilla/Test")
	if err := svc.RecordOutcome(actx, audit.ResultFailure, module.AuditEntry{Action: "auth.login_failed", TargetType: "user", TargetID: uid}); err != nil {
		t.Fatal(err)
	}
	scope := &module.ScopeRef{Module: "inv", Kind: "warehouse", ID: uuid.New()}
	batch := uuid.New()
	if err := svc.RecordDenied(audit.WithBatchID(actx, batch), "item:update", scope); err != nil {
		t.Fatal(err)
	}
	var res, ua string
	if err := pool.QueryRow(ctx, `SELECT e.result, p.user_agent FROM core.audit_events e JOIN core.audit_pii p ON p.audit_event_id=e.id WHERE e.action='auth.login_failed'`).Scan(&res, &ua); err != nil {
		t.Fatal(err)
	}
	if res != "failure" || ua != "Mozilla/Test" {
		t.Errorf("login_failed: result=%q ua=%q", res, ua)
	}
	var sm, sk *string
	var sid, bid *uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT result, scope_module, scope_kind, scope_id, batch_id FROM core.audit_events WHERE action='authz.permission_denied'`).Scan(&res, &sm, &sk, &sid, &bid); err != nil {
		t.Fatal(err)
	}
	if res != "denied" || sm == nil || *sm != "inv" || *sk != "warehouse" || sid == nil || *sid != scope.ID || bid == nil || *bid != batch {
		t.Errorf("denied row wrong: res=%s scope=%v/%v/%v batch=%v", res, sm, sk, sid, bid)
	}
	if vr, err := svc.VerifyChain(ctx); err != nil || !vr.Valid {
		t.Errorf("chain after outcomes: %+v %v", vr, err)
	}
}
