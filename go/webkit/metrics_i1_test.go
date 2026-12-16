package webkit

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/platform/config"
)

// Scraping /metrics shows every metric the Helm alerts and dashboard use.
func TestMetrics_AppSeriesScraped(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ring := "1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, k := range []string{"TOTP", "CSRF", "SSO_COOKIE", "PAGE_TOKEN"} {
		t.Setenv("WEBKIT_KEYS_"+k, ring)
	}
	t.Setenv("WEBKIT_DB_URL", dsn)
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	app := New(cfg)
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	app.installCore()
	if err := app.Start(ctx, true); err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err := app.Pool().Exec(ctx, `INSERT INTO core.jobs(id,name,module,status) VALUES($1,'x.test','mx','queued')`, uuid.New()); err != nil {
		t.Fatal(err)
	}
	mx := metrics.New()
	mx.RegisterJobs(app.Pool(), time.Second)
	mx.RegisterBuildInfo("v", "c")
	metrics.AuditEvents.WithLabelValues("success").Inc()
	metrics.LoginFailures.WithLabelValues("mfa_failed").Inc()
	metrics.JobDuration.WithLabelValues("mx", "success").Observe(0.01)
	rec := httptest.NewRecorder()
	mx.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()
	for _, n := range []string{`webkit_job_queue_depth{module="mx",state="queued"}`, `webkit_job_queue_oldest_seconds{module="mx"}`, `webkit_job_handler_duration_seconds_count{module="mx",outcome="success"} 1`, "webkit_jobs_running ", "webkit_audit_events_total", "webkit_auth_login_failures_total", `webkit_build_info{commit="c",version="v"} 1`} {
		if !strings.Contains(body, n) {
			t.Errorf("missing %s", n)
		}
	}
	_, _ = app.Pool().Exec(ctx, `DELETE FROM core.jobs WHERE name='x.test'`)
}
