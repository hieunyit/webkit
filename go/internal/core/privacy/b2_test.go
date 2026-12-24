package privacy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// b2App builds the audit + privacy modules on pool (no contract middleware: the tests below break the database on
// purpose).
func b2App(t *testing.T, pool *pgxpool.Pool) (*audit.Module, *privacy.Module, http.Handler) {
	t.Helper()
	amod := audit.New()
	pmod := privacy.New()
	pmod.Service().ElevatedCheck = func(context.Context) bool { return true }
	app := webkit.New(&config.Config{}).UseCore(amod, pmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = allowAll{}
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatalf("build: %v", err)
	}
	return amod, pmod, app.Handler()
}

// b2Exec runs ddl now and undo at cleanup (test triggers that make one step fail).
func b2Exec(t *testing.T, pool *pgxpool.Pool, ddl, undo string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), ddl); err != nil {
		t.Fatalf("ddl: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), undo) })
}

// b2FailOn installs a statement-level trigger on table that makes every op fail.
func b2FailOn(t *testing.T, pool *pgxpool.Pool, table, op string) {
	t.Helper()
	b2Exec(t, pool, fmt.Sprintf(`
CREATE OR REPLACE FUNCTION core.wk_b2_fail() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'wk_b2 injected failure'; END $$;
CREATE TRIGGER wk_b2_fail BEFORE %s ON core.%s FOR EACH STATEMENT EXECUTE FUNCTION core.wk_b2_fail();`, op, table),
		fmt.Sprintf(`DROP TRIGGER IF EXISTS wk_b2_fail ON core.%s; DROP FUNCTION IF EXISTS core.wk_b2_fail();`, table))
}

func b2User(t *testing.T, pool *pgxpool.Pool, status string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(context.Background(), `INSERT INTO core.users (id, email, name, status) VALUES ($1, $2, 'Nguyen Van B2', $3)`,
		id, "b2-"+id.String()+"@example.com", status); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, id) })
	return id
}

func b2AuditAs(t *testing.T, amod *audit.Module, pool *pgxpool.Pool, userID uuid.UUID, ua string) {
	t.Helper()
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: userID, IP: "203.0.113.77"})
	ctx = audit.WithUserAgent(ctx, ua)
	ctx = audit.WithActorInfo(ctx, "Nguyen Van B2", "b2@example.com")
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return amod.Service().InTx(ctx, tx, module.AuditEntry{Action: "user.login", TargetType: "user", TargetID: userID})
	}); err != nil {
		t.Fatalf("audit: %v", err)
	}
}

func b2Scrubbed(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) (scrubbed, total int) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `
		SELECT count(*) FILTER (WHERE p.anonymized_at IS NOT NULL), count(*)
		FROM core.audit_pii p JOIN core.audit_events e ON e.id=p.audit_event_id AND e.occurred_at=p.occurred_at
		WHERE e.actor_id=$1`, userID).Scan(&scrubbed, &total); err != nil {
		t.Fatal(err)
	}
	return scrubbed, total
}

// B2.2: the notice gate fails closed. When the notice state cannot be read (latest version or the user's
// acknowledgement), the request gets 503 unavailable and never reaches the handler.
func TestB2_2_NoticeMiddlewareFailsClosed(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	user := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.privacy_notices (version, content) VALUES (1, 'Notice v1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.privacy_acknowledgements (user_id, notice_version) VALUES ($1, 1)`, user); err != nil {
		t.Fatal(err)
	}

	serve := func(svc *privacy.Service) (*httptest.ResponseRecorder, bool) {
		reached := false
		h := svc.RequireNoticeMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			reached = true
			w.WriteHeader(http.StatusNoContent)
		}))
		r := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: user}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w, reached
	}
	expectUnavailable := func(name string, w *httptest.ResponseRecorder, reached bool) {
		t.Helper()
		var p struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		if reached || w.Code != http.StatusServiceUnavailable || p.Code != "unavailable" {
			t.Fatalf("%s: want 503 unavailable and handler not reached, got %d %s reached=%v", name, w.Code, w.Body.String(), reached)
		}
	}

	// Latest notice unreadable (closed pool, empty cache).
	broken, err := db.Connect(ctx, testdb.URL(t), 2)
	if err != nil {
		t.Fatal(err)
	}
	broken.Close()
	w, reached := serve(&privacy.Service{DB: broken, NoticeEnabled: true})
	expectUnavailable("latest notice", w, reached)

	// Latest notice cached, acknowledgement unreadable.
	p2, err := db.Connect(ctx, testdb.URL(t), 2)
	if err != nil {
		t.Fatal(err)
	}
	svc := &privacy.Service{DB: p2, NoticeEnabled: true}
	if w, reached := serve(svc); !reached || w.Code != http.StatusNoContent {
		t.Fatalf("acknowledged user must pass: %d %s", w.Code, w.Body.String())
	}
	p2.Close()
	w, reached = serve(svc)
	expectUnavailable("acknowledgement", w, reached)
}

