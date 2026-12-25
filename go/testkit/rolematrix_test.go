package testkit_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/module"
)

// TestN_9_RoleEndpointMatrix (#9, spec 9.1/9.3, RBAC-07 extended): every registered /api/v1 route is called on the
// running server by four principals and the outcome is asserted per cell, from the route's permission spec (the same
// RouteInfo the x-permission check of TestRBAC07 compares with the OpenAPI documents):
//
//	principal            Require(perms)                         Authenticated     Public
//	anonymous            401                                    401               - (not asserted)
//	no permissions       403                                    not 401/403       -
//	scoped (editor on    not 403 when a perm of the role is     not 401/403       -
//	 one customer)        on the route and the route is scope-
//	                      aware (AnyScope/Scoped/ScopeFromBody);
//	                      403 otherwise
//	super_admin          not 401/403                            not 401/403       -
//
// Routes the router registers as Public but that authenticate inside the handler (knownGaps of TestRBAC07) must
// answer 401 to the anonymous caller. Path parameters are random UUIDs (the guard runs before any lookup, and a
// Scoped route checks system-wide for an unknown id), except {resource_id}, which names a resource inside the
// scoped principal's customer. Every call uses a fresh session, so a call that ends a session cannot leak into the
// next cell. A disagreement fails unless listed in matrixKnown (whose stale entries also fail).
func TestN_9_RoleEndpointMatrix(t *testing.T) {
	base, app := startFullServer(t, nil)
	ctx := context.Background()
	pool := app.Pool()
	// other packages publish notices into the shared test DB; the PRIV-01 gate would answer 403 to every fresh user
	if _, err := pool.Exec(ctx, `TRUNCATE core.privacy_acknowledgements, core.privacy_notices CASCADE`); err != nil {
		t.Fatal(err)
	}

	tag := uuid.NewString()[:8]
	newUser := func(name string) uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO core.users(email,name,status,locale) VALUES($1,$2,'active','en') RETURNING id`,
			fmt.Sprintf("matrix-%s-%s@example.test", name, tag), "Matrix "+name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	bind := func(user uuid.UUID, role string, scope *uuid.UUID) {
		var err error
		if scope == nil {
			_, err = pool.Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id) SELECT 'user',$1,id FROM core.roles WHERE code=$2`, user, role)
		} else {
			_, err = pool.Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id,scope_module,scope_kind,scope_id)
				SELECT 'user',$1,id,'inventory','customer',$3 FROM core.roles WHERE code=$2`, user, role, *scope)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	super, scoped, noperm := newUser("super"), newUser("scoped"), newUser("noperm")
	bind(super, "super_admin", nil)
	customer := uuid.New()
	const scopedRole = "editor"
	bind(scoped, scopedRole, &customer)
	var resource uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO inventory.resources(id,name,kind,scope_id,owner_user_id) VALUES(gen_random_uuid(),$1,'server',$2,$3) RETURNING id`,
		"matrix-"+tag, customer, super).Scan(&resource); err != nil {
		t.Fatal(err)
	}
	rolePerms := map[string]bool{}
	rows, err := pool.Query(ctx, `SELECT rp.permission_code FROM core.role_permissions rp JOIN core.roles r ON r.id=rp.role_id WHERE r.code=$1`, scopedRole)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		rolePerms[c] = true
	}
	rows.Close()
	if !rolePerms["resource:write"] {
		t.Fatalf("role %s should hold resource:write (inventory DefaultRoles), has %v", scopedRole, rolePerms)
	}

	principals := []struct {
		name string
		user *uuid.UUID
	}{{"anonymous", nil}, {"no_permission", &noperm}, {"scoped_" + scopedRole, &scoped}, {"super_admin", &super}}

	var routes []module.RouteInfo
	for _, r := range app.Registry().Routes {
		if strings.HasPrefix(r.Path, "/api/v1/scim/") { // SCIM: own bearer token, outside the session/RBAC model
			continue
		}
		routes = append(routes, r)
	}
	sort.Slice(routes, func(i, j int) bool { return routes[i].Path+routes[i].Method < routes[j].Path+routes[j].Method })
	if len(routes) < 100 {
		t.Fatalf("only %d routes registered", len(routes))
	}

	param := regexp.MustCompile(`\{([^}]+)\}`)
	got := map[string]string{} // "principal METHOD path" -> problem
	cells := 0
	for _, r := range routes {
		path := param.ReplaceAllStringFunc(r.Path, func(m string) string {
			switch m {
			case "{resource_id}":
				return resource.String()
			case "{locale}":
				return "en"
			}
			return uuid.NewString()
		})
		body := []byte("{}")
		if r.Method == http.MethodPost && r.Path == "/api/v1/resources" { // ScopeFromBody: the scope comes from the body
			body, _ = json.Marshal(map[string]any{"name": "matrix-new-" + uuid.NewString()[:8], "kind": "server", "scope_id": customer})
		}
		for _, p := range principals {
			want := expectCell(r, p.name, p.user == nil, rolePerms)
			if want == "" {
				continue
			}
			cells++
			var cookie, csrf string
			if p.user != nil {
				cookie, csrf = matrixSession(ctx, t, pool, base, *p.user)
			}
			code, resp := matrixDo(t, base, r.Method, path, body, cookie, csrf)
			if !cellOK(want, code) {
				got[p.name+" "+r.Method+" "+r.Path] = fmt.Sprintf("got %d, want %s: %s", code, want, trunc(resp))
			}
		}
	}
	var ids []string
	for id := range got {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, ok := matrixKnown[id]; !ok {
			t.Errorf("%s: %s", id, got[id])
		}
	}
	for id, why := range matrixKnown {
		if _, ok := got[id]; !ok {
			t.Errorf("known matrix exception %q (%s) no longer applies: remove it", id, why)
		}
	}
	t.Logf("role x endpoint matrix: %d routes, %d asserted cells, %d known exceptions", len(routes), cells, len(matrixKnown))
}

