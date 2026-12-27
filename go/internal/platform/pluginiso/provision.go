package pluginiso

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	corecatalog "github.com/hieunyit/webkit/contracts/core-api"
	"github.com/hieunyit/webkit/go/module"
)

// Grants is what the migrate job provisions for one plugin (from its compiled manifest and Module declarations).
type Grants struct {
	ID string
	// Resources are extra name prefixes the manifest declares (capabilities.resources): actions/events/jobs may start
	// with "<id>." or "<resource>.". A resource may not be a core prefix (module.IsReservedPluginName).
	Resources []string
	// AuditActions, EventsPublish, Jobs: allowlist entries, exact names or "<prefix>.*".
	AuditActions  []string
	EventsPublish []string
	Jobs          []string
	// AuditFields is the AUD-04 allowlist of every action the plugin declared WithFields (module.AuditAction.Fields);
	// the database enforces it on core_api.audit_append (actions not listed get the unregistered default rules).
	AuditFields map[string][]string
	// CoreRead are the core_api views granted (subset of CoreViews).
	CoreRead []string
	// Notify allows core_api.notify_send (capabilities.notify), at most NotifyPerMinute sends (default 120).
	Notify          bool
	HumanTx         bool
	MachineTx       bool
	NotifyPerMinute int
	// PoolSize is the plugin's max pool size; the role's CONNECTION LIMIT is PoolSize × MaxPods + 2 (migrations, psql).
	PoolSize int
	// MaxPods bounds the replicas that each open a pool (default 10).
	MaxPods int
	// Guards are the role's statement/lock/idle-in-transaction timeouts (Q2, see Guards); zero fields are not set.
	Guards DBGuards
	// PluginRead are "<plugin>.<object>" entries (R1): SELECT on <plugin>_api.<object>, applied by
	// core.plugin_read_apply() while both plugins are enabled and the pair is approved (see ApplyPluginRead).
	PluginRead []string
	// Exports are the objects of <id>_api other plugins may read (R1).
	Exports []string
	// CoreReferences ⊆ {users, groups} (R1): REFERENCES (id) on core.users / core.groups for foreign keys.
	CoreReferences []string
	// External (R1, plugins.provisioning: external): the DBA created the role and ran the role-level grants
	// (ProvisionSQL); the migrate job does not CREATE/ALTER roles or grant on core/core_api, it verifies them.
	External bool
	// AuditMaxPending bounds the plugin's queued audit entries (core_api.audit_append refuses more, 54000); default
	// 10000 (plugins.audit_max_pending, P7 re-review).
	AuditMaxPending int
}

// Beginner starts a transaction (*pgxpool.Pool, *pgx.Conn).
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

func (g Grants) validate() error {
	if err := ValidID(g.ID); err != nil {
		return err
	}
	for _, r := range g.Resources {
		if !idRe.MatchString(r) || module.IsReservedPluginName(r) {
			return fmt.Errorf("pluginiso: plugin %s: resource %q is invalid or reserved by the core", g.ID, r)
		}
	}
	prefixes := append([]string{g.ID}, g.Resources...)
	for _, list := range [][]string{g.AuditActions, g.EventsPublish, g.Jobs} {
		for _, n := range list {
			p, _, ok := strings.Cut(n, ".")
			if !ok || !slices.Contains(prefixes, p) {
				return fmt.Errorf("pluginiso: plugin %s: %q does not start with one of %v", g.ID, n, prefixes)
			}
		}
	}
	for _, v := range g.CoreRead {
		if !slices.Contains(CoreViews, v) {
			return fmt.Errorf("pluginiso: plugin %s: core_read %q is not a core_api view (%v)", g.ID, v, CoreViews)
		}
	}
	for _, r := range g.CoreReferences {
		if r != "users" && r != "groups" {
			return fmt.Errorf("pluginiso: plugin %s: core_references %q must be users or groups", g.ID, r)
		}
	}
	for _, e := range g.PluginRead {
		if t, _, ok := module.PluginReadTarget(e); !ok || t == g.ID {
			return fmt.Errorf("pluginiso: plugin %s: invalid plugin_read %q", g.ID, e)
		}
	}
	return nil
}

