-- +goose Up
-- P2 (PLATFORM-EXT-PLAN 1.9.2): plugin isolation at the Postgres layer.
--
-- Each plugin logs in as its own role webkit_plugin_<id> (created at migrate time by pluginiso.Provision, never by
-- the app). That role has no privilege on core.*; it reads the core only through the security-barrier views of
-- core_api granted per its `core_read` capability, and it writes to the core only through the SECURITY DEFINER
-- functions below. Every function:
--   * resolves the caller from session_user (SET ROLE cannot change it, the plugin role is a member of no role),
--     looked up in core.plugin_grants, which only the migrate job writes;
--   * checks the action / event / job name against the `<id>.` (or declared `<resource>.`) prefix and the declared
--     allowlist (exact names or `<prefix>.*`);
--   * runs with a fixed search_path (pg_catalog, pg_temp last) so a plugin cannot shadow an operator or function;
--   * is EXECUTE-revoked from PUBLIC and granted per plugin role by Provision.
CREATE SCHEMA IF NOT EXISTS core_api;
REVOKE ALL ON SCHEMA core_api FROM PUBLIC;
ALTER DEFAULT PRIVILEGES IN SCHEMA core_api REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC;

-- What each plugin role may do through core_api. Written by the migrate job only (pluginiso.Provision), from the
-- compiled plugin manifests; the app role may read it.
CREATE TABLE IF NOT EXISTS core.plugin_grants (
    plugin_id      text PRIMARY KEY CHECK (plugin_id ~ '^[a-z][a-z0-9_]{1,30}$'),
    role_name      text NOT NULL UNIQUE,
    audit_actions  text[] NOT NULL DEFAULT '{}',
    audit_fields   jsonb NOT NULL DEFAULT '{}',   -- {"<action>": ["field", ...]} for actions declared WithFields
    events_publish text[] NOT NULL DEFAULT '{}',
    jobs           text[] NOT NULL DEFAULT '{}',
    core_read      text[] NOT NULL DEFAULT '{}',
    prefixes       text[] NOT NULL DEFAULT '{}',  -- name prefixes: the plugin id + its declared resources (contract §2)
    notify         boolean NOT NULL DEFAULT false, -- capabilities.notify: core_api.notify_send allowed
    notify_per_minute int NOT NULL DEFAULT 120 CHECK (notify_per_minute > 0),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

-- The event subscriptions the running build registered (event type -> subscription name). core_api.publish_event
-- fans a plugin event out to these, so a plugin cannot pick the subscriptions its event is delivered to. Synced by
-- the app at startup (pluginiso.SyncSubscriptions).
CREATE TABLE IF NOT EXISTS core.event_subscriptions (
    event_type   text NOT NULL,
    subscription text NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_type, subscription)
);

-- Fixed one-minute windows of core_api.notify_send per plugin (rate limit).
CREATE TABLE IF NOT EXISTS core.plugin_notify_rate (
    plugin_id    text PRIMARY KEY,
    window_start timestamptz NOT NULL,
    sent         int NOT NULL DEFAULT 0
);

-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') THEN
    REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON core.plugin_grants FROM webkit_app;
    GRANT SELECT ON core.plugin_grants TO webkit_app;
    GRANT SELECT, INSERT, UPDATE, DELETE ON core.event_subscriptions TO webkit_app;
  END IF;
END $$;
-- +goose StatementEnd

-- Read-only views of the core (core_read capability). security_barrier: a plugin's leaky function in WHERE cannot see
-- rows or columns the view does not expose. Extend with new views (never widen an existing one silently).
CREATE OR REPLACE VIEW core_api.users_public WITH (security_barrier) AS
    SELECT u.id, u.name, u.status FROM core.users u;
CREATE OR REPLACE VIEW core_api.groups_public WITH (security_barrier) AS
    SELECT g.id, g.name, g.source FROM core.groups g;
