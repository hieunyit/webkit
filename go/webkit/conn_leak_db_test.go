package webkit

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// dbConns counts the sessions on the test database other than the counting one.
func dbConns(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestApps_CloseReleasesEveryConnection: building and closing apps (with plugins, breaker included) must give every
// database connection back; a leak of a few connections per app exhausts max_connections over the suite.
func TestApps_CloseReleasesEveryConnection(t *testing.T) {
	probe := t2Pool(t)
	before := dbConns(t, probe)
	for range 4 {
		e := p1DBApp(t)
		if err := e.app.pm().Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
		e.app.Close()
	}
	deadline := time.Now().Add(10 * time.Second)
	var after int
	for {
		after = dbConns(t, probe)
		if after <= before || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if after > before {
		t.Fatalf("connections: %d before, %d after closing 4 apps", before, after)
	}
}
