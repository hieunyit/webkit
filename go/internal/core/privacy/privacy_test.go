package privacy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/hieunyit/webkit/go/internal/core/privacy"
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
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer sdb.Close()
	_, _ = sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS core`)
	st, _ := database.NewStore(goose.DialectPostgres, "core.goose_db_version")
	locker, _ := lock.NewPostgresSessionLocker()
	p, err := goose.NewProvider("", sdb, migrations.Core(), goose.WithStore(st), goose.WithSessionLocker(locker), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatalf("goose: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_, err = pool.Exec(ctx, `TRUNCATE core.privacy_acknowledgements, core.privacy_notices, core.anonymization_requests, core.audit_pii, core.audit_events CASCADE; UPDATE core.audit_chain_head SET last_seq=0, last_hash='\x'::bytea WHERE id=1; UPDATE core.audit_hash_epoch SET hmac_from_seq=1`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return pool
}

type allowAll struct{}

func (allowAll) Check(context.Context, string, *module.ScopeRef) error { return nil }
func (allowAll) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

func TestPRIV04_TruncateIP(t *testing.T) {
	if got := privacy.TruncateIP("192.168.10.45"); got != "192.168.10.0/24" {
		t.Fatalf("IPv4 mask got %q", got)
	}
	if got := privacy.TruncateIP("2001:db8:85a3:1234::99"); got != "2001:db8:85a3::/48" {
		t.Fatalf("IPv6 mask got %q", got)
	}
}

func TestPRIV01_PRIV03_PRIV04_NoticeExportAndAnonymizeWithAuditChain(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	adminID := uuid.New()
	targetID := uuid.New()
	_, _ = pool.Exec(ctx, `DELETE FROM core.users WHERE email IN ('priv-target@example.com')`)
	_, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1,'priv-target@example.com','Nguyen Van B','active')`, targetID)
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, targetID) })

	amod := audit.New()
	pmod := privacy.New()
	pmod.Service().ElevatedCheck = func(context.Context) bool { return true }

	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(amod, pmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = allowAll{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	h := app.Handler()

	var ifMatch string
	doReq := func(actor uuid.UUID, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: actor, IP: "10.20.30.40"}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// PRIV-01: Publish notice v1 -> user acknowledges
	wPut := doReq(adminID, http.MethodPut, "/api/v1/privacy-notice", `{"content":"Chính sách xử lý dữ liệu cá nhân v1"}`)
	if wPut.Code != http.StatusOK {
		t.Fatalf("PUT privacy-notice: %d %s", wPut.Code, wPut.Body.String())
	}
	wAck := doReq(targetID, http.MethodPost, "/api/v1/me/privacy-notice:acknowledge", `{"version":1}`)
	if wAck.Code != http.StatusOK {
		t.Fatalf("POST acknowledge: %d %s", wAck.Code, wAck.Body.String())
	}

	// PRIV-03: GET /me/personal-data -> 200 attachment JSON
	wPD := doReq(targetID, http.MethodGet, "/api/v1/me/personal-data", "")
	if wPD.Code != http.StatusOK || !strings.Contains(wPD.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("GET /me/personal-data: %d %s", wPD.Code, wPD.Body.String())
	}
	if !strings.Contains(wPD.Body.String(), "priv-target@example.com") {
		t.Fatalf("personal data missing email: %s", wPD.Body.String())
	}

	// Record an audit event by targetID so audit_pii has IP/UA/name/email
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		tCtx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: targetID, IP: "203.0.113.77"})
		tCtx = audit.WithUserAgent(tCtx, "Chrome/120")
		tCtx = audit.WithActorInfo(tCtx, "Nguyen Van B", "priv-target@example.com")
		return amod.Service().InTx(tCtx, tx, module.AuditEntry{Action: "user.login", TargetType: "user", TargetID: targetID})
	})

	// PRIV-04: Cannot anonymize active user -> 409 invalid_state_transition
	var curVer int64
	_ = pool.QueryRow(ctx, `SELECT version FROM core.users WHERE id=$1`, targetID).Scan(&curVer)
	// API-IFMATCH-ANON: missing If-Match -> 428, stale -> 412
	if w := doReq(adminID, http.MethodPost, "/api/v1/users/"+targetID.String()+":anonymize", `{"reason":"request"}`); w.Code != http.StatusPreconditionRequired {
		t.Fatalf("API-IFMATCH-ANON without If-Match: %d", w.Code)
	}
	ifMatch = `"v9999"`
	if w := doReq(adminID, http.MethodPost, "/api/v1/users/"+targetID.String()+":anonymize", `{"reason":"request"}`); w.Code != http.StatusPreconditionFailed {
		t.Fatalf("API-IFMATCH-ANON stale If-Match: %d", w.Code)
	}
	ifMatch = fmt.Sprintf(`"v%d"`, curVer)
	if wFail := doReq(adminID, http.MethodPost, "/api/v1/users/"+targetID.String()+":anonymize", `{"reason":"request"}`); wFail.Code != http.StatusConflict {
		t.Fatalf("expected 409 for active user, got %d", wFail.Code)
	}

	// Disable user -> anonymize succeeds -> audit_pii masked to /24 AND audit hash chain STILL VERIFIES (AUD-07 + PRIV-04)!
	_, _ = pool.Exec(ctx, `UPDATE core.users SET status='disabled', version=version+1 WHERE id=$1`, targetID)
	_ = pool.QueryRow(ctx, `SELECT version FROM core.users WHERE id=$1`, targetID).Scan(&curVer)
	ifMatch = fmt.Sprintf(`"v%d"`, curVer)
	wAnon := doReq(adminID, http.MethodPost, "/api/v1/users/"+targetID.String()+":anonymize", `{"reason":"ND356"}`)
	if wAnon.Code != http.StatusOK {
		t.Fatalf("POST :anonymize: %d %s", wAnon.Code, wAnon.Body.String())
	}
	var u privacy.UserSummary
	_ = json.Unmarshal(wAnon.Body.Bytes(), &u)
	if u.Name != "Anonymized User" || !strings.HasSuffix(u.Email, "@anonymized.invalid") || u.ID != targetID {
		t.Fatalf("unexpected anonymized user: %+v", u)
	}
	// Run audit_pii anonymization job
	nUpdated, err := pmod.Service().AnonymizeAuditPII(ctx, targetID)
	if err != nil || nUpdated < 1 {
		t.Fatalf("AnonymizeAuditPII: n=%d err=%v", nUpdated, err)
	}
	var maskedIP, ua, actorEmail string
	_ = pool.QueryRow(ctx, `
		SELECT p.ip, p.user_agent, p.actor_email
		FROM core.audit_pii p
		JOIN core.audit_events e ON e.id=p.audit_event_id AND e.occurred_at=p.occurred_at
		WHERE e.actor_id=$1 AND e.action='user.login'`, targetID).Scan(&maskedIP, &ua, &actorEmail)
	if maskedIP != "203.0.113.0/24" || ua != "" || actorEmail != "" {
		t.Fatalf("audit_pii not properly anonymized: ip=%q ua=%q email=%q", maskedIP, ua, actorEmail)
	}
	// Verify AUD-07 hash chain STILL VALID after PRIV-04!
	vr, err := amod.Service().VerifyChain(ctx)
	if err != nil || !vr.Valid {
		t.Fatalf("audit chain should stay valid after PRIV-04 anonymize, got %+v err=%v", vr, err)
	}
}