// expectCell returns "401", "403", "allowed" (neither 401 nor 403) or "" (not asserted).
func expectCell(r module.RouteInfo, principal string, anon bool, rolePerms map[string]bool) string {
	id := r.Method + " " + r.Path
	if r.Spec.Public {
		if _, ok := knownGaps[id]; ok && anon {
			return "401" // registered Public, authenticated inside the handler
		}
		return ""
	}
	if anon {
		return "401"
	}
	if r.Spec.Authenticated {
		return "allowed"
	}
	switch {
	case principal == "super_admin":
		return "allowed"
	case strings.HasPrefix(principal, "scoped_"):
		scopeAware := r.Spec.AnyScopeKind != "" || r.Spec.ScopeFn != nil || r.Spec.ScopeBody != nil
		held := len(r.Spec.Perms) > 0
		for _, p := range r.Spec.Perms { // the router requires every listed perm (AnyScopeAll: any one of them)
			if !rolePerms[p] {
				held = false
			}
		}
		if r.Spec.AnyScopeKind == module.AnyScopeAll {
			held = false
			for _, p := range r.Spec.Perms {
				held = held || rolePerms[p]
			}
		}
		if held && scopeAware {
			return "allowed"
		}
		return "403"
	default:
		return "403"
	}
}

func cellOK(want string, code int) bool {
	switch want {
	case "allowed":
		return code != http.StatusUnauthorized && code != http.StatusForbidden && code < 500
	case "401":
		return code == http.StatusUnauthorized
	case "403":
		return code == http.StatusForbidden
	}
	return false
}

// matrixSession opens a fresh active, recently re-authenticated session for user and returns its cookie and CSRF token.
func matrixSession(ctx context.Context, t *testing.T, pool *pgxpool.Pool, base string, user uuid.UUID) (string, string) {
	t.Helper()
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	raw := hex.EncodeToString(b)
	h := sha256.Sum256([]byte(raw))
	if _, err := pool.Exec(ctx, `INSERT INTO core.sessions(id_hash,user_id,state,expires_at,elevated_until,amr)
		VALUES($1,$2,'active',now()+interval '1 hour',now()+interval '10 minutes','{pwd}')`, h[:], user); err != nil {
		t.Fatal(err)
	}
	cookie := "__Host-session=" + raw
	code, body := matrixDo(t, base, http.MethodGet, "/api/v1/auth/sessions/current", nil, cookie, "")
	var v struct {
		CsrfToken string `json:"csrf_token"`
	}
	_ = json.Unmarshal(body, &v)
	if code != 200 || v.CsrfToken == "" {
		t.Fatalf("session for %s: %d %s", user, code, body)
	}
	return cookie, v.CsrfToken
}

func matrixDo(t *testing.T, base, method, path string, body []byte, cookie, csrf string) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != nil && method != http.MethodGet && method != http.MethodDelete {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, base+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", base)
	req.Header.Set("Accept", "application/json")
	if rd != nil {
		ct := "application/json"
		if method == http.MethodPatch {
			ct = "application/merge-patch+json"
		}
		req.Header.Set("Content-Type", ct)
	}
	if method != http.MethodGet {
		req.Header.Set("Idempotency-Key", uuid.NewString())
		req.Header.Set("If-Match", `"1"`)
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Csrf-Token", csrf)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, b
}

func trunc(b []byte) string {
	if len(b) > 200 {
		return string(b[:200]) + "..."
	}
	return string(b)
}

// matrixKnown are accepted cells of TestN_9_RoleEndpointMatrix ("principal METHOD /api/v1/path" -> reason).
var matrixKnown = map[string]string{
	// Registered Public (TestRBAC07 knownGaps) and authenticated inside the handler: the PLT-01 request schema check
	// of the router runs before the handler, so an anonymous caller with an invalid body learns 422 before 401.
	// No data is reached; a valid body gets 401. Moving the check after the handler's auth is N3's area (reqvalidate).
	"anonymous POST /api/v1/auth/sessions/current:confirmLink": "Public + handler auth: 422 (schema) precedes 401",
	"anonymous POST /api/v1/auth/sessions/current:confirmMfa":  "Public + handler auth: 422 (schema) precedes 401",
	"anonymous POST /api/v1/client-errors":                     "Public + handler auth: 422 (schema) precedes 401",
	// Authenticated at the router, permission checked in the handler: a caller may read their own user record and
	// their own role bindings without a permission; anyone else's needs user:manage / member:manage (403 here).
	"no_permission GET /api/v1/role-bindings":   "self-only without member:manage (handler check)",
	"scoped_editor GET /api/v1/role-bindings":   "self-only without member:manage (handler check)",
	"no_permission GET /api/v1/users/{user_id}": "own record only without user:manage (handler check)",
	"scoped_editor GET /api/v1/users/{user_id}": "own record only without user:manage (handler check)",
}
