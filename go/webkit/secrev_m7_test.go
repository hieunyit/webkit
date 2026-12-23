package webkit

import (
	"net/netip"
	"testing"

	"github.com/hieunyit/webkit/go/platform/config"
)

func TestSECREV_M7_WarnWhenNoTrustedProxies(t *testing.T) {
	cfg := &config.Config{}
	if !warnNoTrustedProxies(cfg, true) {
		t.Fatal("in-cluster with empty trusted_proxies must warn")
	}
	if warnNoTrustedProxies(cfg, false) {
		t.Fatal("bare dev run must not warn")
	}
	cfg.Server.TrustedProxyPrefixes = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	if warnNoTrustedProxies(cfg, true) {
		t.Fatal("configured proxies must not warn")
	}
}

// CQ-10: a dev deployment in a cluster is not warned about trusted_proxies.
func TestCQ10_NoTrustedProxiesWarningInDev(t *testing.T) {
	t.Setenv("WEBKIT_APP_DEPLOY_ENV", "dev")
	if warnNoTrustedProxies(mustLoad(t, "../../webkit.yaml"), true) {
		t.Fatal("deploy_env=dev must not warn")
	}
}
