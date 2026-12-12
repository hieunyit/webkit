package pluginiso

import (
	"net/netip"
	"testing"
)

// TestP_7_MetadataAlwaysBlocked (review M4): every cloud metadata / link-local address is refused, even by an egress
// rule that allows private addresses (an on-cluster service).
func TestP_7_MetadataAlwaysBlocked(t *testing.T) {
	for _, a := range []string{"169.254.169.254", "169.254.170.2", "169.254.170.23", "169.254.1.1", "fe80::1", "fd00:ec2::254",
		"fd00:ec2::23", "fd00:ec2::1", "168.63.129.16", "100.100.100.200", "::ffff:169.254.169.254", "192.0.0.192"} {
		if why := blockedAddr(netip.MustParseAddr(a), true); why == "" {
			t.Errorf("%s reachable with AllowPrivate", a)
		}
	}
	if why := blockedAddr(netip.MustParseAddr("10.1.2.3"), true); why != "" {
		t.Errorf("a declared private service is blocked: %s", why)
	}
}

// TestP_7_EgressFollowsApproval (review H3): a host in the manifest but not in the approved set is denied.
func TestP_7_EgressFollowsApproval(t *testing.T) {
	approved := map[string]bool{"api.example.com": true}
	e := &egress{plugin: "p7", o: EgressOptions{Rules: []EgressRule{{Host: "api.example.com"}, {Host: "evil.example.com"}},
		Allow: func(h string, _ int) bool { return approved[h] }}}
	if _, ok := e.rule("api.example.com", 443); !ok {
		t.Fatal("approved host denied")
	}
	if _, ok := e.rule("evil.example.com", 443); ok {
		t.Fatal("unapproved host allowed")
	}
}
