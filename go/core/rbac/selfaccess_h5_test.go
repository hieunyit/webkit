package rbac_test

import (
	"net/http"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// Spec 8.4 (H5): GET /role-bindings is allowed for member:manage or for the caller's own bindings; else 403.
func TestH5_ListBindingsSelfOrManage(t *testing.T) {
	e := setupDB(t)
	selfID := e.createUser(t, "H5Self", false)
	otherID := e.createUser(t, "H5Other", false)
	self := &module.Actor{SubjectType: "user", ID: selfID}
	other := &module.Actor{SubjectType: "user", ID: otherID}
	q := "/api/v1/role-bindings?subject_type=user&subject_id=" + selfID.String()

	if rec := e.doReq(t, self, http.MethodGet, q, nil, nil); rec.Code != 200 {
		t.Fatalf("self: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, other, http.MethodGet, q, nil, nil); rec.Code != 403 {
		t.Fatalf("other's bindings without member:manage: want 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, self, http.MethodGet, "/api/v1/role-bindings", nil, nil); rec.Code != 403 {
		t.Fatalf("unfiltered without member:manage: want 403, got %d", rec.Code)
	}
	superID := e.createUser(t, "H5Super", true)
	if rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: superID, Super: true}, http.MethodGet, q, nil, nil); rec.Code != 200 {
		t.Fatalf("super: %d", rec.Code)
	}
}