CREATE OR REPLACE VIEW core_api.group_members_public WITH (security_barrier) AS
    SELECT m.group_id, m.user_id FROM core.group_members m WHERE m.expires_at IS NULL OR m.expires_at > now();
REVOKE ALL ON core_api.users_public, core_api.groups_public, core_api.group_members_public FROM PUBLIC;

-- +goose StatementBegin
-- The calling plugin (session_user), or an exception. Not in core_api: a plugin cannot call it directly.
CREATE OR REPLACE FUNCTION core.plugin_caller() RETURNS core.plugin_grants
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants;
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE role_name = session_user::text;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'core_api: % is not a plugin role', session_user USING ERRCODE = '42501';
  END IF;
  RETURN g;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_caller() FROM PUBLIC;

-- +goose StatementBegin
-- name is allowed for g when its first dot segment is one of g.prefixes (the plugin id, its declared resources) and it
-- matches an entry of list (exact, or "<prefix>.*").
CREATE OR REPLACE FUNCTION core.plugin_name_allowed(g core.plugin_grants, name text, list text[]) RETURNS boolean
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT name IS NOT NULL AND strpos(name, '.') > 1 AND split_part(name, '.', 1) = ANY (g.prefixes)
     AND EXISTS (SELECT 1 FROM unnest(list) e
                 WHERE e = name OR (right(e, 2) = '.*' AND left(name, length(e) - 1) = left(e, length(e) - 1)
                                    AND length(name) > length(e) - 1))
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_name_allowed(core.plugin_grants, text, text[]) FROM PUBLIC;

-- +goose StatementBegin
-- AUD-04 at the database: the same rules audit.RedactChanges applies in Go, as a check (the Go side has already
-- redacted, so a conforming entry always passes; a plugin calling core_api.audit_append with raw SQL cannot record
-- a secret or a field outside its allowlist). Returns NULL when ok, else the reason.
CREATE OR REPLACE FUNCTION core.audit_changes_violation(p jsonb, p_allow text[], p_registered boolean) RETURNS text
LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE
  k text; v jsonb; ik text; iv jsonb;
  frags constant text[] := ARRAY['password','passwd','secret','token','private_key','mfa_code','recovery_code','totp',
    'api_key','credential','authorization','cookie','session_id','client_key','csrf','passphrase'];
BEGIN
  IF p IS NULL OR jsonb_typeof(p) <> 'object' THEN
    RETURN 'changes_not_object';
  END IF;
  -- denylist at every level (keys of every nested object)
  IF EXISTS (
    WITH RECURSIVE walk(val) AS (
      SELECT p
      UNION ALL
      SELECT c.val FROM walk w,
        LATERAL (SELECT e.value AS val FROM jsonb_each(CASE WHEN jsonb_typeof(w.val) = 'object' THEN w.val ELSE '{}'::jsonb END) e
                 UNION ALL
                 SELECT a.value FROM jsonb_array_elements(CASE WHEN jsonb_typeof(w.val) = 'array' THEN w.val ELSE '[]'::jsonb END) a) c
    )
    SELECT 1 FROM walk w, jsonb_object_keys(CASE WHEN jsonb_typeof(w.val) = 'object' THEN w.val ELSE '{}'::jsonb END) key
    WHERE EXISTS (SELECT 1 FROM unnest(frags) f WHERE strpos(lower(key), f) > 0)
  ) THEN
    RETURN 'forbidden_key';
  END IF;
  FOR k, v IN SELECT * FROM jsonb_each(p) LOOP
    IF p_registered THEN
      IF k IN ('before', 'after') THEN
        IF jsonb_typeof(v) = 'object' THEN
          FOR ik IN SELECT jsonb_object_keys(v) LOOP
            IF NOT ik = ANY (p_allow) THEN RETURN 'field_not_allowed:' || k || '.' || ik; END IF;
          END LOOP;
        ELSIF NOT core.audit_is_flat(v) THEN
          RETURN 'field_not_flat:' || k;
        END IF;
      ELSIF NOT k = ANY (p_allow) THEN
        RETURN 'field_not_allowed:' || k;
      END IF;
    ELSE
      IF core.audit_is_flat(v) THEN
        CONTINUE;
      ELSIF jsonb_typeof(v) = 'object' AND k IN ('before', 'after') THEN
        FOR ik, iv IN SELECT * FROM jsonb_each(v) LOOP
          IF NOT core.audit_is_flat(iv) THEN RETURN 'free_form_object:' || k || '.' || ik; END IF;
        END LOOP;
      ELSIF jsonb_typeof(v) = 'object' AND v <> '{}'::jsonb
            AND NOT EXISTS (SELECT 1 FROM jsonb_each(v) e WHERE e.key NOT IN ('before', 'after') OR NOT core.audit_is_flat(e.value)) THEN
        CONTINUE; -- {"before": flat, "after": flat} pair
      ELSE
        RETURN 'free_form_object:' || k;
      END IF;
    END IF;
  END LOOP;
  RETURN NULL;
