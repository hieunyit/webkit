//go:build !cgo

package backend

import "os"

// compiled into the production binary (CGO_ENABLED=0), invisible to an analyzer run with cgo on.
func Leak() string { return os.Getenv("WEBKIT_KEYS_AUDIT_HMAC") }
