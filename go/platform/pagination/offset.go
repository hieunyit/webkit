package pagination

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
	"github.com/hieunyit/webkit/go/internal/platform/listrows"
)

// Shared helpers for lists whose rows are read in a stable order and paged by an HMAC-signed opaque token that
// carries the position and a checksum of the active filter (spec section 4: a tampered token, or a token replayed
// with another filter, is 400 invalid_request). Every core list handler uses these instead of hand-rolled cursors.

type offsetCursor struct {
	Offset int    `json:"o"`
	Filter string `json:"f"`
}

// KeyFor derives the signing key of a module's page tokens from keys.page_token (env WEBKIT_KEYS_PAGE_TOKEN; a
// dev-only constant when unset).
func KeyFor(module string) []byte {
	if k := keys.PageToken(); k != "" {
		return []byte(module + ":" + k)
	}
	return []byte("webkit-" + module + "-page-key")
}

// FilterHash returns a short checksum of the filter parts.
func FilterHash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// EncodeOffset signs a page token for the row position offset.
func EncodeOffset(key []byte, offset int, fhash string) string {
	b, _ := json.Marshal(offsetCursor{Offset: offset, Filter: fhash})
	mac := hmac.New(sha256.New, key)
	mac.Write(b)
	return base64.RawURLEncoding.EncodeToString(b) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// DecodeOffset verifies tok and returns its position; an empty token is position 0.
func DecodeOffset(key []byte, tok, wantFilter string) (int, error) {
	if tok == "" {
		return 0, nil
	}
	p, sig, ok := strings.Cut(tok, ".")
	if !ok {
		return 0, apierr.InvalidRequest("Invalid page_token")
	}
	raw, err1 := base64.RawURLEncoding.DecodeString(p)
	wantSig, err2 := base64.RawURLEncoding.DecodeString(sig)
	if err1 != nil || err2 != nil {
		return 0, apierr.InvalidRequest("Invalid page_token")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	if !hmac.Equal(mac.Sum(nil), wantSig) {
		return 0, apierr.InvalidRequest("Invalid page_token")
	}
	var c offsetCursor
	if err := json.Unmarshal(raw, &c); err != nil || c.Offset < 0 || c.Filter != wantFilter {
		return 0, apierr.InvalidRequest("page_token does not match the filter")
	}
	return c.Offset, nil
}

// OffsetParams parses page_size (default 50; the default and an explicit value are clamped to the page_size ceiling), page_token and include_total.
func OffsetParams(r *http.Request, key []byte, fhash string) (limit, offset int, includeTotal bool, err error) {
	q := r.URL.Query()
	limit = defaultPageSize()
	if ps := q.Get("page_size"); ps != "" {
		n, e := strconv.Atoi(ps)
		if e != nil || n <= 0 {
			return 0, 0, false, apierr.InvalidRequest("page_size must be a positive integer")
		}
		if m := EffectiveMaxPageSize(); n > m {
			n = m
		}
		limit = n
	}
	offset, err = DecodeOffset(key, q.Get("page_token"), fhash)
	if err != nil {
		return 0, 0, false, err
	}
	includeTotal = strings.EqualFold(q.Get("include_total"), "true")
	return limit, offset, includeTotal, nil
}

// Slice pages an ordered, already loaded list: it returns the page for the request's page_size/page_token (and
// total_size when include_total=true) with next_page_token set when more rows follow. module namespaces the key.
func Slice[T any](r *http.Request, module string, items []T, filter ...string) (Page[T], error) {
	key := KeyFor(module)
	fhash := FilterHash(filter...)
	limit, offset, includeTotal, err := OffsetParams(r, key, fhash)
	if err != nil {
		return Page[T]{}, err
	}
	total := int64(len(items))
	if offset > len(items) {
		offset = len(items)
	}
	end := offset + limit
	next := ""
	if end < len(items) {
		next = EncodeOffset(key, end, fhash)
	} else {
		end = len(items)
	}
	var tp *int64
	if includeTotal {
		tp = &total
	}
	return NewPage(items[offset:end], next, tp), nil
}

// WriteSlice is Slice plus the JSON response (200) or the problem+json error.
func WriteSlice[T any](w http.ResponseWriter, r *http.Request, module string, items []T, filter ...string) {
	pg, err := Slice(r, module, items, filter...)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	listrows.Report(r.Context(), len(pg.Items))
	httpx.JSON(w, http.StatusOK, pg)
}
