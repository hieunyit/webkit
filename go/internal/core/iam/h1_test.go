package iam_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// H1: User.groups[] and User.auth_methods[] (additive fields) on GET /users and GET /users/{id}, batched per page.
func TestH1_UserGroupsAndAuthMethods(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	adminID := e.createUser(t, "H1Admin", true)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}
	rich := e.createUser(t, "H1Rich", false)
	bare := e.createUser(t, "H1Bare", false)

	gActive, gExpired := e.newGroup(t, "h1-active"), e.newGroup(t, "h1-expired")
	for _, row := range []struct {
		g   uuid.UUID
		exp *time.Time
	}{{gActive, nil}, {gExpired, ptr(time.Now().Add(-time.Hour))}} {
		if _, err := e.pool.Exec(ctx, `INSERT INTO core.group_members(group_id,user_id,expires_at) VALUES($1,$2,$3)`, row.g, rich, row.exp); err != nil {
			t.Fatal(err)
		}
	}
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	mustExec(`INSERT INTO core.credentials(user_id,password_hash) VALUES($1,'x')`, rich)
	mustExec(`INSERT INTO core.identities(user_id,provider_id,issuer,subject) VALUES($1,'google','https://iss',$2)`, rich, "sub-"+rich.String())
	mustExec(`INSERT INTO core.mfa_factors(user_id,type,confirmed_at) VALUES($1,'totp',now())`, rich)
	mustExec(`INSERT INTO core.mfa_factors(user_id,type) VALUES($1,'webauthn')`, rich) // unconfirmed: not listed

	type detail struct {
		ID     uuid.UUID `json:"id"`
		Groups []struct {
			ID   uuid.UUID `json:"id"`
			Name string    `json:"name"`
		} `json:"groups"`
		AuthMethods []string `json:"auth_methods"`
	}
	check := func(d detail) {
		t.Helper()
		switch d.ID {
		case rich:
			if len(d.Groups) != 1 || d.Groups[0].ID != gActive || !strings.HasPrefix(d.Groups[0].Name, "h1-active") {
				t.Fatalf("rich groups: %+v", d.Groups)
			}
			if strings.Join(d.AuthMethods, ",") != "password,sso:google,mfa:totp" {
				t.Fatalf("rich auth_methods: %v", d.AuthMethods)
			}
		case bare:
			if d.Groups == nil || len(d.Groups) != 0 || d.AuthMethods == nil || len(d.AuthMethods) != 0 {
				t.Fatalf("bare must have empty arrays: %+v", d)
			}
		}
	}

	rec := e.doReq(t, admin, http.MethodGet, "/api/v1/users/"+rich.String(), nil, nil)
	var one detail
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &one) != nil || one.ID != rich {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	check(one)

	rec = e.doReq(t, admin, http.MethodGet, "/api/v1/users?page_size=200", nil, nil)
	var list struct {
		Items []detail `json:"items"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &list) != nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	seen := 0
	for _, d := range list.Items {
		if d.ID == rich || d.ID == bare {
			seen++
		}
		check(d)
	}
	if seen != 2 {
		t.Fatalf("list should contain both users, saw %d", seen)
	}

	// EXPLAIN: both batch queries are index lookups by user_id (no seq scan) and one statement each, i.e. no N+1.
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	for name, sql := range map[string]string{
		"groups": `EXPLAIN SELECT gm.user_id, g.id, g.name FROM core.group_members gm JOIN core.groups g ON g.id=gm.group_id
			WHERE gm.user_id = ANY($1::uuid[]) AND (gm.expires_at IS NULL OR gm.expires_at > $2)`,
		"methods": `EXPLAIN SELECT user_id, method FROM (
			SELECT c.user_id, 'password'::text AS method FROM core.credentials c WHERE c.user_id = ANY($1::uuid[])
			UNION SELECT i.user_id, 'sso:' || i.provider_id FROM core.identities i WHERE i.user_id = ANY($1::uuid[])
			UNION SELECT f.user_id, 'mfa:' || f.type FROM core.mfa_factors f WHERE f.user_id = ANY($1::uuid[]) AND f.confirmed_at IS NOT NULL) m`,
	} {
		args := []any{[]uuid.UUID{rich, bare}}
		if name == "groups" {
			args = append(args, time.Now())
		}
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var plan strings.Builder
		for rows.Next() {
			var line string
			_ = rows.Scan(&line)
			plan.WriteString(line + "\n")
		}
		rows.Close()
		if strings.Contains(plan.String(), "Seq Scan") || !strings.Contains(plan.String(), "Index") {
			t.Fatalf("%s plan is not index-driven:\n%s", name, plan.String())
		}
	}
}

func ptr[T any](v T) *T { return &v }

// H1: GET/DELETE /users/{id}/api-tokens: metadata only, user:manage, If-Match on revoke, audited.
func TestH1_UserAPITokens(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	adminID := e.createUser(t, "H1TokAdmin", true)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}
	ownerID := e.createUser(t, "H1TokOwner", false)
	otherID := e.createUser(t, "H1TokOther", false)
	plainID := e.createUser(t, "H1TokPlain", false)
	plain := &module.Actor{SubjectType: "user", ID: plainID}

	const secretHash = "h1-secret-hash"
	insert := func(owner uuid.UUID, name string, exp time.Time) uuid.UUID {
		id := uuid.New()
		if _, err := e.pool.Exec(ctx, `INSERT INTO core.api_tokens(id,owner_type,owner_id,name,prefix,token_hash,permissions,expires_at) VALUES($1,'user',$2,$3,'wkt_abcd',$4,ARRAY['user:read'],$5)`,
			id, owner, name, []byte(secretHash+id.String()), exp); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = e.pool.Exec(context.Background(), `DELETE FROM core.api_tokens WHERE id=$1`, id) })
		return id
	}
	tok := insert(ownerID, "ci-token", time.Now().Add(24*time.Hour))
	insert(ownerID, "expired", time.Now().Add(-time.Hour)) // not listed
	foreign := insert(otherID, "other-user", time.Now().Add(24*time.Hour))
	base := "/api/v1/users/" + ownerID.String() + "/api-tokens"

	if rec := e.doReq(t, plain, http.MethodGet, base, nil, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin list: %d", rec.Code)
	}
	rec := e.doReq(t, admin, http.MethodGet, base, nil, nil)
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Items) != 1 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	it := list.Items[0]
	if it["id"] != tok.String() || it["name"] != "ci-token" || it["prefix"] != "wkt_abcd" || it["version"] != float64(1) {
		t.Fatalf("metadata: %v", it)
	}
	for _, k := range []string{"token", "token_hash", "secret"} {
		if _, ok := it[k]; ok {
			t.Fatalf("secret field %q leaked", k)
		}
	}
	if strings.Contains(rec.Body.String(), secretHash) {
		t.Fatal("token hash leaked")
	}

	del := base + "/" + tok.String()
	if rec := e.doReq(t, admin, http.MethodDelete, del, nil, nil); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("no If-Match: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, admin, http.MethodDelete, del, nil, map[string]string{"If-Match": `"v9"`}); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale If-Match: %d", rec.Code)
	}
	if rec := e.doReq(t, plain, http.MethodDelete, del, nil, map[string]string{"If-Match": `"v1"`}); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin delete: %d", rec.Code)
	}
	// A token that belongs to another user is not reachable through this user's path.
	if rec := e.doReq(t, admin, http.MethodDelete, base+"/"+foreign.String(), nil, map[string]string{"If-Match": `"v1"`}); rec.Code != http.StatusNotFound {
		t.Fatalf("foreign token: %d", rec.Code)
	}
	if rec := e.doReq(t, admin, http.MethodDelete, del, nil, map[string]string{"If-Match": `"v1"`}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if n := e.audit.count("user.api_token_revoked"); n != 1 {
		t.Fatalf("audit entries = %d", n)
	}
	var revoked bool
	_ = e.pool.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM core.api_tokens WHERE id=$1`, tok).Scan(&revoked)
	if !revoked {
		t.Fatal("token not revoked")
	}
	if rec := e.doReq(t, admin, http.MethodDelete, del, nil, map[string]string{"If-Match": `"v2"`}); rec.Code != http.StatusNotFound {
		t.Fatalf("second delete: %d", rec.Code)
	}
	rec = e.doReq(t, admin, http.MethodGet, base, nil, nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 0 {
		t.Fatalf("list after revoke: %s", rec.Body.String())
	}
	if rec := e.doReq(t, admin, http.MethodGet, "/api/v1/users/"+uuid.NewString()+"/api-tokens", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown user: %d", rec.Code)
	}
}
