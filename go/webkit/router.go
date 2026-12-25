package webkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/module"
)

type route struct {
	info module.RouteInfo
	h    http.Handler
	val  *validateSlot // request validation step, filled by App.handler once the merged OpenAPI is known
}

// validateSlot is the "kiểm schema" step of PLT-01 (after the permission guard and the request-only preconditions,
// before WithMiddleware and the handler). Build fills h from the app's reqvalidate.Validator; until then it is next.
type validateSlot struct {
	next, h  http.Handler
	skip     bool // streaming route: not validated
	skipBody bool // Batch route: parameters only
}

func (s *validateSlot) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.h != nil {
		s.h.ServeHTTP(w, r)
		return
	}
	s.next.ServeHTTP(w, r)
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

// Batch registers a bulk action (module.Router.Batch): POST path, path must name a ":batch<Action>" custom method.
func (c *collector) Batch(path string, h http.HandlerFunc, opts ...module.RouteOption) {
	if h == nil || !strings.Contains(path, ":batch") {
		c.top().fail(fmt.Errorf("route POST /api/v1%s%s: Batch needs a handler and a \":batch<Action>\" path", c.prefix, path))
		return
	}
	c.handle(http.MethodPost, path, h, true, opts...)
}

func (c *collector) Handle(method, path string, h http.Handler, opts ...module.RouteOption) {
	c.handle(method, path, h, false, opts...)
}

// handle registers a route; batch marks a Batch route, whose body envelope go/platform/batch validates itself (its
// 428 if_match_required / 422 batch_too_large are part of the contract, spec 5.1), so the schema check skips the body.
func (c *collector) handle(method, path string, h http.Handler, batch bool, opts ...module.RouteOption) {
	t := c.top()
	var spec module.RouteSpec
	for _, o := range opts {
		o(&spec)
	}
	full := "/api/v1" + c.prefix + path
	switch {
	case spec.Machine && (method != http.MethodPost || len(spec.Perms) != 1 || spec.Perms[0] != c.module+":runner" || spec.ScopeFn != nil || spec.ScopeBody != nil || spec.AnyScopeKind != "" || spec.Streaming):
		t.fail(fmt.Errorf("invalid MachineOnly route %s %s", method, full))
		return
	case btoi(spec.Public)+btoi(spec.Authenticated)+btoi(len(spec.Perms) > 0) > 1:
		t.fail(fmt.Errorf("route %s %s: Public, Authenticated and Require are exclusive", method, full))
		return
	case !spec.Public && !spec.Authenticated && len(spec.Perms) == 0:
		t.fail(fmt.Errorf("route %s %s: missing module.Require(...), module.Authenticated() or module.Public()", method, full))
		return
	case spec.ScopeFn != nil && spec.ScopeBody != nil:
		t.fail(fmt.Errorf("route %s %s: Scoped and ScopeFromBody are exclusive", method, full))
		return
	case spec.ScopeBody != nil && spec.ScopeBody.Field == "":
		t.fail(fmt.Errorf("route %s %s: ScopeFromBody needs a field name", method, full))
		return
	case spec.Streaming && spec.Timeout != 0:
		t.fail(fmt.Errorf("route %s %s: Streaming and WithTimeout are exclusive", method, full))
		return
	case spec.Timeout < 0:
		t.fail(fmt.Errorf("route %s %s: WithTimeout needs a positive duration", method, full))
		return
	}
	if !strings.HasPrefix(path, "/") && (path != "" || c.prefix == "") {
		t.fail(fmt.Errorf("route %s: path must start with /", full))
		return
	}
	for i := len(spec.Middleware) - 1; i >= 0; i-- { // WithMiddleware: outermost first, inside the permission guard
		if spec.Middleware[i] != nil {
			h = spec.Middleware[i](h)
		}
	}
	val := &validateSlot{next: h, skip: spec.Streaming, skipBody: batch}
	h = preconditions(spec, val) // MergePatch (415) then RequireIfMatch (428), outside the schema check and WithMiddleware
	info := module.RouteInfo{Module: c.module, Method: method, Path: full, Spec: spec}
	t.infos = append(t.infos, info)
	if spec.TransactionalReplay || spec.Machine {
		next := h
		h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r.WithContext(actorctx.WithTransactionalReplay(r.Context())))
		})
	} else {
		h = t.app.idempotent(h)
		if spec.NoReplayStore { // COR-12: the key is kept, the response is not
			next := h
			h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r.WithContext(actorctx.WithNoReplayStore(r.Context())))
			})
		} else if looksSecretRoute(method, full) {
			t.app.log.Warn("the response of this route is stored for Idempotency-Key replay; declare module.NoReplayStore() if it returns a secret",
				"method", method, "route", full, "module", c.module)
		}
	}
	t.routes = append(t.routes, route{info: info, h: logModule(info.Module, t.app.deadline(spec, t.guard(spec, info, h))), val: val})
}

// secretPathSuffixes are the path endings of routes that usually return a one-time secret. They only drive the warning
// at registration: module.NoReplayStore alone decides what is stored.
var secretPathSuffixes = []string{"/api-tokens", "/scim-tokens", "/tokens", "/mfa-factors", "/recovery-codes:regenerate"}

// looksSecretRoute reports whether a route without NoReplayStore deserves that warning. /auth/ responses are never
// stored.
func looksSecretRoute(method, path string) bool {
	if method != http.MethodPost || strings.Contains(path, "/auth/") {
		return false
	}
	p := strings.TrimRight(path, "/")
	return slices.ContainsFunc(secretPathSuffixes, func(suf string) bool { return strings.HasSuffix(p, suf) })
}

