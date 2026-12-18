-- +goose Up
-- core_api EXECUTE by full function signature (plan v2 PR-15E, review §5.1; docs/DECISIONS.md "v2 PR-15E").
--
-- Before: core.core_api_function_capability mapped a function NAME to its capability, and core.plugin_core_api_allowed
-- / core.plugin_core_api_apply matched pg_proc.proname against it. An overload added later in core_api (another
-- argument list, maybe other data semantics: users_search(text, integer) next to users_search(text, uuid, integer))
-- would have inherited the EXECUTE of the name it shares, without a catalog entry or a review.
--
-- Now every core_api function a plugin role may execute is declared by its full signature, schema-qualified, with its
-- argument types (core.core_api_function_grants, the spelling of contracts/core-api/catalog.yaml SQLSignature), and
-- resolved to one pg_proc row (to_regprocedure, search_path pg_catalog). Grants, revokes and checks compare that oid:
--   * a function of core_api that no entry resolves to (an overload, a new name) is never granted to a plugin role and
--     loses any EXECUTE a plugin role or PUBLIC holds at the next core.plugin_core_api_apply;
--   * a function of the same name in another schema is never looked at (only schema core_api, and the entry names it);
--   * an overload of a declared name is reported by core.core_api_unexpected_functions(): the migrate job's
--     verification fails on it (pluginiso.verifyCoreAPI), apply raises a WARNING (it does not raise an error: the
--     revokes above have to commit), and the catalog contract test fails;
--   * core.plugin_core_api_allowed lists the views by name and the functions by their declared signature.
-- Capabilities are unchanged (same entries as 202612271100, one function per name today), so every plugin role keeps
-- exactly the privileges it holds: no approval lost, nothing widened (TestPR15E_UpgradeKeepsPrivileges dumps the
-- privileges before and after this migration).
--
-- A7 (DB side): the capability of a function is a manifest capability, never the existence of an SQL object. The two
-- range functions keep 'core_read:stats_audit_daily' / 'core_read:stats_logins_daily' (the approved core_read entry,
-- the source of the logical capabilities reporting.audit.aggregate / reporting.logins.aggregate in the catalog), so
-- their EXECUTE does not depend on the views existing. No view is dropped here.
--
-- The name-keyed core.core_api_function_capability(text) is dropped (the Down section restores it).

-- +goose StatementBegin
-- The core_api functions a plugin role may be granted EXECUTE on: declared signature, the pg_proc row it resolves to
-- (NULL: not created yet, grants nothing) and the manifest capability it needs. Keep in step with
-- contracts/core-api/catalog.yaml (TestCoreAPICatalogGrantsMatchSQL compares signature and capability).
CREATE FUNCTION core.core_api_function_grants() RETURNS TABLE (signature text, fn regprocedure, capability text)
LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT m.signature, to_regprocedure(m.signature), m.capability FROM (VALUES
    ('core_api.publish_event(uuid, text, jsonb)', 'events_publish'),
    ('core_api.enqueue_job(uuid, text, jsonb, timestamptz, text, uuid)', 'jobs'),
    ('core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text, jsonb, text, '
       'uuid, text, bytea, text, text, text, text, boolean, bytea)', 'audit_actions'),
    ('core_api.notify_send(uuid, text, jsonb, jsonb, text, jsonb)', 'notify'),
    ('core_api.users_search(text, text, uuid, integer)', 'core_read:users_directory'),
    ('core_api.users_page(text, uuid, integer)', 'core_read:users_directory'),
    ('core_api.groups_search(text, text, uuid, integer)', 'core_read:groups_public'),
    ('core_api.groups_page(text, uuid, integer)', 'core_read:groups_public'),
    ('core_api.group_members_page(uuid, uuid, integer)', 'core_read:group_members_public'),
    ('core_api.user_groups_page(uuid, uuid, integer)', 'core_read:group_members_public'),
    ('core_api.group_has_member(uuid, uuid)', 'core_read:group_members_public'),
    ('core_api.stats_audit_range(date, date)', 'core_read:stats_audit_daily'),
    ('core_api.stats_logins_range(date, date)', 'core_read:stats_logins_daily')
  ) m(signature, capability)
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_function_grants() FROM PUBLIC;

