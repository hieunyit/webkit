-- +goose Up
-- P7 (docs/review-ext/PLUGIN-SECURITY-REVIEW.md): plugin hardening at the database.
--
-- H1  a plugin never locks the audit chain head: core_api.audit_append queues the entry in core.audit_plugin_pending
--     (plugin transaction, no lock on core.audit_chain_head); the core chains it on its own pool (audit.Service.
--     DrainPlugin) after checking the entry MAC the core audit service computed in Go. core_api.audit_chain_head is gone.
-- H1  core.plugin_backends / core.plugin_terminate: the watchdog of the core (plugins.Manager.RunWatchdog) finds plugin
--     backends idle in transaction, running past the guards, holding advisory locks or blocking core sessions, and
--     terminates them (a plugin can SET statement_timeout = 0; Postgres cannot forbid it).
-- H2  core.locks: core critical sections lock a row of a table plugin roles cannot read, instead of an advisory key
--     any role can take (pg_advisory_lock is EXECUTE-able by PUBLIC).
-- H3  core.plugin_caller narrows the provisioned allowlists to the approved capabilities (core.plugins), and the
--     core_api views return rows only when the approved core_read includes them.
-- H4  core.plugin_caller refuses a plugin whose name prefixes overlap another plugin's.

CREATE TABLE IF NOT EXISTS core.locks (
    name text PRIMARY KEY
);
INSERT INTO core.locks (name) VALUES ('plugins.state'), ('plugins.sync'), ('plugins.migrate'), ('rbac.sync_permissions'),
    ('privacy.notices') ON CONFLICT DO NOTHING;

-- Backends running a plugin's migrations as the plugin role (pluginiso.MigrateAsPlugin): the watchdog leaves them
-- alone (a long CREATE INDEX is not a stuck plugin). Only the migrate role writes it.
CREATE TABLE IF NOT EXISTS core.plugin_migrating (
    pid        int PRIMARY KEY,
    plugin_id  text NOT NULL,
    started_at timestamptz NOT NULL DEFAULT now()
);

-- Plugin audit entries waiting to be chained by the core (H1). Written only through core_api.audit_append.
CREATE TABLE IF NOT EXISTS core.audit_plugin_pending (
    id              uuid PRIMARY KEY,
    plugin_id       text        NOT NULL,
    queued_at       timestamptz NOT NULL DEFAULT clock_timestamp(),
    occurred_at     timestamptz NOT NULL,
    actor_type      text        NOT NULL,
    actor_id        uuid,
    session_id_hash bytea,
    action          text        NOT NULL,
    target_type     text        NOT NULL DEFAULT '',
    target_id       uuid,
    scope_module    text,
    scope_kind      text,
    scope_id        uuid,
    result          text        NOT NULL,
    changes         jsonb       NOT NULL,
    reason          text        NOT NULL DEFAULT '',
    batch_id        uuid,
    request_id      text        NOT NULL DEFAULT '',
    pii_digest      bytea,
    ip              text        NOT NULL DEFAULT '',
    user_agent      text        NOT NULL DEFAULT '',
    actor_name      text        NOT NULL DEFAULT '',
    actor_email     text        NOT NULL DEFAULT '',
    forward         boolean     NOT NULL DEFAULT false,
    entry_mac       bytea       NOT NULL
);
CREATE INDEX IF NOT EXISTS audit_plugin_pending_queue ON core.audit_plugin_pending (queued_at, id);
REVOKE UPDATE ON core.audit_plugin_pending FROM webkit_app;

DROP FUNCTION IF EXISTS core_api.audit_chain_head();
DROP FUNCTION IF EXISTS core_api.audit_append(uuid, bigint, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid,
    text, jsonb, text, uuid, text, bytea, bytea, bytea, text, text, text, text, boolean);

-- +goose StatementBegin
-- list narrowed to the approved entries (exact, or under an approved "<prefix>.*" pattern; a broader pattern than
-- the approved ones is dropped). approved NULL (no core.plugins row yet) keeps list.
CREATE OR REPLACE FUNCTION core.plugin_approved_list(list text[], approved jsonb) RETURNS text[]
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE WHEN approved IS NULL THEN list ELSE coalesce((
    SELECT array_agg(e) FROM unnest(list) e
     WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN approved ELSE '[]' END) a
                    WHERE a = e OR (right(e, 1) <> '*' AND right(a, 2) IN ('.*', ':*')
                                    AND left(e, length(a) - 1) = left(a, length(a) - 1)))), '{}') END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_approved_list(text[], jsonb) FROM PUBLIC;

