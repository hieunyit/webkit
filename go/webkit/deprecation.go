package webkit

import (
	"net/http"
	"strconv"
	"sync"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/settings"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/reqvalidate"
	"github.com/hieunyit/webkit/go/module"
)

// maxDeprecatedTokenClients caps the distinct "token:<id>" values of webkit_deprecated_calls_total{client}; later
// tokens are counted as "token:other" so the series count stays bounded.
const maxDeprecatedTokenClients = 200

// deprecation is the spec 11 / 3.3 step for operations marked `deprecated: true` in the merged OpenAPI document
// (core + modules, indexed by reqvalidate whatever api.validate_requests is): every response carries
//
//	Deprecation: @<unix seconds of x-deprecated-at>   (RFC 9745; "true" when the date is not declared)
//	Sunset: <HTTP-date of x-sunset>                   (RFC 8594, when declared)
//	Link: <successor>; rel="successor-version"        (x-replaced-by, when declared)
//
// and the call is counted in webkit_deprecated_calls_total{operation,client} so operators see who still uses it.
// Routes of non-deprecated operations are returned unchanged (no per-request cost).
func (a *App) deprecation(info module.RouteInfo, h http.Handler) http.Handler {
	op, ok := a.validator.Operation(info.Method, info.Path)
	if !ok || (!op.Deprecated && op.Sunset.IsZero()) {
		return h
	}
	dep := ""
	if op.Deprecated {
		dep = "true"
		if !op.DeprecatedAt.IsZero() {
			dep = "@" + strconv.FormatInt(op.DeprecatedAt.Unix(), 10)
		}
	}
	sunset := ""
	if !op.Sunset.IsZero() {
		sunset = op.Sunset.UTC().Format(http.TimeFormat)
	}
	link := ""
	if op.ReplacedBy != "" {
		link = "<" + op.ReplacedBy + `>; rel="successor-version"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		if dep != "" {
			hd.Set("Deprecation", dep)
		}
		if sunset != "" {
			hd.Set("Sunset", sunset)
		}
		if link != "" {
			hd.Add("Link", link)
		}
		if op.Deprecated {
			metrics.DeprecatedCalls.WithLabelValues(op.Key, a.deprecatedClients.label(r)).Inc()
		}
		h.ServeHTTP(w, r)
	})
}

// clientLabels bounds the client label of webkit_deprecated_calls_total.
type clientLabels struct {
	mu     sync.Mutex
	tokens map[string]struct{}
}

// label is "token:<id>" for an API token (the first maxDeprecatedTokenClients tokens seen, then "token:other"),
// else the actor type ("user", "service_account"), else "anonymous". Never a user id: unbounded and personal data.
func (c *clientLabels) label(r *http.Request) string {
	if t, ok := auth.TokenFrom(r.Context()); ok && t != nil && t.ID != uuid.Nil {
		id := "token:" + t.ID.String()
		c.mu.Lock()
		defer c.mu.Unlock()
		if _, seen := c.tokens[id]; seen {
			return id
		}
		if len(c.tokens) >= maxDeprecatedTokenClients {
			return "token:other"
		}
		if c.tokens == nil {
			c.tokens = map[string]struct{}{}
		}
		c.tokens[id] = struct{}{}
		return id
	}
	if a, ok := module.ActorFrom(r.Context()); ok && a.SubjectType != "" {
		return a.SubjectType
	}
	return "anonymous"
}

// relaxedWarnings is the "cấu hình nới lỏng" entry of GET /settings warnings (and the relaxed-security banner of
// /meta) while request validation is not fully enforced: api.validate_requests=log (production default, DECISIONS
// M5/N3: read-only and unknown fields are still refused) or off.
func (a *App) relaxedWarnings() []settings.SecurityWarning {
	if a.validator == nil {
		return nil
	}
	switch a.validator.Mode() {
	case reqvalidate.Log:
		return []settings.SecurityWarning{{Code: "request_validation_not_enforced", Setting: "api.validate_requests",
			Message: module.I18n{
				"vi": "Cảnh báo: Kiểm schema request đang ở chế độ log (api.validate_requests = log): chỉ trường chỉ đọc và trường lạ bị từ chối, các vi phạm khác chỉ được ghi log",
				"en": "Warning: Request schema validation runs in log mode (api.validate_requests = log): only read-only and unknown fields are rejected, other violations are only logged",
			}}}
	case reqvalidate.Off:
		return []settings.SecurityWarning{{Code: "request_validation_off", Setting: "api.validate_requests",
			Message: module.I18n{
				"vi": "Cảnh báo: Kiểm schema request đang tắt (api.validate_requests = off)",
				"en": "Warning: Request schema validation is disabled (api.validate_requests = off)",
			}}}
	}
	return nil
}
