package webkit

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/ops"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// p5Env is the P5 harness: the whole app (core + plugins through App.UsePlugin) on WEBKIT_TEST_DB, migrated and
// provisioned like the migrate job does (pluginiso: one login role and pool per plugin), then started. Requests run
// through the real router with a super-admin actor; the plugins get their isolated Deps.
type p5Env struct {
	t     *testing.T
	app   *App
	actor uuid.UUID
	start time.Time // DB time at setup: audit rows of earlier runs are ignored
}

// p5DBApp builds and starts the app with plugins ps. Plugin state rows of ids are reset first.
func p5DBApp(t *testing.T, ids []string, ps ...module.Plugin) *p5Env {
	t.Helper()
	return p5DBAppWith(t, nil, ids, ps...)
}

// p5DBAppWith is p5DBApp with setup run on the app before Start (R1: App.PluginGitApprovals).
func p5DBAppWith(t *testing.T, setup func(*App), ids []string, ps ...module.Plugin) *p5Env {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	p5Keys(t)
	t.Setenv("WEBKIT_DB_URL", dsn)
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	app := New(cfg)
	app.SetLogger(slog.New(slog.NewTextHandler(newP5LogWriter(t), &slog.HandlerOptions{Level: slog.LevelWarn})))
	app.UsePlugin(ps...)
	app.installCore()
	if err := app.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		_, _ = app.Pool().Exec(ctx, `DELETE FROM core.plugins WHERE id = $1`, id)
		_, _ = app.Pool().Exec(ctx, `DELETE FROM core.jobs WHERE name LIKE $1`, id+".%")
		_, _ = app.Pool().Exec(ctx, `DELETE FROM core.event_deliveries WHERE subscription LIKE $1`, id+".%")
	}
	if setup != nil {
		setup(app)
	}
	if err := app.Start(ctx, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.deps.Authz = allow{} // the router guard reads it per request; plugins keep the real RBAC service
	app.core.plugins.ElevatedCheck = func(context.Context) bool { return true }
	app.core.settings.Service().ElevatedCheck = func(context.Context) bool { return true }
	e := &p5Env{t: t, app: app, actor: uuid.New()}
	if err := app.Pool().QueryRow(ctx, `SELECT now()`).Scan(&e.start); err != nil {
		t.Fatal(err)
	}
	e.actor = e.user("P5 Admin")
	if _, err := app.Pool().Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id)
		SELECT 'user',$1,id FROM core.roles WHERE code='super_admin'`, e.actor); err != nil {
		t.Fatal(err)
	}
	return e
}

func p5Keys(t *testing.T) {
	r04DevApprove(t) // test harness: first installs approved from the manifest (R-04 dev switch)
	ring := "1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, k := range []string{"TOTP", "CSRF", "SSO_COOKIE", "PAGE_TOKEN"} {
		t.Setenv("WEBKIT_KEYS_"+k, ring)
	}
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "p5-audit-hmac-key-0123456789abcdef0123")
	// the shared test DB has a hash chain in use (other packages): core_api refuses unchained plugin rows then
	t.Setenv("WEBKIT_AUDIT_TAMPER_EVIDENCE", "hash_chain")
}

// user inserts an active user and returns its id.
func (e *p5Env) user(name string) uuid.UUID {
	e.t.Helper()
	id := uuid.New()
	if _, err := e.app.Pool().Exec(context.Background(), `INSERT INTO core.users(id,email,name,status,locale) VALUES($1,$2,$3,'active','en')`,
		id, "p5-"+id.String()[:12]+"@example.com", name); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *p5Env) do(method, path, body string, hdr ...string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, path, rd)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: e.actor, Super: true}))
	w := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(w, r)
	return w
}

// upload posts a CSV import (multipart) and returns the response.
func (e *p5Env) upload(kind, mode, csv string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("kind", kind)
	_ = mw.WriteField("mode", mode)
	fw, _ := mw.CreateFormFile("file", "import.csv")
	_, _ = fw.Write([]byte(csv))
	_ = mw.Close()
	r := httptest.NewRequest("POST", "/api/v1/imports", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: e.actor, Super: true}))
	w := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(w, r)
	return w
}

func (e *p5Env) etag(path string) string {
	e.t.Helper()
	w := e.do("GET", path, "")
	if w.Code != 200 {
		e.t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
	}
	return w.Header().Get("ETag")
}

// action runs POST /plugins/{id}:<verb> with the current ETag.
func (e *p5Env) action(id, verb string) *httptest.ResponseRecorder {
	return e.do("POST", "/api/v1/plugins/"+id+":"+verb, "", "If-Match", e.etag("/api/v1/plugins/"+id))
}

func (e *p5Env) count(q string, args ...any) (n int) {
	e.t.Helper()
	if err := e.app.Pool().QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return
}

// audits counts the audit rows of action written by this run (changes.plugin = id when id != "").
func (e *p5Env) audits(action, id string) int {
	if id == "" {
		return e.count(`SELECT count(*) FROM core.audit_events WHERE action=$1 AND occurred_at >= $2`, action, e.start)
	}
	return e.count(`SELECT count(*) FROM core.audit_events WHERE action=$1 AND changes->>'plugin'=$2 AND occurred_at >= $3`, action, id, e.start)
}

// drain runs the job workers and the event dispatcher until idle.
func (e *p5Env) drain() {
	ctx := context.Background()
	js := e.app.core.jobs.Service()
	for i := 0; i < 100; i++ {
		a, _ := js.ProcessOnce(ctx)
		b, _ := js.DispatchEventsOnce(ctx)
		if !a && !b {
			return
		}
	}
}

func p5JSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("not JSON (%d): %s", w.Code, w.Body)
	}
	return m
}

func p5Code(w *httptest.ResponseRecorder) string {
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	s, _ := m["code"].(string)
	return s
}

// coreHealthy asserts the core still answers (health, a core API read) while a plugin misbehaves.
func (e *p5Env) coreHealthy(what string) {
	e.t.Helper()
	rz := httptest.NewRecorder() // the /readyz probe of serve: core pool + migrations
	ops.ReadyzHandler(ops.DBCheck(e.app.Pool()), ops.MigrationCheck(e.app.Pool())).ServeHTTP(rz, httptest.NewRequest("GET", "/readyz", nil))
	if rz.Code != http.StatusOK {
		e.t.Fatalf("%s: /readyz %d %s", what, rz.Code, rz.Body)
	}
	if w := e.do("GET", "/api/v1/meta", ""); w.Code != http.StatusOK {
		e.t.Fatalf("%s: /meta %d %s", what, w.Code, w.Body)
	}
	if w := e.do("GET", "/api/v1/users?page_size=1", ""); w.Code != http.StatusOK {
		e.t.Fatalf("%s: GET /users %d %s", what, w.Code, w.Body)
	}
}

// p5LogWriter sends warnings and errors of the app to the test log (shown on failure or with -v). Goroutines of the app
// (a plugin breaker retrying) may still log after the test returned, when t.Log is a data race: those lines are dropped.
type p5LogWriter struct {
	t    *testing.T
	mu   *sync.Mutex
	done *bool
}

func newP5LogWriter(t *testing.T) p5LogWriter {
	w := p5LogWriter{t: t, mu: &sync.Mutex{}, done: new(bool)}
	t.Cleanup(func() { w.mu.Lock(); *w.done = true; w.mu.Unlock() })
	return w
}

func (w p5LogWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !*w.done {
		w.t.Log(strings.TrimSpace(string(b)))
	}
	return len(b), nil
}