END $fn$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.audit_is_flat(v jsonb) RETURNS boolean
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE jsonb_typeof(v)
    WHEN 'object' THEN false
    WHEN 'array' THEN NOT EXISTS (SELECT 1 FROM jsonb_array_elements(v) e WHERE jsonb_typeof(e) IN ('object', 'array'))
    ELSE true END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.audit_changes_violation(jsonb, text[], boolean), core.audit_is_flat(jsonb) FROM PUBLIC;

-- +goose StatementBegin
-- Locks the audit chain head (FOR UPDATE, held until the caller's transaction ends) and returns it, so the core audit
-- service, running in the plugin's transaction, can compute the keyed hash of the next event (the HMAC key never
-- reaches the database). Plugin roles only.
CREATE OR REPLACE FUNCTION core_api.audit_chain_head(OUT last_seq bigint, OUT last_hash bytea)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
BEGIN
  PERFORM core.plugin_caller();
  SELECT h.last_seq, h.last_hash INTO last_seq, last_hash FROM core.audit_chain_head h WHERE h.id = 1 FOR UPDATE;
END $fn$;
-- +goose StatementEnd

-- +goose StatementBegin
-- Appends one audit event (+ its audit_pii row) for the calling plugin, in the caller's transaction.
-- Checks: action = '<plugin>.' prefix and declared; module forced to the plugin id; scope only the plugin's own;
-- changes conform to the allowlist/denylist (AUD-04); occurred_at close to now (no back-dating); chained append
-- (p_event_hash set) must continue the locked head exactly (seq = head+1, prev_hash = head hash) and becomes the new
-- head; an unchained append is refused once the chain is in use (head > 0), so a plugin cannot write audit rows that
-- verification would not see. The event hash itself is the HMAC the core computed; a forged one fails VerifyChain.
CREATE OR REPLACE FUNCTION core_api.audit_append(
    p_id uuid, p_seq bigint, p_occurred_at timestamptz, p_actor_type text, p_actor_id uuid, p_session_id_hash bytea,
    p_action text, p_target_type text, p_target_id uuid, p_scope_module text, p_scope_kind text, p_scope_id uuid,
    p_result text, p_changes jsonb, p_reason text, p_batch_id uuid, p_request_id text, p_pii_digest bytea,
    p_prev_hash bytea, p_event_hash bytea, p_ip text, p_user_agent text, p_actor_name text, p_actor_email text,
    p_forward boolean)
