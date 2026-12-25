package sso

import "testing"

func TestPLT06_IdPIPAllowlist(t *testing.T) {
	if !ipAllowed(nil, "1.2.3.4") || !ipAllowed([]string{"10.0.0.0/8"}, "10.1.2.3") || ipAllowed([]string{"10.0.0.0/8"}, "11.1.2.3") {
		t.Fatal("ipAllowed")
	}
}
