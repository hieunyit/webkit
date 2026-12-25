package iam_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// 2.4: a service account token may not outlive the caller's own temporary grant.
func TestT_1_ServiceAccountTokenTerm(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	e.authOps.elevated = true
	role := e.customRole(t, "t1term", "member:manage", "resource:read")
	exp := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	temp, perm := e.createUser(t, "T1Temp", false), e.createUser(t, "T1Perm", false)
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.role_bindings(id,subject_type,subject_id,role_id,expires_at) VALUES($1,'user',$2,$3,$4)`, uuid.New(), temp, role, exp); err != nil {
		t.Fatal(err)
	}
	e.bind(t, "user", perm, role, nil)
	sa := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.service_accounts(id,name,owner_user_id,status) VALUES($1,$2,$3,'active')`, sa, "t1-"+sa.String()[:8], perm); err != nil {
		t.Fatal(err)
	}
	e.bind(t, "service_account", sa, e.customRole(t, "t1sa", "resource:read"), nil)
	issue := func(u uuid.UUID, expires time.Time) (int, string, time.Time) {
		body := map[string]any{"name": "t1", "permissions": []string{"resource:read"}, "expires_at": expires}
		rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: u}, http.MethodPost, "/api/v1/service-accounts/"+sa.String()+"/tokens", body, nil)
		var out struct {
			ExpiresAt time.Time `json:"expires_at"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, rec.Body.String(), out.ExpiresAt
	}
	year, within := exp.AddDate(0, 11, 0), exp.Add(-30*time.Minute)
	if code, body, _ := issue(temp, year); code != 422 || !strings.Contains(body, "out_of_range") {
		t.Fatalf("a year of access from an hour's grant: %d %s", code, body)
	}
	if code, body, _ := issue(temp, within); code != 201 {
		t.Fatalf("within the grant: %d %s", code, body)
	}
	if code, body, got := issue(perm, year); code != 201 || !got.Equal(year) {
		t.Fatalf("permanent grant: %d %s", code, body)
	}
}

// 2.9 / 2.1: :lock and :disable void the links mailed earlier.
func TestT_1_LockVoidsLinks(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	e.authOps.elevated = true
	root := &module.Actor{SubjectType: "user", ID: e.createUser(t, "T1Root", true), Super: true}
	open := func(u uuid.UUID) (n int) {
		if err := e.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM core.password_resets WHERE user_id=$1 AND used_at IS NULL)
			+ (SELECT count(*) FROM core.email_changes WHERE user_id=$1 AND used_at IS NULL)
			+ (SELECT count(*) FROM core.invitations WHERE user_id=$1 AND used_at IS NULL AND revoked_at IS NULL)`, u).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, action := range []string{"lock", "disable"} {
		u, other := e.createUser(t, "T1"+action, false), e.createUser(t, "T1Other", false)
		for _, id := range []uuid.UUID{u, other} {
			h := func() []byte { return auth.HashToken(uuid.NewString()) }
			for _, q := range []string{`INSERT INTO core.password_resets(user_id,kind,token_hash,expires_at) VALUES($1,'reset',$2,now()+interval '1 hour')`,
				`INSERT INTO core.email_changes(user_id,new_email,token_hash,expires_at) VALUES($1,'t1-new@test.local',$2,now()+interval '1 hour')`,
				`INSERT INTO core.invitations(user_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')`} {
				if _, err := e.pool.Exec(ctx, q, id, h()); err != nil {
					t.Fatal(err)
				}
			}
		}
		if rec := e.doReq(t, root, http.MethodPost, "/api/v1/users/"+u.String()+":"+action, map[string]any{"reason": "left the company"}, e.ifm(t, "users", u)); rec.Code != 200 {
			t.Fatalf("%s: %d %s", action, rec.Code, rec.Body)
		}
		if open(u) != 0 || open(other) != 3 {
			t.Fatalf("%s: %d links left, %d of another user", action, open(u), open(other))
		}
	}
}

// 2.9: an invitation binding super_admin follows the rule of POST /role-bindings.
func TestT_1_InviteSuperAdmin(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	e.authOps.elevated = true
	rows, err := e.pool.Query(ctx, `SELECT permission_code FROM core.role_permissions WHERE role_id=$1 UNION SELECT unnest(ARRAY['user:manage','member:manage'])`, e.roleID(t, rbac.RoleSuperAdmin))
	if err != nil {
		t.Fatal(err)
	}
	var perms []string
	for rows.Next() {
		var p string
		_ = rows.Scan(&p)
		perms = append(perms, p)
	}
	clone := e.createUser(t, "T1Clone", false)
	e.bind(t, "user", clone, e.customRole(t, "t1clone", perms...), nil)
	invite := func(a *module.Actor) (int, string) {
		email := fmt.Sprintf("t1-%s@test.local", uuid.NewString()[:8])
		t.Cleanup(func() { _, _ = e.pool.Exec(ctx, `DELETE FROM core.users WHERE email=$1`, email) })
		rec := e.doReq(t, a, http.MethodPost, "/api/v1/users", map[string]any{"email": email, "name": "T1",
			"role_bindings": []map[string]any{{"role_id": e.roleID(t, rbac.RoleSuperAdmin)}}}, nil)
		return rec.Code, rec.Body.String()
	}
	if code, body := invite(&module.Actor{SubjectType: "user", ID: clone}); code != 403 || !strings.Contains(body, "super_admin") {
		t.Fatalf("clone of super_admin: %d %s", code, body)
	}
	if code, body := invite(&module.Actor{SubjectType: "user", ID: e.createUser(t, "T1Root", true), Super: true}); code != 201 {
		t.Fatalf("super admin: %d %s", code, body)
	}
}
