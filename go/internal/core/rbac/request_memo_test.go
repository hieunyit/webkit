package rbac_test

import (
	"context"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

func TestG6b_RequestMemoIsPerRequest(t *testing.T) {
	ctx1 := module.WithRequestMemo(context.Background())
	module.RequestMemoFrom(ctx1).Set("k", true)
	if _, ok := module.RequestMemoFrom(module.WithRequestMemo(context.Background())).Get("k"); ok {
		t.Fatal("memo leaked into another request")
	}
	if _, ok := module.RequestMemoFrom(context.Background()).Get("k"); ok {
		t.Fatal("no memo -> no hit")
	}
	module.RequestMemoFrom(ctx1).Reset()
	if _, ok := module.RequestMemoFrom(ctx1).Get("k"); ok {
		t.Fatal("Reset must drop entries")
	}
}

// The memo answers repeated Check/ScopeFilter/HasAnyScopePermission inside one request, but a binding revoked
// afterwards is seen by the very next request (fresh memo): nothing is cached across requests.
func TestG6b_AuthzMemoNeverCrossesRequests(t *testing.T) {
	e := setupDB(t)
	u := e.createUser(t, "memo-user", false)
	bid := e.bind(t, "user", u, e.roleID(t, rbac.RoleEditor), nil, nil)
	req := func() context.Context {
		return module.WithRequestMemo(module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: u}))
	}
	r1 := req()
	if err := e.svc.Check(r1, "resource:read", nil); err != nil {
		t.Fatalf("granted: %v", err)
	}
	set, _ := e.svc.ScopeFilter(r1, "resource:read", "customer")
	any1, _ := e.svc.HasAnyScopePermission(r1, "resource:read")
	if !set.All || !any1 {
		t.Fatalf("want global grant, got %+v %v", set, any1)
	}
	if _, err := e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE id=$1`, bid); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Check(r1, "resource:read", nil); err != nil {
		t.Fatalf("same request keeps its memoized answer: %v", err)
	}
	r2 := req()
	if err := e.svc.Check(r2, "resource:read", nil); err == nil {
		t.Fatal("next request must see the revoked binding")
	}
	if s2, _ := e.svc.ScopeFilter(r2, "resource:read", "customer"); s2.All {
		t.Fatal("next request ScopeFilter must be empty")
	}
	if a2, _ := e.svc.HasAnyScopePermission(r2, "resource:read"); a2 {
		t.Fatal("next request HasAnyScopePermission must be false")
	}
}