// idempotent applies the Idempotency-Key middleware of Serve to a route, resolved at the first request (the database pool
// does not exist while routes are registered).
func (a *App) idempotent(h http.Handler) http.Handler {
	wrapped := sync.OnceValue(func() http.Handler {
		if a.idempotency == nil {
			return h
		}
		return a.idempotency(h)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { wrapped().ServeHTTP(w, r) })
}

// logModule records the route's owning module for the access log line (OPS-02, §2 #19).
func logModule(name string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		middleware.SetLogModule(r.Context(), name)
		h.ServeHTTP(w, r)
	})
}

// preconditions answers the request-only checks of MergePatch (415) and RequireIfMatch (428), in that order.
func preconditions(spec module.RouteSpec, h http.Handler) http.Handler {
	if !spec.MergePatchOnly && !spec.IfMatch {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if spec.MergePatchOnly {
			if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/merge-patch+json" {
				apierr.Write(w, r, apierr.UnsupportedMediaType())
				return
			}
		}
		if spec.IfMatch && strings.TrimSpace(r.Header.Get("If-Match")) == "" {
			apierr.Write(w, r, apierr.IfMatchRequired())
			return
		}
		h.ServeHTTP(w, r)
	})
}

// defaultRequestTimeout is the per-route request deadline when a route sets neither WithTimeout nor Streaming
// (SEC-20; server.request_timeout overrides it).
const defaultRequestTimeout = 30 * time.Second

// maxScopeBody bounds the body ScopeFromBody reads (same as the JSON body limit of the shared chain).
const maxScopeBody = 1 << 20

func (a *App) requestTimeout() time.Duration {
	if a.cfg != nil {
		if d := a.cfg.Duration("server.request_timeout", defaultRequestTimeout); d > 0 {
			return d
		}
	}
	return defaultRequestTimeout
}

// deadline applies the route's request deadline (L1, review X3): the app default, WithTimeout(d), or none for
// Streaming routes. It replaces the former global 30s Timeout middleware so a route can opt out. The server-wide
// http.write_timeout is pushed back (WithTimeout) or lifted (Streaming) through http.ResponseController.
func (a *App) deadline(spec module.RouteSpec, h http.Handler) http.Handler {
	if spec.Streaming {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rc := http.NewResponseController(w)
			_ = rc.SetWriteDeadline(time.Time{}) // no server write deadline (ErrNotSupported in tests: ignored)
			w.Header().Set("X-Accel-Buffering", "no")
			h.ServeHTTP(w, r)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d := spec.Timeout
		if d == 0 {
			d = a.requestTimeout()
		} else {
			// leave room to write the response after the handler's deadline
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(d + 10*time.Second))
		}
		ctx, cancel := context.WithTimeout(r.Context(), d)
		defer cancel()
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

// scopeFromBody implements module.ScopeFromBody: read the JSON body once (bounded), restore it for the handler and
// return the scope named by the field. Malformed JSON yields no scope (system-wide check, stricter); the handler's
// own decode then reports it.
func scopeFromBody(r *http.Request, bs *module.BodyScope) (*module.ScopeRef, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return nil, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxScopeBody+1))
	_ = r.Body.Close()
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, apierr.PayloadTooLarge()
		}
		return nil, apierr.InvalidRequest("Cannot read the request body")
	}
	if len(raw) > maxScopeBody {
		return nil, apierr.PayloadTooLarge()
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil, nil
	}
	v, ok := m[bs.Field]
	if !ok || string(bytes.TrimSpace(v)) == "null" {
		return nil, nil
	}
	var id uuid.UUID
	if err := json.Unmarshal(v, &id); err != nil {
		return nil, apierr.Validation(apierr.Field("/"+bs.Field, "invalid_format", bs.Field+" must be a UUID"))
	}
	return &module.ScopeRef{Module: bs.Module, Kind: bs.Kind, ID: id}, nil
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
func (c *collector) guard(spec module.RouteSpec, info module.RouteInfo, h http.Handler) http.Handler {
	app := c.app
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !spec.Machine && auth.HasMachineCredential(r.Context()) {
			apierr.Write(w, r, apierr.Unauthenticated())
			return
		}
		if spec.Public {
			h.ServeHTTP(w, r)
			return
		}
		var scope *module.ScopeRef
		if spec.Machine {
			var err error
			machine, sc, err := auth.MachineRoute(r, info.Module, spec.Perms[0])
			if err != nil || app.plugins == nil || !app.plugins.Capabilities(info.Module).MachineTx {
				apierr.Write(w, r, apierr.PermissionDenied(spec.Perms[0]))
				return
			}
			r, scope = machine, sc
		}
		if _, ok := module.ActorFrom(r.Context()); !ok {
			apierr.Write(w, r, apierr.Unauthenticated())
			return
		}
		if spec.Authenticated {
			app.serveAudited(w, r, info, nil, h)
			return
		}
		if spec.ScopeFn != nil {
			s, err := spec.ScopeFn(r)
			if err != nil {
				apierr.Write(w, r, err)
				return
			}
			scope = s
		} else if spec.ScopeBody != nil {
			s, err := scopeFromBody(r, spec.ScopeBody)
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
			app.serveAudited(w, r, info, scope, h)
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
					if rd, ok := auditport.Denied(app.deps.Audit); ok && auditDenied(r) {
						besteffort.Do(wklog.WithLogger(r.Context(), app.log), besteffort.OpDeniedAudit,
							rd.RecordDenied(r.Context(), denied, scope), "permission", denied)
					}
				}
				apierr.Write(w, r, err)
				return
			}
		}
		app.serveAudited(w, r, info, scope, h)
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
	if rd, ok := auditport.Denied(app.deps.Audit); ok && denied != "" && record {
		besteffort.Do(wklog.WithLogger(ctx, app.log), besteffort.OpDeniedAudit,
			rd.RecordDenied(ctx, denied, nil), "permission", denied)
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
