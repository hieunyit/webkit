package settings_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"

	"github.com/hieunyit/webkit/go/internal/core/settings"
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
	_, err = pool.Exec(ctx, `TRUNCATE core.system_settings; UPDATE core.system_settings_meta SET version=1 WHERE id=1`)
	if err != nil {
		t.Fatalf("reset settings: %v", err)
	}
	return pool
}

type allowAll struct{}

func (allowAll) Check(context.Context, string, *module.ScopeRef) error { return nil }
func (allowAll) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

type fakeJobs struct{ enqueued []module.EnqueueRequest }

func (f *fakeJobs) Enqueue(_ context.Context, _ pgx.Tx, r module.EnqueueRequest) error {
	f.enqueued = append(f.enqueued, r)
	return nil
}

type fakeAudit struct{ entries []module.AuditEntry }

func (f *fakeAudit) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	f.entries = append(f.entries, e)
	return nil
}

func TestSET02_SET03_SettingsETagSchemaWarningsAndTestEmail(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	elevated := false
	smod := settings.New()
	smod.Service().ElevatedCheck = func(context.Context) bool { return elevated }
	fj := &fakeJobs{}
	fa := &fakeAudit{}

	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(smod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = allowAll{}
		d.Jobs = fj
		d.Audit = fa
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	h := app.Handler()
	uid := uuid.New()

	doReq := func(method, path, body, ifMatch, ifNoneMatch string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/merge-patch+json")
		}
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		if ifNoneMatch != "" {
			r.Header.Set("If-None-Match", ifNoneMatch)
		}
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// GET /settings -> ETag "v1", 0 warnings by default
	w := doReq(http.MethodGet, "/api/v1/settings", "", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /settings: %d %s", w.Code, w.Body.String())
	}
	etag := w.Header().Get("ETag")
	if etag != `"v1"` {
		t.Fatalf("expected ETag v1, got %q", etag)
	}
	var resp settings.SettingsResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if len(resp.Warnings) != 0 {
		t.Fatalf("expected 0 warnings by default, got %+v", resp.Warnings)
	}
	// If-None-Match -> 304
	if w304 := doReq(http.MethodGet, "/api/v1/settings", "", "", etag); w304.Code != http.StatusNotModified {
		t.Fatalf("expected 304, got %d", w304.Code)
	}

	// PATCH without elevated -> 403 reauthentication_required
	wNoEl := doReq(http.MethodPatch, "/api/v1/settings", `{"core":{"session":{"mfa_required":false}}}`, etag, "")
	if wNoEl.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without elevation, got %d", wNoEl.Code)
	}
	elevated = true

	// PATCH without If-Match -> 428
	if wNoMatch := doReq(http.MethodPatch, "/api/v1/settings", `{"core":{"session":{"mfa_required":false}}}`, "", ""); wNoMatch.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 without If-Match, got %d", wNoMatch.Code)
	}
	// PATCH invalid schema value (min_length=3 < 8) -> 422
	if wBad := doReq(http.MethodPatch, "/api/v1/settings", `{"core":{"password_policy":{"min_length":3}}}`, etag, ""); wBad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on schema violation, got %d: %s", wBad.Code, wBad.Body.String())
	}

	// PATCH valid: set SMTP host AND relax mfa_required:false -> 200, password NEVER returned, SET-03 warning emitted!
	patchBody := `{"core":{"smtp":{"host":"smtp.example.com"},"session":{"mfa_required":false}}}`
	wOK := doReq(http.MethodPatch, "/api/v1/settings", patchBody, etag, "")
	if wOK.Code != http.StatusOK {
		t.Fatalf("PATCH /settings: %d %s", wOK.Code, wOK.Body.String())
	}
	if bytes.Contains(wOK.Body.Bytes(), []byte("super-secret")) {
		t.Fatal("SMTP password leaked in response!")
	}
	var resp2 settings.SettingsResponse
	_ = json.Unmarshal(wOK.Body.Bytes(), &resp2)
	if len(resp2.Warnings) == 0 || resp2.Warnings[0].Code != "mfa_not_required" {
		t.Fatalf("expected SET-03 mfa_not_required warning, got %+v", resp2.Warnings)
	}
	// Stale ETag -> 412
	if wStale := doReq(http.MethodPatch, "/api/v1/settings", `{"core":{"banner":{"enabled":true}}}`, etag, ""); wStale.Code != http.StatusPreconditionFailed {
		t.Fatalf("expected 412 for stale ETag, got %d", wStale.Code)
	}

	// POST /settings:testEmail -> 202 and enqueues notify.send_email
	rTest := httptest.NewRequest(http.MethodPost, "/api/v1/settings:testEmail", bytes.NewBufferString(`{"to":"admin@example.com"}`))
	rTest.Header.Set("Content-Type", "application/json")
	rTest = rTest.WithContext(module.WithActor(rTest.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wTest := httptest.NewRecorder()
	h.ServeHTTP(wTest, rTest)
	if wTest.Code != http.StatusAccepted || len(fj.enqueued) != 1 {
		t.Fatalf("testEmail failed: %d enqueued=%d", wTest.Code, len(fj.enqueued))
	}
}

type policiesStub struct{ module.Base }

func (policiesStub) Name() string { return "policies_stub" }
func (policiesStub) Settings() []module.SettingDef {
	return []module.SettingDef{{Key: "policies.inactive_lock_days", Schema: []byte(`{"type":"integer","minimum":0,"maximum":3650}`), Default: []byte(`90`)}} // as iam
}

func loadCfg(t *testing.T, yml string) *config.Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "webkit.yaml")
	_ = os.WriteFile(p, []byte(yml), 0o600)
	c, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func buildSettingsApp(t *testing.T, cfg *config.Config) (http.Handler, func(method, path, body, ifMatch string) *httptest.ResponseRecorder) {
	t.Helper()
	pool := testPool(t)
	smod := settings.New()
	smod.Service().ElevatedCheck = func(context.Context) bool { return true }
	app := webkit.New(cfg).Middleware(contract.Middleware(t)).UseCore(smod).Use(policiesStub{}).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx, d.Authz, d.Jobs, d.Audit = pool, db.Tx{Pool: pool}, allowAll{}, &fakeJobs{}, &fakeAudit{}
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatalf("build: %v", err)
	}
	h := app.Handler()
	uid := uuid.New()
	return h, func(method, path, body, ifMatch string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/merge-patch+json")
		}
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
}

