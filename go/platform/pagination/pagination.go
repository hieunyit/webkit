// Package pagination implements AIP-158 HMAC-signed opaque page tokens (PLT-02).
package pagination

import (
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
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

// defaultPageSize is the page size of a request without page_size: the ceiling applies to it too.
func defaultPageSize() int { return min(DefaultPageSize, EffectiveMaxPageSize()) }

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
		PageSize:  min(DefaultPageSize, maxSize),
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
