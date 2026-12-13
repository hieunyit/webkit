// Package log provides structured JSON slog logging with automatic secret/PII redaction (OPS-02, SEC-11).
package log

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

type ctxKey struct{}

// New builds a JSON slog.Logger writing to w (defaults to os.Stdout) wrapped with SEC-11 redaction (denylist only).
func New(w io.Writer, levelStr string) *slog.Logger {
	return NewWithOptions(w, Options{Level: levelStr})
}

// Options configures NewWithOptions.
type Options struct {
	// Level is debug | info (default) | warn | error.
	Level string
	// Allowlist turns on the attribute-key allowlist (SEC-11, COMPLIANCE v5 gap #11; on in production): the value
	// of every attribute whose key is neither in DefaultAllowedKeys nor in ExtraKeys is replaced by "[FILTERED]"
	// (the key stays, so a missing entry is visible). Keys inside slog.Group are checked one by one; the content of a
	// map logged under an allowed key is not (the denylist still applies to it).
	Allowlist bool
	// ExtraKeys extends the allowlist (observability.log_allowlist_extra), e.g. the keys a business module logs.
	ExtraKeys []string
}

// Filtered is the value logged in place of an attribute outside the allowlist.
const Filtered = "[FILTERED]"

// NewWithOptions builds the JSON logger: the key denylist (password, token, secret, ... -> "[REDACTED]", at every
// level of nested maps) always; the key allowlist when o.Allowlist. The two layers are independent: a sensitive
// key is redacted even when allowlisted.
func NewWithOptions(w io.Writer, o Options) *slog.Logger {
	if w == nil {
		w = os.Stdout
	}
	ho := &slog.HandlerOptions{Level: parseLevel(o.Level)}
	if o.Allowlist {
		ho.ReplaceAttr = allowlistReplacer(o.ExtraKeys)
	}
	return slog.New(&redactHandler{next: slog.NewJSONHandler(w, ho)})
}

// defaultAllowedKeys are the attribute keys the framework logs (TestN_11_SourceLogKeysAllowlisted keeps the list in
// step with the code) plus a few generic operational keys modules commonly use.
var defaultAllowedKeys = []string{
	// access log / request (OPS-02)
	"request_id", "method", "path", "route", "status", "bytes", "duration_ms", "ip", "user_id", "subject_type",
	"module", "trace_id", "span_id", "url", "url_path",
	// errors
	"err", "error", "panic", "stack", "code", "message", "violations",
	// framework components
	"component", "addr", "release", "app_version", "check", "template", "factor", "kind", "remaining", "action",
	"actor", "records", "job", "job_id", "attempt", "retry_in", "subscription", "events", "event_id",
	"audit_event_id",
	// generic operational keys
	"id", "name", "count", "rows", "total", "limit", "duration", "elapsed_ms", "version", "reason", "stage",
	"provider", "provider_id", "scope", "permission", "target_type", "target_id", "batch_id", "op", "table", "queue",
	// plugins (P1)
	"plugin", "cause", "detail", "value", "backoff",
	// DB connection budget and session settings at start (Q2)
	"plan", "ratio", "replicas", "max_pods", "statement_timeout", "jit", "plan_cache_mode", "want",
	// object storage, antivirus and orphan collectors (R3)
	"namespace", "key", "signature", "collector",
	// reporting datasets (R2)
	"dataset",
}

// DefaultAllowedKeys returns the built-in allowlist (a copy).
func DefaultAllowedKeys() []string { return append([]string(nil), defaultAllowedKeys...) }

// allowlistReplacer is the slog ReplaceAttr of the allowlist. The built-in time/level/msg/source keys (top level)
// pass.
func allowlistReplacer(extra []string) func(groups []string, a slog.Attr) slog.Attr {
	allowed := make(map[string]bool, len(defaultAllowedKeys)+len(extra))
	for _, k := range defaultAllowedKeys {
		allowed[k] = true
	}
	for _, k := range extra {
		if k = strings.ToLower(strings.TrimSpace(k)); k != "" {
			allowed[k] = true
		}
	}
	return func(groups []string, a slog.Attr) slog.Attr {
		if len(groups) == 0 {
			switch a.Key {
			case slog.TimeKey, slog.LevelKey, slog.MessageKey, slog.SourceKey:
				return a
			}
		}
		if a.Value.Kind() == slog.KindGroup || allowed[strings.ToLower(a.Key)] {
			return a
		}
		return slog.String(a.Key, Filtered)
	}
}

func WithLogger(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, ctxKey{}, l)
}

func FromContext(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(ctxKey{}).(*slog.Logger); ok && l != nil {
		return l
	}
	return slog.Default()
}

func parseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

type redactHandler struct {
	next slog.Handler
}

func (h *redactHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l)
}

func (h *redactHandler) Handle(ctx context.Context, r slog.Record) error {
	clean := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		clean.AddAttrs(sanitizeAttr(a))
		return true
	})
	return h.next.Handle(ctx, clean)
}

func (h *redactHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		clean[i] = sanitizeAttr(a)
	}
	return &redactHandler{next: h.next.WithAttrs(clean)}
}

func (h *redactHandler) WithGroup(name string) slog.Handler {
	return &redactHandler{next: h.next.WithGroup(name)}
}

func sanitizeAttr(a slog.Attr) slog.Attr {
	if a.Value.Kind() == slog.KindGroup {
		gs := a.Value.Group()
		out := make([]slog.Attr, len(gs))
		for i, ga := range gs {
			out[i] = sanitizeAttr(ga)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(out...)}
	}
	if isSensitiveKey(a.Key) {
		return slog.String(a.Key, "[REDACTED]")
	}
	if a.Value.Kind() == slog.KindAny { // M1 (SEC-11): maps logged as one attribute are redacted key by key too
		switch v := a.Value.Any().(type) {
		case map[string]any, map[string]string, []any:
			return slog.Any(a.Key, redactValue(v))
		case pgconn.PgError: // R-H2: as a struct value it would be encoded with Detail (the failing row); Error() has none
			return slog.String(a.Key, v.Error())
		}
	}
	return a
}

// redactValue applies the key denylist to nested maps (the same second layer the audit changes get).
func redactValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			if isSensitiveKey(k) {
				out[k] = "[REDACTED]"
				continue
			}
			out[k] = redactValue(x)
		}
		return out
	case map[string]string:
		out := make(map[string]string, len(t))
		for k, x := range t {
			if isSensitiveKey(k) {
				x = "[REDACTED]"
			}
			out[k] = x
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = redactValue(x)
		}
		return out
	}
	return v
}

var safeKeys = map[string]bool{
	"token_prefix": true,
	"mfa_required": true,
	"mfa_source":   true,
	"session_idle": true,
}

func isSensitiveKey(k string) bool {
	lk := strings.ToLower(strings.TrimSpace(k))
	if safeKeys[lk] {
		return false
	}
	for _, needle := range []string{
		"password", "passwd", "secret", "token", "authorization",
		"cookie", "totp", "mfa_code", "api_key", "private_key",
		"client_key", "csrf", "credential", "passphrase",
	} {
		if strings.Contains(lk, needle) {
			return true
		}
	}
	return false
}
