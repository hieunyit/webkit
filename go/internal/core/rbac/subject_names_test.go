package rbac_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// Every binding names its subject (user, group or service account), in the list and in the mutation responses; a
// subject that is gone has no name instead of failing the page.
func TestBase_BindingsNameTheirSubject(t *testing.T) {
	e := setupDB(t)
	ctx := context.Background()
	user := e.createUser(t, "names-user", false)
	group := e.createGroup(t, "names-group")
	sa := e.createSA(t, user, "names-sa")
	gone, role := uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO core.roles(id, name, description, is_system) VALUES ($1, $2, '', false)`, role, "names-"+role.String())
	t.Cleanup(func() {
		_, _ = e.pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE role_id=$1`, role)
		_, _ = e.pool.Exec(ctx, `DELETE FROM core.roles WHERE id=$1`, role)
	})
	name := func(table string, id uuid.UUID) (n string) {
		t.Helper()
		if err := e.pool.QueryRow(ctx, `SELECT name FROM core.`+table+` WHERE id=$1`, id).Scan(&n); err != nil || n == "" {
			t.Fatalf("%s %s: name=%q err=%v", table, id, n, err)
		}
		return n
	}
	want := map[uuid.UUID]string{user: name("users", user), group: name("groups", group), sa: name("service_accounts", sa), gone: ""}
	for id, typ := range map[uuid.UUID]string{user: "user", group: "group", sa: "service_account", gone: "user"} {
		exec(`INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id) VALUES (gen_random_uuid(), $1, $2, $3)`, typ, id, role)
	}
	actor := &module.Actor{SubjectType: "user", ID: e.createUser(t, "names-admin", true), Super: true}
	rec := e.doReq(t, actor, http.MethodGet, "/api/v1/role-bindings?role_id="+role.String(), nil, nil)
	var out struct {
		Items []struct {
			SubjectID   uuid.UUID `json:"subject_id"`
			SubjectName string    `json:"subject_name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 || len(out.Items) != len(want) {
		t.Fatalf("code=%d err=%v body=%s", rec.Code, err, rec.Body)
	}
	for _, it := range out.Items {
		if it.SubjectName != want[it.SubjectID] {
			t.Errorf("subject %s: name=%q want %q", it.SubjectID, it.SubjectName, want[it.SubjectID])
		}
	}
}
