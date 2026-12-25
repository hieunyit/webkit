package iam_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// EXT4 #4c: no existence oracle on role bindings and service accounts. A scoped member:manage holder gets
// permission_denied for a missing id, exactly as for a binding outside its scope; a global holder still gets 404.
func TestN6_4c_NoBindingExistenceOracle(t *testing.T) {
	e := setupIAM(t)
	scA := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custA}
	scB := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custB}
	mmID := e.createUser(t, "N6Oracle", false)
	e.bind(t, "user", mmID, e.customRole(t, "n6mm", "member:manage"), scA)
	mm := &module.Actor{SubjectType: "user", ID: mmID}
	target := e.createUser(t, "N6OracleT", false)
	bB := e.bind(t, "user", target, e.customRole(t, "n6v", "resource:read"), scB)
	missing := uuid.New()

	for _, id := range []uuid.UUID{bB, missing} {
		rec := e.doReq(t, mm, http.MethodDelete, "/api/v1/role-bindings/"+id.String(), nil, map[string]string{"If-Match": `"v1"`})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("DELETE %s: %d %s", id, rec.Code, rec.Body.String())
		}
		rec = e.doReq(t, mm, http.MethodPatch, "/api/v1/role-bindings/"+id.String(), map[string]any{"expires_at": nil}, map[string]string{"If-Match": `"v1"`})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("PATCH %s: %d %s", id, rec.Code, rec.Body.String())
		}
	}
	rec := e.doReq(t, mm, http.MethodPost, "/api/v1/role-bindings:batchDelete",
		map[string]any{"items": []map[string]any{{"id": bB, "version": 1}, {"id": missing, "version": 1}}}, nil)
	if body := rec.Body.String(); rec.Code != http.StatusUnprocessableEntity || strings.Contains(body, "not_found") ||
		strings.Count(body, "permission_denied") < 2 {
		t.Fatalf("batchDelete: %d %s", rec.Code, body)
	}
	rec = e.doReq(t, mm, http.MethodGet, "/api/v1/service-accounts/"+missing.String(), nil, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("GET missing SA: %d %s", rec.Code, rec.Body.String())
	}

	globalID := e.createUser(t, "N6OracleG", false)
	e.bind(t, "user", globalID, e.customRole(t, "n6mmg", "member:manage"), nil)
	rec = e.doReq(t, &module.Actor{SubjectType: "user", ID: globalID}, http.MethodDelete, "/api/v1/role-bindings/"+missing.String(), nil, map[string]string{"If-Match": `"v1"`})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("global DELETE missing: %d %s", rec.Code, rec.Body.String())
	}
}
