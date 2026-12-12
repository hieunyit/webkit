package rbac_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// m4Fixture: a manager holding member:manage only at the parent scope, and bindings of one dedicated role spread over
// the parent scope (visible to the manager), the sibling scope and global (both hidden).
type m4Fixture struct {
	mgr, super, target, group uuid.UUID
	role                      uuid.UUID
	parent, sibling           uuid.UUID
	visible                   uuid.UUID   // binding at parent
	hidden                    []uuid.UUID // bindings at sibling (user, group) and global
}

func m4Setup(t *testing.T, e *testEnv) m4Fixture {
	t.Helper()
	parent, _, _, sibling := e.scopeIDs()
	f := m4Fixture{parent: parent, sibling: sibling}
	f.mgr = e.createUser(t, "m7-mgr", false)
	f.super = e.createUser(t, "m7-super", true)
	f.target = e.createUser(t, "m7-target", false)
	f.group = e.createGroup(t, "m7-g")
	e.addMember(t, f.group, f.target, nil)
	pRef := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: parent}
	sRef := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: sibling}
	e.bind(t, "user", f.mgr, e.sqlRole(t, "member:manage"), pRef, nil)
	f.role = e.sqlRole(t, "resource:read")
	f.visible = e.bind(t, "user", f.target, f.role, pRef, nil)
	f.hidden = []uuid.UUID{
		e.bind(t, "user", f.target, f.role, sRef, nil),
		e.bind(t, "group", f.group, f.role, sRef, nil),
		e.bind(t, "user", f.target, f.role, nil, nil),
	}
	return f
}

type m4Page struct {
	Items []struct {
		ID uuid.UUID `json:"id"`
	} `json:"items"`
	HiddenCount *int64 `json:"hidden_count"`
}

// M4 (gap #7, RBAC-06/SEC-09): GET /role-bindings for a scoped member manager lists only its scopes; with
// include_hidden_count=true it reports how many matching bindings lie outside, never their ids or scopes.
func TestM_7_RoleBindingsHiddenCount(t *testing.T) {
	e := setupDB(t)
	f := m4Setup(t, e)
	path := "/api/v1/role-bindings?role_id=" + f.role.String()
	mgr := &module.Actor{SubjectType: "user", ID: f.mgr}

	rec := e.doReq(t, mgr, http.MethodGet, path+"&include_hidden_count=true", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var pg m4Page
	_ = json.Unmarshal(rec.Body.Bytes(), &pg)
	if len(pg.Items) != 1 || pg.Items[0].ID != f.visible {
		t.Fatalf("visible items: %+v", pg.Items)
	}
	if pg.HiddenCount == nil || *pg.HiddenCount != int64(len(f.hidden)) {
		t.Fatalf("hidden_count = %v, want %d", pg.HiddenCount, len(f.hidden))
	}
	body := rec.Body.String()
	for _, leak := range append([]uuid.UUID{f.sibling, f.group}, f.hidden...) {
		if strings.Contains(body, leak.String()) {
			t.Fatalf("hidden row leaked %s: %s", leak, body)
		}
	}
	if strings.Contains(body, "Sibling Corp") {
		t.Fatalf("hidden scope name leaked: %s", body)
	}

	// The filter only narrows: hidden_count follows it (subject_type=group leaves one hidden binding).
	rec = e.doReq(t, mgr, http.MethodGet, path+"&subject_type=group&include_hidden_count=true", nil, nil)
	pg = m4Page{}
	_ = json.Unmarshal(rec.Body.Bytes(), &pg)
	if rec.Code != 200 || len(pg.Items) != 0 || pg.HiddenCount == nil || *pg.HiddenCount != 1 {
		t.Fatalf("filtered: %d %s", rec.Code, rec.Body.String())
	}

	// Opt-in: no count query, no field.
	rec = e.doReq(t, mgr, http.MethodGet, path, nil, nil)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "hidden_count") {
		t.Fatalf("not requested: %d %s", rec.Code, rec.Body.String())
	}

	// Super admin sees everything: hidden_count 0.
	rec = e.doReq(t, &module.Actor{SubjectType: "user", ID: f.super, Super: true}, http.MethodGet, path+"&include_hidden_count=true", nil, nil)
	pg = m4Page{}
	_ = json.Unmarshal(rec.Body.Bytes(), &pg)
	if rec.Code != 200 || len(pg.Items) != 1+len(f.hidden) || pg.HiddenCount == nil || *pg.HiddenCount != 0 {
		t.Fatalf("super admin: %d %s", rec.Code, rec.Body.String())
	}

	// A caller without member:manage anywhere still gets 403, not a count.
	nobody := e.createUser(t, "m7-nobody", false)
	rec = e.doReq(t, &module.Actor{SubjectType: "user", ID: nobody}, http.MethodGet, path+"&include_hidden_count=true", nil, nil)
	if rec.Code != 403 || strings.Contains(rec.Body.String(), "hidden_count") {
		t.Fatalf("no permission: %d %s", rec.Code, rec.Body.String())
	}
}

// M4: effective permissions of a user as seen by a scoped member manager: grants outside its scopes (direct, via a
// group, global) are filtered in SQL and only counted; ?scope= narrows both lists; super admin hides nothing.
func TestM_7_EffectivePermissionsHiddenCount(t *testing.T) {
	e := setupDB(t)
	f := m4Setup(t, e)
	mgrCtx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: f.mgr})

	grants, hidden, err := e.svc.VisibleEffectivePermissions(mgrCtx, "user", f.target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) != 1 || grants[0].Scope == nil || grants[0].Scope.ID != f.parent || hidden != int64(len(f.hidden)) {
		t.Fatalf("scoped manager: %d grants, hidden %d", len(grants), hidden)
	}
	if b, _ := json.Marshal(grants); strings.Contains(string(b), f.sibling.String()) || strings.Contains(string(b), f.group.String()) {
		t.Fatalf("hidden grant leaked: %s", b)
	}

	// ?scope=parent: the global grant applies there and is hidden; sibling grants are out of the filter.
	grants, hidden, err = e.svc.VisibleEffectivePermissions(mgrCtx, "user", f.target, &module.ScopeRef{Module: "inventory", Kind: "customer", ID: f.parent})
	if err != nil || len(grants) != 1 || hidden != 1 {
		t.Fatalf("scope=parent: %d grants, hidden %d, %v", len(grants), hidden, err)
	}

	superCtx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: f.super, Super: true})
	grants, hidden, err = e.svc.VisibleEffectivePermissions(superCtx, "user", f.target, nil)
	if err != nil || len(grants) != 1+len(f.hidden) || hidden != 0 {
		t.Fatalf("super admin: %d grants, hidden %d, %v", len(grants), hidden, err)
	}
	// The unfiltered API (escalation checks, /me) is unchanged.
	all, err := e.svc.EffectivePermissionsForSubject(mgrCtx, "user", f.target, nil)
	if err != nil || len(all) != 1+len(f.hidden) {
		t.Fatalf("unfiltered: %d %v", len(all), err)
	}
}
