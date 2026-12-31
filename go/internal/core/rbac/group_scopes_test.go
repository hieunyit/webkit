package rbac_test

import (
	"context"
	"slices"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
)

type groupBacked struct{ memScopeProvider }

func (*groupBacked) GroupScope() bool { return true }

// SyncGroupScopes writes exactly the (module, kind) of the providers that implement module.GroupScope, and drops rows
// of kinds no longer declared.
func TestSyncGroupScopes(t *testing.T) {
	e := setupDB(t)
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.machine_group_scopes VALUES('gonep','gone')`); err != nil {
		t.Fatal(err)
	}
	svc := rbac.NewService(e.pool, nil, nil)
	svc.RegisterScope("gsp", &groupBacked{memScopeProvider{kind: "team"}})
	svc.RegisterScope("gsp", &memScopeProvider{kind: "customer"})
	if err := svc.SyncGroupScopes(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := e.pool.Query(ctx, `SELECT plugin_id||'.'||scope_kind FROM core.machine_group_scopes ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	if rows.Err() != nil || !slices.Equal(got, []string{"gsp.team"}) {
		t.Fatalf("machine_group_scopes = %v (%v), want [gsp.team]", got, rows.Err())
	}
}
