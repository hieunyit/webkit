package sso

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
)

type recAudit struct {
	mu  sync.Mutex
	got []string
}

func (a *recAudit) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	a.mu.Lock()
	a.got = append(a.got, e.Action)
	a.mu.Unlock()
	return nil
}

func applyMigration(t *testing.T, pool *pgxpool.Pool, file string) {
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	s = s[strings.Index(s, "-- +goose Up")+12:]
	if i := strings.Index(s, "-- +goose Down"); i >= 0 {
		s = s[:i]
	}
	if _, err := pool.Exec(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if strings.HasSuffix(file, "_iam_rbac.sql") { // N6: core.groups.source (202612161300; its backfill needs audit_events)
		if _, err := pool.Exec(context.Background(), `ALTER TABLE core.groups ADD COLUMN IF NOT EXISTS source text NOT NULL DEFAULT 'manual'`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSSO10_SCIMGroupsCRUD(t *testing.T) {
	_, s, _, pool, h := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	aud := &recAudit{}
	s.Audit = aud
	raw := "scim_" + auth.RandomToken(32)
	pool.Exec(ctx, `INSERT INTO core.scim_tokens(name,token_hash,expires_at) VALUES('t',$1,now()+interval '1 day')`, auth.HashToken(raw))
	u1 := addUser(t, pool, "g1@corp.vn", false)
	u2 := addUser(t, pool, "g2@corp.vn", false)
	pool.Exec(ctx, `UPDATE core.users SET scim_managed=true WHERE id IN ($1,$2)`, u1, u2) // EXT2 R2-S4
	var gid string
	do := func(method, path, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, "/api/v1/scim/v2"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+raw)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	members := func(g map[string]any) int { m, _ := g["members"].([]any); return len(m) }
	steps := []struct {
		name, method, path, body string
		want                     int
		check                    func(t *testing.T, g map[string]any)
	}{
		{"create", "POST", "/Groups", `{"displayName":"Eng","members":[{"value":"` + u1.String() + `"}]}`, 201, func(t *testing.T, g map[string]any) {
			gid, _ = g["id"].(string)
			if g["displayName"] != "Eng" || members(g) != 1 {
				t.Errorf("bad group %v", g)
			}
			var src string // N6 (EXT4 #4b): SCIM-created groups are source scim
			if err := pool.QueryRow(ctx, `SELECT source FROM core.groups WHERE id::text = $1`, gid).Scan(&src); err != nil || src != "scim" {
				t.Errorf("group source %q %v", src, err)
			}
		}},
		{"create duplicate name (case-insensitive)", "POST", "/Groups", `{"displayName":"eng"}`, 409, nil},
		{"create without name", "POST", "/Groups", `{"members":[]}`, 400, nil},
		{"create unknown member", "POST", "/Groups", `{"displayName":"Ghost","members":[{"value":"00000000-0000-4000-8000-000000000001"}]}`, 400, nil},
		{"get", "GET", "/Groups/{gid}", "", 200, func(t *testing.T, g map[string]any) {
			if members(g) != 1 {
				t.Error("members")
			}
		}},
		{"get unknown", "GET", "/Groups/00000000-0000-4000-8000-000000000001", "", 404, nil},
		{"list filter", "GET", "/Groups?filter=displayName%20eq%20%22Eng%22", "", 200, func(t *testing.T, g map[string]any) {
			if g["totalResults"] != float64(1) {
				t.Errorf("total %v", g["totalResults"])
			}
		}},
		{"list bad filter", "GET", "/Groups?filter=members%20co%20x", "", 400, nil},
		{"patch add member", "PATCH", "/Groups/{gid}", `{"Operations":[{"op":"add","path":"members","value":[{"value":"` + u2.String() + `"}]}]}`, 200, func(t *testing.T, g map[string]any) {
			if members(g) != 2 {
				t.Error("want 2 members")
			}
		}},
		{"patch remove by filter", "PATCH", "/Groups/{gid}", `{"Operations":[{"op":"remove","path":"members[value eq \"` + u1.String() + `\"]"}]}`, 200, func(t *testing.T, g map[string]any) {
			if members(g) != 1 {
				t.Error("want 1 member")
			}
		}},
		{"patch rename", "PATCH", "/Groups/{gid}", `{"Operations":[{"op":"replace","path":"displayName","value":"Engineering"}]}`, 200, func(t *testing.T, g map[string]any) {
			if g["displayName"] != "Engineering" {
				t.Error("rename")
			}
		}},
		{"patch bad op", "PATCH", "/Groups/{gid}", `{"Operations":[{"op":"move","path":"members"}]}`, 400, nil},
		{"patch bad path", "PATCH", "/Groups/{gid}", `{"Operations":[{"op":"replace","path":"foo","value":1}]}`, 400, nil},
		{"put replace", "PUT", "/Groups/{gid}", `{"displayName":"Eng2","members":[{"value":"` + u1.String() + `"}]}`, 200, func(t *testing.T, g map[string]any) {
			if g["displayName"] != "Eng2" || members(g) != 1 {
				t.Errorf("replace %v", g)
			}
		}},
	}
	for _, c := range steps {
		code, g := do(c.method, strings.ReplaceAll(c.path, "{gid}", gid), c.body)
		if code != c.want {
			t.Errorf("%s: status %d want %d (%v)", c.name, code, c.want, g)
			continue
		}
		if c.check != nil {
			c.check(t, g)
		}
	}
	// manual/idp members are not touched by SCIM replace
	pool.Exec(ctx, `INSERT INTO core.group_members(group_id,user_id,source) VALUES($1,$2,'manual')`, gid, u2)
	do("PUT", "/Groups/"+gid, `{"displayName":"Eng2","members":[]}`)
	var manual int
	pool.QueryRow(ctx, `SELECT count(*) FROM core.group_members WHERE group_id=$1 AND source='manual'`, gid).Scan(&manual)
	if manual != 1 {
		t.Error("SCIM must not remove manual members")
	}
	// delete blocked while a role binding references the group
	if _, err := pool.Exec(ctx, `INSERT INTO core.roles(id,code,name) VALUES(gen_random_uuid(),'r_scim','r')`); err == nil {
		pool.Exec(ctx, `INSERT INTO core.role_bindings(id,subject_type,subject_id,role_id) SELECT gen_random_uuid(),'group',$1,id FROM core.roles WHERE code='r_scim'`, gid)
		if code, _ := do("DELETE", "/Groups/"+gid, ""); code != 409 {
			t.Errorf("delete bound group: %d", code)
		}
		pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE subject_id=$1`, gid)
	} else {
		t.Logf("role binding setup skipped: %v", err)
	}
	if code, _ := do("DELETE", "/Groups/"+gid, ""); code != 204 {
		t.Errorf("delete: %d", code)
	}
	if code, _ := do("DELETE", "/Groups/"+gid, ""); code != 404 {
		t.Errorf("delete again: %d", code)
	}
	var left int
	pool.QueryRow(ctx, `SELECT count(*) FROM core.users WHERE id IN ($1,$2)`, u1, u2).Scan(&left)
	if left != 2 {
		t.Error("deleting a group must not delete users")
	}
	joined := strings.Join(aud.got, ",")
	for _, a := range []string{"scim.group_created", "scim.group_updated", "scim.group_deleted"} {
		if !strings.Contains(joined, a) {
			t.Errorf("missing audit %s in %s", a, joined)
		}
	}
	if n := strings.Count(joined, "scim.group_created"); n != 1 {
		t.Errorf("failed creates must not be audited: %d", n)
	}
}
