package module

import "net/http"

// Router is the route-registration surface a module sees. Paths are relative to /api/v1.
// Every route MUST get exactly one of Require(...), Authenticated() or Public(); otherwise the app refuses to start.
type Router interface {
	Handle(method, path string, h http.Handler, opts ...RouteOption)
	GET(path string, h http.HandlerFunc, opts ...RouteOption)
	POST(path string, h http.HandlerFunc, opts ...RouteOption)
	PUT(path string, h http.HandlerFunc, opts ...RouteOption)
	PATCH(path string, h http.HandlerFunc, opts ...RouteOption)
	DELETE(path string, h http.HandlerFunc, opts ...RouteOption)
	Group(prefix string) Router
}

// RouteSpec is the collected metadata of one route.
type RouteSpec struct {
	Perms         []string
	Public        bool
	Authenticated bool      // only a logged-in Actor is required, no permission
	AnyScopeKind  string    // non-empty: pass when the actor holds the perms on any scope of this kind (list routes; the handler filters rows)
	ScopeFn       ScopeFunc // nil = system-wide check at the router; handlers may re-check on the object's scope
	Summary       string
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