func init() {
	// AUD-07: the audit module has no built-in HMAC key.
	if os.Getenv("WEBKIT_KEYS_AUDIT_HMAC") == "" {
		os.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "test-audit-hmac-key-0123456789")
	}
}

func TestPrivacyPoolUsesManagedSettingsAndCloses(t *testing.T) {
	cfg := &config.Config{}
	cfg.DB.PrivacyURL = "postgres://webkit_privacy@127.0.0.1:1/webkit?sslmode=disable&pool_max_conns=9&pool_min_conns=3&statement_timeout=0"
	cfg.DB.StatementTimeout = 3 * time.Second
	m := privacy.New()
	app := webkit.New(cfg).UseCore(m)
	ctx := context.Background()
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	pool := m.Service().PrivacyDB
	got := pool.Config()
	if got.MaxConns != privacy.PoolMaxConns || got.MinConns != 0 || got.ConnConfig.RuntimeParams["statement_timeout"] != "3000" {
		t.Fatal("privacy pool did not apply managed settings")
	}
	app.Close()
	if _, err := pool.Acquire(ctx); err == nil || err.Error() != "closed pool" {
		t.Fatalf("acquire after app close: %v", err)
	}
}

type failingPrivacyStartup struct{ module.Base }

func (failingPrivacyStartup) Name() string { return "privacy_startup_failure" }

func (failingPrivacyStartup) Init(context.Context, module.Deps) error {
	return errors.New("startup failure")
}

func TestPrivacyPoolClosesAfterBuildFailure(t *testing.T) {
	cfg := &config.Config{}
	cfg.DB.PrivacyURL = "postgres://webkit_privacy@127.0.0.1:1/webkit?sslmode=disable"
	m := privacy.New()
	app := webkit.New(cfg).UseCore(m, failingPrivacyStartup{})
	ctx := context.Background()
	if err := app.Build(ctx); err == nil || !strings.Contains(err.Error(), "startup failure") {
		t.Fatalf("build: %v", err)
	}
	pool := m.Service().PrivacyDB
	if pool == nil {
		t.Fatal("privacy pool was not initialized before the failure")
	}
	if _, err := pool.Acquire(ctx); err == nil || err.Error() != "closed pool" {
		t.Fatalf("acquire after failed build: %v", err)
	}
}
