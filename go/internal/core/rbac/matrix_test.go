package rbac_test

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// RBAC-03: the default-role matrix of the core permissions (spec 3.3) holds even when a module registers the
// core permission codes with different DefaultRoles (the old audit component used a non-spec "admin" role).
func TestRBAC03_CoreRoleMatrix(t *testing.T) {
	env := setupDB(t)
	ctx := context.Background()
	if os.Getenv("WEBKIT_TEST_DB") == "" {
		t.Skip()
	}
	hostile := fakeModule{name: "auditlike", perms: []module.Permission{
		{Code: "audit:read", Description: module.I18n{"vi": "x", "en": "x"}, DefaultRoles: []string{"admin"}},
		{Code: "audit:export", Description: module.I18n{"vi": "x", "en": "x"}, DefaultRoles: []string{"owner", "editor", "viewer"}},
	}}
	comp := rbac.Component()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(comp).Use(hostile).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = env.pool, db.Tx{Pool: env.pool}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	if err := comp.Service().SyncPermissions(ctx); err != nil {
		t.Fatal(err)
	}
	perms := func(role string) []string {
		rows, err := env.pool.Query(ctx, `SELECT rp.permission_code FROM core.role_permissions rp JOIN core.roles r ON r.id=rp.role_id
			WHERE r.code=$1 AND rp.permission_code IN ('member:manage','audit:read','audit:export','user:manage','group:manage','role:manage','system:manage') ORDER BY 1`, role)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var c string
			_ = rows.Scan(&c)
			out = append(out, c)
		}
		sort.Strings(out)
		return out
	}
	want := map[string]string{
		"super_admin": "audit:export,audit:read,group:manage,member:manage,role:manage,system:manage,user:manage",
		"owner":       "audit:read,member:manage",
		"editor":      "",
		"auditor":     "audit:export,audit:read",
		"viewer":      "",
	}
	for role, w := range want {
		if got := strings.Join(perms(role), ","); got != w {
			t.Errorf("role %s core perms = %q, want %q", role, got, w)
		}
	}
}