// B2.1: without WEBKIT_DB_PRIVACY_URL the audit_pii scrub runs on the app pool but as role webkit_privacy, never with
// the privileges of the app login.
func TestB2_1_AuditPIIScrubRunsAsPrivacyRole(t *testing.T) {
	pool := testPool(t)
	amod, pmod, _ := b2App(t, pool)
	user := b2User(t, pool, "disabled")
	b2AuditAs(t, amod, pool, user, "Chrome/120")
	b2Exec(t, pool, `
CREATE OR REPLACE FUNCTION core.wk_b2_role() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF current_user <> 'webkit_privacy' THEN RAISE EXCEPTION 'audit_pii updated as %', current_user; END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER wk_b2_role BEFORE UPDATE ON core.audit_pii FOR EACH ROW EXECUTE FUNCTION core.wk_b2_role();`,
		`DROP TRIGGER IF EXISTS wk_b2_role ON core.audit_pii; DROP FUNCTION IF EXISTS core.wk_b2_role();`)

	n, err := pmod.Service().AnonymizeAuditPII(context.Background(), user)
	if err != nil || n != 1 {
		t.Fatalf("scrub as webkit_privacy: n=%d err=%v", n, err)
	}
}

// B2.3: the audit_pii scrub is all-or-nothing and a failure to complete the request is returned.
func TestB2_3_AuditPIIScrubAllOrNothing(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	amod, pmod, _ := b2App(t, pool)
	user := b2User(t, pool, "disabled")
	b2AuditAs(t, amod, pool, user, "Chrome/120")
	b2AuditAs(t, amod, pool, user, "boom")
	b2Exec(t, pool, `
CREATE OR REPLACE FUNCTION core.wk_b2_row() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.user_agent = 'boom' THEN RAISE EXCEPTION 'wk_b2 injected failure'; END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER wk_b2_row BEFORE UPDATE ON core.audit_pii FOR EACH ROW EXECUTE FUNCTION core.wk_b2_row();`,
		`DROP TRIGGER IF EXISTS wk_b2_row ON core.audit_pii; DROP FUNCTION IF EXISTS core.wk_b2_row();`)

	if _, err := pmod.Service().AnonymizeAuditPII(ctx, user); err == nil {
		t.Fatal("a failing row must fail the scrub")
	}
	if s, total := b2Scrubbed(t, pool, user); s != 0 || total != 2 {
		t.Fatalf("partial scrub committed: %d of %d rows", s, total)
	}
	_, _ = pool.Exec(ctx, `DROP TRIGGER IF EXISTS wk_b2_row ON core.audit_pii`)

	// The scrub succeeds but completing the anonymization request fails: the error is returned (job retries).
	if _, err := pool.Exec(ctx, `INSERT INTO core.anonymization_requests (id, user_id, reason) VALUES ($1, $2, 'b2')`, uuid.New(), user); err != nil {
		t.Fatal(err)
	}
	b2FailOn(t, pool, "anonymization_requests", "UPDATE")
	if _, err := pmod.Service().AnonymizeAuditPII(ctx, user); err == nil {
		t.Fatal("a failure to complete the anonymization request must be returned")
	}
	_, _ = pool.Exec(ctx, `DROP TRIGGER IF EXISTS wk_b2_fail ON core.anonymization_requests`)
	if _, err := pmod.Service().AnonymizeAuditPII(ctx, user); err != nil {
		t.Fatalf("retry: %v", err)
	}
	var open int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM core.anonymization_requests WHERE user_id=$1 AND completed_at IS NULL`, user).Scan(&open)
	if s, total := b2Scrubbed(t, pool, user); s != total || open != 0 {
		t.Fatalf("retry must finish: scrubbed %d of %d, open requests %d", s, total, open)
	}
}

// B2.3: a failing step of the staging copy anonymizer rolls everything back and is reported.
func TestB2_3_AnonymizeCopyRollsBackOnFailure(t *testing.T) {
	pool := testPool(t)
	user := b2User(t, pool, "active")
	b2FailOn(t, pool, "sessions", "DELETE")
	if _, err := privacy.AnonymizeCopy(context.Background(), pool); err == nil {
		t.Fatal("AnonymizeCopy must report the failed step")
	}
	var name string
	_ = pool.QueryRow(context.Background(), `SELECT name FROM core.users WHERE id=$1`, user).Scan(&name)
	if name != "Nguyen Van B2" {
		t.Fatalf("users anonymized although the copy failed: %q", name)
	}
}

// B2.3: a failing anonymization step aborts the request (no 200, user untouched) and the failure is audited.
func TestB2_3_AnonymizeUserFailureAbortsAndIsAudited(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	_, _, h := b2App(t, pool)
	user := b2User(t, pool, "disabled")
	b2FailOn(t, pool, "login_events", "UPDATE")
	var ver int64
	_ = pool.QueryRow(ctx, `SELECT version FROM core.users WHERE id=$1`, user).Scan(&ver)

	r := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+user.String()+":anonymize", bytes.NewBufferString(`{"reason":"ND356"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("If-Match", fmt.Sprintf(`"v%d"`, ver))
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d %s", w.Code, w.Body.String())
	}
	var anonymized bool
	_ = pool.QueryRow(ctx, `SELECT anonymized_at IS NOT NULL FROM core.users WHERE id=$1`, user).Scan(&anonymized)
	if anonymized {
		t.Fatal("user anonymized although a step failed")
	}
	var failures int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM core.audit_events WHERE action='privacy.anonymize' AND target_id=$1 AND result='failure'`, user).Scan(&failures)
	if failures != 1 {
		t.Fatalf("failed anonymization must be audited once, got %d", failures)
	}
}

// Review3: the managed privacy pool must not be trusted to be the privacy login. A WEBKIT_DB_PRIVACY_URL that logs in
// with the app login (not a member of webkit_privacy) fails closed instead of scrubbing with the app's rights.
func TestB2_1_PrivacyURLWithAppLoginFailsClosed(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	const role = "wk_r3b_applogin"
	for _, q := range []string{
		`DROP OWNED BY ` + role, `DROP ROLE IF EXISTS ` + role,
	} {
		_, _ = pool.Exec(ctx, q)
	}
	if _, err := pool.Exec(ctx, `CREATE ROLE `+role+` LOGIN PASSWORD 'r3b'`); err != nil {
		t.Skipf("cannot create test role: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP OWNED BY `+role)
		_, _ = pool.Exec(context.Background(), `DROP ROLE IF EXISTS `+role)
	})
	// Direct rights wide enough that the scrub would succeed if it ran as this login.
	if _, err := pool.Exec(ctx, `GRANT USAGE ON SCHEMA core TO `+role+`;
GRANT SELECT ON ALL TABLES IN SCHEMA core TO `+role+`; GRANT UPDATE ON core.audit_pii, core.anonymization_requests TO `+role); err != nil {
		t.Fatal(err)
	}
	amod, pmod, _ := b2App(t, pool)
	user := b2User(t, pool, "disabled")
	b2AuditAs(t, amod, pool, user, "Chrome/120")

	u, err := url.Parse(testdb.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(role, "r3b")
	pp, err := db.Connect(ctx, u.String(), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pp.Close()
	svc := pmod.Service()
	svc.PrivacyDB = pp
	_, err = svc.AnonymizeAuditPII(ctx, user)
	if err == nil || !strings.Contains(err.Error(), "webkit_privacy") {
		t.Fatalf("scrub on a privacy pool whose login is not webkit_privacy must fail closed, err=%v", err)
	}
	if scrubbed, _ := b2Scrubbed(t, pool, user); scrubbed != 0 {
		t.Fatalf("%d rows scrubbed with app rights", scrubbed)
	}
}
