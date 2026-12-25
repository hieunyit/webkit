package errors

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// J1 review M1: a deadlock or serialization failure is a retryable 503 unavailable with Retry-After, not a 500.
func TestJ_M1_DeadlockIsRetryable503(t *testing.T) {
	for _, code := range []string{"40P01", "40001"} {
		e := From(&pgconn.PgError{Code: code})
		if e.Status != 503 || e.Code != CodeUnavailable || e.Header.Get("Retry-After") == "" {
			t.Errorf("%s: %d %s %v", code, e.Status, e.Code, e.Header)
		}
	}
}
