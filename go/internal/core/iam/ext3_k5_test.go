package iam_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// EXT3 (low): user:manage may not revoke the sessions or API tokens of a super admin, nor send it a reset link;
// another super admin may.
func TestEXT3_UserManageVsSuperAdmin(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	s1 := e.createUser(t, "E3a", true)
	s2 := e.createUser(t, "E3b", true)
	um := e.createUser(t, "E3um", false)
	e.bind(t, "user", um, e.customRole(t, "e3um", "user:manage"), nil)
	admin := &module.Actor{SubjectType: "user", ID: um}
	tok := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.api_tokens(id, owner_type, owner_id, name, token_hash, expires_at)
		VALUES ($1, 'user', $2, 'e3', decode(md5(random()::text), 'hex'), now() + interval '1 day')`, tok, s2); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = e.pool.Exec(ctx, `DELETE FROM core.api_tokens WHERE id=$1`, tok) })

	if c := e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+s2.String()+"/sessions:revokeAll", nil, nil).Code; c != 403 {
		t.Fatalf("user:manage revokes super admin sessions: %d", c)
	}
	if c := e.doReq(t, admin, http.MethodDelete, "/api/v1/users/"+s2.String()+"/api-tokens/"+tok.String(), nil, e.ifm(t, "api_tokens", tok)).Code; c != 403 {
		t.Fatalf("user:manage revokes super admin token: %d", c)
	}
	if c := e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+s2.String()+":sendPasswordReset", nil, e.ifm(t, "users", s2)).Code; c != 403 {
		t.Fatalf("user:manage sends super admin reset: %d", c)
	}
	sup := &module.Actor{SubjectType: "user", ID: s1, Super: true}
	if c := e.doReq(t, sup, http.MethodPost, "/api/v1/users/"+s2.String()+"/sessions:revokeAll", nil, nil).Code; c != 200 {
		t.Fatalf("super admin revokes another super admin's sessions: %d", c)
	}
	if c := e.doReq(t, sup, http.MethodDelete, "/api/v1/users/"+s2.String()+"/api-tokens/"+tok.String(), nil, e.ifm(t, "api_tokens", tok)).Code; c != 204 {
		t.Fatalf("super admin revokes another super admin's token: %d", c)
	}
}
