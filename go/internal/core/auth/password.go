package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"
)

// Argon2id parameters (AUTH-03): m = 19 MiB, t = 2, p = 1. They live inside the PHC string so they can change later.
const (
	argonMem     = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonKeyLen  = 32
	argonSaltLen = 16
)

func normalizePW(p string) string { return norm.NFKC.String(p) }

func HashPassword(pw string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(normalizePW(pw)), salt, argonTime, argonMem, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMem, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword compares in constant time, reading parameters from the hash string.
func VerifyPassword(pw, encoded string) bool {
	p := strings.Split(encoded, "$")
	if len(p) != 6 || p[1] != "argon2id" {
		return false
	}
	var v int
	var m, t uint32
	var th uint8
	if _, err := fmt.Sscanf(p[2], "v=%d", &v); err != nil || v != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(p[3], "m=%d,t=%d,p=%d", &m, &t, &th); err != nil || m > 1<<20 || t > 10 || th == 0 {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(p[4])
	want, err2 := base64.RawStdEncoding.DecodeString(p[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(normalizePW(pw)), salt, t, m, th, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash is verified when the account does not exist so timing matches a real check (AUTH-05).
var dummyHash = func() string { h, _ := HashPassword("dummy-password-for-timing"); return h }()

// PolicyConfig are the password rules of AUTH-03 (limits editable on the System page).
type PolicyConfig struct {
	MinWithMFA    int // 8
	MinWithoutMFA int // 15
	Max           int // >= 64
	SystemName    string
}

func DefaultPolicy(system string) PolicyConfig {
	return PolicyConfig{MinWithMFA: 8, MinWithoutMFA: 15, Max: 128, SystemName: system}
}

// Check returns "" when ok, or a field error code: too_short, too_long, breached_password, weak_password.
func (c PolicyConfig) Check(pw, email string, hasMFA bool, bloom *Bloom) string {
	n := utf8.RuneCountInString(normalizePW(pw))
	minLen := c.MinWithoutMFA
	if hasMFA {
		minLen = c.MinWithMFA
	}
	switch {
	case n < minLen:
		return "too_short"
	case n > c.Max:
		return "too_long"
	}
	low := strings.ToLower(normalizePW(pw))
	if bloom != nil && bloom.Test(low) {
		return "breached_password"
	}
	if c.SystemName != "" && strings.Contains(low, strings.ToLower(c.SystemName)) && n < minLen+8 {
		return "weak_password"
	}
	if email != "" {
		e := strings.ToLower(email)
		if low == e || (len(low) >= 4 && strings.Contains(e, low)) || (strings.Contains(low, e)) {
			return "weak_password"
		}
		if local, _, ok := strings.Cut(e, "@"); ok && len(local) >= 4 && low == local {
			return "weak_password"
		}
	}
	return ""
}