-- +goose StatementBegin
-- The functions of schema core_api that no entry of core.core_api_function_grants resolves to; overload: another
-- function of core_api has the same name and is declared (an overload never declared on its own).
CREATE FUNCTION core.core_api_unexpected_functions() RETURNS TABLE (fn regprocedure, overload boolean)
LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT p.oid::regprocedure,
         EXISTS (SELECT 1 FROM core.core_api_function_grants() m JOIN pg_proc q ON q.oid = m.fn WHERE q.proname = p.proname)
    FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
   WHERE n.nspname = 'core_api'
     AND p.oid NOT IN (SELECT m.fn::oid FROM core.core_api_function_grants() m WHERE m.fn IS NOT NULL)
   ORDER BY 1
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_unexpected_functions() FROM PUBLIC;

-- +goose StatementBegin
-- As 202612281000_plugin_bootstrap_approval.sql (A2: no core.plugins row approves nothing), except the functions are
-- the declared signatures whose capability is given (not every pg_proc row of a matching name).
CREATE OR REPLACE FUNCTION core.plugin_core_api_allowed(p_plugin text) RETURNS text[]
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb; caps text[] := '{}'; reads text[];
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE plugin_id = p_plugin;
  IF NOT FOUND THEN
    RETURN '{}';
  END IF;
  reads := g.core_read;
  SELECT p.approved_capabilities INTO a FROM core.plugins p WHERE p.id = p_plugin;
  a := coalesce(a, '{}'::jsonb); -- A2: no core.plugins row approves nothing
  g.audit_actions  := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
  g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
  g.jobs           := core.plugin_approved_list(g.jobs, a -> 'jobs');
  g.notify         := g.notify AND coalesce(a -> 'notify' = 'true'::jsonb, false);
  reads            := core.plugin_approved_list(g.core_read, a -> 'core_read');
  -- g.core_read is not narrowed: the approval of a view is the row gate of core.plugin_may_read
  IF cardinality(g.audit_actions) > 0 THEN caps := caps || 'audit_actions'::text; END IF;
  IF cardinality(g.events_publish) > 0 THEN caps := caps || 'events_publish'::text; END IF;
  IF cardinality(g.jobs) > 0 THEN caps := caps || 'jobs'::text; END IF;
  IF g.notify THEN caps := caps || 'notify'::text; END IF;
  caps := caps || ARRAY(SELECT 'core_read:' || v FROM unnest(coalesce(reads, '{}')) v);
  RETURN ARRAY(
    SELECT c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
     WHERE n.nspname = 'core_api' AND c.relkind = 'v' AND c.relname::text = ANY (g.core_read)
    UNION
    SELECT m.signature FROM core.core_api_function_grants() m WHERE m.fn IS NOT NULL AND m.capability = ANY (caps)
    ORDER BY 1);
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_core_api_allowed(text) FROM PUBLIC;

