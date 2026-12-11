package webkit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

type denyRecorder struct {
	module.Audit
	n int
}

func (d *denyRecorder) RecordDenied(context.Context, string, *module.ScopeRef) error {
	d.n++
	return nil
}

// AUD-02: a refused write is audited; a refused read (GET/HEAD) only goes to log/metric.
func TestAUD02_DeniedReadsNotAudited(t *testing.T) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }
	m := tm{name: "m1", setup: func(r module.Router) {
		r.GET("/x", ok, module.Require("x:read"))
		r.POST("/x", ok, module.Require("x:read"))
	}}
	rec := &denyRecorder{}
	a := New(&config.Config{}).Use(m).SetDeps(func(d *module.Deps) { d.Authz = allow{deny: "x:read"}; d.Audit = rec })
	if err := a.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	do := func(method string) int {
		r := httptest.NewRequest(method, "/api/v1/x", nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user"}))
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w.Code
	}
	for _, mth := range []string{"GET"} {
		if c := do(mth); c != 403 || rec.n != 0 {
			t.Fatalf("%s: code %d audits %d", mth, c, rec.n)
		}
	}
	if c := do("POST"); c != 403 || rec.n != 1 {
		t.Fatalf("POST: code %d audits %d", c, rec.n)
	}
}
