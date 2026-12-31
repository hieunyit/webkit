package module

import (
	"net/http"
	"time"
)

// Router is the route-registration surface a module sees. Paths are relative to /api/v1.
// Ordinary routes MUST get exactly one of Require(...), Authenticated() or Public(); otherwise the app refuses to start.
// An experimental machine POST uses MachineOnly with one runner permission as its sole authorization option.
type Router interface {
	Handle(method, path string, h http.Handler, opts ...RouteOption)
	GET(path string, h http.HandlerFunc, opts ...RouteOption)
	POST(path string, h http.HandlerFunc, opts ...RouteOption)
	PUT(path string, h http.HandlerFunc, opts ...RouteOption)
	PATCH(path string, h http.HandlerFunc, opts ...RouteOption)
	DELETE(path string, h http.HandlerFunc, opts ...RouteOption)
	Group(prefix string) Router
	// Batch registers a bulk action POST <path>, path "/<collection>:batch<Action>" (J1). Build h with
	// batch.Handler (go/platform/batch) and give the route the options of the single-object route: Require(perm)
	// system-wide, or Require(perm) + AnyScope(kind) when the handler checks perm on every object's scope
	// (batch.Spec.Scope). See docs/en/guides/bulk-actions.md.
	Batch(path string, h http.HandlerFunc, opts ...RouteOption)
}

// RouteSpec is the collected metadata of one route.
type RouteSpec struct {
	// TransactionalReplay: the handler owns duplicate processing inside its authorization transaction.
	//
	// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
	TransactionalReplay bool
	// Machine: only a host-verified machine credential may enter this route.
	//
	// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
	Machine       bool
	Perms         []string
	Public        bool
	Authenticated bool      // only a logged-in Actor is required, no permission
	AnyScopeKind  string    // non-empty: pass when the actor holds the perms on any scope of this kind (list routes; the handler filters rows)
	ScopeFn       ScopeFunc // nil = system-wide check at the router; handlers may re-check on the object's scope
	Summary       string

	// Timeout is the request deadline of this route (WithTimeout); 0 = the app default (server.request_timeout, 30s).
	Timeout time.Duration
	// Streaming routes (SSE, long exports) get no request deadline, no server write deadline and an unbuffered
	// response (X-Accel-Buffering: no); the handler must stop when the request context is cancelled.
	Streaming bool
	// Middleware wraps the handler after authentication and the permission check (WithMiddleware), outermost first.
	Middleware []func(http.Handler) http.Handler
	// ScopeBody, when set, makes the router read the scope id from a JSON body field (ScopeFromBody).
	ScopeBody *BodyScope
	// MergePatchOnly answers 415 unless Content-Type is application/merge-patch+json (MergePatch).
	MergePatchOnly bool
	// IfMatch answers 428 when the If-Match header is missing (RequireIfMatch).
	IfMatch bool
	// NoReplayStore: the Idempotency-Key store keeps the key of this route but never its response (NoReplayStore).
	NoReplayStore bool
}

// BodyScope describes ScopeFromBody: the scope is {Module, Kind, body[Field]}.
type BodyScope struct {
	Field  string
	Module string
	Kind   string
}

type RouteOption func(*RouteSpec)

// ScopeFunc derives the scope to authorize against from the request (e.g. path param customer_id).
type ScopeFunc func(r *http.Request) (*ScopeRef, error)

// RouteInfo describes a registered route for the registry/OpenAPI checks.
type RouteInfo struct {
	Module string
	Method string
	Path   string // full, e.g. /api/v1/resources/{id}
	Spec   RouteSpec
}

// Require: caller needs ALL perms. The router enforces them via Authz.Check (system-wide, or on Scoped's scope).
func Require(perms ...string) RouteOption {
	return func(s *RouteSpec) { s.Perms = append(s.Perms, perms...) }
}

// TransactionalReplay bypasses HTTP idempotency storage. The handler must authorize
// every attempt, including duplicate keys, and manage any replay inside its transaction.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
func TransactionalReplay() RouteOption { return func(s *RouteSpec) { s.TransactionalReplay = true } }

