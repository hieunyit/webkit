package webkit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/idempotency"
)

type cor12Mod struct {
	module.Base
	calls *int
}

func (cor12Mod) Name() string { return "cor12" }
func (cor12Mod) Permissions() []module.Permission {
	return []module.Permission{{Code: "cor12:write", Description: module.I18n{"vi": "Ghi", "en": "Write"}}}
}
func (m cor12Mod) Routes(r module.Router) {
	h := func(w http.ResponseWriter, _ *http.Request) {
		*m.calls++
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"token":"one-time secret"}`))
	}
	r.POST("/cor12-credentials", h, module.Require("cor12:write"), module.NoReplayStore())
	r.POST("/cor12-items", h, module.Require("cor12:write"))
}

// COR-12: module.NoReplayStore reaches the idempotency middleware through the router: the route keeps the key (a retry
// is refused) but not the response; a route of the same module without the option still replays.
func TestCOR12_RouterNoReplayStore(t *testing.T) {
	calls := 0
	app := New(&config.Config{}).Use(cor12Mod{calls: &calls}).SetDeps(func(d *module.Deps) {
		d.Authz = &t1Authz{}
		d.Clock = module.ClockFunc(time.Now)
	})
	app.idempotency = idempotency.Middleware(idempotency.NewMemoryStore())
	if err := app.Build(t.Context()); err != nil {
		t.Fatal(err)
	}
	var spec module.RouteSpec
	for _, ri := range app.Registry().Routes {
		if ri.Path == "/api/v1/cor12-credentials" {
			spec = ri.Spec
		}
	}
	if !spec.NoReplayStore {
		t.Fatalf("route spec misses NoReplayStore: %+v", spec)
	}
	u := uuid.New()
	do := func(path, key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: u})))
		return w
	}
	key := uuid.NewString()
	if w := do("/api/v1/cor12-credentials", key); w.Code != 201 || !strings.Contains(w.Body.String(), "one-time secret") {
		t.Fatalf("first: %d %s", w.Code, w.Body)
	}
	if w := do("/api/v1/cor12-credentials", key); w.Code != 422 || strings.Contains(w.Body.String(), "one-time secret") || calls != 1 {
		t.Fatalf("retry: %d %s (calls=%d)", w.Code, w.Body, calls)
	}
	key = uuid.NewString()
	do("/api/v1/cor12-items", key)
	if w := do("/api/v1/cor12-items", key); w.Code != 201 || w.Header().Get("Idempotent-Replayed") != "true" || calls != 2 {
		t.Fatalf("route without the option: %d %v (calls=%d)", w.Code, w.Header(), calls)
	}
}