RETURNS bigint
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE
  g core.plugin_grants;
  h record;
  v_seq bigint;
  v_allow text[];
  v_bad text;
  v_ev uuid;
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
  IF g.audit_fields ? p_action THEN
    SELECT coalesce(array_agg(x), '{}') INTO v_allow FROM jsonb_array_elements_text(g.audit_fields -> p_action) x;
    v_bad := core.audit_changes_violation(p_changes, v_allow, true);
  ELSE
    v_bad := core.audit_changes_violation(p_changes, '{}', false);
  END IF;
  IF v_bad IS NOT NULL THEN
    RAISE EXCEPTION 'core_api.audit_append: changes rejected (%)', v_bad USING ERRCODE = '22023';
  END IF;

  IF p_event_hash IS NOT NULL THEN
    SELECT c.last_seq, c.last_hash INTO h FROM core.audit_chain_head c WHERE c.id = 1 FOR UPDATE;
    IF p_seq IS DISTINCT FROM h.last_seq + 1 OR p_prev_hash IS DISTINCT FROM h.last_hash THEN
      RAISE EXCEPTION 'core_api.audit_append: chain head moved (lock it with core_api.audit_chain_head first)' USING ERRCODE = '40001';
    END IF;
    INSERT INTO core.audit_events (id, seq, occurred_at, actor_type, actor_id, session_id_hash, action, module, target_type,
        target_id, scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id, pii_digest, prev_hash, event_hash)
    VALUES (p_id, p_seq, p_occurred_at, p_actor_type, p_actor_id, p_session_id_hash, p_action, g.plugin_id, coalesce(p_target_type, ''),
        p_target_id, p_scope_module, p_scope_kind, p_scope_id, coalesce(p_result, 'success'), p_changes, coalesce(p_reason, ''),
        p_batch_id, coalesce(p_request_id, ''), p_pii_digest, p_prev_hash, p_event_hash);
    UPDATE core.audit_chain_head SET last_seq = p_seq, last_hash = p_event_hash WHERE id = 1;
    v_seq := p_seq;
  ELSE
    IF EXISTS (SELECT 1 FROM core.audit_chain_head c WHERE c.id = 1 AND c.last_seq > 0) THEN
      RAISE EXCEPTION 'core_api.audit_append: the audit chain is in use, an unchained event is refused' USING ERRCODE = '42501';
    END IF;
    INSERT INTO core.audit_events (id, occurred_at, actor_type, actor_id, session_id_hash, action, module, target_type,
        target_id, scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id, pii_digest)
    VALUES (p_id, p_occurred_at, p_actor_type, p_actor_id, p_session_id_hash, p_action, g.plugin_id, coalesce(p_target_type, ''),
        p_target_id, p_scope_module, p_scope_kind, p_scope_id, coalesce(p_result, 'success'), p_changes, coalesce(p_reason, ''),
        p_batch_id, coalesce(p_request_id, ''), p_pii_digest)
    RETURNING seq INTO v_seq;
  END IF;
  INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, actor_email)
  VALUES (p_id, p_occurred_at, coalesce(p_ip, ''), coalesce(p_user_agent, ''), coalesce(p_actor_name, ''), coalesce(p_actor_email, ''));

  IF p_forward THEN -- AUD-05: core.audit.recorded for the forwarder, as audit.Service.publishRecorded does
    v_ev := gen_random_uuid();
    INSERT INTO core.outbox_events (id, type, source, occurred_at, data, created_at)
    VALUES (v_ev, 'core.audit.recorded', 'core', now(), jsonb_build_object('id', p_id, 'action', p_action,
            'occurred_at', p_occurred_at, 'result', coalesce(p_result, 'success')), now());
    INSERT INTO core.event_deliveries (event_id, subscription, status, next_attempt_at)
    SELECT v_ev, s.subscription, 'pending', now() FROM core.event_subscriptions s WHERE s.event_type = 'core.audit.recorded'
    ON CONFLICT DO NOTHING;
  END IF;
  RETURN v_seq;
END $fn$;
-- +goose StatementEnd

