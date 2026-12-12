package rbac_test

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

func (e *testEnv) bindingExpiry(t *testing.T, id uuid.UUID) *time.Time {
	t.Helper()
	var exp *time.Time
	if err := e.pool.QueryRow(context.Background(), `SELECT expires_at FROM core.role_bindings WHERE id=$1`, id).Scan(&exp); err != nil {
		t.Fatal(err)
	}
	return exp
}

// O1 B5: PATCH /role-bindings/{id} merge-patch tri-state: {} keeps expires_at, null clears it, a time sets it.
func TestO_B5_PatchBindingExpiresTriState(t *testing.T) {
	e := setupDB(t)
	super := &module.Actor{SubjectType: "user", ID: e.createUser(t, "o1-super", true), Super: true}
	target := e.createUser(t, "o1-target", false)
	exp := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	b := e.bind(t, "user", target, e.roleID(t, rbac.RoleViewer), nil, &exp)
	path := "/api/v1/role-bindings/" + b.String()

	rec := e.doReq(t, super, http.MethodPatch, path, map[string]any{}, e.ifm(t, "role_bindings", b))
	if rec.Code != 200 || rec.Header().Get("ETag") == "" {
		t.Fatalf("{}: %d %s", rec.Code, rec.Body.String())
	}
	if got := e.bindingExpiry(t, b); got == nil || !got.Equal(exp) {
		t.Fatalf("{} must keep expires_at %v, got %v", exp, got)
	}
	// {} still compares If-Match.
	if rec := e.doReq(t, super, http.MethodPatch, path, map[string]any{}, map[string]string{"If-Match": `"v999"`}); rec.Code != 412 {
		t.Fatalf("{} stale If-Match: %d", rec.Code)
	}
	later := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
	if rec := e.doReq(t, super, http.MethodPatch, path, map[string]any{"expires_at": later}, e.ifm(t, "role_bindings", b)); rec.Code != 200 {
		t.Fatalf("set: %d %s", rec.Code, rec.Body.String())
	}
	if got := e.bindingExpiry(t, b); got == nil || !got.Equal(later) {
		t.Fatalf("set expires_at: got %v", got)
	}
	if rec := e.doReq(t, super, http.MethodPatch, path, map[string]any{"expires_at": nil}, e.ifm(t, "role_bindings", b)); rec.Code != 200 {
		t.Fatalf("null: %d %s", rec.Code, rec.Body.String())
	}
	if got := e.bindingExpiry(t, b); got != nil {
		t.Fatalf("null must clear expires_at, got %v", got)
	}
}

// O1 C: core PATCH routes accept application/merge-patch+json only (415 for application/json).
func TestO_C_PatchMergePatchOnly(t *testing.T) {
	e := setupDB(t)
	super := &module.Actor{SubjectType: "user", ID: e.createUser(t, "o1-mp", true), Super: true}
	b := e.bind(t, "user", e.createUser(t, "o1-mp-t", false), e.roleID(t, rbac.RoleViewer), nil, nil)
	hdr := e.ifm(t, "role_bindings", b)
	hdr["Content-Type"] = "application/json"
	rec := e.doReq(t, super, http.MethodPatch, "/api/v1/role-bindings/"+b.String(), map[string]any{}, hdr)
	if rec.Code != 415 {
		t.Fatalf("PATCH with application/json: %d %s", rec.Code, rec.Body.String())
	}
}

// O1 D: a super admin target needs a role, reported as required_role (required_permission is always a permission).
func TestO_D_RequiredRoleNotPermission(t *testing.T) {
	e := setupDB(t)
	mgr := &module.Actor{SubjectType: "user", ID: e.createUser(t, "o1-rr-mgr", false)}
	e.bind(t, "user", mgr.ID, e.sqlRole(t, "member:manage"), nil, nil)
	sup := e.createUser(t, "o1-rr-sup", true)
	var b uuid.UUID
	if err := e.pool.QueryRow(context.Background(), `SELECT id FROM core.role_bindings WHERE subject_type='user' AND subject_id=$1 AND role_id=$2`, sup, e.roleID(t, rbac.RoleSuperAdmin)).Scan(&b); err != nil {
		b = e.bind(t, "user", sup, e.roleID(t, rbac.RoleSuperAdmin), nil, nil)
	}
	rec := e.doReq(t, mgr, http.MethodDelete, "/api/v1/role-bindings/"+b.String(), nil, e.ifm(t, "role_bindings", b))
	if rec.Code != 403 {
		t.Fatalf("delete super admin binding as non-super: %d %s", rec.Code, rec.Body.String())
	}
	var p map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if rp, ok := p["required_permission"].(string); ok && !strings.Contains(rp, ":") {
		t.Fatalf("required_permission holds a role: %v", p)
	}
	if p["required_role"] != "super_admin" {
		t.Fatalf("required_role: %v", p)
	}
}
