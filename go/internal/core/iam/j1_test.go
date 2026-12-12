package iam_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

func j1Body(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return m
}

// j1Errors maps id -> code of a 422 batch_failed (errors[]) or of a per_item 200 (results[] with status error).
func j1Errors(t *testing.T, rec *httptest.ResponseRecorder) map[uuid.UUID]string {
	t.Helper()
	b := j1Body(t, rec)
	list, _ := b["errors"].([]any)
	if res, ok := b["results"].([]any); ok {
		list = res
	}
	out := map[uuid.UUID]string{}
	for _, it := range list {
		m, _ := it.(map[string]any)
		if st, ok := m["status"]; ok && st != "error" {
			continue
		}
		id, _ := uuid.Parse(m["id"].(string))
		out[id], _ = m["code"].(string)
	}
	return out
}

// items builds the items [{id, version}] of a version-checked batch (M3, spec 5.1) from the current row versions
// of core.<table>; an id without a row gets version 1.
func (e *iamEnv) items(t *testing.T, table string, ids ...uuid.UUID) []map[string]any {
	t.Helper()
	out := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		v := int64(1)
		_ = e.pool.QueryRow(context.Background(), `SELECT version FROM core.`+table+` WHERE id=$1`, id).Scan(&v)
		out = append(out, map[string]any{"id": id, "version": v})
	}
	return out
}

func (e *iamEnv) userStatus(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var st string
	if err := e.pool.QueryRow(context.Background(), `SELECT status FROM core.users WHERE id=$1`, id).Scan(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

// batchEntries counts the audit entries of action on targets that carry batch id bid.
func (e *iamEnv) batchEntries(action string, bid uuid.UUID, targets ...uuid.UUID) int {
	e.audit.mu.Lock()
	defer e.audit.mu.Unlock()
	n := 0
	for _, en := range e.audit.entries {
		for _, id := range targets {
			if en.Action == action && en.TargetID == id && en.BatchID == bid {
				n++
			}
		}
	}
	return n
}

// J1: :batchDisable runs disableUserIn for every id (the :disable guards): disabling oneself is
// self_action_forbidden, a super admin target needs a super admin caller; one failure rolls the whole batch back
// (422 batch_failed, errors[] only for the failing ids). The valid batch commits with one user.disabled audit
// entry per user, all with the response's batch_id.
func TestJ_UsersBatchDisableSelfSuperAdminAndAudit(t *testing.T) {
	e := setupIAM(t)
	mgr := e.createUser(t, "J1Mgr", false)
	e.bind(t, "user", mgr, e.customRole(t, "j1um", "user:manage"), nil)
	u1, u2 := e.createUser(t, "J1U1", false), e.createUser(t, "J1U2", false)
	sup := e.createUser(t, "J1Sup", true)
	actor := &module.Actor{SubjectType: "user", ID: mgr}

	rec := e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchDisable",
		map[string]any{"items": e.items(t, "users", u1, mgr, sup, u2), "reason": "offboarding"}, nil)
	if rec.Code != http.StatusUnprocessableEntity || j1Body(t, rec)["code"] != "batch_failed" {
		t.Fatalf("mixed batch: %d %s", rec.Code, rec.Body.String())
	}
	errs := j1Errors(t, rec)
	if len(errs) != 2 || errs[mgr] != "self_action_forbidden" || errs[sup] != "permission_denied" {
		t.Fatalf("errors[]: %v", errs)
	}
	if e.userStatus(t, u1) != "active" || e.userStatus(t, u2) != "active" {
		t.Fatal("all_or_nothing: valid users must stay active when the batch fails")
	}

	rec = e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchDisable", map[string]any{"items": e.items(t, "users", u1, u2), "reason": "offboarding"}, nil)
	if rec.Code != 200 || j1Body(t, rec)["succeeded"] != float64(2) {
		t.Fatalf("valid batch: %d %s", rec.Code, rec.Body.String())
	}
	if e.userStatus(t, u1) != "disabled" || e.userStatus(t, u2) != "disabled" {
		t.Fatal("users not disabled")
	}
	bid, _ := uuid.Parse(j1Body(t, rec)["batch_id"].(string))
	if n := e.batchEntries("user.disabled", bid, u1, u2); n != 2 { // the spy also saw the rolled-back attempt
		t.Fatalf("audit entries with batch_id %s: %d want 2", bid, n)
	}

	// Without user:manage the router answers 403 before any object.
	other := &module.Actor{SubjectType: "user", ID: e.createUser(t, "J1NoPerm", false)}
	if rec := e.doReq(t, other, http.MethodPost, "/api/v1/users:batchEnable", map[string]any{"items": e.items(t, "users", u1)}, nil); rec.Code != 403 {
		t.Fatalf("no user:manage: %d", rec.Code)
	}
	rec = e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchEnable", map[string]any{"items": e.items(t, "users", u1, u2)}, nil)
	if rec.Code != 200 || e.userStatus(t, u1) != "active" {
		t.Fatalf("batchEnable: %d %s", rec.Code, rec.Body.String())
	}
	// Cap: 201 items.
	many := make([]map[string]any, 201)
	for i := range many {
		many[i] = map[string]any{"id": uuid.New(), "version": 1}
	}
	rec = e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchEnable", map[string]any{"items": many}, nil)
	if b := j1Body(t, rec); rec.Code != 422 || b["code"] != "batch_too_large" || b["count"] != float64(201) {
		t.Fatalf("cap: %d %s", rec.Code, rec.Body.String())
	}
}

// J1 filter mode on users is gone (M3): a filter carries no versions, so every user action answers 428
// if_match_required for it and changes nothing; "select all N" lists the users (with versions) and sends items.
func TestJ_UsersBatchFilterMode(t *testing.T) {
	e := setupIAM(t)
	mgr := e.createUser(t, "J1FMgr", false)
	e.bind(t, "user", mgr, e.customRole(t, "j1fum", "user:manage"), nil)
	actor := &module.Actor{SubjectType: "user", ID: mgr}
	tag := "jf" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	a, b := e.createUser(t, tag+"a", false), e.createUser(t, tag+"b", false)

	rec := e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchDisable",
		map[string]any{"filter": map[string]any{"q": tag, "status": "active"}, "reason": "cleanup"}, nil)
	if rec.Code != http.StatusPreconditionRequired || j1Body(t, rec)["code"] != "if_match_required" || e.userStatus(t, a) != "active" || e.userStatus(t, b) != "active" {
		t.Fatalf("filter disable: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchResendInvitation",
		map[string]any{"filter": map[string]any{"q": tag}}, nil); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("filter on resend: %d", rec.Code)
	}
}

