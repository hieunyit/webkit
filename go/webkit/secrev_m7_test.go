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
