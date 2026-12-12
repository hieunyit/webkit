package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestOPS02_MetricsUseRoutePattern(t *testing.T) {
	c := New()
	r := chi.NewRouter()
	r.Use(c.Middleware)
	r.Get("/api/v1/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/users/0193-abc", nil))

	w := httptest.NewRecorder()
	c.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	body := w.Body.String()
	if !strings.Contains(body, `route="/api/v1/users/{id}"`) {
		t.Fatalf("expected route pattern label, got:\n%s", body)
	}
	if strings.Contains(body, "0193-abc") {
		t.Fatal("high-cardinality raw ID leaked into metric labels")
	}
}

// I1/OPS: every metric referenced by the Helm alerts and dashboard is exported.
func TestAppMetricsScrape(t *testing.T) {
	c := New()
	c.RegisterBuildInfo("1.2.3", "abc")
	AuditEvents.WithLabelValues("success").Inc()
	LoginFailures.WithLabelValues("invalid_credentials").Inc()
	rec := httptest.NewRecorder()
	c.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()
	for _, n := range []string{"webkit_audit_events_total{result=\"success\"}", "webkit_auth_login_failures_total{reason=\"invalid_credentials\"}",
		"webkit_build_info{commit=\"abc\",version=\"1.2.3\"} 1", "webkit_up 1", "webkit_uptime_seconds", "webkit_jobs_failed_total", "webkit_client_errors_total"} {
		if !strings.Contains(body, n) {
			t.Errorf("missing %s", n)
		}
	}
}