-- +goose StatementBegin
-- Publishes one event of the calling plugin to the outbox, in the caller's transaction. The type must carry the
-- '<plugin>.' prefix and be declared (events_publish); deliveries go to the subscriptions the build registered for
-- that type (core.event_subscriptions), never to ones the plugin names.
CREATE OR REPLACE FUNCTION core_api.publish_event(p_id uuid, p_type text, p_data jsonb)
RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants;
BEGIN
  g := core.plugin_caller();
  IF NOT core.plugin_name_allowed(g, p_type, g.events_publish) THEN
    RAISE EXCEPTION 'core_api.publish_event: event % not declared by plugin %', p_type, g.plugin_id USING ERRCODE = '42501';
  END IF;
  IF p_id IS NULL THEN
    p_id := gen_random_uuid();
  END IF;
  INSERT INTO core.outbox_events (id, type, source, occurred_at, data, created_at)
  VALUES (p_id, p_type, g.plugin_id, now(), coalesce(p_data, '{}'::jsonb), now());
  INSERT INTO core.event_deliveries (event_id, subscription, status, next_attempt_at)
  SELECT p_id, s.subscription, 'pending', now() FROM core.event_subscriptions s WHERE s.event_type = p_type
  ON CONFLICT DO NOTHING;
  RETURN p_id;
END $fn$;
-- +goose StatementEnd

-- +goose StatementBegin
-- Enqueues one job of the calling plugin (transactional outbox). The name must carry the '<plugin>.' prefix and be
-- declared (jobs); module is forced to the plugin id. Returns NULL when deduplicated against an active job.
CREATE OR REPLACE FUNCTION core_api.enqueue_job(p_id uuid, p_name text, p_payload jsonb, p_run_at timestamptz,
    p_dedupe_key text, p_created_by uuid)
RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; v_id uuid;
BEGIN
  g := core.plugin_caller();
  IF NOT core.plugin_name_allowed(g, p_name, g.jobs) THEN
    RAISE EXCEPTION 'core_api.enqueue_job: job % not declared by plugin %', p_name, g.plugin_id USING ERRCODE = '42501';
  END IF;
  IF p_id IS NULL THEN
    p_id := gen_random_uuid();
  END IF;
  INSERT INTO core.jobs (id, name, module, payload, dedupe_key, status, run_at, created_by, created_at, updated_at)
  VALUES (p_id, p_name, g.plugin_id, coalesce(p_payload, '{}'::jsonb), p_dedupe_key, 'queued', coalesce(p_run_at, now()),
          p_created_by, now(), now())
  ON CONFLICT (name, dedupe_key) WHERE dedupe_key IS NOT NULL AND status IN ('queued','running') DO NOTHING
  RETURNING id INTO v_id;
  RETURN v_id;
END $fn$;
-- +goose StatementEnd

