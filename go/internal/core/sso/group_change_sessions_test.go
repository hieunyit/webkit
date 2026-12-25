package sso

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/platform/db"
)

// AUTH-13 on the two IdP paths: SSO group mapping and SCIM. Joining or leaving an admin group ends the user's sessions;
// a sign-in or a SCIM push that changes nothing must not sign anybody out.
func TestSTAB_IdPGroupChangesEndAdminSessions(t *testing.T) {
	m, _, _, pool, h := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	u, other := addUser(t, pool, "stab@corp.vn", false), addUser(t, pool, "stab2@corp.vn", false)
	exec(`UPDATE core.users SET scim_managed=true WHERE id = ANY($1)`, []uuid.UUID{u, other})
	var admins, plain, role uuid.UUID
	for name, id := range map[string]*uuid.UUID{"StabAdmins": &admins, "StabPlain": &plain} {
		if err := pool.QueryRow(ctx, `INSERT INTO core.groups(id,name) VALUES(gen_random_uuid(),$1) RETURNING id`, name).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO core.permissions(code,module) VALUES('group:manage','core') ON CONFLICT DO NOTHING`)
	if err := pool.QueryRow(ctx, `INSERT INTO core.roles(code,name) VALUES('stab_adm','S') RETURNING id`).Scan(&role); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,'group:manage')`, role)
	exec(`INSERT INTO core.role_bindings(subject_type,subject_id,role_id) VALUES('group',$1,$2)`, admins, role)
	exec(`INSERT INTO core.idp_group_mappings(provider_id,idp_group,group_id) VALUES('kc','adm',$1),('kc','plain',$2)`, admins, plain)

	open := func(id uuid.UUID) {
		exec(`DELETE FROM core.sessions WHERE user_id=$1`, id)
		exec(`INSERT INTO core.sessions(id_hash,user_id,state,expires_at) VALUES($1,$2,'active',now()+interval '1 hour')`, auth.HashToken(uuid.NewString()), id)
	}
	want := func(step string, id uuid.UUID, n int) {
		t.Helper()
		var got int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.sessions WHERE user_id=$1`, id).Scan(&got); err != nil || got != n {
			t.Fatalf("%s: %d sessions, want %d (%v)", step, got, n, err)
		}
	}
	sync := func(groups ...string) {
		t.Helper()
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { return m.syncGroups(ctx, tx, "kc", u, groups) }); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		step   string
		groups []string
		left   int
	}{{"sso joins plain", []string{"plain"}, 1}, {"sso joins admin", []string{"plain", "adm"}, 0},
		{"sso unchanged", []string{"plain", "adm"}, 1}, {"sso leaves admin", []string{"plain"}, 0}, {"sso leaves plain", nil, 1}} {
		open(u)
		sync(c.groups...)
		want(c.step, u, c.left)
	}

	m.cfg.SCIMGrantable = []string{"group:manage"}
	raw := "scim_" + auth.RandomToken(32)
	exec(`INSERT INTO core.scim_tokens(name,token_hash,expires_at) VALUES('t',$1,now()+interval '1 day')`, auth.HashToken(raw))
	val := func(ids ...uuid.UUID) string {
		s := ""
		for i, id := range ids {
			if i > 0 {
				s += ","
			}
			s += `{"value":"` + id.String() + `"}`
		}
		return "[" + s + "]"
	}
	patch := func(op string, v string) string {
		return `{"Operations":[{"op":"` + op + `","path":"members","value":` + v + `}]}`
	}
	for _, c := range []struct {
		step, method string
		group        uuid.UUID
		body         string
		u, other     int
	}{
		{"scim adds to plain", "PATCH", plain, patch("add", val(u)), 1, 1},
		{"scim adds to admin", "PATCH", admins, patch("add", val(u)), 0, 1},
		{"scim re-sends the same list", "PUT", admins, `{"displayName":"StabAdmins","members":` + val(u) + `}`, 1, 1},
		{"scim swaps the member", "PUT", admins, `{"displayName":"StabAdmins","members":` + val(other) + `}`, 0, 0},
		{"scim removes from admin", "PATCH", admins, patch("remove", val(other)), 1, 0},
	} {
		open(u)
		open(other)
		if rec := scimDo(h, raw, c.method, "/Groups/"+c.group.String(), c.body); rec.Code != 200 {
			t.Fatalf("%s: %d %s", c.step, rec.Code, rec.Body.String())
		}
		want(c.step, u, c.u)
		want(c.step+" (other)", other, c.other)
	}
}