-- +goose StatementBegin
-- As 202612261000_core_api_grants.sql, except a function is granted when its oid is the one a signature of
-- core.plugin_core_api_allowed resolves to; every other core_api function (an overload, an undeclared name) is revoked
-- from the role. Unexpected overloads raise a WARNING after the revokes.
CREATE OR REPLACE FUNCTION core.plugin_core_api_apply(p_plugin text DEFAULT NULL) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE r record; o record; want text[]; fns oid[]; n integer := 0; roid oid; bad text;
BEGIN
  PERFORM 1 FROM core.locks WHERE name = 'plugins.core_api_apply' FOR UPDATE; -- GRANTs on one object do not run concurrently
  FOR o IN SELECT c.oid, c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
            WHERE n.nspname = 'core_api' AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
              AND (has_table_privilege('public', c.oid, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
                   OR EXISTS (SELECT 1 FROM pg_attribute a, aclexplode(a.attacl) x
                               WHERE a.attrelid = c.oid AND a.attacl IS NOT NULL AND x.grantee = 0))
  LOOP
    EXECUTE format('REVOKE ALL ON core_api.%I FROM PUBLIC', o.relname);
    n := n + 1;
  END LOOP;
  FOR o IN SELECT p.oid FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
            WHERE n.nspname = 'core_api' AND has_function_privilege('public', p.oid, 'EXECUTE')
  LOOP
    EXECUTE format('REVOKE ALL ON FUNCTION %s FROM PUBLIC', o.oid::regprocedure);
    n := n + 1;
  END LOOP;

  FOR r IN
    SELECT g.plugin_id, g.role_name AS role FROM core.plugin_grants g
     WHERE (p_plugin IS NULL OR g.plugin_id = p_plugin) AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname = g.role_name)
    UNION ALL
    SELECT NULL, x.rolname::text FROM pg_roles x
     WHERE p_plugin IS NULL AND x.rolname LIKE 'webkit\_plugin\_%'
       AND NOT EXISTS (SELECT 1 FROM core.plugin_grants g WHERE g.role_name = x.rolname::text)
    ORDER BY 2
  LOOP
    want := CASE WHEN r.plugin_id IS NULL THEN '{}'::text[] ELSE core.plugin_core_api_allowed(r.plugin_id) END;
    fns := ARRAY(SELECT m.fn::oid FROM core.core_api_function_grants() m WHERE m.fn IS NOT NULL AND m.signature = ANY (want));
    SELECT oid INTO roid FROM pg_roles WHERE rolname = r.role;
    FOR o IN SELECT c.oid, c.relname::text AS name, c.relkind FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
              WHERE n.nspname = 'core_api' AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f') ORDER BY 2
    LOOP
      IF o.relkind = 'v' AND o.name = ANY (want) THEN
        IF has_table_privilege(roid, o.oid, 'INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
           OR EXISTS (SELECT 1 FROM pg_attribute a, aclexplode(a.attacl) x
                       WHERE a.attrelid = o.oid AND a.attacl IS NOT NULL AND x.grantee = roid AND x.privilege_type <> 'SELECT') THEN
          EXECUTE format('REVOKE ALL ON core_api.%I FROM %I', o.name, r.role);
          n := n + 1;
        END IF;
        IF NOT has_table_privilege(roid, o.oid, 'SELECT') THEN
          EXECUTE format('GRANT SELECT ON core_api.%I TO %I', o.name, r.role);
          n := n + 1;
        END IF;
      ELSIF has_table_privilege(roid, o.oid, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
            OR EXISTS (SELECT 1 FROM pg_attribute a, aclexplode(a.attacl) x
                        WHERE a.attrelid = o.oid AND a.attacl IS NOT NULL AND x.grantee = roid) THEN
        EXECUTE format('REVOKE ALL ON core_api.%I FROM %I', o.name, r.role);
        n := n + 1;
      END IF;
    END LOOP;
    FOR o IN SELECT p.oid FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
              WHERE n.nspname = 'core_api' ORDER BY p.oid::regprocedure::text
    LOOP
      IF o.oid = ANY (fns) THEN
        IF NOT has_function_privilege(roid, o.oid, 'EXECUTE') THEN
          EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO %I', o.oid::regprocedure, r.role);
          n := n + 1;
        END IF;
      ELSIF has_function_privilege(roid, o.oid, 'EXECUTE') THEN
        EXECUTE format('REVOKE ALL ON FUNCTION %s FROM %I', o.oid::regprocedure, r.role);
        n := n + 1;
      END IF;
    END LOOP;
  END LOOP;

  SELECT string_agg(u.fn::text, ', ') INTO bad FROM core.core_api_unexpected_functions() u WHERE u.overload;
  IF bad IS NOT NULL THEN
    RAISE WARNING 'core_api: undeclared overload(s) %: never granted to a plugin role', bad
      USING HINT = 'Declare the signature in core.core_api_function_grants and contracts/core-api/catalog.yaml, or drop it.';
  END IF;
  RETURN n;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_core_api_apply(text) FROM PUBLIC;

DROP FUNCTION core.core_api_function_capability(text);

-- Existing installations: the same privileges (one function per declared name); an undeclared core_api function a
-- plugin role or PUBLIC could execute loses it now.
SELECT core.plugin_core_api_apply();

-- +goose Down
-- The name-keyed mapping of 202612271100 and the bodies of 202612281000 (plugin_core_api_allowed) and 202612261000
-- (plugin_core_api_apply) come back; privileges stay as reconciled.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.core_api_function_capability(p_name text) RETURNS text
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE p_name WHEN 'publish_event'      THEN 'events_publish'
                     WHEN 'enqueue_job'        THEN 'jobs'
                     WHEN 'audit_append'       THEN 'audit_actions'
                     WHEN 'notify_send'        THEN 'notify'
                     WHEN 'users_search'       THEN 'core_read:users_directory'
                     WHEN 'users_page'         THEN 'core_read:users_directory'
                     WHEN 'groups_search'      THEN 'core_read:groups_public'
                     WHEN 'groups_page'        THEN 'core_read:groups_public'
                     WHEN 'group_members_page' THEN 'core_read:group_members_public'
                     WHEN 'user_groups_page'   THEN 'core_read:group_members_public'
                     WHEN 'group_has_member'   THEN 'core_read:group_members_public'
                     WHEN 'stats_audit_range'  THEN 'core_read:stats_audit_daily'
                     WHEN 'stats_logins_range' THEN 'core_read:stats_logins_daily' END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_function_capability(text) FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_core_api_allowed(p_plugin text) RETURNS text[]
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb; caps text[] := '{}'; reads text[];
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE plugin_id = p_plugin;
  IF NOT FOUND THEN
    RETURN '{}';
  END IF;
  reads := g.core_read;
  SELECT p.approved_capabilities INTO a FROM core.plugins p WHERE p.id = p_plugin;
  a := coalesce(a, '{}'::jsonb); -- A2: no core.plugins row approves nothing
  g.audit_actions  := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
  g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
  g.jobs           := core.plugin_approved_list(g.jobs, a -> 'jobs');
  g.notify         := g.notify AND coalesce(a -> 'notify' = 'true'::jsonb, false);
  reads            := core.plugin_approved_list(g.core_read, a -> 'core_read');
  -- g.core_read is not narrowed: the approval of a view is the row gate of core.plugin_may_read
  IF cardinality(g.audit_actions) > 0 THEN caps := caps || 'audit_actions'::text; END IF;
  IF cardinality(g.events_publish) > 0 THEN caps := caps || 'events_publish'::text; END IF;
  IF cardinality(g.jobs) > 0 THEN caps := caps || 'jobs'::text; END IF;
  IF g.notify THEN caps := caps || 'notify'::text; END IF;
  caps := caps || ARRAY(SELECT 'core_read:' || v FROM unnest(coalesce(reads, '{}')) v);
  RETURN ARRAY(
    SELECT c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
     WHERE n.nspname = 'core_api' AND c.relkind = 'v' AND c.relname::text = ANY (g.core_read)
    UNION
    SELECT p.proname::text FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
     WHERE n.nspname = 'core_api' AND core.core_api_function_capability(p.proname::text) = ANY (caps)
    ORDER BY 1);
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_core_api_allowed(text) FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_core_api_apply(p_plugin text DEFAULT NULL) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE r record; o record; want text[]; n integer := 0; roid oid;
BEGIN
  PERFORM 1 FROM core.locks WHERE name = 'plugins.core_api_apply' FOR UPDATE; -- GRANTs on one object do not run concurrently
  FOR o IN SELECT c.oid, c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
            WHERE n.nspname = 'core_api' AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
              AND (has_table_privilege('public', c.oid, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
                   OR EXISTS (SELECT 1 FROM pg_attribute a, aclexplode(a.attacl) x
                               WHERE a.attrelid = c.oid AND a.attacl IS NOT NULL AND x.grantee = 0))
  LOOP
    EXECUTE format('REVOKE ALL ON core_api.%I FROM PUBLIC', o.relname);
    n := n + 1;
  END LOOP;
  FOR o IN SELECT p.oid FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
            WHERE n.nspname = 'core_api' AND has_function_privilege('public', p.oid, 'EXECUTE')
  LOOP
    EXECUTE format('REVOKE ALL ON FUNCTION %s FROM PUBLIC', o.oid::regprocedure);
    n := n + 1;
  END LOOP;

  FOR r IN
    SELECT g.plugin_id, g.role_name AS role FROM core.plugin_grants g
     WHERE (p_plugin IS NULL OR g.plugin_id = p_plugin) AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname = g.role_name)
    UNION ALL
    SELECT NULL, x.rolname::text FROM pg_roles x
     WHERE p_plugin IS NULL AND x.rolname LIKE 'webkit\_plugin\_%'
       AND NOT EXISTS (SELECT 1 FROM core.plugin_grants g WHERE g.role_name = x.rolname::text)
    ORDER BY 2
  LOOP
    want := CASE WHEN r.plugin_id IS NULL THEN '{}'::text[] ELSE core.plugin_core_api_allowed(r.plugin_id) END;
    SELECT oid INTO roid FROM pg_roles WHERE rolname = r.role;
    FOR o IN SELECT c.oid, c.relname::text AS name, c.relkind FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
              WHERE n.nspname = 'core_api' AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f') ORDER BY 2
    LOOP
      IF o.relkind = 'v' AND o.name = ANY (want) THEN
        IF has_table_privilege(roid, o.oid, 'INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
           OR EXISTS (SELECT 1 FROM pg_attribute a, aclexplode(a.attacl) x
                       WHERE a.attrelid = o.oid AND a.attacl IS NOT NULL AND x.grantee = roid AND x.privilege_type <> 'SELECT') THEN
          EXECUTE format('REVOKE ALL ON core_api.%I FROM %I', o.name, r.role);
          n := n + 1;
        END IF;
        IF NOT has_table_privilege(roid, o.oid, 'SELECT') THEN
          EXECUTE format('GRANT SELECT ON core_api.%I TO %I', o.name, r.role);
          n := n + 1;
        END IF;
      ELSIF has_table_privilege(roid, o.oid, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
            OR EXISTS (SELECT 1 FROM pg_attribute a, aclexplode(a.attacl) x
                        WHERE a.attrelid = o.oid AND a.attacl IS NOT NULL AND x.grantee = roid) THEN
        EXECUTE format('REVOKE ALL ON core_api.%I FROM %I', o.name, r.role);
        n := n + 1;
      END IF;
    END LOOP;
    FOR o IN SELECT p.oid, p.proname::text AS name FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
              WHERE n.nspname = 'core_api' ORDER BY 2
    LOOP
      IF o.name = ANY (want) THEN
        IF NOT has_function_privilege(roid, o.oid, 'EXECUTE') THEN
          EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO %I', o.oid::regprocedure, r.role);
          n := n + 1;
        END IF;
      ELSIF has_function_privilege(roid, o.oid, 'EXECUTE') THEN
        EXECUTE format('REVOKE ALL ON FUNCTION %s FROM %I', o.oid::regprocedure, r.role);
        n := n + 1;
      END IF;
    END LOOP;
  END LOOP;
  RETURN n;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_core_api_apply(text) FROM PUBLIC;

DROP FUNCTION IF EXISTS core.core_api_unexpected_functions();
DROP FUNCTION IF EXISTS core.core_api_function_grants();