func ident(s string) string { return pgx.Identifier{s}.Sanitize() }

func literal(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// Provision creates or updates the login role of g.ID with password, its grants and its core.plugin_grants row, in one
// transaction on db (the migrate connection; it needs CREATEROLE, or superuser). Run it after the plugin's own
// migrations: it also hands every object of schema <id> (except goose_db_version) to the plugin role, so a view or
// SECURITY DEFINER function a plugin migration created runs with the plugin's privileges, never the migrate role's.
// The password is sent as a SCRAM-SHA-256 verifier, so it never appears in the server log.
func Provision(ctx context.Context, db Beginner, g Grants, password string) error {
	if err := g.validate(); err != nil {
		return err
	}
	if len(password) < 16 {
		return fmt.Errorf("pluginiso: plugin %s: DB password must be at least 16 characters (%s)", g.ID, PasswordEnv(g.ID))
	}
	verifier, err := scramVerifier(password)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return provision(ctx, tx, g, verifier) })
}

// ensureRole creates or updates the login role of g.ID (attributes, password, no membership) and makes the migrate
// role (current_user) a member of it. It runs before the plugin's migrations (MigrateAsPlugin) and again in Provision.
func ensureRole(ctx context.Context, tx pgx.Tx, g Grants, verifier string) error {
	role := RoleName(g.ID)
	exec := func(sql string) error {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return fmt.Errorf("pluginiso: provision %s: %w", g.ID, err)
		}
		return nil
	}
	pods := g.MaxPods
	if pods <= 0 {
		pods = 10
	}
	pool := max(g.PoolSize, 1)
	attrs := fmt.Sprintf("LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS CONNECTION LIMIT %d PASSWORD %s",
		pool*pods+2, literal(verifier))

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, role).Scan(&exists); err != nil {
		return err
	}
	var super bool
	var ver int
	var me string
	if err := tx.QueryRow(ctx, `SELECT rolsuper, current_setting('server_version_num')::int, current_user::text FROM pg_roles WHERE rolname = current_user`).Scan(&super, &ver, &me); err != nil {
		return err
	}
	if exists && !super && ver >= 160000 {
		// PG16+: CREATEROLE manages only the roles it holds ADMIN OPTION on (it gets it on the roles it creates). A
		// plugin role created by someone else (a DBA, an earlier migrate role) needs a one-time grant (runbook §2.1b).
		var admin bool
		if err := tx.QueryRow(ctx, `SELECT pg_has_role(current_user, $1, 'MEMBER WITH ADMIN OPTION')`, role).Scan(&admin); err != nil {
			return err
		}
		if !admin {
			return fmt.Errorf("pluginiso: provision %s: role %s exists but the migrate role %s cannot manage it (PostgreSQL 16+: "+
				"CREATEROLE needs ADMIN OPTION on a role it did not create); run once as a superuser: GRANT %s TO %s WITH ADMIN OPTION "+
				"(docs/vi/runbook.md §2.1b)", g.ID, role, me, ident(role), ident(me))
		}
	}
	if exists {
		alter := attrs
		if !super {
			// A non-superuser may not even restate SUPERUSER/REPLICATION/BYPASSRLS/CREATEDB it does not hold (PG16+);
			// verifyIsolation below still refuses a role that has any of them.
			alter = fmt.Sprintf("LOGIN NOCREATEROLE NOINHERIT CONNECTION LIMIT %d PASSWORD %s", pool*pods+2, literal(verifier))
		}
		if err := exec("ALTER ROLE " + ident(role) + " WITH " + alter); err != nil {
			return err
		}
	} else if err := exec("CREATE ROLE " + ident(role) + " WITH " + attrs); err != nil {
		return err
	}
	// The plugin role is a member of no role: SET ROLE / RESET ROLE can reach nothing but itself.
	rows, err := tx.Query(ctx, `SELECT r.rolname FROM pg_auth_members m JOIN pg_roles r ON r.oid = m.roleid
		JOIN pg_roles u ON u.oid = m.member WHERE u.rolname = $1`, role)
	if err != nil {
		return err
	}
	parents, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, p := range parents {
		if err := exec("REVOKE " + ident(p) + " FROM " + ident(role) + " CASCADE"); err != nil {
			return err
		}
	}
	// The migrate role must act as the owner of the plugin's objects for later migrations (ALTER TABLE) and to hand
	// objects over (ALTER ... OWNER TO): it becomes a member of the plugin role (never the reverse).
	if !super {
		grant := "GRANT " + ident(role) + " TO CURRENT_USER"
		if ver >= 160000 {
			grant += " WITH INHERIT TRUE, SET TRUE"
		}
		if err := exec(grant); err != nil {
			return err
		}
	}
	return nil
}

