package rbac_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// The scope picker: GET /scope-kinds lists the registered kinds (any signed-in user), GET /scopes:search finds objects of one
// kind. Without permission= it needs member:manage at some scope and returns only the objects where the caller holds
// it, inherited ones included; with permission= it returns the objects where the caller holds one of them.
func TestScopePicker(t *testing.T) {
	e := setupDB(t)
	parent, child, grand, sibling := e.scopeIDs()
	uSuper := e.createUser(t, "sp-super", true)
	uOwner := e.createUser(t, "sp-owner", false)
	e.bind(t, "user", uOwner, e.roleID(t, rbac.RoleOwner), &module.ScopeRef{Module: "inventory", Kind: "customer", ID: parent}, nil)
	uViewer := e.createUser(t, "sp-viewer", false)
	e.bind(t, "user", uViewer, e.roleID(t, rbac.RoleViewer), nil, nil)

	super := &module.Actor{SubjectType: "user", ID: uSuper, Super: true}
	owner := &module.Actor{SubjectType: "user", ID: uOwner}
	viewer := &module.Actor{SubjectType: "user", ID: uViewer}

	rec := e.doReq(t, owner, http.MethodGet, "/api/v1/scope-kinds", nil, nil)
	var kinds struct {
		Items []rbac.ScopeKindView `json:"items"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &kinds) != nil ||
		!slices.ContainsFunc(kinds.Items, func(k rbac.ScopeKindView) bool {
			return k.Module == "inventory" && k.Type == "customer" && k.Label["vi"] == "customer" && k.Label["en"] == "customer"
		}) {
		t.Fatalf("GET /scope-kinds: %d %s", rec.Code, rec.Body.String())
	}

	ids := func(actor *module.Actor, query string) []uuid.UUID {
		t.Helper()
		rec := e.doReq(t, actor, http.MethodGet, "/api/v1/scopes:search?"+query, nil, nil)
		if rec.Code != 200 {
			t.Fatalf("GET /scopes:search?%s: %d %s", query, rec.Code, rec.Body.String())
		}
		var page struct {
			Items []rbac.ScopeRefView `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		out := []uuid.UUID{}
		for _, it := range page.Items {
			if it.Module != "inventory" || it.Type != "customer" || it.Name == "" {
				t.Fatalf("item %+v", it)
			}
			out = append(out, it.ID)
		}
		return out
	}
	sameSet := func(got, want []uuid.UUID) bool {
		return len(got) == len(want) && !slices.ContainsFunc(want, func(id uuid.UUID) bool { return !slices.Contains(got, id) })
	}
	if got := ids(super, "kind=inventory.customer"); !sameSet(got, []uuid.UUID{parent, child, grand, sibling}) {
		t.Errorf("super admin: %v", got)
	}
	if got := ids(owner, "kind=inventory.customer"); !sameSet(got, []uuid.UUID{parent, child, grand}) {
		t.Errorf("owner of the parent (its children inherit it): %v", got)
	}
	unicodeQuery := "kind=inventory.customer&q=" + url.QueryEscape(strings.Repeat("ế", 200))
	if got := ids(owner, unicodeQuery); !sameSet(got, []uuid.UUID{parent, child, grand}) {
		t.Errorf("owner with a 200-code-point query: %v", got)
	}
	if got := ids(super, "kind=inventory.customer&limit=2"); len(got) != 2 {
		t.Errorf("limit: %v", got)
	}
	// permission=: the token form. Objects where the caller holds one of them; none is an empty list, not 403.
	if got := ids(owner, "kind=inventory.customer&permission=member:manage&permission=nothing:here"); !sameSet(got, []uuid.UUID{parent, child, grand}) {
		t.Errorf("owner, permission=member:manage: %v", got)
	}
	if got := ids(viewer, "kind=inventory.customer&permission=member:manage"); len(got) != 0 {
		t.Errorf("viewer, permission=member:manage: %v", got)
	}
	if got := ids(owner, "kind=inventory.customer&permission=nothing:here"); len(got) != 0 {
		t.Errorf("owner, a permission held nowhere: %v", got)
	}

	for _, c := range []struct {
		actor *module.Actor
		query string
		code  int
	}{
		{viewer, "kind=inventory.customer", 403},
		{viewer, unicodeQuery, 403},
		{owner, "kind=customer", 422},
		{owner, "kind=", 422},
		{owner, "kind=inventory.customer&limit=0", 422},
		{owner, "kind=inventory.customer&limit=51", 422},
		{owner, "kind=inventory.customer&q=" + strings.Repeat("x", 201), 422},
		{owner, "kind=inventory.nothing", 404},
		{owner, "kind=inventory.customer&permission=", 422},
	} {
		if rec := e.doReq(t, c.actor, http.MethodGet, "/api/v1/scopes:search?"+c.query, nil, nil); rec.Code != c.code {
			t.Errorf("GET /scopes:search?%.40s: %d, want %d: %s", c.query, rec.Code, c.code, rec.Body.String())
		}
	}
	if rec := e.doReq(t, viewer, http.MethodGet, "/api/v1/scope-kinds", nil, nil); rec.Code != 200 {
		t.Errorf("GET /scope-kinds without member:manage: %d", rec.Code)
	}
}
