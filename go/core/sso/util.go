package sso

import (
	"crypto/subtle"
	"encoding/base64"
)

func base64URL(b []byte) string            { return base64.RawURLEncoding.EncodeToString(b) }
func unbase64URL(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }
func ctEq(a, b string) bool                { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
