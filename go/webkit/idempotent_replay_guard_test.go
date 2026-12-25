package webkit

import (
	"context"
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

type t1Mod struct {
	module.Base
	calls         *int
	transactional bool
}

func (t1Mod) Name() string { return "t1" }
func (t1Mod) Permissions() []module.Permission {
	return []module.Permission{{Code: "t1:write", Description: module.I18n{"vi": "Ghi", "en": "Write"}}}
}
func (m t1Mod) Routes(r module.Router) {
	opts := []module.RouteOption{module.Require("t1:write")}
	if m.transactional {
		opts = append(opts, module.TransactionalReplay())
	}
	r.POST("/t1-items", func(w http.ResponseWriter, _ *http.Request) {
		*m.calls++
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"secret":"first answer"}`))
	}, opts...)
}

type t1Authz struct{ deny bool }

func (a *t1Authz) Check(context.Context, string, *module.ScopeRef) error {
	if a.deny {
		return module.ErrPermissionDenied
	}
	return nil
}
func (a *t1Authz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{}, nil
}

// EXTERNAL-7 #9: a stored answer is replayed only to a caller who passes the route's permission guard now.
func TestT_1_ReplayIsBehindTheGuard(t *testing.T) {
	calls, az := 0, &t1Authz{}
	app := New(&config.Config{}).Use(t1Mod{calls: &calls}).SetDeps(func(d *module.Deps) {
		d.Authz = az
		d.Clock = module.ClockFunc(time.Now)
	})
	app.idempotency = idempotency.Middleware(idempotency.NewMemoryStore())
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	u, key := uuid.New(), uuid.NewString()
	do := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/v1/t1-items", strings.NewReader(`{}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: u})))
		return w
	}
	if w := do(); w.Code != 201 || calls != 1 {
		t.Fatalf("first: %d %s", w.Code, w.Body)
	}
	if w := do(); w.Code != 201 || w.Header().Get("Idempotent-Replayed") != "true" || calls != 1 {
		t.Fatalf("replay: %d %v, %d calls", w.Code, w.Header(), calls)
	}
	az.deny = true
	if w := do(); w.Code != 403 || strings.Contains(w.Body.String(), "first answer") || calls != 1 {
		t.Fatalf("after the permission was lost: %d %s", w.Code, w.Body)
	}
}

// Every duplicate enters the handler on a transaction-managed route. Nothing
// reaches the shared replay store, including the first successful response.
func TestTransactionalReplayBypassesHTTPStorage(t *testing.T) {
	calls := 0
	app := New(&config.Config{}).Use(t1Mod{calls: &calls, transactional: true}).SetDeps(func(d *module.Deps) { d.Authz = &t1Authz{} })
	app.idempotency = func(next http.Handler) http.Handler { t.Fatal("unexpected response storage"); return next }
	if err := app.Build(t.Context()); err != nil {
		t.Fatal(err)
	}
	user, key := uuid.New(), uuid.NewString()
	for range 2 {
		r := httptest.NewRequest("POST", "/api/v1/t1-items", nil)
		r.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: user})))
		if rec.Code != 201 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d, headers %v", rec.Code, rec.Header())
		}
	}
	if calls != 2 {
		t.Fatalf("handler calls: %d", calls)
	}
}