func provision(ctx context.Context, tx pgx.Tx, g Grants, verifier string) error {
	role, schema := RoleName(g.ID), g.ID
	exec := func(sql string) error {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return fmt.Errorf("pluginiso: provision %s: %w", g.ID, err)
		}
		return nil
	}
	if !g.External {
		if err := ensureRole(ctx, tx, g, verifier); err != nil {
			return err
		}
		if err := revokePublicReach(ctx, tx, role); err != nil {
			return err
		}
	} else if err := externalRoleReady(ctx, tx, g); err != nil {
		return err
	}
	var dbname string
	if err := tx.QueryRow(ctx, `SELECT current_database()`).Scan(&dbname); err != nil {
		return err
	}
	if !g.External { // R1: plugins.provisioning external: the DBA ran these (ProvisionSQL); verified below
		for _, st := range g.roleStatements(dbname) {
			if err := exec(st); err != nil {
				return err
			}
		}
	}
	for _, st := range g.schemaStatements() {
		if err := exec(st); err != nil {
			return err
		}
	}
	if err := handOver(ctx, tx, schema, role); err != nil {
		return fmt.Errorf("pluginiso: provision %s: %w", g.ID, err)
	}
	if err := handOver(ctx, tx, schema+"_api", role); err != nil {
		return fmt.Errorf("pluginiso: provision %s: %w", g.ID, err)
	}
	if err := recordPluginRead(ctx, tx, g); err != nil {
		return fmt.Errorf("pluginiso: provision %s: %w", g.ID, err)
	}
	// P7 (review H4): a name prefix (plugin id or declared resource) belongs to one plugin only.
	var clash string
	if err := tx.QueryRow(ctx, `SELECT coalesce(string_agg(plugin_id, ', '), '') FROM core.plugin_grants
		WHERE plugin_id <> $1 AND prefixes && $2`, g.ID, append([]string{g.ID}, g.Resources...)).Scan(&clash); err != nil {
		return err
	}
	if clash != "" {
		return fmt.Errorf("pluginiso: provision %s: its id or capabilities.resources overlap the name prefixes of plugin(s) %s "+
			"(a prefix belongs to one plugin; remove the stale core.plugin_grants row of a removed plugin)", g.ID, clash)
	}
	fields, err := json.Marshal(nonNilFields(g.AuditFields))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO core.plugin_grants (plugin_id, role_name, audit_actions, audit_fields, events_publish, jobs,
			core_read, prefixes, notify, notify_per_minute, human_tx, machine_tx, audit_max_pending, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, now())
		ON CONFLICT (plugin_id) DO UPDATE SET role_name = EXCLUDED.role_name, audit_actions = EXCLUDED.audit_actions,
			audit_fields = EXCLUDED.audit_fields, events_publish = EXCLUDED.events_publish, jobs = EXCLUDED.jobs,
			core_read = EXCLUDED.core_read, prefixes = EXCLUDED.prefixes, notify = EXCLUDED.notify,
			notify_per_minute = EXCLUDED.notify_per_minute, human_tx = EXCLUDED.human_tx, machine_tx = EXCLUDED.machine_tx,
			audit_max_pending = EXCLUDED.audit_max_pending, updated_at = now()`,
		g.ID, role, nonNil(g.AuditActions), fields, nonNil(g.EventsPublish), nonNil(g.Jobs), nonNil(g.CoreRead),
		append([]string{g.ID}, g.Resources...), g.Notify, notifyRate(g.NotifyPerMinute), g.HumanTx, g.MachineTx, auditMaxPending(g.AuditMaxPending)); err != nil {
		return fmt.Errorf("pluginiso: provision %s: plugin_grants: %w", g.ID, err)
	}
	// PR-04: the core_api privileges of the role follow the approval too (both modes, idempotent), then both modes
	// check the same rule: exactly what core.plugin_core_api_allowed gives, nothing for PUBLIC.
	if err := ApplyCoreAPI(ctx, tx, g.ID); err != nil {
		return fmt.Errorf("pluginiso: provision %s: %w", g.ID, err)
	}
	if g.External {
		if err := verifyExternal(ctx, tx, g, dbname); err != nil {
			return err
		}
	}
	if err := verifyCoreAPI(ctx, tx, g); err != nil {
		return err
	}
	if err := verifyCoreDeletes(ctx, tx, g.ID); err != nil { // R-H2
		return err
	}
	return verifyIsolation(ctx, tx, role, g.CoreReferences)
}

// roleStatements are the role-level statements of the provisioning (session settings, database, core and core_api
// grants): the migrate role runs them in managed mode; in external mode ProvisionSQL hands them to the DBA.
func (g Grants) roleStatements(dbname string) []string {
	role := RoleName(g.ID)
	stmts := []string{`ALTER ROLE ` + ident(role) + ` SET search_path = ` + ident(g.ID) + `, core_api`}
	stmts = append(stmts, g.Guards.roleSettings(role)...) // Q2: per-plugin session guards
	stmts = append(stmts,
		"GRANT CONNECT ON DATABASE "+ident(dbname)+" TO "+ident(role),
		// nothing on the core, whatever default privileges or earlier grants said
		"REVOKE ALL ON SCHEMA core FROM "+ident(role),
		"REVOKE ALL ON ALL TABLES IN SCHEMA core FROM "+ident(role),
		"REVOKE ALL ON ALL SEQUENCES IN SCHEMA core FROM "+ident(role),
		"REVOKE ALL ON ALL FUNCTIONS IN SCHEMA core FROM "+ident(role),
		// core_api (PR-04): usage, then nothing but the declared views and the functions whose capability the
		// manifest gives (core.plugin_core_api_apply narrows both to the approval afterwards); nothing for PUBLIC
		"GRANT USAGE ON SCHEMA core_api TO "+ident(role),
		"REVOKE ALL ON ALL TABLES IN SCHEMA core_api FROM PUBLIC, "+ident(role),
		"REVOKE ALL ON ALL FUNCTIONS IN SCHEMA core_api FROM PUBLIC, "+ident(role),
	)
	if fs := g.coreAPIFunctions(); len(fs) > 0 {
		// P7: core_api.audit_append queues (no chain-head lock); core_api.audit_chain_head no longer exists.
		stmts = append(stmts, "GRANT EXECUTE ON FUNCTION "+strings.Join(fs, ", ")+" TO "+ident(role))
	}
	for _, v := range g.CoreRead {
		stmts = append(stmts, "GRANT SELECT ON core_api."+ident(v)+" TO "+ident(role))
	}
	// R1: foreign keys to core.users(id) / core.groups(id), nothing else on core (no USAGE at runtime: the FK check
	// runs with the referenced table owner's rights).
	for _, t := range g.CoreReferences {
		stmts = append(stmts, "GRANT REFERENCES (id) ON core."+ident(t)+" TO "+ident(role))
	}
	return stmts
}

// HasCapability reports whether the manifest gives capability c (a corecatalog.FunctionCapabilities entry) a
// non-empty value: the condition of EXECUTE on a core_api function with grant: capability. "core_read:<view>" (a read
// function, PR-07) is given when core_read lists the view. An unknown capability is never given (a new kind of function
// is closed until it is mapped here and in core.core_api_function_grants).
func (g Grants) HasCapability(c string) bool {
	if v, ok := strings.CutPrefix(c, corecatalog.ReadCapabilityPrefix); ok {
		return slices.Contains(g.CoreRead, v)
	}
	switch c {
	case "audit_actions":
		return len(g.AuditActions) > 0
	case "events_publish":
		return len(g.EventsPublish) > 0
	case "jobs":
		return len(g.Jobs) > 0
	case "notify":
		return g.Notify
	case "human_tx":
		return g.HumanTx
	case "machine_tx":
		return g.MachineTx
	}
	return false
}

// coreAPIFunctions are the core_api functions the manifest gives the role EXECUTE on (grant: capability in
// contracts/core-api/catalog.yaml), as "core_api.<name>(<types>)" in catalog order.
func (g Grants) coreAPIFunctions() []string {
	var out []string
	for _, o := range corecatalog.Default().Functions() {
		if o.Grant == corecatalog.GrantCapability && g.HasCapability(o.Capability) {
			out = append(out, o.SQLSignature())
		}
	}
	return out
}

// schemaStatements create the plugin's schemas (owned by the migrate role) and grant the plugin role USAGE on them
// (never CREATE: no DDL from a pod, SEC-14). <id>_api holds the objects other plugins may read (R1, plugin_read).
func (g Grants) schemaStatements() []string {
	role := ident(RoleName(g.ID))
	var out []string
	for _, sch := range []string{g.ID, g.ID + "_api"} {
		out = append(out, "CREATE SCHEMA IF NOT EXISTS "+ident(sch), "REVOKE ALL ON SCHEMA "+ident(sch)+" FROM PUBLIC",
			"GRANT USAGE ON SCHEMA "+ident(sch)+" TO "+role)
	}
	return out
}

// handOver makes role the owner of every object in schema except goose's version table, and removes PUBLIC grants.
func handOver(ctx context.Context, tx pgx.Tx, schema, role string) error {
	q := `
	SELECT CASE c.relkind WHEN 'v' THEN 'VIEW' WHEN 'm' THEN 'MATERIALIZED VIEW' WHEN 'S' THEN 'SEQUENCE'
	                      WHEN 'f' THEN 'FOREIGN TABLE' WHEN 'c' THEN 'TYPE' ELSE 'TABLE' END,
	       format('%I.%I', n.nspname, c.relname)
	  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	 WHERE n.nspname = $1 AND c.relkind IN ('r','p','v','m','S','f','c') AND c.relname <> 'goose_db_version'
	   AND NOT (c.relkind = 'S' AND EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_class'::regclass
	            AND d.objid = c.oid AND d.deptype IN ('a','i')))           -- owned by a column: follows its table
	   AND NOT (c.relkind = 'S' AND c.relname = 'goose_db_version_id_seq')
	   AND pg_get_userbyid(c.relowner) <> $2
	UNION ALL
	SELECT 'ROUTINE', p.oid::regprocedure::text
	  FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	 WHERE n.nspname = $1 AND pg_get_userbyid(p.proowner) <> $2
	UNION ALL
	SELECT CASE t.typtype WHEN 'd' THEN 'DOMAIN' ELSE 'TYPE' END, format('%I.%I', n.nspname, t.typname)
	  FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
	 WHERE n.nspname = $1 AND t.typtype IN ('e','d','r') AND pg_get_userbyid(t.typowner) <> $2`
	rows, err := tx.Query(ctx, q, schema, role)
	if err != nil {
		return err
	}
	type obj struct{ kind, name string }
	objs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (obj, error) {
		var o obj
		return o, r.Scan(&o.kind, &o.name)
	})
	if err != nil {
		return err
	}
	// ALTER ... OWNER TO needs the new owner to hold CREATE on the schema unless the migrate role is a superuser.
	// The grant lives only inside this transaction: it is revoked before commit, so the plugin role (and a pod)
	// never has CREATE on its schema (SEC-14).
	if len(objs) > 0 {
		if _, err := tx.Exec(ctx, "GRANT CREATE ON SCHEMA "+ident(schema)+" TO "+ident(role)); err != nil {
			return err
		}
	}
	for _, o := range objs {
		if _, err := tx.Exec(ctx, "ALTER "+o.kind+" "+o.name+" OWNER TO "+ident(role)); err != nil {
			return fmt.Errorf("owner of %s %s: %w", o.kind, o.name, err)
		}
	}
	if _, err := tx.Exec(ctx, "REVOKE CREATE ON SCHEMA "+ident(schema)+" FROM "+ident(role)); err != nil {
		return err
	}
	for _, s := range []string{
		"REVOKE ALL ON ALL TABLES IN SCHEMA " + ident(schema) + " FROM PUBLIC",
		"REVOKE ALL ON ALL SEQUENCES IN SCHEMA " + ident(schema) + " FROM PUBLIC",
		"REVOKE ALL ON ALL FUNCTIONS IN SCHEMA " + ident(schema) + " FROM PUBLIC",
		"REVOKE ALL ON " + ident(schema) + ".goose_db_version FROM " + ident(role),
	} {
		if strings.Contains(s, "goose_db_version") {
			var has bool
			if err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, schema+".goose_db_version").Scan(&has); err != nil || !has {
				continue
			}
		}
		if _, err := tx.Exec(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

// verifyIsolation fails the provisioning when the role could still reach the core (a PUBLIC grant, a membership).
func verifyIsolation(ctx context.Context, tx pgx.Tx, role string, refs []string) error {
	var bad string
	err := tx.QueryRow(ctx, `
	SELECT coalesce(string_agg(x, ', '), '') FROM (
	  SELECT 'role attributes' AS x FROM pg_roles WHERE rolname = $1
	     AND (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls OR rolinherit)
	  UNION ALL SELECT 'member of ' || r.rolname FROM pg_auth_members m JOIN pg_roles r ON r.oid = m.roleid
	     JOIN pg_roles u ON u.oid = m.member WHERE u.rolname = $1
	  UNION ALL SELECT 'usage on schema core' WHERE has_schema_privilege($1, 'core', 'USAGE')
	  UNION ALL SELECT 'privilege on core.' || c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	     WHERE n.nspname = 'core' AND c.relkind IN ('r','p','v','m')
	       AND has_table_privilege($1, c.oid, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
	  -- R1: column privileges: only REFERENCES on core.users(id) / core.groups(id) when declared (core_references)
	  UNION ALL SELECT 'column privilege on core.' || c.relname || '.' || a.attname || ' (' || x.privilege_type || ')'
	     FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace,
	          LATERAL aclexplode(a.attacl) x
	    WHERE n.nspname = 'core' AND a.attacl IS NOT NULL AND x.grantee = (SELECT oid FROM pg_roles WHERE rolname = $1)
	      AND NOT (x.privilege_type = 'REFERENCES' AND a.attname = 'id' AND c.relname = ANY($2::text[]))
	) s`, role, nonNil(refs)).Scan(&bad)
	if err != nil {
		return err
	}
	if bad != "" {
		return fmt.Errorf("pluginiso: role %s is not isolated: %s", role, bad)
	}
	return nil
}

func auditMaxPending(n int) int {
	if n <= 0 {
		return 10000
	}
	return n
}

func notifyRate(n int) int {
	if n <= 0 {
		return 120
	}
	return n
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilFields(m map[string][]string) map[string][]string {
	out := make(map[string][]string, len(m))
	for k, v := range m {
		out[k] = nonNil(v)
	}
	return out
}

// scramVerifier returns the SCRAM-SHA-256 verifier Postgres stores for password (RFC 5802/7677; ASCII passwords need no
// SASLprep). Sending the verifier instead of the password keeps the plaintext out of the server log.
func scramVerifier(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	for _, c := range password {
		if c > 0x7e || c < 0x20 {
			return "", errors.New("pluginiso: DB password must be printable ASCII")
		}
	}
	const iter = 4096
	salted, err := pbkdf2.Key(sha256.New, password, salt, iter, sha256.Size)
	if err != nil {
		return "", err
	}
	mac := func(key []byte, msg string) []byte {
		m := hmac.New(sha256.New, key)
		m.Write([]byte(msg))
		return m.Sum(nil)
	}
	stored := sha256.Sum256(mac(salted, "Client Key"))
	server := mac(salted, "Server Key")
	b64 := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", iter, b64(salt), b64(stored[:]), b64(server)), nil
}

// publicFuncs are pg_catalog functions EXECUTE-able by PUBLIC that a plugin has no business calling (P7, review H2 and
// Low): advisory locks (a plugin could block a core section or a migration) and large-object creation (unbounded
// storage outside its schema). Postgres cannot revoke them from one role while PUBLIC holds them: revokePublicReach
// revokes them from PUBLIC and grants them back to the core roles, which needs a superuser migrate role. Otherwise the
// watchdog (advisory locks) and the runbook (§2.1c) cover them.
var publicFuncs = []string{
	"pg_advisory_lock(bigint)", "pg_advisory_lock(integer, integer)", "pg_advisory_lock_shared(bigint)",
	"pg_advisory_lock_shared(integer, integer)", "pg_try_advisory_lock(bigint)", "pg_try_advisory_lock(integer, integer)",
	"pg_try_advisory_lock_shared(bigint)", "pg_try_advisory_lock_shared(integer, integer)",
	"pg_advisory_xact_lock(bigint)", "pg_advisory_xact_lock(integer, integer)", "pg_advisory_xact_lock_shared(bigint)",
	"pg_advisory_xact_lock_shared(integer, integer)", "pg_try_advisory_xact_lock(bigint)",
	"pg_try_advisory_xact_lock(integer, integer)", "pg_try_advisory_xact_lock_shared(bigint)",
	"pg_try_advisory_xact_lock_shared(integer, integer)",
	"lo_create(oid)", "lo_creat(integer)", "lo_from_bytea(oid, bytea)",
}

// revokePublicReach removes what PUBLIC grants by default and a plugin role does not need (P7): TEMPORARY on the
// database (when the migrate role owns it or is a superuser), and, with a superuser migrate role, the advisory-lock
// and large-object functions above. The core roles (webkit_app, webkit_privacy, the migrate role) get them back.
func revokePublicReach(ctx context.Context, tx pgx.Tx, role string) error {
	var super, owner bool
	var dbname string
	if err := tx.QueryRow(ctx, `SELECT r.rolsuper, pg_get_userbyid(d.datdba) = current_user, d.datname
		FROM pg_roles r, pg_database d WHERE r.rolname = current_user AND d.datname = current_database()`).Scan(&super, &owner, &dbname); err != nil {
		return err
	}
	var core []string
	rows, err := tx.Query(ctx, `SELECT quote_ident(rolname) FROM pg_roles WHERE rolname IN ('webkit_app', 'webkit_privacy')
		UNION SELECT quote_ident(current_user::text)`)
	if err != nil {
		return err
	}
	core, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	to := strings.Join(core, ", ")
	var stmts []string
	if super || owner {
		stmts = append(stmts, "REVOKE TEMPORARY ON DATABASE "+ident(dbname)+" FROM PUBLIC",
			"GRANT TEMPORARY ON DATABASE "+ident(dbname)+" TO "+to,
			"REVOKE TEMPORARY ON DATABASE "+ident(dbname)+" FROM "+ident(role))
	}
	if super {
		fs := "FUNCTION " + strings.Join(publicFuncs, ", ")
		stmts = append(stmts, "REVOKE EXECUTE ON "+fs+" FROM PUBLIC", "GRANT EXECUTE ON "+fs+" TO "+to)
	}
	for _, s := range stmts {
		if _, err := tx.Exec(ctx, s); err != nil {
			return fmt.Errorf("pluginiso: revoke PUBLIC defaults: %w", err)
		}
	}
	return nil
}
