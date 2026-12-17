package pluginiso

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// core_api privileges per capability (plan v2 PR-04; migration 202612261000_core_api_grants.sql):
//
//   - provisioning (both modes, Grants.roleStatements): REVOKE everything in core_api from the role and from PUBLIC,
//     GRANT SELECT on the declared views and EXECUTE on the functions whose capability the manifest gives
//     (contracts/core-api/catalog.yaml, grant: capability). Managed mode runs it; external mode hands it to the DBA.
//   - approval: core.plugin_core_api_apply() narrows those privileges to the approved capabilities and gives them back
//     on approval, never beyond core.plugin_grants (what the migrate job provisioned from the manifest). The migrate
//     job runs it for each provisioned plugin; the core runs it with core.plugin_read_apply() at startup and after every
//     state or approval change (plugins.Manager), so a narrowed approval takes the privilege away at once.
//   - verification (both modes, verifyCoreAPI): the role holds exactly core.plugin_core_api_allowed(<id>) in core_api
//     and PUBLIC holds nothing there; otherwise the provisioning fails with the statements that fix it.

// ApplyCoreAPI runs core.plugin_core_api_apply for plugin id ("" = every plugin role, including a webkit_plugin_*
// role whose core.plugin_grants row is gone, which loses everything). Idempotent; safe to re-run.
func ApplyCoreAPI(ctx context.Context, q Querier, id string) error {
	var n int
	var arg any
	if id != "" {
		arg = id
	}
	if err := q.QueryRow(ctx, `SELECT core.plugin_core_api_apply($1::text)`, arg).Scan(&n); err != nil {
		return fmt.Errorf("pluginiso: core_api apply: %w", err)
	}
	return nil
}

// verifyCoreAPI fails when role RoleName(g.ID) holds anything in schema core_api beyond what
// core.plugin_core_api_allowed gives it (SELECT on approved views, EXECUTE on functions of approved capabilities),
// lacks one of those, or when PUBLIC holds a privilege there. Privileges inherited from another role need a membership,
// which verifyIsolation refuses.
func verifyCoreAPI(ctx context.Context, tx pgx.Tx, g Grants) error {
	role := RoleName(g.ID)
	rows, err := tx.Query(ctx, `
	WITH want AS (SELECT unnest(core.plugin_core_api_allowed($1)) AS name),
	     rel AS (SELECT c.oid, c.relname::text AS name, c.relkind FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	              WHERE n.nspname = 'core_api' AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')),
	     fn AS (SELECT p.oid, p.proname::text AS name FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	             WHERE n.nspname = 'core_api')
	SELECT * FROM (
	  SELECT 'missing view' AS what, quote_ident(rel.name) AS obj FROM rel
	   WHERE rel.relkind = 'v' AND rel.name IN (SELECT name FROM want) AND NOT has_table_privilege($2, rel.oid, 'SELECT')
	  UNION ALL
	  SELECT 'extra relation', quote_ident(rel.name) FROM rel
	   WHERE (has_table_privilege($2, rel.oid, 'INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
	          OR (has_table_privilege($2, rel.oid, 'SELECT') AND NOT (rel.relkind = 'v' AND rel.name IN (SELECT name FROM want)))
	          OR EXISTS (SELECT 1 FROM pg_attribute a, aclexplode(a.attacl) x
	                      WHERE a.attrelid = rel.oid AND a.attacl IS NOT NULL
	                        AND x.grantee = (SELECT oid FROM pg_roles WHERE rolname = $2)
	                        AND NOT (x.privilege_type = 'SELECT' AND rel.relkind = 'v' AND rel.name IN (SELECT name FROM want))))
	  UNION ALL
	  SELECT 'public relation', quote_ident(rel.name) FROM rel
	   WHERE has_table_privilege('public', rel.oid, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
	      OR EXISTS (SELECT 1 FROM pg_attribute a, aclexplode(a.attacl) x WHERE a.attrelid = rel.oid AND a.attacl IS NOT NULL AND x.grantee = 0)
	  UNION ALL
	  SELECT 'missing function', fn.oid::regprocedure::text FROM fn
	   WHERE fn.name IN (SELECT name FROM want) AND NOT has_function_privilege($2, fn.oid, 'EXECUTE')
	  UNION ALL
	  SELECT 'extra function', fn.oid::regprocedure::text FROM fn
	   WHERE fn.name NOT IN (SELECT name FROM want) AND has_function_privilege($2, fn.oid, 'EXECUTE')
	  UNION ALL
	  SELECT 'public function', fn.oid::regprocedure::text FROM fn WHERE has_function_privilege('public', fn.oid, 'EXECUTE')
	) s ORDER BY 1, 2`, g.ID, role)
	if err != nil {
		return err
	}
	type problem struct{ what, obj string }
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (problem, error) {
		var p problem
		return p, r.Scan(&p.what, &p.obj)
	})
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return nil
	}
	var msgs []string
	for _, p := range found {
		var fix string
		switch p.what {
		case "missing view":
			fix = "GRANT SELECT ON core_api." + p.obj + " TO " + ident(role)
		case "extra relation":
			fix = "REVOKE ALL ON core_api." + p.obj + " FROM " + ident(role)
		case "public relation":
			fix = "REVOKE ALL ON core_api." + p.obj + " FROM PUBLIC"
		case "missing function":
			fix = "GRANT EXECUTE ON FUNCTION " + p.obj + " TO " + ident(role)
		case "extra function":
			fix = "REVOKE ALL ON FUNCTION " + p.obj + " FROM " + ident(role)
		default:
			fix = "REVOKE ALL ON FUNCTION " + p.obj + " FROM PUBLIC"
		}
		msgs = append(msgs, p.what+" "+p.obj+" (fix: "+fix+")")
	}
	return fmt.Errorf("pluginiso: plugin %s: role %s does not hold exactly the core_api privileges of its approved manifest "+
		"(a grant by another grantor, or PUBLIC): %s", g.ID, role, strings.Join(msgs, "; "))
}