// CFG-8.1 / SET-03: webkit.yaml is the initial value of the runtime settings (not shadowed by the setting default);
// a DB override from the System page wins over yaml; warnings follow the effective values.
func TestCFG81_YamlInitialValuesAndPriority(t *testing.T) {
	cfg := loadCfg(t, `
app: {name: Demo, base_url: "http://localhost:8080", deploy_env: dev}
policies: {mfa_required: false, session_idle: 10m, session_absolute: 2h, inactive_lock_days: 0}
audit: {retention_months: 24}
privacy: {notice: false}
`)
	_, do := buildSettingsApp(t, cfg)
	w := do(http.MethodGet, "/api/v1/settings", "", "")
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var resp settings.SettingsResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	sess := resp.Sections["core"]["session"].(map[string]any)
	if sess["mfa_required"] != false || sess["idle_timeout_seconds"] != float64(600) || sess["absolute_timeout_seconds"] != float64(7200) {
		t.Fatalf("yaml policies must be the initial core.session: %v", sess)
	}
	if resp.Sections["core"]["audit"].(map[string]any)["retention_months"] != float64(24) ||
		resp.Sections["core"]["privacy"].(map[string]any)["notice_enabled"] != false ||
		resp.Sections["policies"]["inactive_lock_days"] != float64(0) {
		t.Fatalf("yaml audit/privacy/inactive_lock_days not applied: %+v", resp.Sections)
	}
	codes := map[string]bool{}
	for _, wn := range resp.Warnings {
		codes[wn.Code] = true
	}
	if !codes["mfa_not_required"] || !codes["inactive_lock_disabled"] {
		t.Fatalf("SET-03 warnings from effective config expected, got %+v", resp.Warnings)
	}
	// DB override beats yaml.
	etag := w.Header().Get("ETag")
	w2 := do(http.MethodPatch, "/api/v1/settings", `{"core":{"session":{"mfa_required":true}},"policies":{"inactive_lock_days":30}}`, etag)
	if w2.Code != 200 {
		t.Fatalf("patch: %d %s", w2.Code, w2.Body.String())
	}
	var resp2 settings.SettingsResponse
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)
	if resp2.Sections["core"]["session"].(map[string]any)["mfa_required"] != true || len(resp2.Warnings) != 0 {
		t.Fatalf("override must win and clear warnings: %+v", resp2)
	}
}

