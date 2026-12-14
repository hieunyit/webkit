package iam_test

import (
	"context"
	"crypto/rand"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

func (e *iamEnv) openSession(t *testing.T, user uuid.UUID) {
	t.Helper()
	h := make([]byte, 32)
	_, _ = rand.Read(h)
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO core.sessions(id_hash,user_id,state,expires_at) VALUES($1,$2,'active',now()+interval '1 hour')`, h, user); err != nil {
		t.Fatal(err)
	}
}

func (e *iamEnv) sessions(t *testing.T, user uuid.UUID) (n int) {
	t.Helper()
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM core.sessions WHERE user_id=$1`, user).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// AUTH-13: joining or leaving a group bound to an admin role ends the sessions of that user, one at a time or in a
// batch, like a direct role binding does. Groups without an admin role, and everybody else, keep theirs.
func TestSTAB_GroupMembershipEndsAdminSessions(t *testing.T) {
	e := setupIAM(t)
	e.authOps.elevated = true
	sup := &module.Actor{SubjectType: "user", ID: e.createUser(t, "StabSup", true), Super: true}
	admins, readers, expired := e.newGroup(t, "stab-admins"), e.newGroup(t, "stab-readers"), e.newGroup(t, "stab-expired")
	adminRole := e.customRole(t, "stabadm", "group:manage")
	e.bind(t, "group", admins, adminRole, nil)
	e.bind(t, "group", readers, e.customRole(t, "stabread", "audit:read"), nil)
	e.bind(t, "group", expired, adminRole, nil)
	if _, err := e.pool.Exec(context.Background(), `UPDATE core.role_bindings SET expires_at=now()-interval '1 hour' WHERE subject_id=$1`, expired); err != nil {
		t.Fatal(err)
	}
	bystander := e.createUser(t, "StabBystander", false)
	e.openSession(t, bystander)

	for _, c := range []struct {
		name  string
		group uuid.UUID
		left  int
	}{{"admin group", admins, 0}, {"plain group", readers, 1}, {"expired binding", expired, 1}} {
		for _, batch := range []bool{false, true} {
			u := e.createUser(t, "StabU", false)
			base := "/api/v1/groups/" + c.group.String() + "/members"
			check := func(step string, rec interface{ Result() *http.Response }) {
				t.Helper()
				if code := rec.Result().StatusCode; code >= 300 {
					t.Fatalf("%s batch=%v %s: status %d", c.name, batch, step, code)
				}
				if n := e.sessions(t, u); n != c.left {
					t.Fatalf("%s batch=%v %s: %d sessions, want %d", c.name, batch, step, n, c.left)
				}
			}
			e.openSession(t, u)
			if batch {
				check("add", e.doReq(t, sup, http.MethodPost, base+":batchAdd", map[string]any{"ids": []uuid.UUID{u}}, e.ifm(t, "groups", c.group)))
			} else {
				check("add", e.doReq(t, sup, http.MethodPost, base, map[string]any{"user_id": u}, nil))
			}
			if c.left == 0 {
				e.openSession(t, u)
			}
			if batch {
				check("remove", e.doReq(t, sup, http.MethodPost, base+":batchRemove", map[string]any{"ids": []uuid.UUID{u}}, e.ifm(t, "groups", c.group)))
			} else {
				check("remove", e.doReq(t, sup, http.MethodDelete, base+"/"+u.String(), nil, e.ifm(t, "groups", c.group)))
			}
		}
	}
	if n := e.sessions(t, bystander); n != 1 {
		t.Fatalf("bystander has %d sessions", n)
	}
}
