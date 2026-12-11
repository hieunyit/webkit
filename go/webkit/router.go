package webkit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

type route struct {
	info module.RouteInfo
	h    http.Handler
}

// collector implements module.Router; it records routes, enforces Require/Public and wraps handlers with Authz.Check.
type collector struct {
	app    *App
	module string
	prefix string
	root   *collector
	infos  []module.RouteInfo
	routes []route
	err    error
}

func (c *collector) top() *collector {
	if c.root != nil {
		return c.root
	}
	return c
}

func (c *collector) Group(prefix string) module.Router {
	return &collector{app: c.app, module: c.module, prefix: c.prefix + prefix, root: c.top()}
}

func (c *collector) Handle(method, path string, h http.Handler, opts ...module.RouteOption) {
	t := c.top()
	var spec module.RouteSpec
	for _, o := range opts {
		o(&spec)
	}
	full := "/api/v1" + c.prefix + path
	switch {
	case btoi(spec.Public)+btoi(spec.Authenticated)+btoi(len(spec.Perms) > 0) > 1:
		t.fail(fmt.Errorf("route %s %s: Public, Authenticated and Require are exclusive", method, full))
		return
	case !spec.Public && !spec.Authenticated && len(spec.Perms) == 0:
		t.fail(fmt.Errorf("route %s %s: missing module.Require(...), module.Authenticated() or module.Public()", method, full))
		return
	}
	if !strings.HasPrefix(path, "/") && (path != "" || c.prefix == "") {
		t.fail(fmt.Errorf("route %s: path must start with /", full))
		return
	}
	info := module.RouteInfo{Module: c.module, Method: method, Path: full, Spec: spec}
	t.infos = append(t.infos, info)
	t.routes = append(t.routes, route{info: info, h: t.guard(spec, h)})
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (c *collector) fail(err error) {
	if c.err == nil {
		c.err = err
	}
}

// guard enforces perms using the app's Authz resolved at request time (providers fill it before Init).
func (c *collector) guard(spec module.RouteSpec, h http.Handler) http.Handler {
	if spec.Public {
		return h
	}
	app := c.app
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := module.ActorFrom(r.Context()); !ok {
			apierr.Write(w, r, apierr.Unauthenticated())
			return
		}
		if spec.Authenticated {
			h.ServeHTTP(w, r)
			return
		}
		var scope *module.ScopeRef
		if spec.ScopeFn != nil {
			s, err := spec.ScopeFn(r)
			if err != nil {
				apierr.Write(w, r, err)
				return
			}
			scope = s
		}
		if app.deps.Authz == nil {
			apierr.Write(w, r, apierr.Internal(errors.New("authz not configured")))
			return
		}
		if spec.AnyScopeKind == module.AnyScopeAll {
			// OR over the listed perms, held system-wide or at any scope; the handler still checks the exact scope.
			if err := app.holdsAnywhere(r.Context(), spec.Perms, auditDenied(r)); err != nil {
				apierr.Write(w, r, err)
				return
			}
			h.ServeHTTP(w, r)
			return
		}
		for _, p := range spec.Perms {
			var err error
			if spec.AnyScopeKind != "" {
				var set module.ScopeSet
				if set, err = app.deps.Authz.ScopeFilter(r.Context(), p, spec.AnyScopeKind); err == nil && !set.All && len(set.IDs) == 0 {
					err = module.ErrPermissionDenied
				}
			} else {
				err = app.deps.Authz.Check(r.Context(), p, scope)
			}
			if err != nil {
				var pe *module.PermissionError
				denied := ""
				if errors.As(err, &pe) {
					denied = pe.Permission
				} else if errors.Is(err, module.ErrPermissionDenied) {
					denied = p
				}
				if denied != "" { // AUD-02: record permission_denied for writes only (denied reads: log/metric)
					err = apierr.PermissionDenied(denied)
					if rd, ok := app.deps.Audit.(interface {
						RecordDenied(context.Context, string, *module.ScopeRef) error
					}); ok && auditDenied(r) {
						_ = rd.RecordDenied(r.Context(), denied, scope)
					}
				}
				apierr.Write(w, r, err)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

func (c *collector) GET(p string, h http.HandlerFunc, o ...module.RouteOption) {
	c.Handle("GET", p, h, o...)
}
func (c *collector) POST(p string, h http.HandlerFunc, o ...module.RouteOption) {
	c.Handle("POST", p, h, o...)
}
func (c *collector) PUT(p string, h http.HandlerFunc, o ...module.RouteOption) {
	c.Handle("PUT", p, h, o...)
}
func (c *collector) PATCH(p string, h http.HandlerFunc, o ...module.RouteOption) {
	c.Handle("PATCH", p, h, o...)
}
func (c *collector) DELETE(p string, h http.HandlerFunc, o ...module.RouteOption) {
	c.Handle("DELETE", p, h, o...)
}

// anyScopeAuthz is implemented by the RBAC service: perm held system-wide or on at least one scope.
type anyScopeAuthz interface {
	HasAnyScopePermission(ctx context.Context, perm string) (bool, error)
}

// holdsAnywhere returns nil when the actor holds at least one of perms system-wide or at some scope, else a
// permission_denied error naming the first perm (module.AnyScope("*")).
func (app *App) holdsAnywhere(ctx context.Context, perms []string, record bool) error {
	az, _ := app.deps.Authz.(anyScopeAuthz)
	if az == nil {
		// A custom Authz that cannot answer "any scope": do not turn scoped holders away here. Every AnyScopeAll
		// route is guarded again in its handler (exact scope), so this only skips the early refusal.
		return nil
	}
	for _, p := range perms {
		if app.deps.Authz.Check(ctx, p, nil) == nil {
			return nil
		}
		if ok, err := az.HasAnyScopePermission(ctx, p); err != nil {
			return err
		} else if ok {
			return nil
		}
	}
	denied := ""
	if len(perms) > 0 {
		denied = perms[0]
	}
	if rd, ok := app.deps.Audit.(interface {
		RecordDenied(context.Context, string, *module.ScopeRef) error
	}); ok && denied != "" && record {
		_ = rd.RecordDenied(ctx, denied, nil)
	}
	return apierr.PermissionDenied(denied)
}

// auditDenied: AUD-02 audits refused writes only; a refused GET/HEAD/OPTIONS is not audited.
func auditDenied(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}
