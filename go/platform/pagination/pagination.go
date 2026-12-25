// Package pagination implements AIP-158 HMAC-signed opaque page tokens with key rotation (PLT-02, OPS-06).
package pagination

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
)

const (
	DefaultPageSize = 50
	MaxPageSize     = 200 // hard ceiling (spec: page_size 1..200); limits.page_size_max can only lower it
)

var pageSizeMax atomic.Int32

func init() { pageSizeMax.Store(MaxPageSize) }

// SetMaxPageSize applies limits.page_size_max (PLT-02) process-wide; values outside 1..MaxPageSize are ignored.
// Call once at startup, before serving.
func SetMaxPageSize(n int) {
	if n >= 1 && n <= MaxPageSize {
		pageSizeMax.Store(int32(n))
	}
}

// EffectiveMaxPageSize is the page_size ceiling in force (limits.page_size_max, default MaxPageSize).
func EffectiveMaxPageSize() int { return int(pageSizeMax.Load()) }

type Request struct {
	PageSize     int
	PageToken    string
	IncludeTotal bool
	// IncludeHiddenCount is include_hidden_count=true (M4, RBAC-06/SEC-09): also count the rows matching the filter
	// that the caller's scope hides (hidden_count). Opt-in because it costs one more count query.
	IncludeHiddenCount bool
	OrderBy            string
	Fields             []string
	Expand             []string
}

// Page is the standard list response envelope (spec section 4).
type Page[T any] struct {
	Items         []T    `json:"items"`
	NextPageToken string `json:"next_page_token,omitempty"`
	TotalSize     *int64 `json:"total_size,omitempty"`
	// HiddenCount is the number of rows matching the filter that the caller may not see because of its permission
	// scope (spec 4.1, RBAC-06, SEC-09): a count only, never ids or content. Nil when not requested or when the
	// caller holds no scope at all on the collection.
	HiddenCount *int64 `json:"hidden_count,omitempty"`
}

func NewPage[T any](items []T, nextToken string, total *int64) Page[T] {
	if items == nil {
		items = make([]T, 0)
	}
	return Page[T]{
		Items:         items,
		NextPageToken: nextToken,
		TotalSize:     total,
	}
}

// ParseRequest parses standard list query parameters (page_size, page_token, include_total, order_by, fields, expand).
// page_size > maxSize is silently clamped to maxSize per spec section 4.
func ParseRequest(r *http.Request, maxSize int) (Request, error) {
	if eff := EffectiveMaxPageSize(); maxSize <= 0 || maxSize > eff {
		maxSize = eff
	}
	q := r.URL.Query()
	req := Request{
		PageSize:  DefaultPageSize,
		PageToken: strings.TrimSpace(q.Get("page_token")),
		OrderBy:   strings.TrimSpace(q.Get("order_by")),
	}
	if raw := strings.TrimSpace(q.Get("page_size")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return req, apierr.InvalidRequest("page_size must be a positive integer")
		}
		if n > maxSize {
			n = maxSize
		}
		req.PageSize = n
	}
	if raw := strings.TrimSpace(q.Get("include_total")); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return req, apierr.InvalidRequest("include_total must be a boolean")
		}
		req.IncludeTotal = b
	}
	if raw := strings.TrimSpace(q.Get("include_hidden_count")); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return req, apierr.InvalidRequest("include_hidden_count must be a boolean")
		}
		req.IncludeHiddenCount = b
	}
	if raw := strings.TrimSpace(q.Get("fields")); raw != "" {
		req.Fields = splitCSV(raw)
	}
	if raw := strings.TrimSpace(q.Get("expand")); raw != "" {
		req.Expand = splitCSV(raw)
	}
	return req, nil
}

// Cursor holds the signed state inside an opaque page_token: sort key values, tie-breaker id, and filter checksum.
type Cursor struct {
	Keys       []any  `json:"k,omitempty"`
	ID         string `json:"id"`
	FilterHash string `json:"f,omitempty"`
}

// Codec signs and verifies opaque page tokens using a versioned HMAC keyring (OPS-06). It has no public
// constructor and its zero value is not usable: modules sign page tokens with Deps.Pages, other code with
// NewKeysetCodec.
type Codec struct {
	ring *keys.Keyring
}

// Encode serializes and signs c as "<ver>.<b64payload>.<b64sig>".
func (c *Codec) Encode(cur Cursor) (string, error) {
	payload, err := json.Marshal(cur)
	if err != nil {
		return "", err
	}
	p64 := base64.RawURLEncoding.EncodeToString(payload)
	ver, sig, err := c.ring.Sign([]byte(p64))
	if err != nil {
		return "", err
	}
	s64 := base64.RawURLEncoding.EncodeToString(sig)
	return strconv.Itoa(ver) + "." + p64 + "." + s64, nil
}

// Decode verifies token signature and filter checksum; tampering or filter mismatch returns 400 invalid_request.
func (c *Codec) Decode(token string, expectedFilterHash string) (Cursor, error) {
	var cur Cursor
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return cur, apierr.InvalidRequest("Invalid page_token")
	}
	ver, err := strconv.Atoi(parts[0])
	if err != nil || ver <= 0 {
		return cur, apierr.InvalidRequest("Invalid page_token")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return cur, apierr.InvalidRequest("Invalid page_token")
	}
	if !c.ring.Verify(ver, []byte(parts[1]), sig) {
		return cur, apierr.InvalidRequest("Invalid page_token")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return cur, apierr.InvalidRequest("Invalid page_token")
	}
	if err := json.Unmarshal(raw, &cur); err != nil {
		return cur, apierr.InvalidRequest("Invalid page_token")
	}
	if expectedFilterHash != "" && cur.FilterHash != expectedFilterHash {
		return cur, apierr.InvalidRequest("page_token does not match the current filter")
	}
	return cur, nil
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