// NoReplayStore keeps the response of this route out of the Idempotency-Key store, for routes whose response carries
// a one-time secret (API tokens, TOTP secrets, recovery codes, enrollment tokens). The key still guards the route: a
// concurrent duplicate answers 409 idempotency_key_in_progress, and a retry with the same key and body after a 2xx
// answers 422 idempotency_key_reused instead of replaying the response or running the operation again. A retry after
// any other status (4xx, 5xx) runs the handler again, as without a key. The client that lost the first response
// starts over with a new key; it gets a new secret and should revoke the one it never saw.
// It has no effect with TransactionalReplay() or MachineOnly(): those routes bypass the store entirely.
func NoReplayStore() RouteOption { return func(s *RouteSpec) { s.NoReplayStore = true } }

// MachineOnly registers a POST restricted to a verified machine with the scoped <plugin>:runner permission.
// It adds the single runner permission to the route and enables TransactionalReplay.
// The handler must call Deps.Machines.RequireInTx in the same transaction as the work.
// See tools/contract/testdata/rolling-server/main.go for a working route and handler.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
func MachineOnly(permission string) RouteOption {
	return func(s *RouteSpec) {
		s.Machine = true
		s.TransactionalReplay = true
		s.Perms = append(s.Perms, permission)
	}
}

// Public: no authentication or permission (login, health, ...). Use sparingly.
func Public() RouteOption { return func(s *RouteSpec) { s.Public = true } }

// Authenticated: route only needs a logged-in Actor (session or token), no permission (e.g. /me/*).
func Authenticated() RouteOption { return func(s *RouteSpec) { s.Authenticated = true } }

// Scoped makes the router check Require perms on the scope returned by fn.
func Scoped(fn ScopeFunc) RouteOption { return func(s *RouteSpec) { s.ScopeFn = fn } }

// AnyScopeAll is the AnyScope kind meaning "any scope of any kind".
const AnyScopeAll = "*"

// AnyScope makes the router accept an actor holding the Require perms on at least one scope of the given kind (or
// system-wide). Use on list routes: the handler then narrows rows with Authz.ScopeFilter.
//
// AnyScope(AnyScopeAll) is the kind-less form for routes whose handler checks the exact scope itself: the router lets
// the actor through when it holds ANY of the Require perms (OR, unlike the usual AND) system-wide or on any scope.
func AnyScope(kind string) RouteOption { return func(s *RouteSpec) { s.AnyScopeKind = kind } }

func Summary(text string) RouteOption { return func(s *RouteSpec) { s.Summary = text } }

// WithTimeout sets this route's request deadline (context.WithTimeout) instead of the 30s default; it also extends
// the server write deadline so the response can still be written. Use for slow synchronous work (big exports).
func WithTimeout(d time.Duration) RouteOption { return func(s *RouteSpec) { s.Timeout = d } }

// Streaming marks a long-lived response (Server-Sent Events, chunked downloads): no request deadline, no server
// write deadline, and buffering proxies are told not to buffer. Flush with http.NewResponseController(w).Flush()
// and return when r.Context() is done.
func Streaming() RouteOption { return func(s *RouteSpec) { s.Streaming = true } }

// WithMiddleware adds per-route middleware (outermost first). It runs after the shared chain, authentication and
// the route's permission check, right around the handler.
func WithMiddleware(mws ...func(http.Handler) http.Handler) RouteOption {
	return func(s *RouteSpec) { s.Middleware = append(s.Middleware, mws...) }
}

// ScopeFromBody is Scoped for create routes whose scope comes from the JSON body: the router reads the body once
// (at most 1 MiB), takes the UUID in the top-level field, checks Require perms on {mod, kind, id} (system-wide when
// the field is absent or null) and hands the handler an intact, re-readable body. A field that is not a UUID is
// 422 validation_failed. Exclusive with Scoped.
func ScopeFromBody(field, mod, kind string) RouteOption {
	return func(s *RouteSpec) { s.ScopeBody = &BodyScope{Field: field, Module: mod, Kind: kind} }
}

// MergePatch makes the router answer 415 unsupported_media_type unless the request Content-Type is
// application/merge-patch+json (RFC 7396). It runs after authentication and the permission check, before
// RequireIfMatch and WithMiddleware, so an unauthorized caller still gets 401/403 first (L4).
func MergePatch() RouteOption { return func(s *RouteSpec) { s.MergePatchOnly = true } }

// RequireIfMatch makes the router answer 428 if_match_required when the If-Match header is missing. The handler
// still compares If-Match with the row version (412 etag_mismatch), e.g. with crud.Rows.Update (L4).
func RequireIfMatch() RouteOption { return func(s *RouteSpec) { s.IfMatch = true } }
