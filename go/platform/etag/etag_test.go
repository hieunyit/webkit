package etag

import (
	"net/http"
	"net/http/httptest"
	"testing"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

func TestPLT04_ETagIfMatchAndIfNoneMatch(t *testing.T) {
	if got := Format(12); got != `"v12"` {
		t.Fatalf("Format(12) = %q", got)
	}

	// Missing If-Match -> 428 if_match_required
	r := httptest.NewRequest("PATCH", "/api/v1/users/1", nil)
	if err := CheckIfMatch(r, 12); apierr.From(err).Status != 428 || apierr.From(err).Code != apierr.CodeIfMatchRequired {
		t.Fatalf("expected 428 if_match_required, got %v", err)
	}

	// Mismatch -> 412 etag_mismatch
	r.Header.Set("If-Match", `"v11"`)
	if err := CheckIfMatch(r, 12); apierr.From(err).Status != 412 || apierr.From(err).Code != apierr.CodeETagMismatch {
		t.Fatalf("expected 412 etag_mismatch, got %v", err)
	}

	// Weak ETag rejected for If-Match -> 412
	r.Header.Set("If-Match", `W/"v12"`)
	if err := CheckIfMatch(r, 12); apierr.From(err).Status != 412 {
		t.Fatalf("weak ETag must fail If-Match, got %v", err)
	}

	// Exact strong match -> nil
	r.Header.Set("If-Match", `"v12"`)
	if err := CheckIfMatch(r, 12); err != nil {
		t.Fatalf("exact match failed: %v", err)
	}

	// If-None-Match -> 304
	w := httptest.NewRecorder()
	rGet := httptest.NewRequest("GET", "/api/v1/users/1", nil)
	rGet.Header.Set("If-None-Match", `W/"v12"`)
	if !CheckIfNoneMatch(w, rGet, 12) || w.Code != http.StatusNotModified || w.Header().Get("ETag") != `"v12"` {
		t.Fatalf("expected 304 with ETag, got %d %q", w.Code, w.Header().Get("ETag"))
	}
}