// SEC-06 / SEC-18: no SMTP password in the DB; tls_mode none only when deploy_env=dev.
func TestSEC06_SEC18_SMTPSetting(t *testing.T) {
	for _, tc := range []struct {
		env     string
		body    string
		wantOK  bool
		wantMsg string
	}{
		{"production", `{"core":{"smtp":{"host":"smtp.example.com","password":"super-secret"}}}`, false, "password"},
		{"production", `{"core":{"smtp":{"host":"smtp.example.com","tls_mode":"none"}}}`, false, "tls_mode"},
		{"staging", `{"core":{"smtp":{"host":"smtp.example.com","tls_mode":"none"}}}`, false, "tls_mode"},
		{"production", `{"core":{"smtp":{"host":"smtp.example.com","tls_mode":"tls"}}}`, true, ""},
		{"dev", `{"core":{"smtp":{"host":"localhost","tls_mode":"none"}}}`, true, ""},
	} {
		cfg := loadCfg(t, "app: {name: Demo, base_url: \"http://localhost:8080\", deploy_env: "+tc.env+"}\n")
		_, do := buildSettingsApp(t, cfg)
		w := do(http.MethodGet, "/api/v1/settings", "", "")
		pw := do(http.MethodPatch, "/api/v1/settings", tc.body, w.Header().Get("ETag"))
		if tc.wantOK != (pw.Code == 200) {
			t.Fatalf("%s %s: code %d %s", tc.env, tc.body, pw.Code, pw.Body.String())
		}
		if !tc.wantOK && (pw.Code != 422 || !bytes.Contains(pw.Body.Bytes(), []byte(tc.wantMsg))) {
			t.Fatalf("%s: want 422 mentioning %s, got %d %s", tc.env, tc.wantMsg, pw.Code, pw.Body.String())
		}
		if bytes.Contains(pw.Body.Bytes(), []byte("super-secret")) {
			t.Fatal("password echoed")
		}
	}
	// Nothing with a password may reach the DB.
	pool := testPool(t)
	var n int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM core.system_settings WHERE value ? 'password'`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d settings rows hold a password", n)
	}
}

// SECREV M6 (settings side): re-pointing core.smtp needs an elevated session, is audited with the new host, and the
// password can never be stored (it is only ever taken from WEBKIT_SMTP_URL, which notify binds to its own server).
func TestSECREV_M6_SMTPChangeElevatedAndAudited(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	t.Cleanup(func() { // the shared test DB must not keep an attacker SMTP host for other packages' tests
		_, _ = pool.Exec(context.Background(), `TRUNCATE core.system_settings; UPDATE core.system_settings_meta SET version=1 WHERE id=1`)
	})
	elevated := false
	smod := settings.New()
	smod.Service().ElevatedCheck = func(context.Context) bool { return elevated }
	fa := &fakeAudit{}
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(smod).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx, d.Authz, d.Jobs, d.Audit = pool, db.Tx{Pool: pool}, allowAll{}, &fakeJobs{}, fa
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	do := func(method, body, ifMatch string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/settings", bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/merge-patch+json")
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w
	}
	g := do(http.MethodGet, "", "")
	tag := g.Header().Get("ETag")
	hostPatch := `{"core":{"smtp":{"host":"mail.attacker.tld","port":2525}}}`
	if w := do(http.MethodPatch, hostPatch, tag); w.Code != http.StatusForbidden {
		t.Fatalf("not elevated: %d want 403", w.Code)
	}
	if len(fa.entries) != 0 {
		t.Fatal("a refused change must not be audited as applied")
	}
	elevated = true
	if w := do(http.MethodPatch, `{"core":{"smtp":{"host":"x.example","password":"stolen"}}}`, tag); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("password in the setting: %d want 422", w.Code)
	}
	if w := do(http.MethodPatch, hostPatch, tag); w.Code != http.StatusOK {
		t.Fatalf("elevated change: %d %s", w.Code, w.Body.String())
	}
	if len(fa.entries) != 1 || fa.entries[0].Action != "settings.update" {
		t.Fatalf("audit entries: %+v", fa.entries)
	}
	if b, _ := json.Marshal(fa.entries[0].Changes); !bytes.Contains(b, []byte("mail.attacker.tld")) {
		t.Fatalf("audit must record the new host: %s", b)
	}
}
