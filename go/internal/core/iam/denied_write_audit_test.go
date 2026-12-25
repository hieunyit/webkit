package iam_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// RecordOutcome / RecordDenied make the spy an audit recorder for refusals (AUD-02), as audit.Service is.
func (a *auditSpy) RecordOutcome(_ context.Context, result string, e module.AuditEntry) error {
	e.Result = result
	a.mu.Lock()
	a.denied = append(a.denied, e)
	a.mu.Unlock()
	return nil
}

func (a *auditSpy) RecordDenied(ctx context.Context, perm string, scope *module.ScopeRef) error {
	return a.RecordOutcome(ctx, "denied", module.AuditEntry{Action: "authz.permission_denied", Scope: scope, Changes: map[string]any{"permission": perm}})
}

func (a *auditSpy) takeDenied() []module.AuditEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	d := a.denied
	a.denied = nil
	return d
}

// AUD-02 (M1 gap #1): a write refused inside the handler is audited exactly once, with actor, route and target.
func TestM_1_HandlerDeniedWritesAudited(t *testing.T) {
	e := setupIAM(t)
	mgrID := e.createUser(t, "M1Mgr", false)
	mgr := &module.Actor{SubjectType: "user", ID: mgrID}
	e.bind(t, "user", mgrID, e.customRole(t, "m1", "member:manage", "group:manage", "user:manage"), nil)
	victim := e.createUser(t, "M1Victim", false)
	e.audit.takeDenied()

	// escalation via POST /role-bindings: member:manage held, owner's permissions not
	rec := e.doReq(t, mgr, http.MethodPost, "/api/v1/role-bindings",
		map[string]any{"subject_type": "user", "subject_id": victim, "role_id": e.roleID(t, rbac.RoleOwner)}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("escalation: %d %s", rec.Code, rec.Body.String())
	}
	d := e.audit.takeDenied()
	if len(d) != 1 || d[0].Action != "authz.permission_denied" || d[0].Result != "denied" ||
		d[0].Changes["route"] != "POST /api/v1/role-bindings" || d[0].Changes["permission"] == nil {
		t.Fatalf("escalation audited %d times: %+v", len(d), d)
	}

	// member add blocked by checkGroupGrantable (group bound to a role the caller lacks)
	g := e.newGroup(t, "m1admins")
	e.bind(t, "group", g, e.roleID(t, rbac.RoleOwner), nil)
	rec = e.doReq(t, mgr, http.MethodPost, "/api/v1/groups/"+g.String()+"/members", map[string]any{"user_id": victim}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("member add: %d %s", rec.Code, rec.Body.String())
	}
	d = e.audit.takeDenied()
	if len(d) != 1 || d[0].TargetType != "group" || d[0].TargetID != g || d[0].Changes["route"] != "POST /api/v1/groups/{group_id}/members" {
		t.Fatalf("member add audited %d times: %+v", len(d), d)
	}

	// refused by the router (no permission at all): audited once, by the router
	nobody := &module.Actor{SubjectType: "user", ID: e.createUser(t, "M1Nobody", false)}
	rec = e.doReq(t, nobody, http.MethodPost, "/api/v1/groups", map[string]any{"name": "x"}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("router denial: %d", rec.Code)
	}
	if d = e.audit.takeDenied(); len(d) != 1 {
		t.Fatalf("router denial audited %d times", len(d))
	}

	// a refused read is not audited
	rec = e.doReq(t, nobody, http.MethodGet, "/api/v1/users/"+victim.String()+"/sessions", nil, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read denial: %d", rec.Code)
	}
	if d = e.audit.takeDenied(); len(d) != 0 {
		t.Fatalf("refused read audited: %+v", d)
	}
}
