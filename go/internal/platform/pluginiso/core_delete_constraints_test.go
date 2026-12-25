package pluginiso_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/testdb"
)

// TestR_1_ProvisionRefusesBlockingConstraints (R-H2): the migrate job checks the real catalog. Each case creates tables
// behind the static guard's back; when they would make `DELETE FROM core.groups` fail (or could), the provisioning
// fails and names the constraint; the harmless ones provision and the delete works.
func TestR_1_ProvisionRefusesBlockingConstraints(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	const id = "r1fk"
	pw := "r1-fk-password-0123456789abc"
	reset := func() {
		testdb.DropSchemas(t, pool, "r1fk", "r1fk_api")
		for _, s := range []string{`DELETE FROM core.plugin_grants WHERE plugin_id = 'r1fk'`} {
			if _, err := pool.Exec(ctx, s); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Cleanup(func() {
		reset()
		_, _ = pool.Exec(ctx, `DROP OWNED BY `+pluginiso.RoleName(id))
		_, _ = pool.Exec(ctx, `DROP ROLE IF EXISTS `+pluginiso.RoleName(id))
	})
	g := pluginiso.Grants{ID: id, CoreReferences: []string{"groups"}, PoolSize: 1}
	const a = `CREATE TABLE r1fk.a (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), g uuid REFERENCES core.groups(id) ON DELETE CASCADE);`
	const n = `CREATE TABLE r1fk.a (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), g uuid REFERENCES core.groups(id) ON DELETE SET NULL);`
	const seed = `INSERT INTO r1fk.a (g) VALUES ($1);`
	for _, c := range []struct {
		name, ddl, want string
		blocks          bool // the constraint really blocks the delete with the seeded rows
	}{
		{"notnull", `CREATE TABLE r1fk.a (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), g uuid NOT NULL REFERENCES core.groups(id) ON DELETE SET NULL);`, "column g is NOT NULL", true},
		{"check", n + `ALTER TABLE r1fk.a ADD CONSTRAINT need_g CHECK (g IS NOT NULL);`, "need_g", true},
		{"check_not_valid", n + `ALTER TABLE r1fk.a ADD CONSTRAINT never CHECK (false) NOT VALID;`, "never is NOT VALID", false},
		{"domain", `CREATE DOMAIN r1fk.gid AS uuid NOT NULL; CREATE TABLE r1fk.a (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), g r1fk.gid REFERENCES core.groups(id) ON DELETE SET NULL);`, "domain type gid", true},
		{"no_action", `CREATE TABLE r1fk.a (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), g uuid REFERENCES core.groups(id));`, "not ON DELETE CASCADE", true},
		{"unique_nulls", n + `ALTER TABLE r1fk.a ADD CONSTRAINT one_null UNIQUE NULLS NOT DISTINCT (g); INSERT INTO r1fk.a (g) VALUES (NULL);`, "one_null", true},
		{"unique_where_null", n + `CREATE UNIQUE INDEX uq_null ON r1fk.a ((1)) WHERE g IS NULL; INSERT INTO r1fk.a (g) VALUES (NULL);`, "uq_null", true},
		{"exclude_where_null", n + `ALTER TABLE r1fk.a ADD COLUMN k int DEFAULT 1; ALTER TABLE r1fk.a ADD CONSTRAINT ex_null EXCLUDE USING btree (k WITH =) WHERE (g IS NULL); INSERT INTO r1fk.a (g) VALUES (NULL);`, "ex_null", true},
		{"generated", `CREATE TABLE r1fk.a (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), g uuid REFERENCES core.groups(id) ON DELETE SET NULL, x int GENERATED ALWAYS AS (1/(CASE WHEN g IS NULL THEN 0 ELSE 1 END)) STORED);`, "generated column x", true},
		{"chain", a + `CREATE TABLE r1fk.b (a uuid NOT NULL REFERENCES r1fk.a(id));`, "foreign key b_a_fkey of r1fk.b", false},
		{"chain_deep", a + `CREATE TABLE r1fk.b (id uuid PRIMARY KEY, a uuid REFERENCES r1fk.a(id) ON DELETE CASCADE); CREATE TABLE r1fk.c (b uuid REFERENCES r1fk.b(id) ON DELETE RESTRICT);`, "c_b_fkey", false},
		{"trigger", a + `CREATE FUNCTION r1fk.no() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''no''; END'; CREATE TRIGGER stop BEFORE DELETE ON r1fk.a FOR EACH ROW EXECUTE FUNCTION r1fk.no();`, "trigger stop", true},
		{"trigger_update", n + `CREATE FUNCTION r1fk.no() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''no''; END'; CREATE TRIGGER stop BEFORE UPDATE ON r1fk.a FOR EACH ROW EXECUTE FUNCTION r1fk.no();`, "trigger stop", true},
		{"rule", a + `CREATE RULE keep AS ON DELETE TO r1fk.a DO INSTEAD NOTHING;`, "rule keep", true},
		{"ok_cascade", a + `CREATE TABLE r1fk.b (a uuid NOT NULL REFERENCES r1fk.a(id) ON DELETE CASCADE);`, "", false},
		{"ok_setnull", n + `CREATE INDEX ON r1fk.a (g) WHERE g IS NOT NULL; CREATE UNIQUE INDEX ON r1fk.a (g, id); CREATE TABLE r1fk.b (a uuid NOT NULL REFERENCES r1fk.a(id));`, "", false},
		{"ok_setnull_exclude", n + `ALTER TABLE r1fk.a ADD CONSTRAINT ex EXCLUDE USING btree (g WITH =); INSERT INTO r1fk.a (g) VALUES (NULL);`, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			reset()
			if _, err := pool.Exec(ctx, `CREATE SCHEMA r1fk; `+c.ddl); err != nil {
				t.Fatal(err)
			}
			err := pluginiso.Provision(ctx, pool, g, pw)
			if c.want == "" && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "could block a delete")) {
				t.Fatalf("want %q, got %v", c.want, err)
			}
			// What the check claims, on a real delete (rolled back).
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			gid := newGroup(t, tx)
			if _, err := tx.Exec(ctx, seed, pgx.QueryExecModeExec, gid); err != nil { // no cached types: the tables change per case
				if c.name == "check_not_valid" { // no new row fits; rows that predate the constraint are the problem
					return
				}
				t.Fatal(err)
			}
			_, derr := tx.Exec(ctx, `DELETE FROM core.groups WHERE id = $1`, gid)
			if c.blocks != (derr != nil) {
				t.Fatalf("DELETE FROM core.groups: blocked = %v, want %v (%v)", derr != nil, c.blocks, derr)
			}
		})
	}
}

