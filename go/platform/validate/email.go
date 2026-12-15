package validate

import (
	"net/mail"
	"regexp"
	"strings"
)

// emailRe matches a bare email address with a valid DNS domain (at least one dot and a >=2-letter TLD), matching
// Zod v4 z.email() so CLI, API validation, and web login enforce one email format.
var emailRe = regexp.MustCompile(`^(?:[A-Za-z0-9_'+\-]+\.)*[A-Za-z0-9_'+\-]*[A-Za-z0-9_+-]@(?:[A-Za-z0-9](?:[A-Za-z0-9\-]*[A-Za-z0-9])?\.)+[A-Za-z]{2,}$`)

// IsEmail reports whether s is a normalized bare email address (no display name, no surrounding spaces, <= 254 bytes,
// and a domain with a TLD of at least two ASCII letters, rejecting bare hosts like admin@localhost).
func IsEmail(s string) bool {
	if len(s) == 0 || len(s) > 254 || strings.TrimSpace(s) != s {
		return false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s {
		return false
	}
	return emailRe.MatchString(s)
}

// NormalizeEmail trims whitespace, lowercases raw, and reports whether the result is a valid email address.
func NormalizeEmail(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	return s, IsEmail(s)
}
