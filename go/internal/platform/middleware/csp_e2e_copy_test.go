package middleware

import (
	"os"
	"strings"
	"testing"
)

// TestT_3_CSPCopyMatchesE2E keeps web/e2e/lib/csp.txt, the header the Playwright CSP specs serve pages with, equal to
// the production policy, and the policy free of inline allowances (EXTERNAL-7 item 5.1).
func TestT_3_CSPCopyMatchesE2E(t *testing.T) {
	b, err := os.ReadFile("../../../../web/e2e/lib/csp.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(b)); got != DefaultStrictCSP {
		t.Errorf("web/e2e/lib/csp.txt = %q, want DefaultStrictCSP %q", got, DefaultStrictCSP)
	}
	if strings.Contains(DefaultStrictCSP, "unsafe-") {
		t.Errorf("DefaultStrictCSP must not allow inline or eval: %q", DefaultStrictCSP)
	}
}
