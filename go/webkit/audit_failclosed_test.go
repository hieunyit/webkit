package webkit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	dto "github.com/prometheus/client_model/go"
)

type downRecorder struct{ module.Audit }

func (downRecorder) RecordDenied(context.Context, string, *module.ScopeRef) error {
	return errors.New("audit store down")
}
func (downRecorder) RecordOutcome(context.Context, string, module.AuditEntry) error {
	return errors.New("audit store down")
}

// CQ-03: a refusal stays a 403 when its audit entry fails, from the route guard and from the handler, and each lost
// entry is counted.
func TestCQ03_LostDenialAuditIsCounted(t *testing.T) {
	m := tm{name: "m1", setup: func(r module.Router) {
		r.POST("/guarded", func(http.ResponseWriter, *http.Request) {}, module.Require("x:write"))
		r.POST("/inner", func(w http.ResponseWriter, r *http.Request) {
			apierr.Write(w, r, apierr.PermissionDenied("x:write"))
		}, module.Authenticated())
	}}
	a := New(&config.Config{}).Use(m).SetDeps(func(d *module.Deps) { d.Authz = allow{deny: "x:write"}; d.Audit = downRecorder{} })
	if err := a.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/guarded", "/api/v1/inner"} {
		before := bestEffortCount(t, metrics.OpDeniedAudit)
		r := httptest.NewRequest(http.MethodPost, path, nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user"}))
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		if d := bestEffortCount(t, metrics.OpDeniedAudit) - before; w.Code != http.StatusForbidden || d != 1 {
			t.Fatalf("%s: status %d counter delta %v", path, w.Code, d)
		}
	}
}

func bestEffortCount(t *testing.T, op string) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.BestEffortFailures.WithLabelValues(op).Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}
