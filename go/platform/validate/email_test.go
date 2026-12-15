package validate

import (
	"strings"
	"testing"
)

func TestIsEmailAndNormalizeEmail(t *testing.T) {
	valid := []string{
		"admin@example.com",
		"a+1.b_c@sub.example.vn",
		"ok@x.vn",
		"noreply@webkit.local",
		"Admin.User@Example.COM",
	}
	for _, s := range valid {
		if !IsEmail(s) {
			t.Errorf("IsEmail(%q) = false, want true", s)
		}
		norm, ok := NormalizeEmail("  " + s + "  ")
		if !ok || norm != strings.ToLower(s) {
			t.Errorf("NormalizeEmail(%q) = (%q, %v), want (%q, true)", s, norm, ok, strings.ToLower(s))
		}
	}

	invalid := []string{
		"",
		"   ",
		"admin@localhost",
		"webkit@localhost",
		"a@b",
		"a@b.c",
		"a@127.0.0.1",
		"a@b..com",
		"a@.com",
		"a@com.",
		"a@-b.com",
		"a@b-.com",
		"Admin <admin@example.com>",
		"a b@example.com",
		" admin@example.com",
		"admin@example.com ",
		strings.Repeat("a", 243) + "@example.com", // 255 bytes
	}
	for _, s := range invalid {
		if IsEmail(s) {
			t.Errorf("IsEmail(%q) = true, want false", s)
		}
	}
}
