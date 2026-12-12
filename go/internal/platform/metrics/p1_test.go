package metrics

import (
	"context"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/platform/db"
)

// TestP_P4a_PoolWaitMetrics: with a 1-connection pool, one acquire that waits then succeeds and one that is canceled
// while waiting show up in the webkit_db_pool_* wait counters; every pool metric the Helm dashboard and alerts use is
// exported. Needs Postgres.
func TestP_P4a_PoolWaitMetrics(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := db.ConnectWithOptions(ctx, dsn, db.Options{MaxConns: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute, HealthCheckPeriod: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	held, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	base := pool.Stat() // Ping/first acquire may already count as an empty-pool acquire
	baseEmpty, baseCanceled := base.EmptyAcquireCount(), base.CanceledAcquireCount()
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	if _, err := pool.Acquire(cctx); err == nil {
		t.Fatal("acquire on a full pool must time out")
	}
	cancel()
	done := make(chan error, 1)
	go func() {
		c, err := pool.Acquire(ctx)
		if err == nil {
			c.Release()
		}
		done <- err
	}()
	time.Sleep(100 * time.Millisecond)
	held.Release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	c := New()
	c.RegisterDBPool(pool)
	rec := httptest.NewRecorder()
	c.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()
	val := func(name string) string {
		m := regexp.MustCompile(`(?m)^` + name + `(?:\{plugin=""\})? (\S+)$`).FindStringSubmatch(body) // Q2: core pool = plugin=""
		if m == nil {
			t.Fatalf("missing %s in:\n%s", name, body)
		}
		return m[1]
	}
	itoa := func(n int64) string { return strconv.FormatInt(n, 10) }
	if v := val("webkit_db_pool_wait_count_total"); v != itoa(baseEmpty+baseCanceled+2) {
		t.Errorf("wait_count_total = %s, want 2 (1 waited + 1 canceled)", v)
	}
	if v := val("webkit_db_pool_canceled_acquire_total"); v != itoa(baseCanceled+1) {
		t.Errorf("canceled_acquire_total = %s, want 1", v)
	}
	if v := val("webkit_db_pool_empty_acquire_total"); v != itoa(baseEmpty+1) {
		t.Errorf("empty_acquire_total = %s, want 1", v)
	}
	if v := val("webkit_db_pool_wait_duration_seconds_total"); v == "0" {
		t.Errorf("wait_duration_seconds_total = 0, want > 0")
	}

	// every webkit_db_pool_* name used by the dashboard and the PrometheusRule exists
	for _, f := range []string{"../../../../deploy/helm/webkit/files/dashboard.json", "../../../../deploy/helm/webkit/templates/prometheusrule.yaml"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range regexp.MustCompile(`webkit_db_pool_[a-z_]+`).FindAllString(string(b), -1) {
			if !strings.Contains(body, "\n"+name+" ") && !strings.Contains(body, "\n"+name+"{") {
				t.Errorf("%s uses %s, which the app does not export", f, name)
			}
		}
	}
}
