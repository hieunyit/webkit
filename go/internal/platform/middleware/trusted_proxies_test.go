package middleware

import (
	"net/http/httptest"
	"testing"
)

// EXTERNAL-7 #8: bare addresses, IPv4-mapped peers and zones in server.trusted_proxies.
func TestT_1_TrustedProxies(t *testing.T) {
	trusted := ParseTrustedProxies([]string{"10.0.0.0/8", " 192.0.2.10 ", "::ffff:172.16.0.0/108", "fe80::/10", "2001:db8::5", "garbage", ""})
	if len(trusted) != 5 {
		t.Fatalf("parsed %v", trusted)
	}
	for _, tc := range []struct{ name, remote, xff, want string }{
		{"mapped proxy", "[::ffff:10.1.1.1]:80", "198.51.100.7", "198.51.100.7"},
		{"bare proxy address", "192.0.2.10:80", "198.51.100.7", "198.51.100.7"},
		{"neighbour of the bare address", "192.0.2.11:80", "198.51.100.7", "192.0.2.11"},
		{"mapped prefix, plain peer", "172.16.0.9:80", "198.51.100.7", "198.51.100.7"},
		{"outside the mapped prefix", "172.32.0.9:80", "198.51.100.7", "172.32.0.9"},
		{"zoned proxy", "[fe80::1%eth0]:80", "198.51.100.7", "198.51.100.7"},
		{"bare IPv6", "[2001:db8::5]:80", "2001:db8:1::1", "2001:db8:1::1"},
		{"mapped client", "10.1.1.1:80", "::ffff:198.51.100.7", "198.51.100.7"},
		{"mapped hop in the chain", "10.1.1.1:80", "6.6.6.6, 198.51.100.7, ::ffff:10.2.2.2", "198.51.100.7"},
		{"untrusted mapped client cannot spoof", "[::ffff:203.0.113.9]:80", "1.2.3.4", "203.0.113.9"},
		{"garbage hop", "10.1.1.1:80", "6.6.6.6, nonsense", "10.1.1.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.remote
		r.Header.Set("X-Forwarded-For", tc.xff)
		if got := ResolveClientIP(r, trusted); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.1.1.1:80"
	r.Header.Set("X-Forwarded-For", "198.51.100.7")
	if got := ResolveClientIP(r, nil); got != "10.1.1.1" {
		t.Errorf("no trusted proxy configured: %s", got)
	}
}