func newGroup(t *testing.T, tx pgx.Tx) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := tx.QueryRow(context.Background(), `INSERT INTO core.groups (name) VALUES ('r1fk-' || gen_random_uuid()) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestR_1_EmptyApprovalWithholdsEverything (external review #7, 1.1): approved_capabilities = '{}', or an approval that
// omits a list, approves nothing of it in core_api and its views. A2 (expectation changed on purpose): a plugin without
// a core.plugins row no longer gets its provisioned lists either; only the row the core prepares before Init (the
// deploy's approval of the first install) gives them.
func TestR_1_EmptyApprovalWithholdsEverything(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	newUser(t, e.core)
	_, _ = e.core.Exec(ctx, `DELETE FROM core.plugins WHERE id = $1`, pid)
	t.Cleanup(func() { _, _ = e.core.Exec(context.Background(), `DELETE FROM core.plugins WHERE id = $1`, pid) })
	state := func() (users int, event, job error) {
		t.Helper()
		if err := e.deps.DB.QueryRow(ctx, `SELECT count(*)::int FROM core_api.users_public`).Scan(&users); err != nil {
			t.Fatal(err)
		}
		_, event = e.deps.DB.Exec(ctx, `SELECT core_api.publish_event(gen_random_uuid(), $1, '{}')`, pid+".item.created")
		_, job = e.deps.DB.Exec(ctx, `SELECT core_api.enqueue_job(gen_random_uuid(), $1, '{}', now(), NULL, NULL)`, pid+".sync")
		return
	}
	users, event, job := state()
	if users != 0 {
		t.Fatalf("A2: no core.plugins row: users_public returned %d rows", users)
	}
	mustDenied(t, "A2: event without a core.plugins row", event)
	mustDenied(t, "A2: job without a core.plugins row", job)
	prepared(t, e.core, pid)
	if users, event, job := state(); users == 0 || event != nil || job != nil {
		t.Fatalf("prepared first install: %d users, event %v, job %v", users, event, job)
	}
	for _, approved := range []string{`{}`, `{"routes": ["/x"]}`, `{"core_read": null, "events_publish": null, "jobs": null}`, `null`} {
		if _, err := e.core.Exec(ctx, `INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash, approved_capabilities)
			VALUES ($1, true, 'pending_approval', '1.0.0', '', $2::jsonb) ON CONFLICT (id) DO UPDATE SET approved_capabilities = EXCLUDED.approved_capabilities`,
			pid, approved); err != nil {
			t.Fatal(err)
		}
		users, event, job := state()
		if users != 0 {
			t.Errorf("approved %s: users_public returned %d rows", approved, users)
		}
		mustDenied(t, "event with approved "+approved, event)
		mustDenied(t, "job with approved "+approved, job)
	}
}
