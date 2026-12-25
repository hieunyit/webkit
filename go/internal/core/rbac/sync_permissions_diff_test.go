package rbac_test

import (
	"context"
	"sync"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit"
	"github.com/hieunyit/webkit/go/webkit"
)

// TestEXT_S4_SyncPermissionsWritesOnlyDiff: a second sync (another pod at rolling deploy) rewrites nothing, concurrent
// syncs serialize on an advisory lock without error, and a removed grant is restored by the diff.
func TestEXT_S4_SyncPermissionsWritesOnlyDiff(t *testing.T) {
	pool := testkit.ConnectDB(t)
	ctx := context.Background()
	comp := rbac.Component()
	app := webkit.New(&config.Config{}).UseCore(comp).SetDeps(func(d *module.Deps) { d.DB, d.Tx = pool, db.Tx{Pool: pool} })
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := comp.Service()
	if err := svc.SyncPermissions(ctx); err != nil {
		t.Fatal(err)
	}
	snap := func() string {
		var s string
		if err := pool.QueryRow(ctx, `SELECT (SELECT string_agg(code||xmin::text, ',' ORDER BY code) FROM core.permissions) || '|' ||
			(SELECT string_agg(role_id::text||permission_code||xmin::text, ',' ORDER BY role_id, permission_code) FROM core.role_permissions) || '|' ||
			(SELECT string_agg(code||xmin::text, ',' ORDER BY code) FROM core.roles WHERE is_system)`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snap()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := svc.SyncPermissions(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if after := snap(); after != before {
		t.Fatal("SyncPermissions rewrote unchanged rows")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM core.role_permissions WHERE permission_code='audit:read' AND role_id=(SELECT id FROM core.roles WHERE code='auditor')`); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncPermissions(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM core.role_permissions rp JOIN core.roles r ON r.id=rp.role_id WHERE r.code='auditor' AND rp.permission_code='audit:read'`).Scan(&n)
	if n != 1 {
		t.Fatal("diff did not restore the missing grant")
	}
}
