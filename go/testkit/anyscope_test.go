package testkit_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/testkit"
)

type anyScopeMod struct{ module.Base }

func (anyScopeMod) Name() string { return "anyscope" }
func (anyScopeMod) Permissions() []module.Permission {
	return []module.Permission{
		{Code: "thing:manage", Description: module.I18n{"vi": "Quản lý", "en": "Manage"}},
		{Code: "thing:audit", Description: module.I18n{"vi": "Xem", "en": "Audit"}},
	}
}
func (anyScopeMod) Routes(r module.Router) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	r.GET("/things", ok, module.Require("thing:manage"), module.AnyScope(module.AnyScopeAll))
	r.GET("/either", ok, module.Require("thing:manage", "thing:audit"), module.AnyScope(module.AnyScopeAll))
	r.GET("/strict", ok, module.Require("thing:manage"))
}

// TestSECREV_AnyScope: the router refuses an actor holding the permission nowhere, lets through a system-wide holder
// and a holder on some scope only (the handler then checks the exact scope), and a plain Require stays system-wide.
func TestSECREV_AnyScope(t *testing.T) {
	cases := []struct {
		name   string
		authz  testkit.Authz
		path   string
		status int
	}{
		{"no permission anywhere is blocked", testkit.Allow("other:x"), "/api/v1/things", 403},
		{"system-wide holder passes", testkit.Allow("thing:manage"), "/api/v1/things", 204},
		{"scoped holder passes", testkit.AllowScopes(uuid.New()), "/api/v1/things", 204},
		{"scoped holder is still refused by a plain Require", testkit.AllowScopes(uuid.New()), "/api/v1/strict", 403},
		{"OR over the listed perms: second perm is enough", testkit.Allow("thing:audit"), "/api/v1/either", 204},
		{"OR over the listed perms: neither", testkit.Allow("other:x"), "/api/v1/either", 403},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := testkit.New(t, c.authz, anyScopeMod{})
			if r := e.Do("GET", c.path, nil); r.Code != c.status {
				t.Fatalf("%s: got %d want %d (%s)", c.path, r.Code, c.status, r.Body.String())
			}
		})
	}
}
