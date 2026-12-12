package testkit

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
)

// QueryCounter is a pgx tracer that counts the SQL statements a pool runs (spec 9.2: at most 10 SQL per request).
// Attach it with webkit.App.SetDBTracer (or pgxpool config ConnConfig.Tracer), then wrap the request in Budget/Measure.
// The job/delivery poller statements (claims and the P4b next-due probes) are ignored. Transaction control (BEGIN, COMMIT, ROLLBACK) is not counted; every other statement, including those inside a
// transaction and those of background goroutines on the same pool, is. Run budget tests sequentially (go test -p 1).
type QueryCounter struct {
	n   atomic.Int64
	log atomic.Pointer[[]string]
}

// backgroundSQL are statements of the worker loops (job and webhook-delivery pollers), which run on their own timer
// and belong to no request.
var backgroundSQL = []string{"-- name: ReclaimExpiredLeases", "-- name: ClaimDueJob", "-- name: ClaimDueDelivery", "-- name: NextJobDue", "-- name: NextDeliveryDue"}

var _ pgx.QueryTracer = (*QueryCounter)(nil)

func (c *QueryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	for _, bg := range backgroundSQL {
		if strings.Contains(d.SQL, bg) {
			return ctx
		}
	}
	s := strings.ToUpper(strings.TrimSpace(d.SQL))
	if s == "BEGIN" || s == "COMMIT" || s == "ROLLBACK" || strings.HasPrefix(s, "BEGIN ") || strings.HasPrefix(s, "SAVEPOINT") || strings.HasPrefix(s, "RELEASE") {
		return ctx
	}
	c.n.Add(1)
	for {
		old := c.log.Load()
		var next []string
		if old != nil {
			next = append(next, *old...)
		}
		next = append(next, strings.Join(strings.Fields(d.SQL), " "))
		if c.log.CompareAndSwap(old, &next) {
			break
		}
	}
	return ctx
}

func (c *QueryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Reset zeroes the counter and the recorded statements.
func (c *QueryCounter) Reset() { c.n.Store(0); c.log.Store(nil) }

// Count is the number of statements since the last Reset.
func (c *QueryCounter) Count() int { return int(c.n.Load()) }

// Statements returns the SQL (whitespace collapsed) since the last Reset.
func (c *QueryCounter) Statements() []string {
	if p := c.log.Load(); p != nil {
		return append([]string(nil), *p...)
	}
	return nil
}

// Measure resets the counter, runs fn and returns the number of statements fn caused.
func (c *QueryCounter) Measure(fn func()) int {
	c.Reset()
	fn()
	return c.Count()
}

// Budget fails t when fn runs more than limit statements; label names the request in the message, which lists the SQL.
func (c *QueryCounter) Budget(t testing.TB, label string, limit int, fn func()) {
	t.Helper()
	if n := c.Measure(fn); n > limit {
		t.Errorf("%s ran %d SQL statements, budget %d:\n  %s", label, n, limit, strings.Join(c.Statements(), "\n  "))
	} else {
		t.Logf("%s: %d SQL statements (budget %d)", label, n, limit)
	}
}