// J1 per_item: :batchResendInvitation commits each invited user on its own; a user not in status invited is a
// per-id error in a 200, and only the successful ones get a mail.
func TestJ_UsersBatchResendInvitationPerItem(t *testing.T) {
	e := setupIAM(t)
	mgr := e.createUser(t, "J1RMgr", false)
	e.bind(t, "user", mgr, e.customRole(t, "j1rum", "user:manage"), nil)
	inv, act := e.createUser(t, "J1Inv", false), e.createUser(t, "J1Act", false)
	if _, err := e.pool.Exec(context.Background(), `UPDATE core.users SET status='invited' WHERE id=$1`, inv); err != nil {
		t.Fatal(err)
	}
	e.authOps.mu.Lock()
	sentBefore := len(e.authOps.sent)
	e.authOps.mu.Unlock()
	rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: mgr}, http.MethodPost, "/api/v1/users:batchResendInvitation",
		map[string]any{"items": e.items(t, "users", inv, act)}, nil)
	b := j1Body(t, rec)
	if rec.Code != 200 || b["mode"] != "per_item" || b["succeeded"] != float64(1) || b["failed"] != float64(1) {
		t.Fatalf("per_item: %d %s", rec.Code, rec.Body.String())
	}
	if errs := j1Errors(t, rec); len(errs) != 1 || errs[act] != "invalid_state_transition" {
		t.Fatalf("results: %v", errs)
	}
	e.authOps.mu.Lock()
	sent := len(e.authOps.sent) - sentBefore
	e.authOps.mu.Unlock()
	if sent != 1 {
		t.Fatalf("mails sent: %d want 1", sent)
	}
}

