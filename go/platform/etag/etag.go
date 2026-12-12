// Package etag implements optimistic concurrency via version-based ETags, If-Match, and If-None-Match (PLT-04, spec 5.1).
package etag

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// Format returns the strong ETag string `"v<version>"` per spec section 3.3.
func Format(version int64) string {
	return fmt.Sprintf(`"v%d"`, version)
}

// Parse extracts version from a strong ETag `"v12"`. If allowWeak is true, `W/"v12"` is also accepted.
func Parse(raw string, allowWeak bool) (int64, bool) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "W/") {
		if !allowWeak {
			return 0, false
		}
		s = strings.TrimPrefix(s, "W/")
	}
	if len(s) < 4 || s[0] != '"' || s[len(s)-1] != '"' {
		return 0, false
	}
	inner := s[1 : len(s)-1]
	if !strings.HasPrefix(inner, "v") {
		return 0, false
	}
	v, err := strconv.ParseInt(inner[1:], 10, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

// Set writes the ETag response header for version.
func Set(w http.ResponseWriter, version int64) {
	w.Header().Set("ETag", Format(version))
}

// CheckIfMatch verifies the If-Match header against currentVersion.
// Missing header -> 428 if_match_required; mismatch or invalid/weak ETag -> 412 etag_mismatch.
func CheckIfMatch(r *http.Request, currentVersion int64) error {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return apierr.IfMatchRequired()
	}
	if raw == "*" {
		return nil
	}
	for _, part := range strings.Split(raw, ",") {
		if v, ok := Parse(part, false); ok && v == currentVersion {
			return nil
		}
	}
	return apierr.ETagMismatch()
}

// ParseIfMatch extracts the expected version from If-Match (useful for SQL `WHERE id = $1 AND version = $2`).
// Returns 428 if missing, 412 if malformed or weak.
func ParseIfMatch(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, apierr.IfMatchRequired()
	}
	v, ok := Parse(raw, false)
	if !ok {
		return 0, apierr.ETagMismatch()
	}
	return v, nil
}

// CheckIfNoneMatch sets ETag and writes 304 Not Modified if If-None-Match matches currentVersion.
// Returns true when 304 was written (caller should return without writing a body).
func CheckIfNoneMatch(w http.ResponseWriter, r *http.Request, currentVersion int64) bool {
	Set(w, currentVersion)
	raw := strings.TrimSpace(r.Header.Get("If-None-Match"))
	if raw == "" {
		return false
	}
	if raw == "*" {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	for _, part := range strings.Split(raw, ",") {
		if v, ok := Parse(part, true); ok && v == currentVersion {
			w.WriteHeader(http.StatusNotModified)
			return true
		}
	}
	return false
}

// RequireIfMatch middleware enforces that an If-Match header is present on requests (returns 428 if absent).
func RequireIfMatch(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSpace(r.Header.Get("If-Match")) == "" {
			apierr.Write(w, r, apierr.IfMatchRequired())
			return
		}
		next.ServeHTTP(w, r)
	})
}
