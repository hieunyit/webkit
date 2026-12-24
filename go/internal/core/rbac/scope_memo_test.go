package rbac_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// A token-scoped check (every machine request: MachineRoute restricts the token to the credential scope) resolves the
// scope ancestors once per request, not once for the token and once for the bindings: each provider lookup is a
// database query in a plugin. The answer is unchanged, and the next request asks the provider again.
func TestScopeAncestorsResolvedOncePerRequest(t *testing.T) {
	e := setupDB(t)
	parent, child, _, sibling := e.scopeIDs()
	owner := e.createUser(t, "anc-owner", false)
	sa := e.createSA(t, owner, "anc-runner")
	e.bind(t, "service_account", sa, e.roleID(t, rbac.RoleViewer), &module.ScopeRef{Module: "inventory", Kind: "customer", ID: parent}, nil)
	req := func(scope uuid.UUID) context.Context {
		ctx := module.WithRequestMemo(module.WithActor(context.Background(), module.Actor{SubjectType: "service_account", ID: sa}))
		return auth.WithToken(ctx, &auth.TokenInfo{OwnerType: "service_account", OwnerID: sa, Permissions: []string{"resource:read"},
			ScopeModule: "inventory", ScopeID: &scope})
	}
	childRef := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: child}

	ctx := req(child)
	e.sp.gets.Store(0)
	if err := e.svc.Check(ctx, "resource:read", childRef); err != nil {
		t.Fatalf("inherited grant on the token scope: %v", err)
	}
	if got := e.sp.gets.Load(); got != 2 { // child, then its parent
		t.Fatalf("provider lookups for one check = %d, want 2 (child and parent, once)", got)
	}
	if err := e.svc.Check(ctx, "resource:write", childRef); err == nil {
		t.Fatal("viewer must not get resource:write")
	}
	if got := e.sp.gets.Load(); got != 2 {
		t.Fatalf("a second check on the same scope in the same request asked the provider again: %d lookups", got)
	}
	if err := e.svc.Check(req(child), "resource:read", childRef); err != nil {
		t.Fatal(err)
	}
	if got := e.sp.gets.Load(); got != 4 {
		t.Fatalf("the next request must resolve again: %d lookups, want 4", got)
	}
	// Same denials as before: a scope outside the token, and a token scope outside the bindings.
	if err := e.svc.Check(req(child), "resource:read", &module.ScopeRef{Module: "inventory", Kind: "customer", ID: sibling}); err == nil {
		t.Fatal("scope outside the token scope must be denied")
	}
	siblingRef := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: sibling}
	if err := e.svc.Check(req(sibling), "resource:read", siblingRef); err == nil {
		t.Fatal("scope without a binding must be denied")
	}
}
