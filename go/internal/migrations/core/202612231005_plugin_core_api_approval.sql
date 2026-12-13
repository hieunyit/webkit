-- +goose Up
-- External review #7 (1.1): core.plugin_approved_list read a missing entry of approved_capabilities as "no approval
-- recorded" and kept the whole provisioned list. approved_capabilities = '{}' (a plugin waiting for its first approval)
-- and an approval that omits an empty list both have a missing entry, so nothing was withheld from such a plugin.
-- Now a missing entry approves nothing. "No approval recorded" is the missing core.plugins row only, decided by the
-- callers below: a plugin on its first start, before plugins.Sync approved it with the deploy. The migrate job writes the
-- row of a plugin that needs an approval first (trusted, not in the committed snapshot) before the plugin can connect.
--
-- The state of the plugin (decision per function and view, docs/DECISIONS.md 2026-12-23): a disabled, tripped, failed or
-- pending plugin still owes its data obligations (personal data export, anonymization, retention jobs, audit;
-- contract §5) and they run on its own role. What an obligation may need stays bound to the approval only:
-- audit_append, publish_event, enqueue_job, and the views that identify or address a person or a group. Everything else
-- needs an enabled plugin in state active: notify_send, the statistics views, member counts, and any view added later
-- until it is listed in plugin_may_read.

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_approved_list(list text[], approved jsonb) RETURNS text[]
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT coalesce((
    SELECT array_agg(e) FROM unnest(list) e
     WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN approved ELSE '[]' END) a
                    WHERE a = e OR (right(e, 1) <> '*' AND right(a, 2) IN ('.*', ':*')
                                    AND left(e, length(a) - 1) = left(a, length(a) - 1)))), '{}')
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_approved_list(text[], jsonb) FROM PUBLIC;

-- +goose StatementBegin
-- The calling plugin (session_user), its allowlists narrowed to the approved capabilities, or an exception.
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
-- core_api views: rows only for the core and for a plugin whose approved core_read includes the view; and, unless a data
-- obligation may need the view, only while the plugin is enabled and active.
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

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_approved_list(list text[], approved jsonb) RETURNS text[]
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE WHEN approved IS NULL THEN list ELSE coalesce((
    SELECT array_agg(e) FROM unnest(list) e
     WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN approved ELSE '[]' END) a
                    WHERE a = e OR (right(e, 1) <> '*' AND right(a, 2) IN ('.*', ':*')
                                    AND left(e, length(a) - 1) = left(a, length(a) - 1)))), '{}') END
$fn$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_caller() RETURNS core.plugin_grants
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb;
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE role_name = session_user::text;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'core_api: % is not a plugin role', session_user USING ERRCODE = '42501';
  END IF;
  IF EXISTS (SELECT 1 FROM core.plugin_grants o WHERE o.plugin_id <> g.plugin_id AND o.prefixes && g.prefixes) THEN
    RAISE EXCEPTION 'core_api: plugin % shares a name prefix with another plugin', g.plugin_id USING ERRCODE = '42501';
  END IF;
  SELECT p.approved_capabilities INTO a FROM core.plugins p WHERE p.id = g.plugin_id;
  IF a IS NOT NULL THEN
    g.audit_actions  := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
    g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
    g.jobs           := core.plugin_approved_list(g.jobs, a -> 'jobs');
    g.core_read      := core.plugin_approved_list(g.core_read, a -> 'core_read');
    g.prefixes       := ARRAY[g.plugin_id] || core.plugin_approved_list(array_remove(g.prefixes, g.plugin_id), a -> 'resources');
    g.notify         := g.notify AND coalesce((a ->> 'notify')::boolean, false);
  END IF;
  RETURN g;
END $fn$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_may_read(p_view text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE WHEN g.plugin_id IS NULL THEN true
              ELSE p_view = ANY (core.plugin_approved_list(g.core_read, p.approved_capabilities -> 'core_read')) END
    FROM (SELECT 1) one
    LEFT JOIN core.plugin_grants g ON g.role_name = session_user::text
    LEFT JOIN core.plugins p ON p.id = g.plugin_id
$fn$;
-- +goose StatementEnd
