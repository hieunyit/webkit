package webkit

import (
	"bytes"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/platform/config"
)

// COMPLIANCE v5 gap #11 (SEC-11): the app logger allowlists attribute keys in production only, extended by
// observability.log_allowlist_extra (WEBKIT_OBSERVABILITY_LOG_ALLOWLIST_EXTRA, comma separated).
func TestN_11_AppLoggerAllowlistInProduction(t *testing.T) {
	t.Setenv("WEBKIT_OBSERVABILITY_LOG_ALLOWLIST_EXTRA", "sku, warehouse")
	for _, env := range []string{"production", "staging"} {
		var buf bytes.Buffer
		cfg := &config.Config{}
		cfg.App.DeployEnv = env
		newLogger(&buf, cfg).Info("x", "request_id", "r", "sku", "S1", "customer_email", "c@d.e")
		out := buf.String()
		if !strings.Contains(out, `"request_id":"r"`) || !strings.Contains(out, `"sku":"S1"`) {
			t.Fatalf("%s: allowlisted keys lost: %s", env, out)
		}
		if filtered := strings.Contains(out, `"customer_email":"[FILTERED]"`); filtered != (env == "production") {
			t.Fatalf("%s: filtered=%v: %s", env, filtered, out)
		}
	}
}
