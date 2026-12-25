package iam_test

import (
	"net/http"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// Spec 8.3 (H5): GET /users/{id} is allowed for user:manage or the user themself; other users get 403.
func TestH5_GetUserSelfOrManage(t *testing.T) {
	e := setupIAM(t)
	selfID := e.createUser(t, "H5Self", false)
	otherID := e.createUser(t, "H5Other", false)
	mgrID := e.createUser(t, "H5Mgr", false)
	e.bind(t, "user", mgrID, e.customRole(t, "h5um", "user:manage"), nil)
	path := "/api/v1/users/" + selfID.String()

	if rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: selfID}, http.MethodGet, path, nil, nil); rec.Code != 200 {
		t.Fatalf("self: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: otherID}, http.MethodGet, path, nil, nil); rec.Code != 403 {
		t.Fatalf("other without user:manage: want 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: mgrID}, http.MethodGet, path, nil, nil); rec.Code != 200 {
		t.Fatalf("user:manage: %d %s", rec.Code, rec.Body.String())
	}
}
