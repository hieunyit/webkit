package ratelimit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/listrows"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// readRows runs one list GET of actor returning n rows through chain.
func readRows(chain func(http.Handler) http.Handler, actor uuid.UUID, n int) {
	h := chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		listrows.Report(r.Context(), n)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	r := httptest.NewRequest("GET", "/api/v1/users?page_size=200", nil)
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: actor}))
	h.ServeHTTP(httptest.NewRecorder(), r)
}

// COMPLIANCE v5 gap #4 (A65): with the Postgres store the 20,000 rows/hour are counted across pods. Two pods each
// serving 15,000 rows to one actor raise exactly one alert (on the read that crosses 20,000, total 30,000 counted
// over both); per-pod memory counters (the fallback) see 15,000 each and never alert. A new window restarts at 0.
func TestN_4_BulkReadCountedAcrossPods(t *testing.T) {
	dsn := testdb.URL(t)
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	sdb := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sdb.Close() }()
	if err := migrations.Up(ctx, sdb, "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}
	actor := uuid.New()
	key := "user:" + actor.String()
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM core.rate_limits WHERE scope = $1 AND key = $2`, BulkReadScope, key)
	}()

	now := time.Now().UTC()
	clock := func() time.Time { return now }
	var alerts []int
	alert := func(_ *http.Request, a string, total int) {
		if a != key {
			t.Errorf("alert key %q", a)
		}
		alerts = append(alerts, total)
	}
	podA := BulkReadAlertCounter(NewPGLimiter(pool, clock), BulkReadLimit, alert)
	podB := BulkReadAlertCounter(NewPGLimiter(pool, clock), BulkReadLimit, alert)
	for i := 0; i < 3; i++ { // A 5000, B 5000, ... : 15,000 rows per pod
		readRows(podA, actor, 5000)
		readRows(podB, actor, 5000)
	}
	if len(alerts) != 1 || alerts[0] != 25000 {
		t.Fatalf("shared counter alerts: %v (want one, at 25000)", alerts)
	}
	var stored int
	if err := pool.QueryRow(ctx, `SELECT count FROM core.rate_limits WHERE scope = $1 AND key = $2`, BulkReadScope, key).Scan(&stored); err != nil || stored != 30000 {
		t.Fatalf("stored count %d %v", stored, err)
	}

	// next hour: the window restarts, one alert again once over the limit
	now = now.Add(time.Hour + time.Second)
	alerts = nil
	readRows(podA, actor, 20000)
	readRows(podB, actor, 1)
	readRows(podA, actor, 1)
	if len(alerts) != 1 || alerts[0] != 20001 {
		t.Fatalf("next window alerts: %v", alerts)
	}

	// per-pod memory (rate_limit_store=memory, or the PG fallback): each pod sees only its own rows
	alerts = nil
	memA := BulkReadAlertCounter(NewMemoryLimiter(clock), BulkReadLimit, alert)
	memB := BulkReadAlertCounter(NewMemoryLimiter(clock), BulkReadLimit, alert)
	for i := 0; i < 3; i++ {
		readRows(memA, actor, 5000)
		readRows(memB, actor, 5000)
	}
	if len(alerts) != 0 {
		t.Fatalf("per-pod memory must not see the other pod's rows: %v", alerts)
	}
	readRows(memA, actor, 5001) // 20,001 on pod A alone
	if len(alerts) != 1 || alerts[0] != 20001 {
		t.Fatalf("per-pod alert: %v", alerts)
	}
}
