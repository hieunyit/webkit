package sso

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
)

// EXT2 R2-S4: SCIM adds only manageable, non-anonymized accounts, and only to groups whose role permissions are all
// within sso.scim_grantable_permissions (any business permission, not only *:manage).
func TestEXT2_S4_SCIMAddMembersScope(t *testing.T) {
	m, _, _, pool, h := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	raw := "scim_" + auth.RandomToken(32)
	pool.Exec(ctx, `INSERT INTO core.scim_tokens(name,token_hash,expires_at) VALUES('t',$1,now()+interval '1 day')`, auth.HashToken(raw))
	prov := addUser(t, pool, "p@corp.vn", false)
	pool.Exec(ctx, `UPDATE core.users SET scim_managed=true WHERE id=$1`, prov)
	local := addUser(t, pool, "l@corp.vn", false)
	anon := addUser(t, pool, "a@corp.vn", false)
	pool.Exec(ctx, `UPDATE core.users SET scim_managed=true, anonymized_at=now() WHERE id=$1`, anon)

	var plain, bound, roleID uuid.UUID
	pool.QueryRow(ctx, `INSERT INTO core.groups(id,name) VALUES(gen_random_uuid(),'Plain2') RETURNING id`).Scan(&plain)
	pool.QueryRow(ctx, `INSERT INTO core.groups(id,name) VALUES(gen_random_uuid(),'Writers') RETURNING id`).Scan(&bound)
	pool.QueryRow(ctx, `INSERT INTO core.roles(code,name) VALUES('ext2_writer','W') RETURNING id`).Scan(&roleID)
	pool.Exec(ctx, `INSERT INTO core.permissions(code,module) VALUES('resource:delete','inventory') ON CONFLICT DO NOTHING`)
	pool.Exec(ctx, `INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,'resource:delete')`, roleID)
	pool.Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id) VALUES('group',$1,$2)`, bound, roleID)
	add := func(g, u uuid.UUID) int {
		return scimDo(h, raw, "PATCH", "/Groups/"+g.String(), `{"Operations":[{"op":"add","path":"members","value":[{"value":"`+u.String()+`"}]}]}`).Code
	}
	if c := add(plain, local); c != 403 {
		t.Fatalf("local account: %d", c)
	}
	if c := add(plain, anon); c != 400 {
		t.Fatalf("anonymized account: %d", c)
	}
	if c := add(plain, prov); c != 200 {
		t.Fatalf("SCIM account into plain group: %d", c)
	}
	if c := add(bound, prov); c != 403 {
		t.Fatalf("group with resource:delete (not *:manage): %d", c)
	}
	m.cfg.SCIMGrantable = []string{"resource:delete"}
	if c := add(bound, prov); c != 200 {
		t.Fatalf("group within sso.scim_grantable_permissions: %d", c)
	}
}
