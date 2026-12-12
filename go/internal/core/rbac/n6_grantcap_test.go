package rbac_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

// EXT4 #2: grantCap of a global binding counts only the caller's global grants; a scoped binding counts global grants
// plus grants on that scope or its ancestors. A permanent grant at some scope never lifts the cap elsewhere.
func TestN6_2_GrantCapScopeFiltered(t *testing.T) {
	e := setupDB(t)
	u := e.createUser(t, "n6-mgr", false)
	other := e.createUser(t, "n6-other", false)
	role := e.sqlRole(t, "member:manage", "resource:read")
	parent, child, _, sibling := e.scopeIDs()
	ref := func(id any) map[string]any {
		return map[string]any{"module": "inventory", "type": "customer", "id": id}
	}
	exp := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	e.bind(t, "user", u, role, nil, &exp)                                                                // global, temporary
	e.bind(t, "user", u, role, &module.ScopeRef{Module: "inventory", Kind: "customer", ID: parent}, nil) // permanent at parent
	actor := &module.Actor{SubjectType: "user", ID: u}
	post := func(scope map[string]any, expires *time.Time) (int, string) {
		body := map[string]any{"subject_type": "user", "subject_id": other, "role_id": role}
		if scope != nil {
			body["scope"] = scope
		}
		if expires != nil {
			body["expires_at"] = expires
		}
		rec := e.doReq(t, actor, http.MethodPost, "/api/v1/role-bindings", body, nil)
		return rec.Code, rec.Body.String()
	}
	// Global, permanent: the permanent parent-scoped grant must not count.
	if code, body := post(nil, nil); code != http.StatusUnprocessableEntity || !strings.Contains(body, "expires_at") {
		t.Fatalf("global permanent: %d %s", code, body)
	}
	// Sibling scope: only the temporary global grant applies.
	if code, body := post(ref(sibling), nil); code != http.StatusUnprocessableEntity || !strings.Contains(body, "expires_at") {
		t.Fatalf("sibling permanent: %d %s", code, body)
	}
	// Child of parent: the permanent ancestor grant applies.
	if code, body := post(ref(child), nil); code != http.StatusCreated {
		t.Fatalf("child permanent: %d %s", code, body)
	}
	within := exp.Add(-time.Hour)
	if code, body := post(nil, &within); code != http.StatusCreated {
		t.Fatalf("global within cap: %d %s", code, body)
	}
}
