package rbac_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// EXT3 R2-S2: a temporary holder of role X with member:manage cannot hand X to its own group or a service account it
// controls, and cannot create a binding that outlives its own grant.
func TestEXT3_R2S2_NoSelfGrantViaGroupOrSA(t *testing.T) {
	e := setupDB(t)
	ctx := context.Background()
	u := e.createUser(t, "x3-mgr", false)
	other := e.createUser(t, "x3-other", false)
	role := e.sqlRole(t, "member:manage", "resource:read")
	exp := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	e.bind(t, "user", u, role, nil, &exp)
	actor := &module.Actor{SubjectType: "user", ID: u}
	post := func(subjType string, subj uuid.UUID, expires *time.Time) (int, string) {
		body := map[string]any{"subject_type": subjType, "subject_id": subj, "role_id": role}
		if expires != nil {
			body["expires_at"] = expires
		}
		rec := e.doReq(t, actor, http.MethodPost, "/api/v1/role-bindings", body, nil)
		return rec.Code, rec.Body.String()
	}

	g := e.createGroup(t, "x3-g")
	e.addMember(t, g, u, nil)
	if code, body := post("group", g, nil); code != 409 || !strings.Contains(body, "self_action_forbidden") {
		t.Fatalf("own group: %d %s", code, body)
	}
	owned := e.createSA(t, u, "x3-owned")
	if code, body := post("service_account", owned, nil); code != 409 || !strings.Contains(body, "self_action_forbidden") {
		t.Fatalf("owned SA: %d %s", code, body)
	}
	created := e.createSA(t, other, "x3-created")
	// review2 B3: the creator relation is business data written by POST /service-accounts (iam), not an audit row.
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.service_account_controllers(service_account_id, user_id, relation)
		VALUES ($1, $2, 'creator')`, created, u); err != nil {
		t.Fatal(err)
	}
	if code, body := post("service_account", created, nil); code != 409 || !strings.Contains(body, "self_action_forbidden") {
		t.Fatalf("SA created by caller: %d %s", code, body)
	}

	// review2 B3: a relation present only in audit (SA created by a pod on the previous release, no table row) still
	// blocks: the check is the union of the table and the audit-derived condition.
	auditOnly := e.createSA(t, other, "x3-audit-only")
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.audit_events(id, actor_type, actor_id, action, target_type, target_id)
		VALUES ($1, 'user', $2, 'service_account.created', 'service_account', $3)`, uuid.New(), u, auditOnly); err != nil {
		t.Fatal(err)
	}
	minterOnly := e.createSA(t, other, "x3-minter-audit-only")
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.audit_events(id, actor_type, actor_id, action, target_type, target_id, changes)
		VALUES ($1, 'user', $2, 'service_account.token_created', 'api_token', $1, jsonb_build_object('service_account_id', $3::text))`,
		uuid.New(), u, minterOnly); err != nil {
		t.Fatal(err)
	}
	for _, sa := range []uuid.UUID{auditOnly, minterOnly} {
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM core.service_account_controllers WHERE service_account_id=$1`, sa).Scan(&n); err != nil || n != 0 {
			t.Fatalf("expected no table row: %d %v", n, err)
		}
		if code, body := post("service_account", sa, nil); code != 409 || !strings.Contains(body, "self_action_forbidden") {
			t.Fatalf("audit-only relation: %d %s", code, body)
		}
	}

	// Cap: a binding for someone else may not outlive the caller's own temporary grant.
	if code, body := post("user", other, nil); code/100 != 4 || !strings.Contains(body, "expires_at") {
		t.Fatalf("permanent binding beyond own grant: %d %s", code, body)
	}
	later := exp.Add(time.Hour)
	if code, body := post("user", other, &later); code/100 != 4 || !strings.Contains(body, "expires_at") {
		t.Fatalf("binding beyond own grant: %d %s", code, body)
	}
	sooner := exp.Add(-time.Hour)
	if code, body := post("user", other, &sooner); code != 201 {
		t.Fatalf("binding within own grant: %d %s", code, body)
	}

	// A super admin in an elevated session may bind a group it belongs to.
	sup := e.createUser(t, "x3-super", true)
	e.addMember(t, g, sup, nil)
	e.elevated = true
	rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: sup, Super: true}, http.MethodPost, "/api/v1/role-bindings",
		map[string]any{"subject_type": "group", "subject_id": g, "role_id": role}, nil)
	if rec.Code != 201 {
		t.Fatalf("super admin elevated: %d %s", rec.Code, rec.Body.String())
	}
}
