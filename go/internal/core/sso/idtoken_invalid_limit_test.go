package sso

import (
	"errors"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// SEC-27 (M1): verification errors map to short non-sensitive reasons; the audit rows are rate-limited.
func TestM_1_IDTokenInvalidReasonAndLimit(t *testing.T) {
	for err, want := range map[error]string{
		errors.New("oidc: failed to verify signature: x"):                            "signature",
		&oidc.TokenExpiredError{Expiry: time.Now()}:                                  "expired",
		errors.New("oidc: id token issued by a different provider, expected issuer"): "issuer",
		errors.New("oidc: expected audience \"a\" got []"):                           "audience",
		errors.New("oidc: malformed jwt"):                                            "malformed",
		errors.New("boom"):                                                           "invalid",
	} {
		if got := idTokenFailureReason(err); got != want {
			t.Errorf("%v: %s want %s", err, got, want)
		}
	}
	now := time.Now()
	n := 0
	for i := 0; i < 25; i++ {
		if idTokenAuditAllowed("m1-test", now) {
			n++
		}
	}
	if n != idTokenAuditPerMinute || !idTokenAuditAllowed("m1-test", now.Add(time.Minute)) {
		t.Fatalf("rate limit: %d allowed", n)
	}
}
