package iam_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// COMPLIANCE v5 gap #1 (AUD-02) probe: escalation attempts through a batch leave a trace. /users:batchDisable on a
// super admin and on oneself, and /role-bindings:batchDelete on a binding out of the caller's scope, each record
// exactly one authz.permission_denied per refused object (no second entry from the router), sharing one batch_id.
func TestN_1_BatchEscalationProbeAudited(t *testing.T) {
	e := setupIAM(t)
	mgr := e.createUser(t, "N1Mgr", false)
	e.bind(t, "user", mgr, e.customRole(t, "n1um", "user:manage"), nil)
	u1, sup := e.createUser(t, "N1U1", false), e.createUser(t, "N1Sup", true)
	actor := &module.Actor{SubjectType: "user", ID: mgr}
	e.audit.takeDenied()

	rec := e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchDisable",
		map[string]any{"items": e.items(t, "users", u1, sup, mgr), "reason": "probe"}, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("batchDisable: %d %s", rec.Code, rec.Body.String())
	}
	d := e.audit.takeDenied()
	byTarget := map[uuid.UUID]module.AuditEntry{}
	for _, x := range d {
		byTarget[x.TargetID] = x
	}
	if len(d) != 2 || byTarget[sup].Changes["code"] != "permission_denied" || byTarget[mgr].Changes["code"] != "self_action_forbidden" {
		t.Fatalf("batchDisable denials: %+v", d)
	}
	if d[0].BatchID == uuid.Nil || d[0].BatchID != d[1].BatchID || d[0].TargetType != "user" ||
		d[0].Changes["route"] != "POST /api/v1/users:batchDisable" || d[0].Result != "denied" {
		t.Fatalf("batchDisable entries: %+v", d)
	}

	scA := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custA}
	scB := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custB}
	mm := e.createUser(t, "N1MM", false)
	e.bind(t, "user", mm, e.customRole(t, "n1mm", "member:manage"), scA)
	target := e.createUser(t, "N1Target", false)
	viewer := e.customRole(t, "n1view", "resource:read")
	bA, bB := e.bind(t, "user", target, viewer, scA), e.bind(t, "user", target, viewer, scB)
	e.audit.takeDenied()
	rec = e.doReq(t, &module.Actor{SubjectType: "user", ID: mm}, http.MethodPost, "/api/v1/role-bindings:batchDelete",
		map[string]any{"items": e.items(t, "role_bindings", bA, bB)}, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("batchDelete: %d %s", rec.Code, rec.Body.String())
	}
	if d = e.audit.takeDenied(); len(d) != 1 || d[0].TargetID != bB || d[0].TargetType != "role_binding" || d[0].BatchID == uuid.Nil {
		t.Fatalf("batchDelete denials: %+v", d)
	}
}
