-- +goose Up
-- Plan v2 A2 (docs/DECISIONS.md "v2 A2"; docs/architecture/v2-open-decisions.md): a plugin without a
-- core.plugins row is no longer treated as "first start, approved by the deploy".
--
-- Before: plugins.Sync wrote the core.plugins row of a new plugin after its Init, so the database read a missing row as
-- the deploy's approval: core.plugin_caller returned the provisioned allowlists unnarrowed (notify included, without the
-- enabled/active check), core.plugin_may_read let every provisioned view through (the statistics views included), and
-- core.plugin_core_api_allowed kept EXECUTE on every provisioned function. A plugin's Init ran with all of it.
--
-- Now the core resolves, persists and reconciles the approval of every compiled plugin before any Init
-- (plugins.Manager.Prepare, under the core.locks row 'plugins.sync'): the row exists when plugin code first runs. A
-- missing row therefore means a plugin the core has not prepared (a migrate job ahead of the first core start, a row
-- deleted by hand, a half-removed plugin) and approves nothing:
--   * core.plugin_caller: the allowlists narrowed by an empty approval (no audit action, event, job, core_read,
--     declared resource prefix beyond the plugin id, no notify);
--   * core.plugin_may_read: no row of any core_api view;
--   * core.plugin_core_api_allowed: no core_api function (the SELECT on a provisioned view stays: the approval of a
--     view is the row gate above, as for a pending plugin, 202612261000).
-- A plugin role without a core.plugin_grants row and the core roles are unchanged. The bodies are otherwise those of
-- 202612231005 (plugin_caller), 202612261000 (plugin_may_read) and 202612271100 (plugin_core_api_allowed).

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_caller() RETURNS core.plugin_grants
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb; active boolean;
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE role_name = session_user::text;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'core_api: % is not a plugin role', session_user USING ERRCODE = '42501';
  END IF;
  IF EXISTS (SELECT 1 FROM core.plugin_grants o WHERE o.plugin_id <> g.plugin_id AND o.prefixes && g.prefixes) THEN
    RAISE EXCEPTION 'core_api: plugin % shares a name prefix with another plugin', g.plugin_id USING ERRCODE = '42501';
  END IF;
  SELECT p.approved_capabilities, p.enabled AND p.state = 'active' INTO a, active FROM core.plugins p WHERE p.id = g.plugin_id;
  IF NOT FOUND THEN
    a := '{}'; active := false; -- A2: no core.plugins row approves nothing
  END IF;
  a := coalesce(a, '{}'::jsonb);
  g.audit_actions  := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
  g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
  g.jobs           := core.plugin_approved_list(g.jobs, a -> 'jobs');
  g.core_read      := core.plugin_approved_list(g.core_read, a -> 'core_read');
  g.prefixes       := ARRAY[g.plugin_id] || core.plugin_approved_list(array_remove(g.prefixes, g.plugin_id), a -> 'resources');
  g.notify         := g.notify AND active AND coalesce(a -> 'notify' = 'true'::jsonb, false); -- no obligation notifies
  RETURN g;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_caller() FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_may_read(p_view text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role
              WHEN p.id IS NULL THEN false -- A2: no core.plugins row approves nothing
              ELSE p_view = ANY (core.plugin_approved_list(g.core_read, p.approved_capabilities -> 'core_read'))
                   AND ((p.enabled AND p.state = 'active')
                        OR p_view IN ('users_public', 'users_contact', 'users_directory', 'groups_public', 'group_members_public'))
              END, false)
    FROM (SELECT 1) one
    LEFT JOIN core.plugin_grants g ON g.role_name = session_user::text
    LEFT JOIN core.plugins p ON p.id = g.plugin_id
$fn$;
-- +goose StatementEnd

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

-- Existing installations: a plugin role provisioned by a migrate job but not yet prepared by a core start loses its
-- core_api EXECUTE now; the next core start (Prepare) gives back what its persisted approval covers.
SELECT core.plugin_core_api_apply();

-- +goose Down
-- The definitions of 202612231005 (plugin_caller), 202612261000 (plugin_may_read) and 202612271100
-- (plugin_core_api_allowed): a missing core.plugins row reads as the deploy's approval again.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_caller() RETURNS core.plugin_grants
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb; active boolean;
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE role_name = session_user::text;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'core_api: % is not a plugin role', session_user USING ERRCODE = '42501';
  END IF;
  IF EXISTS (SELECT 1 FROM core.plugin_grants o WHERE o.plugin_id <> g.plugin_id AND o.prefixes && g.prefixes) THEN
    RAISE EXCEPTION 'core_api: plugin % shares a name prefix with another plugin', g.plugin_id USING ERRCODE = '42501';
  END IF;
  SELECT p.approved_capabilities, p.enabled AND p.state = 'active' INTO a, active FROM core.plugins p WHERE p.id = g.plugin_id;
  IF NOT FOUND THEN
    RETURN g; -- first start, see above
  END IF;
  a := coalesce(a, '{}'::jsonb);
  g.audit_actions  := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
  g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
  g.jobs           := core.plugin_approved_list(g.jobs, a -> 'jobs');
  g.core_read      := core.plugin_approved_list(g.core_read, a -> 'core_read');
  g.prefixes       := ARRAY[g.plugin_id] || core.plugin_approved_list(array_remove(g.prefixes, g.plugin_id), a -> 'resources');
  g.notify         := g.notify AND active AND coalesce(a -> 'notify' = 'true'::jsonb, false); -- no obligation notifies
  RETURN g;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_caller() FROM PUBLIC;

-- +goose StatementBegin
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
  IF FOUND THEN
    a := coalesce(a, '{}'::jsonb);
    g.audit_actions  := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
    g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
    g.jobs           := core.plugin_approved_list(g.jobs, a -> 'jobs');
    g.notify         := g.notify AND coalesce(a -> 'notify' = 'true'::jsonb, false);
    reads            := core.plugin_approved_list(g.core_read, a -> 'core_read');
    -- g.core_read is not narrowed: the approval of a view is the row gate of core.plugin_may_read
  END IF;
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

SELECT core.plugin_core_api_apply();
