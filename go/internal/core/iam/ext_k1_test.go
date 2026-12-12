package iam_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// EXT H3: PATCH /groups/{id}/members/{uid} runs the same anti-escalation check as adding a member, and an expired
// membership cannot be revived by moving its term.
func TestEXT_H3_PatchGroupMemberAntiEscalation(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	mgrID := e.createUser(t, "EH3Mgr", false)
	mgr := &module.Actor{SubjectType: "user", ID: mgrID}
	e.bind(t, "user", mgrID, e.customRole(t, "gm", "group:manage"), nil)
	victim := e.createUser(t, "EH3Victim", false)
	admins := e.newGroup(t, "eh3-admins")
	e.bind(t, "group", admins, e.roleID(t, rbac.RoleOwner), nil)
	soon := time.Now().Add(time.Hour)
	for _, u := range []uuid.UUID{mgrID, victim} {
		if _, err := e.pool.Exec(ctx, `INSERT INTO core.group_members(group_id,user_id,source,expires_at) VALUES($1,$2,'manual',$3)`, admins, u, soon); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = e.pool.Exec(ctx, `DELETE FROM core.group_members WHERE group_id=$1`, admins) })
	patch := func(a *module.Actor, u uuid.UUID) int {
		rec := e.doReq(t, a, http.MethodPatch, "/api/v1/groups/"+admins.String()+"/members/"+u.String(), map[string]any{"expires_at": nil}, e.ifm(t, "groups", admins))
		return rec.Code
	}
	if c := patch(mgr, mgrID); c != 409 && c != 403 {
		t.Fatalf("self extension: %d", c)
	}
	// while a member, mgr holds the group's roles; drop it so it is a plain group:manage holder again
	_, _ = e.pool.Exec(ctx, `DELETE FROM core.group_members WHERE group_id=$1 AND user_id=$2`, admins, mgrID)
	if c := patch(mgr, victim); c != 403 {
		t.Fatalf("extend member of a group whose roles the caller lacks: %d", c)
	}
	var exp *time.Time
	_ = e.pool.QueryRow(ctx, `SELECT expires_at FROM core.group_members WHERE group_id=$1 AND user_id=$2`, admins, victim).Scan(&exp)
	if exp == nil {
		t.Fatal("membership became permanent")
	}
	// expired row: even a super admin cannot revive it through PATCH (404); POST re-adds it after the checks
	super := &module.Actor{SubjectType: "user", ID: e.createUser(t, "EH3Super", true), Super: true}
	_, _ = e.pool.Exec(ctx, `UPDATE core.group_members SET expires_at=now()-interval '1 minute' WHERE group_id=$1 AND user_id=$2`, admins, victim)
	if c := patch(super, victim); c != 404 {
		t.Fatalf("revive expired membership: %d", c)
	}
	if rec := e.doReq(t, super, http.MethodPost, "/api/v1/groups/"+admins.String()+"/members", map[string]any{"user_id": victim}, nil); rec.Code != 201 {
		t.Fatalf("re-add after expiry: %d %s", rec.Code, rec.Body.String())
	}
}

// EXT M3: :resetMfa on a super admin needs another super admin (never the target itself).
func TestEXT_M3_ResetMFAOnSuperAdmin(t *testing.T) {
	e := setupIAM(t)
	e.authOps.elevated = true
	s1 := e.createUser(t, "EM3S1", true)
	s2 := e.createUser(t, "EM3S2", true)
	um := e.createUser(t, "EM3UM", false)
	e.bind(t, "user", um, e.customRole(t, "um", "user:manage"), nil)
	reset := func(a *module.Actor, target uuid.UUID) int {
		return e.doReq(t, a, http.MethodPost, "/api/v1/users/"+target.String()+":resetMfa", map[string]any{"reason": "ext"}, e.ifm(t, "users", target)).Code
	}
	if c := reset(&module.Actor{SubjectType: "user", ID: um}, s2); c != 403 {
		t.Fatalf("user:manage resetting a super admin: %d", c)
	}
	if c := reset(&module.Actor{SubjectType: "user", ID: s2, Super: true}, s2); c != 409 {
		t.Fatalf("super admin resetting itself: %d", c)
	}
	if c := reset(&module.Actor{SubjectType: "user", ID: s1, Super: true}, s2); c != 200 {
		t.Fatalf("super admin resetting another: %d", c)
	}
}

// EXT M7: an anonymized user cannot be re-enabled.
func TestEXT_M7_EnableAnonymizedRefused(t *testing.T) {
	e := setupIAM(t)
	admin := &module.Actor{SubjectType: "user", ID: e.createUser(t, "EM7Admin", true), Super: true}
	victim := e.createUser(t, "EM7Victim", false)
	_, _ = e.pool.Exec(context.Background(), `UPDATE core.users SET status='disabled', anonymized_at=now() WHERE id=$1`, victim)
	rec := e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+victim.String()+":enable", map[string]any{}, e.ifm(t, "users", victim))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "invalid_state_transition") {
		t.Fatalf("enable anonymized: %d %s", rec.Code, rec.Body.String())
	}
}

// EXT M9: LIKE wildcards in the directory query are literal, so q=%%% does not list every user (IAM-10).
func TestEXT_M9_DirectoryWildcardsEscaped(t *testing.T) {
	e := setupIAM(t)
	plain := &module.Actor{SubjectType: "user", ID: e.createUser(t, "EM9Plain", false)}
	e.createUser(t, "EM9Other", false)
	for _, q := range []string{"%25%25%25", "___", "%25_%25"} {
		rec := e.doReq(t, plain, http.MethodGet, "/api/v1/users?q="+q, nil, nil)
		var out struct {
			Items []json.RawMessage `json:"items"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != 200 || len(out.Items) != 0 {
			t.Fatalf("q=%s: %d items=%d", q, rec.Code, len(out.Items))
		}
	}
	rec := e.doReq(t, plain, http.MethodGet, "/api/v1/users?q=em9other", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "EM9Other") {
		t.Fatalf("normal search: %d %s", rec.Code, rec.Body.String())
	}
}

// EXT W6: duplicate group / user / service account names still report conflicting_id although the tx is aborted.
func TestEXT_W6_IAMConflictingID(t *testing.T) {
	e := setupIAM(t)
	super := &module.Actor{SubjectType: "user", ID: e.createUser(t, "EW6Super", true), Super: true}
	g := e.newGroup(t, "ew6")
	var gname, email string
	_ = e.pool.QueryRow(context.Background(), `SELECT name FROM core.groups WHERE id=$1`, g).Scan(&gname)
	if rec := e.doReq(t, super, http.MethodPost, "/api/v1/groups", map[string]any{"name": gname}, nil); rec.Code != 409 || !strings.Contains(rec.Body.String(), g.String()) {
		t.Fatalf("group conflict: %d %s", rec.Code, rec.Body.String())
	}
	u := e.createUser(t, "EW6User", false)
	_ = e.pool.QueryRow(context.Background(), `SELECT email FROM core.users WHERE id=$1`, u).Scan(&email)
	if rec := e.doReq(t, super, http.MethodPost, "/api/v1/users", map[string]any{"email": email, "name": "X"}, nil); rec.Code != 409 || !strings.Contains(rec.Body.String(), u.String()) {
		t.Fatalf("user conflict: %d %s", rec.Code, rec.Body.String())
	}
}
