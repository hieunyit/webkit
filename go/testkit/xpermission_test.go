package testkit_test

import (
	"context"
	"os"
	"testing"

	"github.com/hieunyit/webkit/api"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/testkit"
	"github.com/hieunyit/webkit/go/webkit"

	"github.com/hieunyit/webkit/examples/inventory"
)

// RBAC-07: every route in the OpenAPI documents has a matching x-permission in the router, and vice versa.
// Needs Postgres (WEBKIT_TEST_DB), like the `routes` command.
func TestRBAC07_XPermissionMatchesRouter(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ring := "1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, k := range []string{"TOTP", "CSRF", "SSO_COOKIE", "PAGE_TOKEN"} {
		t.Setenv("WEBKIT_KEYS_"+k, ring)
	}
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "testkit-audit-hmac-key-0123456789abcdef")
	t.Setenv("WEBKIT_DB_URL", dsn)
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	routes, err := webkit.New(cfg).Use(inventory.Module()).Routes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	inv, err := os.ReadFile("../../examples/inventory/api/inventory.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	testkit.CheckXPermission(t, routes, knownGaps, api.CoreSpec, inv)
}

func TestRBAC07_CheckerDetectsMismatch(t *testing.T) {
	spec := []byte("paths:\n  /things/{id}:\n    get:\n      x-permission: thing:read\n    delete:\n      x-permission: thing:write\n")
	routes := []module.RouteInfo{
		{Method: "GET", Path: "/api/v1/things/{tid}", Spec: module.RouteSpec{Perms: []string{"thing:read"}}},
		{Method: "DELETE", Path: "/api/v1/things/{id}", Spec: module.RouteSpec{Perms: []string{"thing:read"}}},
		{Method: "POST", Path: "/api/v1/things", Spec: module.RouteSpec{Authenticated: true}},
	}
	p, err := testkit.XPermissionProblems(routes, spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 2 || p["DELETE /api/v1/things/{}"] == "" || p["POST /api/v1/things"] == "" {
		t.Fatalf("want DELETE perm mismatch + undocumented POST, got %v", p)
	}
}

// knownGaps are accepted disagreements (RBAC-07), each a route whose guard lives in the handler. Remove an entry
// when the route gets a real module.Require; the test fails on stale entries.
var knownGaps = map[string]string{
	"DELETE /api/v1/auth/sessions/current":                 "by design Public: the caller holds a partial session (pending_mfa / mfa_enrollment_required / pending_link) that the auth middleware does not turn into an Actor, so module.Authenticated would always answer 401; the handler requires the exact session state (CurrentSession/Active); the middleware enforces CSRF + Origin",
	"GET /api/v1/auth/sessions/current":                    "by design Public: the caller holds a partial session (pending_mfa / mfa_enrollment_required / pending_link) that the auth middleware does not turn into an Actor, so module.Authenticated would always answer 401; the handler requires the exact session state (CurrentSession/Active); the middleware enforces CSRF + Origin",
	"GET /api/v1/meta":                                     "partial or pre-login session: authenticated inside the handler",
	"GET /api/v1/privacy-notice":                           "partial or pre-login session: authenticated inside the handler",
	"POST /api/v1/auth/sessions/current:confirmLink":       "by design Public: the caller holds a partial session (pending_mfa / mfa_enrollment_required / pending_link) that the auth middleware does not turn into an Actor, so module.Authenticated would always answer 401; the handler requires the exact session state (CurrentSession/Active); the middleware enforces CSRF + Origin",
	"POST /api/v1/auth/sessions/current:confirmMfa":        "by design Public: the caller holds a partial session (pending_mfa / mfa_enrollment_required / pending_link) that the auth middleware does not turn into an Actor, so module.Authenticated would always answer 401; the handler requires the exact session state (CurrentSession/Active); the middleware enforces CSRF + Origin",
	"POST /api/v1/auth/sessions/current:enrollMfa":         "by design Public: the caller holds a partial session (pending_mfa / mfa_enrollment_required / pending_link) that the auth middleware does not turn into an Actor, so module.Authenticated would always answer 401; the handler requires the exact session state (CurrentSession/Active); the middleware enforces CSRF + Origin",
	"POST /api/v1/auth/sessions/current:reauthenticate":    "by design Public: the caller holds a partial session (pending_mfa / mfa_enrollment_required / pending_link) that the auth middleware does not turn into an Actor, so module.Authenticated would always answer 401; the handler requires the exact session state (CurrentSession/Active); the middleware enforces CSRF + Origin",
	"POST /api/v1/auth/sessions/current:verifyMfa":         "by design Public: the caller holds a partial session (pending_mfa / mfa_enrollment_required / pending_link) that the auth middleware does not turn into an Actor, so module.Authenticated would always answer 401; the handler requires the exact session state (CurrentSession/Active); the middleware enforces CSRF + Origin",
	"POST /api/v1/auth/sessions/current:webauthnChallenge": "by design Public: the caller holds a partial session (pending_mfa / mfa_enrollment_required / pending_link) that the auth middleware does not turn into an Actor, so module.Authenticated would always answer 401; the handler requires the exact session state (CurrentSession/Active); the middleware enforces CSRF + Origin",
	"POST /api/v1/client-errors":                           "partial or pre-login session: authenticated inside the handler",
}
