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
//   - functions by full signature (PR-15E, migration 202612281400_core_api_function_signatures.sql): a function is
//     granted only when its pg_proc row is the one a signature of core.core_api_function_grants resolves to (schema,
//     name, argument types), never by name. An overload of a declared name that is not declared itself is never
//     granted, and the verification fails on it (core.core_api_unexpected_functions).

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
// lacks one of those, when a view or function its grants require no longer exists (G1), when PUBLIC holds a privilege there, or when core_api has an undeclared overload of a declared
// function (PR-15E). Privileges inherited from another role need a membership,
// which verifyIsolation refuses.
func verifyCoreAPI(ctx context.Context, tx pgx.Tx, g Grants) error {
	role := RoleName(g.ID)
	rows, err := tx.Query(ctx, `
	WITH want AS (SELECT unnest(core.plugin_core_api_allowed($1)) AS name),
	     rel AS (SELECT c.oid, c.relname::text AS name, c.relkind FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	              WHERE n.nspname = 'core_api' AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')),
	     fn AS (SELECT p.oid, p.oid IN (SELECT m.fn::oid FROM core.core_api_function_grants() m
	                                     WHERE m.fn IS NOT NULL AND m.signature IN (SELECT name FROM want)) AS wanted
	              FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'core_api')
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
	   WHERE fn.wanted AND NOT has_function_privilege($2, fn.oid, 'EXECUTE')
	  UNION ALL
	  SELECT 'extra function', fn.oid::regprocedure::text FROM fn
	   WHERE NOT fn.wanted AND has_function_privilege($2, fn.oid, 'EXECUTE')
	  UNION ALL
	  SELECT 'public function', fn.oid::regprocedure::text FROM fn WHERE has_function_privilege('public', fn.oid, 'EXECUTE')
	  UNION ALL
	  SELECT 'undeclared overload', u.fn::text FROM core.core_api_unexpected_functions() u WHERE u.overload
	  UNION ALL
	  -- G1: an object the grants require that no longer exists lists nothing in core.plugin_core_api_allowed, so none of
	  -- the checks above sees it
	  SELECT 'dropped view', quote_ident(v) FROM core.plugin_grants pg, unnest(pg.core_read) v
	   WHERE pg.plugin_id = $1 AND NOT EXISTS (SELECT 1 FROM rel WHERE rel.relkind = 'v' AND rel.name = v)
	  UNION ALL
	  SELECT 'dropped function', m.signature FROM core.core_api_function_grants() m, core.plugin_grants pg
	   WHERE pg.plugin_id = $1 AND m.fn IS NULL AND m.capability = ANY (
	         ARRAY(SELECT 'core_read:' || v FROM unnest(pg.core_read) v)
	         || CASE WHEN cardinality(pg.audit_actions) > 0 THEN ARRAY['audit_actions'] ELSE '{}'::text[] END
	         || CASE WHEN cardinality(pg.events_publish) > 0 THEN ARRAY['events_publish'] ELSE '{}'::text[] END
	         || CASE WHEN cardinality(pg.jobs) > 0 THEN ARRAY['jobs'] ELSE '{}'::text[] END
	         || CASE WHEN pg.notify THEN ARRAY['notify'] ELSE '{}'::text[] END)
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
		case "undeclared overload":
			fix = "DROP FUNCTION " + p.obj + ", or declare its signature in core.core_api_function_grants and contracts/core-api/catalog.yaml"
		case "dropped view", "dropped function":
			fix = "restore the core_api object (re-run the core migrations), then re-provision the plugin"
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
		"(a grant by another grantor, PUBLIC, or an undeclared overload): %s", g.ID, role, strings.Join(msgs, "; "))
}
