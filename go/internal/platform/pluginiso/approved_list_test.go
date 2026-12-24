package pluginiso_test

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
)

// sqlApprovedList returns the SQL definition of core.plugin_approved_list that 202612290702 replaced, read from the
// Up section of 202612231005 (not a copy), renamed to pg_temp.approved_list_sql. The plpgsql body must return the same
// array, dimensions and lower bound included, for every input.
func sqlApprovedList(t *testing.T) string {
	t.Helper()
	src, err := fs.ReadFile(migrations.Core(), "202612231005_plugin_core_api_approval.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(src), "-- +goose Down")
	const head = "CREATE OR REPLACE FUNCTION core.plugin_approved_list("
	_, rest, ok := strings.Cut(up, head)
	body, _, ok2 := strings.Cut(rest, "$fn$;")
	if !ok || !ok2 || !strings.Contains(body, "LANGUAGE sql") {
		t.Fatal("202612231005: the SQL definition of core.plugin_approved_list was not found")
	}
	return "CREATE FUNCTION pg_temp.approved_list_sql(" + body + "$fn$"
}

func TestPluginApprovedListMatchesSQLBody(t *testing.T) {
	core := connectDB(t)
	ctx := t.Context()
	conn, err := core.Acquire(ctx) // pg_temp is per connection
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, sqlApprovedList(t)); err != nil {
		t.Fatal(err)
	}
	var lang string
	if err := conn.QueryRow(ctx, `SELECT l.lanname FROM pg_proc p JOIN pg_language l ON l.oid = p.prolang
 WHERE p.oid = 'core.plugin_approved_list(text[],jsonb)'::regprocedure`).Scan(&lang); err != nil {
		t.Fatal(err)
	}
	if lang != "plpgsql" {
		t.Fatalf("core.plugin_approved_list is %s, want plpgsql (migration 202612290702)", lang)
	}
	lists := []string{"NULL", "'{}'", "'{a}'", "'{a,b,a}'", `'{x.read,x.write,"x.*",y:z,NULL,"",*,.*,:*}'`,
		"'{{a,b},{c,d}}'", "'[0:1]={a,b}'", "'{audit.user.created,jobs:run,res-1}'"}
	approvals := []string{"NULL", "'null'", `'{"a":1}'`, `'"a"'`, "'[]'", `'["a"]'`, `'["x.*"]'`, `'["y:*"]'`,
		`'[null, 1, "a", ["a"], {"k": 1}]'`, `'["*"]'`, `'[""]'`, `'[".*"]'`, `'[":*"]'`, `'["x.*", "a", "b", "a"]'`,
		`'["audit.*", "jobs:*", "res-1"]'`, `'["x.read.*", "x"]'`}
	for _, l := range lists {
		for _, a := range approvals {
			var same bool
			var got, want *string
			err := conn.QueryRow(ctx, `SELECT n IS NOT DISTINCT FROM o AND array_dims(n) IS NOT DISTINCT FROM array_dims(o), n::text, o::text
 FROM (SELECT core.plugin_approved_list(`+l+`::text[], `+a+`::jsonb) n, pg_temp.approved_list_sql(`+l+`::text[], `+a+`::jsonb) o) x`).Scan(&same, &got, &want)
			if err != nil {
				t.Fatalf("list %s approved %s: %v", l, a, err)
			}
			if !same {
				t.Errorf("list %s approved %s: plpgsql %v, sql %v", l, a, deref(got), deref(want))
			}
		}
	}
}

func deref(s *string) string {
	if s == nil {
		return "NULL"
	}
	return *s
}

// 202612290703: machine proofs live in an UNLOGGED table; who may write it does not change. A plugin role can neither
// read nor write it directly (only core_api.machine_require consumes a proof), so a plugin still cannot mint one.
func TestMachineProofsUnloggedAndHostOnly(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	var persistence string
	var pluginRead, pluginWrite, appInsert bool
	if err := e.core.QueryRow(ctx, `SELECT c.relpersistence::text,
	  has_table_privilege($1, 'core.machine_tx_proofs', 'SELECT'),
	  has_table_privilege($1, 'core.machine_tx_proofs', 'INSERT,UPDATE,DELETE,TRUNCATE'),
	  NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') OR has_table_privilege('webkit_app', 'core.machine_tx_proofs', 'INSERT')
	 FROM pg_class c WHERE c.oid = 'core.machine_tx_proofs'::regclass`, pluginiso.RoleName(pid)).Scan(&persistence, &pluginRead, &pluginWrite, &appInsert); err != nil {
		t.Fatal(err)
	}
	if persistence != "u" {
		t.Errorf("core.machine_tx_proofs relpersistence = %q, want u (UNLOGGED)", persistence)
	}
	if pluginRead || pluginWrite {
		t.Errorf("plugin role privileges on core.machine_tx_proofs: read=%v write=%v, want none", pluginRead, pluginWrite)
	}
	if !appInsert {
		t.Error("the host application role lost INSERT on core.machine_tx_proofs")
	}
}
