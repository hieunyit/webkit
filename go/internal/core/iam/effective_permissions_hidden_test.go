package iam_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// M4 (gap #7, RBAC-06/SEC-09): GET /users/{id}/effective-permissions for a user admin whose member:manage is limited
// to customer A lists the grants at A and returns hidden_count for the rest (customer B, global); super admin sees 0.
func TestM_7_EffectivePermissionsHTTP(t *testing.T) {
	e := setupIAM(t)
	refA := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custA}
	refB := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custB}
	admin := e.createUser(t, "m7-admin", false)
	e.bind(t, "user", admin, e.customRole(t, "m7-users", "user:manage"), nil)
	e.bind(t, "user", admin, e.customRole(t, "m7-members", "member:manage"), refA)
	super := e.createUser(t, "m7-super", true)

	target := e.createUser(t, "m7-target", false)
	role := e.customRole(t, "m7-read", "resource:read")
	e.bind(t, "user", target, role, refA)
	hiddenB := e.bind(t, "user", target, role, refB)
	hiddenG := e.bind(t, "user", target, role, nil)

	type page struct {
		Items []struct {
			Via   map[string]any `json:"via"`
			Scope *struct {
				ID uuid.UUID `json:"id"`
			} `json:"scope"`
		} `json:"items"`
		HiddenCount *int64 `json:"hidden_count"`
	}
	get := func(actor module.Actor) (page, string) {
		t.Helper()
		rec := e.doReq(t, &actor, http.MethodGet, "/api/v1/users/"+target.String()+"/effective-permissions", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("effective-permissions: %d %s", rec.Code, rec.Body.String())
		}
		var pg page
		_ = json.Unmarshal(rec.Body.Bytes(), &pg)
		return pg, rec.Body.String()
	}

	pg, body := get(module.Actor{SubjectType: "user", ID: admin})
	if len(pg.Items) != 1 || pg.Items[0].Scope == nil || pg.Items[0].Scope.ID != e.custA {
		t.Fatalf("visible grants: %s", body)
	}
	if pg.HiddenCount == nil || *pg.HiddenCount != 2 {
		t.Fatalf("hidden_count: %s", body)
	}
	for _, leak := range []string{e.custB.String(), hiddenB.String(), hiddenG.String(), "Customer B"} {
		if strings.Contains(body, leak) {
			t.Fatalf("hidden grant leaked (%s): %s", leak, body)
		}
	}

	pg, body = get(module.Actor{SubjectType: "user", ID: super, Super: true})
	if len(pg.Items) != 3 || pg.HiddenCount == nil || *pg.HiddenCount != 0 {
		t.Fatalf("super admin: %s", body)
	}
}
