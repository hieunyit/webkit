package audit_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 5)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer sdb.Close()
	_, _ = sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS core`)
	st, err := database.NewStore(goose.DialectPostgres, "core.goose_db_version")
	if err != nil {
		t.Fatalf("goose store: %v", err)
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		t.Fatalf("goose locker: %v", err)
	}
	p, err := goose.NewProvider("", sdb, migrations.Core(), goose.WithStore(st), goose.WithSessionLocker(locker), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatalf("goose provider: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

func resetAuditTables(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	_, err := pool.Exec(ctx, `TRUNCATE core.audit_pii, core.audit_events CASCADE; UPDATE core.audit_chain_head SET last_seq=0, last_hash='\x'::bytea WHERE id=1; UPDATE core.audit_hash_epoch SET hmac_from_seq=1`)
	if err != nil {
		t.Fatalf("truncate audit tables: %v", err)
	}
}

type fakeAuthz struct {
	global map[string]bool
	scopes map[string][]uuid.UUID // kind -> ids
}

func (f fakeAuthz) Check(_ context.Context, perm string, scope *module.ScopeRef) error {
	if f.global[perm] {
		return nil
	}
	if scope != nil {
		for _, id := range f.scopes[scope.Kind] {
			if id == scope.ID {
				return nil
			}
		}
	}
	return &module.PermissionError{Permission: perm}
}

func (f fakeAuthz) ScopeFilter(_ context.Context, perm, scopeKind string) (module.ScopeSet, error) {
	if f.global[perm] {
		return module.ScopeSet{All: true}, nil
	}
	if ids, ok := f.scopes[scopeKind]; ok {
		return module.ScopeSet{IDs: ids}, nil
	}
	if _, k, ok := strings.Cut(scopeKind, "."); ok {
		return module.ScopeSet{IDs: f.scopes[k]}, nil
	}
	return module.ScopeSet{}, nil
}

type fakeScopeProvider struct{ kind string }

func (p fakeScopeProvider) Kind() string       { return p.kind }
func (p fakeScopeProvider) Label() module.I18n { return module.I18n{"vi": p.kind} }
func (p fakeScopeProvider) Get(context.Context, uuid.UUID) (*module.ScopeInfo, error) {
	return nil, nil
}
func (p fakeScopeProvider) List(context.Context, string, int) ([]module.ScopeInfo, error) {
	return nil, nil
}
func (p fakeScopeProvider) Condition(string, []uuid.UUID, int) (string, []any) { return "", nil }

type scopeMod struct {
	module.Base
	kind string
}

func (m scopeMod) Name() string { return "inv" }
func (m scopeMod) AuditActions() []module.AuditAction {
	return []module.AuditAction{{Code: "inv.item.update", Label: module.I18n{"vi": "Sửa mục", "en": "Update item"}}}
}
func (m scopeMod) Extensions() module.Extensions {
	return module.Extensions{Scope: []module.ScopeProvider{fakeScopeProvider{kind: m.kind}}}
}

func TestAUD04_Redaction(t *testing.T) {
	in := map[string]any{
		"name":          "Alice",
		"password":      "s3cr3t",
		"password_hash": "argon2...",
		"api_token":     "wkb_abc",
		"nested": map[string]any{
			"role":          "admin",
			"client_secret": "shh",
			"mfa_code":      "123456",
		},
	}
	out := audit.SanitizeChanges(in)
	if out["name"] != "Alice" {
		t.Fatalf("expected name kept, got %v", out)
	}
	for _, k := range []string{"password", "password_hash", "api_token"} {
		if _, ok := out[k]; ok {
			t.Fatalf("forbidden key %q leaked", k)
		}
	}
	nested := out["nested"].(map[string]any)
	if nested["role"] != "admin" {
		t.Fatalf("expected nested role kept")
	}
	if _, ok := nested["client_secret"]; ok {
		t.Fatalf("nested secret leaked")
	}
	if _, ok := nested["mfa_code"]; ok {
		t.Fatalf("nested mfa_code leaked")
	}
}

func TestAUD01_AUD05_AUD07_TxAppendOnlyAndHashChain(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()

	mod := audit.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(mod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{global: map[string]bool{"audit:read": true}}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	svc := mod.Service()
	uid := uuid.New()
	sessID := uuid.New()
	actCtx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uid, SessionID: sessID, IP: "10.1.2.3", RequestID: "req-1"})
	actCtx = audit.WithUserAgent(actCtx, "TestBrowser/1.0")
	actCtx = audit.WithActorInfo(actCtx, "Alice", "alice@example.com")

	// AUD-01: Rollback discards audit record
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := svc.InTx(actCtx, tx, module.AuditEntry{
			Action: "user.update", TargetType: "user", TargetID: uid,
			Changes: map[string]any{"name": "Bob", "password": "secret"},
		}); err != nil {
			return err
		}
		return errors.New("force rollback")
	})
	if err == nil {
		t.Fatal("expected rollback error")
	}
	var cnt int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM core.audit_events`).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("expected 0 rows after rollback, got %d", cnt)
	}

	// AUD-01 + AUD-03: Commit writes event + pii
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return svc.InTx(actCtx, tx, module.AuditEntry{
			Action: "user.update", TargetType: "user", TargetID: uid,
			Changes: map[string]any{"name": "Alice2", "secret_key": "must-strip"},
		})
	})
	if err != nil {
		t.Fatalf("commit audit: %v", err)
	}

	// AUD-05: UPDATE and DELETE on audit_events must be rejected by DB trigger
	if _, err := pool.Exec(ctx, `UPDATE core.audit_events SET action = 'tampered'`); err == nil {
		t.Fatal("expected UPDATE on audit_events to fail")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM core.audit_events`); err == nil {
		t.Fatal("expected DELETE on audit_events to fail")
	}

	// Second event + AUD-07 chain verify
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return svc.InTx(actCtx, tx, module.AuditEntry{Action: "user.disable", TargetType: "user", TargetID: uid})
	})
	if err != nil {
		t.Fatalf("second audit: %v", err)
	}
	vr, err := svc.VerifyChain(ctx)
	if err != nil {
		t.Fatalf("verify chain: %v", err)
	}
	if !vr.Valid || vr.Checked != 2 {
		t.Fatalf("expected valid chain with 2 events, got %+v", vr)
	}

	// Unauthorized audit_pii mutation without privacy.anonymize must fail VerifyChain
	if _, err := pool.Exec(ctx, `UPDATE core.audit_pii SET ip = '1.1.1.1'`); err != nil {
		t.Fatalf("mutate audit_pii: %v", err)
	}
	vr2, err := svc.VerifyChain(ctx)
	if err != nil {
		t.Fatalf("verify chain 2: %v", err)
	}
	if vr2.Valid || len(vr2.Mismatches) == 0 {
		t.Fatalf("expected tampered pii_digest mismatch, got %+v", vr2)
	}

	// Legitimate anonymization (anonymized_at set + privacy.anonymize event in chain) is accepted
	if _, err := pool.Exec(ctx, `UPDATE core.audit_pii SET anonymized_at = now(), user_agent = '', actor_name = '', actor_email = ''`); err != nil {
		t.Fatalf("mark anonymized: %v", err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		adminCtx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New(), IP: "10.0.0.1"})
		return svc.InTx(adminCtx, tx, module.AuditEntry{Action: "privacy.anonymize", TargetType: "user", TargetID: uid, Reason: "GDPR"})
	})
	if err != nil {
		t.Fatalf("record privacy.anonymize: %v", err)
	}
	vr3, err := svc.VerifyChain(ctx)
	if err != nil {
		t.Fatalf("verify chain 3: %v", err)
	}
	if !vr3.Valid || vr3.AcceptedAnonymized != 2 {
		t.Fatalf("expected valid chain with 2 accepted anonymized events, got %+v", vr3)
	}
}

func TestAUD06_QueryFilterScopeAndPagination(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()

	scopeA := uuid.New()
	scopeB := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)

	mod := audit.New()
	var currentAuthz module.Authz = fakeAuthz{global: map[string]bool{"audit:read": true}}
	dynAuthz := dynamicAuthz{get: func() module.Authz { return currentAuthz }}

	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(mod).Use(scopeMod{kind: "customer"}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = dynAuthz
		d.Clock = module.ClockFunc(func() time.Time { return now })
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	svc := mod.Service()
	uid := uuid.New()
	baseCtx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uid, IP: "127.0.0.1"})

	// Insert 3 events: 1 global user.login, 1 scopeA, 1 scopeB
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := svc.InTx(baseCtx, tx, module.AuditEntry{Action: "user.login", TargetType: "user", TargetID: uid}); err != nil {
			return err
		}
		if err := svc.InTx(audit.WithScope(baseCtx, &module.ScopeRef{Module: "inv", Kind: "customer", ID: scopeA}), tx,
			module.AuditEntry{Action: "inv.item.update", TargetType: "item", TargetID: uuid.New()}); err != nil {
			return err
		}
		return svc.InTx(audit.WithScope(baseCtx, &module.ScopeRef{Module: "inv", Kind: "customer", ID: scopeB}), tx,
			module.AuditEntry{Action: "inv.item.update", TargetType: "item", TargetID: uuid.New()})
	})

	h := app.Handler()
	reqWithActor := func(url string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, url, nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// >92 days -> 400
	w := reqWithActor("/api/v1/audit-events?occurred_after=" + now.AddDate(0, 0, -100).Format(time.RFC3339) + "&occurred_before=" + now.Format(time.RFC3339))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >92d, got %d: %s", w.Code, w.Body.String())
	}

	// Global audit:read + prefix filter user.*
	w = reqWithActor("/api/v1/audit-events?action=user.*&include_total=true")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var lr audit.ListResult
	_ = json.Unmarshal(w.Body.Bytes(), &lr)
	if len(lr.Items) != 1 || lr.Items[0].Action != "user.login" {
		t.Fatalf("expected 1 user.login event, got %+v", lr.Items)
	}

	// Pagination + filter mismatch token check
	w = reqWithActor("/api/v1/audit-events?page_size=1")
	_ = json.Unmarshal(w.Body.Bytes(), &lr)
	if len(lr.Items) != 1 || lr.NextPageToken == "" {
		t.Fatalf("expected page 1 with next token, got %+v", lr)
	}
	// An omitted range is resolved from the first page's cursor, not a fresh clock read.
	now = now.Add(5 * time.Second)
	wNext := reqWithActor("/api/v1/audit-events?page_size=1&page_token=" + lr.NextPageToken)
	if wNext.Code != http.StatusOK {
		t.Fatalf("expected next page with default date range to remain valid, got %d: %s", wNext.Code, wNext.Body.String())
	}
	wBad := reqWithActor("/api/v1/audit-events?page_size=1&action=user.*&page_token=" + lr.NextPageToken)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on filter mismatch page_token, got %d", wBad.Code)
	}

	// Scoped audit:read sees ONLY scopeA
	currentAuthz = fakeAuthz{scopes: map[string][]uuid.UUID{"customer": {scopeA}}}
	w = reqWithActor("/api/v1/audit-events")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for scoped user, got %d: %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &lr)
	if len(lr.Items) != 1 || lr.Items[0].ScopeID == nil || *lr.Items[0].ScopeID != scopeA {
		t.Fatalf("scoped user must see only scopeA event, got %+v", lr.Items)
	}

	// GET /audit-actions
	w = reqWithActor("/api/v1/audit-actions")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for audit-actions, got %d", w.Code)
	}

	// result: the stored value is failure; failed (the old spec name) is read as failure.
	currentAuthz = fakeAuthz{global: map[string]bool{"audit:read": true}}
	if err := svc.RecordOutcome(baseCtx, audit.ResultFailure, module.AuditEntry{Action: "auth.login_failed", TargetType: "user", TargetID: uid}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"failure", "failed"} {
		w = reqWithActor("/api/v1/audit-events?result=" + q)
		if w.Code != http.StatusOK {
			t.Fatalf("result=%s: %d %s", q, w.Code, w.Body.String())
		}
		_ = json.Unmarshal(w.Body.Bytes(), &lr)
		if len(lr.Items) != 1 || lr.Items[0].Result != audit.ResultFailure || lr.Items[0].Action != "auth.login_failed" {
			t.Fatalf("result=%s: one failure event, got %+v", q, lr.Items)
		}
	}
}

type dynamicAuthz struct{ get func() module.Authz }

func (d dynamicAuthz) Check(ctx context.Context, p string, s *module.ScopeRef) error {
	return d.get().Check(ctx, p, s)
}
func (d dynamicAuthz) ScopeFilter(ctx context.Context, p, k string) (module.ScopeSet, error) {
	return d.get().ScopeFilter(ctx, p, k)
}

func init() {
	// AUD-07: no built-in HMAC key; tests that build the audit module supply one via env.
	if os.Getenv("WEBKIT_KEYS_AUDIT_HMAC") == "" {
		os.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "test-audit-hmac-key-0123456789")
	}
}