-- +goose StatementBegin
-- Sends one notification for the calling plugin (capability notify). Checks: capability; type '<plugin>.' prefixed;
-- recipient an existing, active, not anonymized user (never a group, a service account or an address); link empty or
-- a same-origin relative path (SEC-26: the core prefixes app.base_url in e-mail; an absolute or protocol-relative URL
-- is refused here, so a plugin cannot send phishing links); bounded sizes; per-plugin rate limit (notify_per_minute,
-- fixed one-minute window, refused with 54000 when exceeded). Delivery is a core job (notify.plugin_send, module
-- notify) committed with the caller's transaction: the core notify service then applies the user's preferences,
-- writes the inbox row and queues the e-mail exactly as for a core notification. Returns the job id.
CREATE OR REPLACE FUNCTION core_api.notify_send(p_user_id uuid, p_type text, p_title jsonb, p_body jsonb, p_link text, p_data jsonb)
RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; v_id uuid := gen_random_uuid(); v_sent int;
BEGIN
  g := core.plugin_caller();
  IF NOT g.notify THEN
    RAISE EXCEPTION 'core_api.notify_send: plugin % does not declare capabilities.notify', g.plugin_id USING ERRCODE = '42501';
  END IF;
  IF p_type IS NULL OR left(p_type, length(g.plugin_id) + 1) <> g.plugin_id || '.' OR p_type !~ '^[a-z0-9_.]{3,100}$' THEN
    RAISE EXCEPTION 'core_api.notify_send: type % is not prefixed %.', p_type, g.plugin_id USING ERRCODE = '42501';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM core.users u WHERE u.id = p_user_id AND u.status = 'active' AND u.anonymized_at IS NULL) THEN
    RAISE EXCEPTION 'core_api.notify_send: recipient is not an active user' USING ERRCODE = '22023';
  END IF;
  IF coalesce(p_link, '') <> '' AND (p_link !~ '^/([^/\\]|$)' OR p_link ~ '[[:space:][:cntrl:]\\]' OR length(p_link) > 2000) THEN
    RAISE EXCEPTION 'core_api.notify_send: link must be a relative path of the app' USING ERRCODE = '22023';
  END IF;
  IF length(coalesce(p_title, '{}')::text) > 4000 OR length(coalesce(p_body, '{}')::text) > 32000
     OR length(coalesce(p_data, '{}')::text) > 16000 THEN
    RAISE EXCEPTION 'core_api.notify_send: notification too large' USING ERRCODE = '22023';
  END IF;
  INSERT INTO core.plugin_notify_rate AS r (plugin_id, window_start, sent) VALUES (g.plugin_id, date_trunc('minute', now()), 1)
  ON CONFLICT (plugin_id) DO UPDATE SET
    sent = CASE WHEN r.window_start = date_trunc('minute', now()) THEN r.sent + 1 ELSE 1 END,
    window_start = date_trunc('minute', now())
  RETURNING sent INTO v_sent;
  IF v_sent > g.notify_per_minute THEN
    RAISE EXCEPTION 'core_api.notify_send: plugin % exceeded % notifications per minute', g.plugin_id, g.notify_per_minute
      USING ERRCODE = '54000';
  END IF;
  INSERT INTO core.jobs (id, name, module, payload, status, run_at, created_at, updated_at)
  VALUES (v_id, 'notify.plugin_send', 'notify', jsonb_build_object('plugin', g.plugin_id, 'user_id', p_user_id, 'type', p_type,
          'title', coalesce(p_title, '{}'::jsonb), 'body', coalesce(p_body, '{}'::jsonb), 'link', coalesce(p_link, ''),
          'data', coalesce(p_data, '{}'::jsonb)), 'queued', now(), now(), now());
  RETURN v_id;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.notify_send(uuid, text, jsonb, jsonb, text, jsonb) FROM PUBLIC;

REVOKE ALL ON FUNCTION core_api.audit_chain_head(), core_api.publish_event(uuid, text, jsonb),
    core_api.enqueue_job(uuid, text, jsonb, timestamptz, text, uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION core_api.audit_append(uuid, bigint, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid,
    text, jsonb, text, uuid, text, bytea, bytea, bytea, text, text, text, text, boolean) FROM PUBLIC;

-- +goose Down
DROP FUNCTION IF EXISTS core_api.notify_send(uuid, text, jsonb, jsonb, text, jsonb);
DROP TABLE IF EXISTS core.plugin_notify_rate;
DROP FUNCTION IF EXISTS core_api.enqueue_job(uuid, text, jsonb, timestamptz, text, uuid);
DROP FUNCTION IF EXISTS core_api.publish_event(uuid, text, jsonb);
DROP FUNCTION IF EXISTS core_api.audit_append(uuid, bigint, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid,
    text, jsonb, text, uuid, text, bytea, bytea, bytea, text, text, text, text, boolean);
DROP FUNCTION IF EXISTS core_api.audit_chain_head();
DROP FUNCTION IF EXISTS core.audit_changes_violation(jsonb, text[], boolean);
DROP FUNCTION IF EXISTS core.audit_is_flat(jsonb);
DROP FUNCTION IF EXISTS core.plugin_name_allowed(core.plugin_grants, text, text[]);
DROP FUNCTION IF EXISTS core.plugin_caller();
DROP VIEW IF EXISTS core_api.group_members_public;
DROP VIEW IF EXISTS core_api.groups_public;
DROP VIEW IF EXISTS core_api.users_public;
DROP TABLE IF EXISTS core.event_subscriptions;
DROP TABLE IF EXISTS core.plugin_grants;
DROP SCHEMA IF EXISTS core_api;