-- +goose StatementBegin
-- The calling plugin (session_user), its allowlists narrowed to the approved capabilities, or an exception.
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
REVOKE ALL ON FUNCTION core.plugin_caller() FROM PUBLIC;

-- +goose StatementBegin
-- core_api views: rows only for the core and for a plugin whose approved core_read includes the view (H3). EXECUTE
-- stays with PUBLIC: plugin roles call it through the views (they have no USAGE on schema core).
CREATE OR REPLACE FUNCTION core.plugin_may_read(p_view text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE WHEN g.plugin_id IS NULL THEN true
              ELSE p_view = ANY (core.plugin_approved_list(g.core_read, p.approved_capabilities -> 'core_read')) END
    FROM (SELECT 1) one
    LEFT JOIN core.plugin_grants g ON g.role_name = session_user::text
    LEFT JOIN core.plugins p ON p.id = g.plugin_id
$fn$;
-- +goose StatementEnd

CREATE OR REPLACE VIEW core_api.users_public WITH (security_barrier) AS
    SELECT u.id, u.name, u.status FROM core.users u WHERE (SELECT core.plugin_may_read('users_public'));
CREATE OR REPLACE VIEW core_api.users_contact WITH (security_barrier) AS
    SELECT u.id, u.name, u.email, u.status FROM core.users u WHERE (SELECT core.plugin_may_read('users_contact'));
CREATE OR REPLACE VIEW core_api.groups_public WITH (security_barrier) AS
    SELECT g.id, g.name, g.source FROM core.groups g WHERE (SELECT core.plugin_may_read('groups_public'));
CREATE OR REPLACE VIEW core_api.group_members_public WITH (security_barrier) AS
    SELECT m.group_id, m.user_id FROM core.group_members m
     WHERE (m.expires_at IS NULL OR m.expires_at > now()) AND (SELECT core.plugin_may_read('group_members_public'));

-- +goose StatementBegin
-- Queues one audit entry of the calling plugin (H1). Same checks as before P7 (action prefix and allowlist, own scope,
-- AUD-04 changes, occurred_at near now), but no lock on the chain head and no hash: the core chains the entry after
-- verifying p_entry_mac (an HMAC the core audit service computed in Go; raw SQL cannot produce one), and takes the
-- actor from the entry it signed, not from a plugin argument.
CREATE OR REPLACE FUNCTION core_api.audit_append(
    p_id uuid, p_occurred_at timestamptz, p_actor_type text, p_actor_id uuid, p_session_id_hash bytea,
    p_action text, p_target_type text, p_target_id uuid, p_scope_module text, p_scope_kind text, p_scope_id uuid,
    p_result text, p_changes jsonb, p_reason text, p_batch_id uuid, p_request_id text, p_pii_digest bytea,
    p_ip text, p_user_agent text, p_actor_name text, p_actor_email text, p_forward boolean, p_entry_mac bytea)
RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE
  g core.plugin_grants;
  v_allow text[];
  v_bad text;
BEGIN
  g := core.plugin_caller();
  IF NOT core.plugin_name_allowed(g, p_action, g.audit_actions) THEN
    RAISE EXCEPTION 'core_api.audit_append: action % not declared by plugin %', p_action, g.plugin_id USING ERRCODE = '42501';
  END IF;
  IF p_scope_module IS NOT NULL AND p_scope_module <> g.plugin_id THEN
    RAISE EXCEPTION 'core_api.audit_append: scope module % is not plugin %', p_scope_module, g.plugin_id USING ERRCODE = '42501';
  END IF;
  IF p_occurred_at IS NULL OR p_occurred_at < now() - interval '5 minutes' OR p_occurred_at > now() + interval '5 minutes' THEN
    RAISE EXCEPTION 'core_api.audit_append: occurred_at out of range' USING ERRCODE = '22023';
  END IF;
  IF p_entry_mac IS NULL OR length(p_entry_mac) <> 32 THEN
    RAISE EXCEPTION 'core_api.audit_append: entry MAC missing' USING ERRCODE = '22023';
  END IF;
  IF g.audit_fields ? p_action THEN
    SELECT coalesce(array_agg(x), '{}') INTO v_allow FROM jsonb_array_elements_text(g.audit_fields -> p_action) x;
    v_bad := core.audit_changes_violation(p_changes, v_allow, true);
  ELSE
    v_bad := core.audit_changes_violation(p_changes, '{}', false);
  END IF;
  IF v_bad IS NOT NULL THEN
    RAISE EXCEPTION 'core_api.audit_append: changes rejected (%)', v_bad USING ERRCODE = '22023';
  END IF;
  INSERT INTO core.audit_plugin_pending (id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action,
      target_type, target_id, scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id,
      pii_digest, ip, user_agent, actor_name, actor_email, forward, entry_mac)
  VALUES (p_id, g.plugin_id, p_occurred_at, coalesce(p_actor_type, 'system'), p_actor_id, p_session_id_hash, p_action,
      coalesce(p_target_type, ''), p_target_id, p_scope_module, p_scope_kind, p_scope_id, coalesce(p_result, 'success'),
      p_changes, coalesce(p_reason, ''), p_batch_id, coalesce(p_request_id, ''), p_pii_digest, coalesce(p_ip, ''),
      coalesce(p_user_agent, ''), coalesce(p_actor_name, ''), coalesce(p_actor_email, ''), coalesce(p_forward, false),
      p_entry_mac);
  PERFORM pg_notify('webkit_audit_pending', '');
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text,
    jsonb, text, uuid, text, bytea, text, text, text, text, boolean, bytea) FROM PUBLIC;

