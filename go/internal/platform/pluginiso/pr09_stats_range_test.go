package pluginiso_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// PR-09 (plan v2 §4.4): core_api.stats_audit_range / stats_logins_range return what the views return for the same
// UTC days ([p_from, p_to), raw occurred_at, whatever the session time zone), stats_audit_range without the buckets of
// fewer than 5 events, and refuse a missing, empty, reversed or longer than 366 days range, a core role and more than
// 50000 buckets. Grants and lifecycle states: TestPR05_LifecycleMatrix (the functions are in the catalog).
//
// core.audit_events is append-only: the events are written on a random day of 1900-1954 under a random module, so a
// re-run on the same database neither sees nor disturbs earlier rows.
func TestPR09_StatsRangeFunctions(t *testing.T) {
	e := setupPR05(t)
	ctx := context.Background()
	d := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, rand.IntN(20000))
	mod := fmt.Sprintf("zzpr09_%d", rand.Int64())
	day := func(n int) time.Time { return d.AddDate(0, 0, n) }
	ins := func(at time.Time, action, result string, count int) {
		t.Helper()
		m := mod
		if !strings.HasPrefix(action, mod) {
			m = "auth"
		}
		e.exec(`INSERT INTO core.audit_events (id, occurred_at, action, module, result)
			SELECT gen_random_uuid(), $1, $2, $3, $4 FROM generate_series(1, $5)`, at, action, m, result, count)
	}
	ins(day(-1).Add(24*time.Hour-time.Second), mod+".x", "success", 5)    // before p_from
	ins(day(0), mod+".x", "success", 6)                                   // first instant of p_from
	ins(day(0).Add(time.Hour), mod+".y", "failure", 4)                    // 4 < 5: dropped
	ins(day(1).Add(12*time.Hour), mod+".x", "success", 5)                 // exactly 5: kept
	ins(day(2).Add(24*time.Hour-time.Millisecond), mod+".x", "denied", 7) // last millisecond of the range
	ins(day(3), mod+".x", "success", 9)                                   // p_to itself: excluded
	ins(day(1), "auth.login", "success", 1)                               // logins: no threshold
	ins(day(1).Add(time.Minute), "auth.login_failed", "failure", 2)       //
	ins(day(1).Add(2*time.Minute), "sso.login", "denied", 1)              // any non-success: failure
	ins(day(3).Add(-time.Microsecond), "sso.login", "success", 3)         // last instant of day(2)

	conn := e.conns[pa]
	// a session time zone far from UTC changes nothing: days are UTC
	if _, err := conn.Exec(ctx, `SET TimeZone = 'Pacific/Kiritimati'`); err != nil {
		t.Fatal(err)
	}
	type bucket struct {
		Day                    string
		Module, Action, Result string
		N                      int64
	}
	collect := func(q string, args ...any) ([]bucket, error) {
		rows, err := conn.Query(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[bucket])
	}
	audit, err := collect(`SELECT day::text, module, action, result, n FROM core_api.stats_audit_range($1, $2)
		WHERE module = $3 ORDER BY 1, 2, 3, 4`, day(0), day(3), mod)
	if err != nil {
		t.Fatal(err)
	}
	ds := func(n int) string { return day(n).Format(time.DateOnly) }
	want := []bucket{{ds(0), mod, mod + ".x", "success", 6}, {ds(1), mod, mod + ".x", "success", 5}, {ds(2), mod, mod + ".x", "denied", 7}}
	if !slices.Equal(audit, want) {
		t.Fatalf("stats_audit_range:\n got %v\nwant %v", audit, want)
	}
	// the view, on the same days, has the same buckets plus the small one
	view, err := collect(`SELECT day::text, module, action, result, n FROM core_api.stats_audit_daily
		WHERE module = $3 AND day >= $1::date AND day < $2::date ORDER BY 1, 2, 3, 4`, day(0), day(3), mod)
	if err != nil {
		t.Fatal(err)
	}
	small := bucket{ds(0), mod, mod + ".y", "failure", 4}
	if !slices.Equal(slices.DeleteFunc(slices.Clone(view), func(b bucket) bool { return b == small }), want) || len(view) != 4 {
		t.Fatalf("stats_audit_daily on the same days: %v", view)
	}

	logins, err := collect(`SELECT day::text, '', '', result, n FROM core_api.stats_logins_range($1, $2) ORDER BY 1, 4`, day(1), day(3))
	if err != nil {
		t.Fatal(err)
	}
	wantLogins := []bucket{{ds(1), "", "", "failure", 3}, {ds(1), "", "", "success", 1}, {ds(2), "", "", "success", 3}}
	if !slices.Equal(logins, wantLogins) {
		t.Fatalf("stats_logins_range:\n got %v\nwant %v", logins, wantLogins)
	}
	viewLogins, err := collect(`SELECT day::text, '', '', result, n FROM core_api.stats_logins_daily
		WHERE day >= $1::date AND day < $2::date ORDER BY 1, 4`, day(1), day(3))
	if err != nil || !slices.Equal(viewLogins, wantLogins) {
		t.Fatalf("stats_logins_daily on the same days: %v (%v)", viewLogins, err)
	}

	code := func(err error) string {
		var pe *pgconn.PgError
		if errors.As(err, &pe) {
			return pe.Code
		}
		return fmt.Sprint(err)
	}
	for _, fn := range []string{"stats_audit_range", "stats_logins_range"} {
		for name, c := range map[string]struct {
			from, to any
			want     string
		}{
			"366 days":      {day(0), day(366), ""},
			"367 days":      {day(0), day(367), "22023"},
			"empty":         {day(0), day(0), "22023"},
			"reversed":      {day(1), day(0), "22023"},
			"no p_from":     {nil, day(1), "22023"},
			"no p_to":       {day(0), nil, "22023"},
			"one day (min)": {day(0), day(1), ""},
		} {
			_, err := collect(`SELECT '', '', '', '', count(*) FROM core_api.`+fn+`($1::date, $2::date)`, c.from, c.to)
			if got := code(err); (c.want == "" && err != nil) || (c.want != "" && got != c.want) {
				t.Errorf("%s %s: %v, want %q", fn, name, err, c.want)
			}
		}
		// the core (a role without core.plugin_grants) uses the datasets: the function refuses it
		_, err := e.core.Exec(ctx, `SELECT * FROM core_api.`+fn+`($1, $2)`, day(0), day(1))
		if code(err) != "42501" {
			t.Errorf("%s as a core role: %v, want 42501", fn, err)
		}
	}

	// more than 50000 buckets: refused, not truncated (50001 actions x 5 events on one day of its own)
	big := day(10)
	if err := pgx.BeginFunc(ctx, e.core, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '120s'`); err != nil { // 250k rows, every audit index
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO core.audit_events (id, occurred_at, action, module)
			SELECT gen_random_uuid(), $1, $2 || '.a' || (i % 50001), $2 FROM generate_series(0, 250004) i`, big, mod)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := collect(`SELECT day::text, module, action, result, n FROM core_api.stats_audit_range($1, $2)`, big, big.AddDate(0, 0, 1)); code(err) != "54000" {
		t.Errorf("50001 buckets: %v, want 54000", err)
	}
}