// J1: :batchDelete of role bindings checks member:manage on the scope of EACH binding (prepareDeleteBinding, as
// DELETE /role-bindings/{id}); group :batchAdd/:batchRemove run the single endpoints' functions.
func TestJ_RoleBindingsAndGroupMembersBatch(t *testing.T) {
	e := setupIAM(t)
	scA := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custA}
	scB := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custB}
	mm := e.createUser(t, "J1MM", false)
	e.bind(t, "user", mm, e.customRole(t, "j1mm", "member:manage"), scA)
	target := e.createUser(t, "J1Target", false)
	viewer := e.customRole(t, "j1view", "resource:read")
	bA, bB := e.bind(t, "user", target, viewer, scA), e.bind(t, "user", target, viewer, scB)
	actor := &module.Actor{SubjectType: "user", ID: mm}

	rec := e.doReq(t, actor, http.MethodPost, "/api/v1/role-bindings:batchDelete", map[string]any{"items": e.items(t, "role_bindings", bA, bB)}, nil)
	if errs := j1Errors(t, rec); rec.Code != 422 || len(errs) != 1 || errs[bB] != "permission_denied" {
		t.Fatalf("mixed scopes: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, actor, http.MethodPost, "/api/v1/role-bindings:batchDelete", map[string]any{"items": e.items(t, "role_bindings", bA)}, nil)
	if rec.Code != 200 {
		t.Fatalf("own scope: %d %s", rec.Code, rec.Body.String())
	}
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM core.role_bindings WHERE id = ANY($1)`, []uuid.UUID{bA, bB}).Scan(&n)
	if n != 1 {
		t.Fatalf("bindings left: %d want 1 (customer B)", n)
	}

	gm := e.createUser(t, "J1GM", true) // super admin: passes the group anti-escalation check
	g := e.newGroup(t, "j1g")
	m1, m2 := e.createUser(t, "J1M1", false), e.createUser(t, "J1M2", false)
	gActor := &module.Actor{SubjectType: "user", ID: gm, Super: true}
	path := "/api/v1/groups/" + g.String() + "/members"
	rec = e.doReq(t, gActor, http.MethodPost, path+":batchAdd", map[string]any{"ids": []uuid.UUID{m1, m2, uuid.New()}}, nil)
	if rec.Code != 422 || len(j1Errors(t, rec)) != 1 {
		t.Fatalf("add with unknown user: %d %s", rec.Code, rec.Body.String())
	}
	if rec = e.doReq(t, gActor, http.MethodPost, path+":batchAdd", map[string]any{"ids": []uuid.UUID{m1, m2}}, nil); rec.Code != 200 {
		t.Fatalf("add: %d %s", rec.Code, rec.Body.String())
	}
	if rec = e.doReq(t, gActor, http.MethodPost, path+":batchRemove", map[string]any{"ids": []uuid.UUID{m1, m2}}, e.ifm(t, "groups", g)); rec.Code != 200 {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body.String())
	}
	if c := e.audit.count("group.member_removed"); c < 2 {
		t.Fatalf("member_removed audits: %d", c)
	}
}

type notifySpy struct {
	mu   sync.Mutex
	sent []module.Notification
}

func (n *notifySpy) Send(_ context.Context, _ pgx.Tx, m module.Notification) error {
	n.mu.Lock()
	n.sent = append(n.sent, m)
	n.mu.Unlock()
	return nil
}

// J1 review M2 (M3): no filter, misspelt or not, ever reaches "every user": the user actions take only items, so
// any filter is 428 before it is even parsed.
func TestJ_M2_UsersFilterAllowList(t *testing.T) {
	e := setupIAM(t)
	mgr := e.createUser(t, "J1M2Mgr", false)
	e.bind(t, "user", mgr, e.customRole(t, "j1m2", "user:manage"), nil)
	actor := &module.Actor{SubjectType: "user", ID: mgr}
	for _, f := range []map[string]any{{"stauts": "invited"}, {}, {"status": "bogus"}, {"page_size": "5"}} {
		rec := e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchEnable", map[string]any{"filter": f}, nil)
		if rec.Code != http.StatusPreconditionRequired || j1Body(t, rec)["code"] != "if_match_required" {
			t.Errorf("filter %v: %d %s", f, rec.Code, rec.Body.String())
		}
	}
}

// J1 review L3: :batchAdd sends ONE summary notification per member manager, not one per added member.
func TestJ_L3_BatchAddOneNotification(t *testing.T) {
	e := setupIAM(t)
	spy := &notifySpy{}
	e.iamSvc.Notify = spy
	t.Cleanup(func() { e.iamSvc.Notify = nil })
	g := e.newGroup(t, "j1l3")
	e.bind(t, "group", g, e.customRole(t, "j1l3r", "resource:read"), nil) // group holds a role binding
	mm := e.createUser(t, "J1L3MM", false)
	e.bind(t, "user", mm, e.customRole(t, "j1l3mm", "member:manage"), nil)
	sup := e.createUser(t, "J1L3Sup", true)
	m1, m2, m3 := e.createUser(t, "J1L3a", false), e.createUser(t, "J1L3b", false), e.createUser(t, "J1L3c", false)
	rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: sup, Super: true}, http.MethodPost,
		"/api/v1/groups/"+g.String()+"/members:batchAdd", map[string]any{"ids": []uuid.UUID{m1, m2, m3}}, nil)
	if rec.Code != 200 {
		t.Fatalf("batchAdd: %d %s", rec.Code, rec.Body.String())
	}
	spy.mu.Lock()
	defer spy.mu.Unlock()
	n := 0
	for _, s := range spy.sent {
		if s.UserID == mm {
			n++
			if !strings.Contains(s.Body["en"], "3 new members") {
				t.Errorf("summary body: %q", s.Body["en"])
			}
		}
	}
	if n != 1 {
		t.Fatalf("notifications to the member manager: %d want 1", n)
	}
}
