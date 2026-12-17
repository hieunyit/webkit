-- +goose Up
-- core_api privileges per capability (plan v2 PR-04, gaps G1, G2, G3, G12, G16, G17; contracts/core-api/catalog.yaml).
--
-- Before: every plugin role got EXECUTE on the four core_api functions whatever its manifest said (each function
-- refuses a caller without the capability, so it was harmless, but a function added later would have been open to
-- every plugin), and SELECT on a core_api view was removed only by the next migrate job.
--
-- Now a plugin role holds exactly these core_api privileges, from its provisioned grants (core.plugin_grants, written
-- by the migrate job from the manifest) and its approval (core.plugins.approved_capabilities):
--   * EXECUTE on a function whose capability (core.core_api_function_capability) is declared, approved and not empty;
--     a core_api function this function does not map is never granted to any plugin role;
--   * SELECT on a view listed in the provisioned core_read. The approval of a view stays a row gate
--     (core.plugin_may_read: zero rows), not a privilege: a plugin waiting for the approval of a new view (state
--     pending_approval, or a trusted plugin without approval) keeps running its Init and its data obligations on what
--     is approved instead of failing on 42501; a view removed from the manifest loses its SELECT at the next migrate
--     job. For a function the two give the same answer (42501), so its approval is a privilege;
--   * nothing else in core_api (no other privilege on a view, nothing on any other relation), and nothing for PUBLIC.
-- The state of the plugin (disabled, tripped...) is not a privilege matter: it stays enforced row by row by
-- core.plugin_may_read and core.plugin_caller (data obligations of a disabled plugin, DECISIONS 2026-12-23).
-- core.plugin_core_api_apply() reconciles the privileges (idempotent: it issues a GRANT/REVOKE only for a
-- difference). The migrate job runs it after provisioning a plugin (both provisioning modes) and the core runs it with
-- core.plugin_read_apply() after a state or approval change and at startup, so a narrowed approval takes EXECUTE away
-- at once and an approval gives back what the migrate job provisioned, never more.
--
-- G3: core.plugin_may_read read "no core.plugin_grants row" as a core role and returned true. A plugin role
-- (webkit_plugin_<id>, pluginiso.RoleName) whose row is gone (a half-removed plugin, docs/runbook.md) now reads no
-- row; core roles are unchanged. "No core.plugins row" (first start, before plugins.Sync approved the deploy) is
-- unchanged: the provisioned grants apply, as in core.plugin_caller.

INSERT INTO core.locks (name) VALUES ('plugins.core_api_apply') ON CONFLICT DO NOTHING;

-- +goose StatementBegin
-- The manifest capability a core_api function checks (catalog.yaml `capability` of the functions with
-- `grant: capability`). NULL: never granted to a plugin role.
CREATE OR REPLACE FUNCTION core.core_api_function_capability(p_name text) RETURNS text
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE p_name WHEN 'publish_event' THEN 'events_publish'
                     WHEN 'enqueue_job'   THEN 'jobs'
                     WHEN 'audit_append'  THEN 'audit_actions'
                     WHEN 'notify_send'   THEN 'notify' END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_function_capability(text) FROM PUBLIC;

-- +goose StatementBegin
-- The core_api objects (view and function names) the role of plugin p_plugin may hold: the views of its provisioned
-- core_read, the functions of its provisioned capabilities narrowed by its approval (no core.plugins row: first
-- start, the provisioned grants). Empty without a core.plugin_grants row.
CREATE OR REPLACE FUNCTION core.plugin_core_api_allowed(p_plugin text) RETURNS text[]
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb; caps text[] := '{}';
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE plugin_id = p_plugin;
  IF NOT FOUND THEN
    RETURN '{}';
  END IF;
  SELECT p.approved_capabilities INTO a FROM core.plugins p WHERE p.id = p_plugin;
  IF FOUND THEN
    a := coalesce(a, '{}'::jsonb);
    g.audit_actions  := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
    g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
    g.jobs           := core.plugin_approved_list(g.jobs, a -> 'jobs');
    g.notify         := g.notify AND coalesce(a -> 'notify' = 'true'::jsonb, false);
    -- g.core_read is not narrowed: the approval of a view is the row gate of core.plugin_may_read (see above)
  END IF;
  IF cardinality(g.audit_actions) > 0 THEN caps := caps || 'audit_actions'::text; END IF;
  IF cardinality(g.events_publish) > 0 THEN caps := caps || 'events_publish'::text; END IF;
  IF cardinality(g.jobs) > 0 THEN caps := caps || 'jobs'::text; END IF;
  IF g.notify THEN caps := caps || 'notify'::text; END IF;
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
-- Reconciles the core_api privileges of the role of plugin p_plugin (NULL: every plugin role, including a
-- webkit_plugin_* role without a core.plugin_grants row, which keeps nothing) with core.plugin_core_api_allowed, and
-- removes every PUBLIC privilege on core_api objects. Returns the number of GRANT/REVOKE statements run (0 when
-- already reconciled). A privilege granted by another grantor survives the REVOKE: the migrate job's verification
-- (pluginiso) reports it.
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

-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') THEN
    GRANT EXECUTE ON FUNCTION core.plugin_core_api_apply(text) TO webkit_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
-- G3: as 202612231005_plugin_core_api_approval.sql, except a plugin role without a core.plugin_grants row reads nothing.
CREATE OR REPLACE FUNCTION core.plugin_may_read(p_view text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role
              WHEN p.id IS NULL THEN p_view = ANY (g.core_read) -- first start, see 202612231005
              ELSE p_view = ANY (core.plugin_approved_list(g.core_read, p.approved_capabilities -> 'core_read'))
                   AND ((p.enabled AND p.state = 'active')
                        OR p_view IN ('users_public', 'users_contact', 'users_directory', 'groups_public', 'group_members_public'))
              END, false)
    FROM (SELECT 1) one
    LEFT JOIN core.plugin_grants g ON g.role_name = session_user::text
    LEFT JOIN core.plugins p ON p.id = g.plugin_id
$fn$;
-- +goose StatementEnd

-- Existing installations: plugin roles lose now what the new rule does not give them (first-start plugins keep their
-- provisioned grants; the next migrate job and core start re-run it).
SELECT core.plugin_core_api_apply();

-- +goose Down
-- The privileges stay as reconciled; the provisioning of the previous release grants EXECUTE on the four functions to
-- every plugin role again at its next migrate job.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_may_read(p_view text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN true
              WHEN p.id IS NULL THEN p_view = ANY (g.core_read) -- first start, see above
              ELSE p_view = ANY (core.plugin_approved_list(g.core_read, p.approved_capabilities -> 'core_read'))
                   AND ((p.enabled AND p.state = 'active')
                        OR p_view IN ('users_public', 'users_contact', 'users_directory', 'groups_public', 'group_members_public'))
              END, false)
    FROM (SELECT 1) one
    LEFT JOIN core.plugin_grants g ON g.role_name = session_user::text
    LEFT JOIN core.plugins p ON p.id = g.plugin_id
$fn$;
-- +goose StatementEnd
DROP FUNCTION IF EXISTS core.plugin_core_api_apply(text);
DROP FUNCTION IF EXISTS core.plugin_core_api_allowed(text);
DROP FUNCTION IF EXISTS core.core_api_function_capability(text);
DELETE FROM core.locks WHERE name = 'plugins.core_api_apply';