-- +goose StatementBegin
-- Plugin backends of this database for the watchdog (H1): the role, state ages, whether it holds an advisory lock and
-- whether it blocks a non-plugin session. SECURITY DEFINER: the migrate role owns it and is a member of every plugin
-- role (Provision), so it sees their state; the app role only calls it.
CREATE OR REPLACE FUNCTION core.plugin_backends()
RETURNS TABLE (pid int, role text, backend_start timestamptz, state text, state_secs double precision,
               xact_secs double precision, query_secs double precision, advisory boolean, blocks_core boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT a.pid, a.usename::text, a.backend_start, coalesce(a.state, ''),
         coalesce(extract(epoch FROM now() - a.state_change), 0)::double precision,
         coalesce(extract(epoch FROM now() - a.xact_start), 0)::double precision,
         coalesce(extract(epoch FROM now() - a.query_start), 0)::double precision,
         EXISTS (SELECT 1 FROM pg_locks l WHERE l.pid = a.pid AND l.locktype = 'advisory' AND l.granted),
         EXISTS (SELECT 1 FROM pg_stat_activity b
                  WHERE b.pid <> a.pid AND b.wait_event_type = 'Lock' AND b.usename NOT LIKE 'webkit\_plugin\_%'
                    AND a.pid = ANY (pg_blocking_pids(b.pid)))
    FROM pg_stat_activity a
   WHERE a.usename LIKE 'webkit\_plugin\_%' AND a.datname = current_database() AND a.pid <> pg_backend_pid()
     AND NOT EXISTS (SELECT 1 FROM core.plugin_migrating m WHERE m.pid = a.pid)
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_backends() FROM PUBLIC;

-- +goose StatementBegin
-- Terminates one plugin backend (watchdog, H1); refuses any other backend.
CREATE OR REPLACE FUNCTION core.plugin_terminate(p_pid int) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_stat_activity a WHERE a.pid = p_pid AND a.usename LIKE 'webkit\_plugin\_%') THEN
    RETURN false;
  END IF;
  RETURN pg_terminate_backend(p_pid);
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_terminate(int) FROM PUBLIC;

-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') THEN
    GRANT EXECUTE ON FUNCTION core.plugin_backends(), core.plugin_terminate(int) TO webkit_app;
    GRANT SELECT, UPDATE ON core.locks TO webkit_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS core.plugin_terminate(int);
DROP FUNCTION IF EXISTS core.plugin_backends();
DROP FUNCTION IF EXISTS core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text,
    jsonb, text, uuid, text, bytea, text, text, text, text, boolean, bytea);
CREATE OR REPLACE VIEW core_api.users_public WITH (security_barrier) AS SELECT u.id, u.name, u.status FROM core.users u;
CREATE OR REPLACE VIEW core_api.users_contact WITH (security_barrier) AS SELECT u.id, u.name, u.email, u.status FROM core.users u;
CREATE OR REPLACE VIEW core_api.groups_public WITH (security_barrier) AS SELECT g.id, g.name, g.source FROM core.groups g;
CREATE OR REPLACE VIEW core_api.group_members_public WITH (security_barrier) AS
    SELECT m.group_id, m.user_id FROM core.group_members m WHERE m.expires_at IS NULL OR m.expires_at > now();
DROP FUNCTION IF EXISTS core.plugin_may_read(text);
DROP TABLE IF EXISTS core.audit_plugin_pending;
DROP TABLE IF EXISTS core.plugin_migrating;
DROP TABLE IF EXISTS core.locks;
-- core.plugin_caller / core_api.audit_append(25 args) / core_api.audit_chain_head: re-run 202612201100_core_api.sql
-- (its Up is idempotent) after this Down to restore the pre-P7 functions.
