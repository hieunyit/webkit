package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// waitDBQuiet waits until no other backend of the test database has run anything for 200ms: the job and dispatch
// loops have done their wake-up polls and are sleeping.
func waitDBQuiet(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var busy int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND pid <> pg_backend_pid() AND backend_type = 'client backend'
			AND (state <> 'idle' OR state_change > clock_timestamp() - interval '200 milliseconds')`).Scan(&busy); err != nil {
			t.Fatal(err)
		}
		if busy == 0 {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("the database did not go quiet (%d busy backends)", busy)
		}
	}
}
