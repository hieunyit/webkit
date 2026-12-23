-- +goose Up
-- CH05: single-use, transaction-bound human authorization proofs for isolated plugin writes.
ALTER TABLE core.plugin_grants ADD COLUMN IF NOT EXISTS human_tx BOOLEAN NOT NULL DEFAULT FALSE;
CREATE TABLE IF NOT EXISTS core.human_tx_proofs (
    id UUID PRIMARY KEY,
    plugin_id TEXT NOT NULL,
    transaction_id BIGINT NOT NULL,
    user_id UUID NOT NULL,
    session_id_hash BYTEA NOT NULL CHECK (octet_length(session_id_hash) = 32),
    permission TEXT NOT NULL,
    scope_module TEXT,
    scope_kind TEXT,
    scope_id UUID,
    require_elevated BOOLEAN NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    CHECK ((scope_module IS NULL) = (scope_kind IS NULL)),
    CHECK ((scope_module IS NULL) = (scope_id IS NULL))
);
CREATE INDEX IF NOT EXISTS human_tx_proofs_expiry ON core.human_tx_proofs (expires_at);
REVOKE ALL ON core.human_tx_proofs FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') THEN
    GRANT INSERT, DELETE ON core.human_tx_proofs TO webkit_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core_api.human_require(proof UUID) RETURNS UUID
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE
  g core.plugin_grants;
  p core.human_tx_proofs%ROWTYPE;
  active BOOLEAN;
  global_only BOOLEAN;
  permission_module TEXT;
  now_at TIMESTAMPTZ;
  group_ids UUID[];
  binding RECORD;
  allowed BOOLEAN := FALSE;
  elevated_until TIMESTAMPTZ;
BEGIN
  g := core.plugin_caller();
  SELECT g.human_tx AND enabled AND state = 'active' AND approved_capabilities -> 'human_tx' = 'true'::jsonb
    INTO active FROM core.plugins WHERE id = g.plugin_id FOR SHARE;
  IF NOT coalesce(active, FALSE) THEN
    RAISE EXCEPTION 'human authorization capability is inactive' USING ERRCODE = '42501';
  END IF;

  SELECT * INTO p FROM core.human_tx_proofs WHERE id = proof FOR UPDATE;
  IF NOT FOUND OR p.plugin_id <> g.plugin_id OR p.transaction_id <> txid_current()
     OR p.expires_at <= clock_timestamp() THEN
    RAISE EXCEPTION 'invalid or expired human authorization proof' USING ERRCODE = '42501';
  END IF;

  now_at := clock_timestamp();
  SELECT is_global_only, module INTO global_only, permission_module
    FROM core.permissions WHERE code = p.permission FOR KEY SHARE;
  IF NOT FOUND OR permission_module <> g.plugin_id OR (global_only AND p.scope_id IS NOT NULL) THEN
    RAISE EXCEPTION 'permission does not match the authorized scope' USING ERRCODE = '42501';
  END IF;

  -- Lock the rows that make a direct or group based permission effective. A revocation that commits first is seen
  -- as missing; a check that locks first holds the relevant rows through the plugin's commit.
  PERFORM 1 FROM core.group_members gm
   WHERE gm.user_id = p.user_id AND (gm.expires_at IS NULL OR gm.expires_at > now_at)
   ORDER BY gm.group_id FOR UPDATE;
  SELECT coalesce(array_agg(gm.group_id ORDER BY gm.group_id), '{}'::uuid[]) INTO group_ids
    FROM core.group_members gm WHERE gm.user_id = p.user_id AND (gm.expires_at IS NULL OR gm.expires_at > now_at);

  FOR binding IN
    SELECT rb.id, rb.role_id, r.code AS role_code
      FROM core.role_bindings rb JOIN core.roles r ON r.id = rb.role_id
     WHERE ((rb.subject_type = 'user' AND rb.subject_id = p.user_id)
        OR (rb.subject_type = 'group' AND rb.subject_id = ANY(group_ids)))
       AND (rb.expires_at IS NULL OR rb.expires_at > now_at)
       AND ((p.scope_id IS NULL AND rb.scope_id IS NULL)
         OR (p.scope_id IS NOT NULL AND (rb.scope_id IS NULL OR
             (rb.scope_module = p.scope_module AND rb.scope_kind = p.scope_kind AND rb.scope_id = p.scope_id))))
     ORDER BY rb.id FOR UPDATE OF rb
  LOOP
    IF binding.role_code = 'super_admin' THEN
      allowed := TRUE;
      EXIT;
    END IF;
    PERFORM 1 FROM core.role_permissions rp
      WHERE rp.role_id = binding.role_id AND rp.permission_code = p.permission FOR KEY SHARE;
    IF FOUND THEN
      allowed := TRUE;
      EXIT;
    END IF;
  END LOOP;
  IF NOT allowed THEN
    RAISE EXCEPTION 'human authorization permission revoked or missing' USING ERRCODE = '42501';
  END IF;

  SELECT s.elevated_until INTO elevated_until FROM core.sessions s
   WHERE s.id_hash = p.session_id_hash AND s.user_id = p.user_id AND s.state = 'active'
     AND s.expires_at > now_at FOR UPDATE;
  IF NOT FOUND OR (p.require_elevated AND (elevated_until IS NULL OR elevated_until <= now_at)) THEN
    RAISE EXCEPTION 'human session is inactive or not elevated' USING ERRCODE = '42501';
  END IF;
  PERFORM 1 FROM core.users u WHERE u.id = p.user_id AND u.status = 'active' FOR UPDATE;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'human user is inactive' USING ERRCODE = '42501';
  END IF;

  DELETE FROM core.human_tx_proofs WHERE id = p.id;
  RETURN p.user_id;
END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.human_require(uuid) FROM PUBLIC;

-- Include the new boolean capability in plugin role reconciliation; otherwise a correct explicit grant would be
-- revoked on the next plugin_core_api_apply run. No core.plugin_grants column is needed because approval is in core.plugins.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_core_api_allowed(p_plugin text) RETURNS text[]
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb; caps text[] := '{}'; reads text[];
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE plugin_id = p_plugin;
  IF NOT FOUND THEN RETURN '{}'; END IF;
  reads := g.core_read;
  SELECT p.approved_capabilities INTO a FROM core.plugins p WHERE p.id = p_plugin;
  a := coalesce(a, '{}'::jsonb);
  g.audit_actions := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
  g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
  g.jobs := core.plugin_approved_list(g.jobs, a -> 'jobs');
  g.notify := g.notify AND coalesce(a -> 'notify' = 'true'::jsonb, false);
  reads := core.plugin_approved_list(g.core_read, a -> 'core_read');
  IF cardinality(g.audit_actions) > 0 THEN caps := caps || 'audit_actions'::text; END IF;
  IF cardinality(g.events_publish) > 0 THEN caps := caps || 'events_publish'::text; END IF;
  IF cardinality(g.jobs) > 0 THEN caps := caps || 'jobs'::text; END IF;
  IF g.notify THEN caps := caps || 'notify'::text; END IF;
  IF g.human_tx AND coalesce(a -> 'human_tx' = 'true'::jsonb, false) THEN caps := caps || 'human_tx'::text; END IF;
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
CREATE OR REPLACE FUNCTION core.core_api_function_grants() RETURNS TABLE (signature text, fn regprocedure, capability text)
LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT m.signature, to_regprocedure(m.signature), m.capability FROM (VALUES
    ('core_api.publish_event(uuid, text, jsonb)', 'events_publish'),
    ('core_api.enqueue_job(uuid, text, jsonb, timestamptz, text, uuid)', 'jobs'),
    ('core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text, jsonb, text, uuid, text, bytea, text, text, text, text, boolean, bytea)', 'audit_actions'),
    ('core_api.notify_send(uuid, text, jsonb, jsonb, text, jsonb)', 'notify'),
    ('core_api.users_search(text, text, uuid, integer)', 'core_read:users_directory'),
    ('core_api.users_page(text, uuid, integer)', 'core_read:users_directory'),
    ('core_api.groups_search(text, text, uuid, integer)', 'core_read:groups_public'),
    ('core_api.groups_page(text, uuid, integer)', 'core_read:groups_public'),
    ('core_api.group_members_page(uuid, uuid, integer)', 'core_read:group_members_public'),
    ('core_api.user_groups_page(uuid, uuid, integer)', 'core_read:group_members_public'),
    ('core_api.group_has_member(uuid, uuid)', 'core_read:group_members_public'),
    ('core_api.stats_audit_range(date, date)', 'core_read:stats_audit_daily'),
    ('core_api.stats_logins_range(date, date)', 'core_read:stats_logins_daily'),
    ('core_api.human_require(uuid)', 'human_tx')
  ) m(signature, capability)
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_function_grants() FROM PUBLIC;

-- +goose Down
DROP FUNCTION IF EXISTS core_api.human_require(uuid);
-- Restore the prior capability reconciliation function without human_tx.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_core_api_allowed(p_plugin text) RETURNS text[]
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb; caps text[] := '{}'; reads text[];
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE plugin_id = p_plugin;
  IF NOT FOUND THEN RETURN '{}'; END IF;
  reads := g.core_read;
  SELECT p.approved_capabilities INTO a FROM core.plugins p WHERE p.id = p_plugin;
  a := coalesce(a, '{}'::jsonb);
  g.audit_actions := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
  g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
  g.jobs := core.plugin_approved_list(g.jobs, a -> 'jobs');
  g.notify := g.notify AND coalesce(a -> 'notify' = 'true'::jsonb, false);
  reads := core.plugin_approved_list(g.core_read, a -> 'core_read');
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
-- Restore the prior function-grant catalogue without human_require.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.core_api_function_grants() RETURNS TABLE (signature text, fn regprocedure, capability text)
LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT m.signature, to_regprocedure(m.signature), m.capability FROM (VALUES
    ('core_api.publish_event(uuid, text, jsonb)', 'events_publish'),
    ('core_api.enqueue_job(uuid, text, jsonb, timestamptz, text, uuid)', 'jobs'),
    ('core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text, jsonb, text, uuid, text, bytea, text, text, text, text, boolean, bytea)', 'audit_actions'),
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
DROP TABLE IF EXISTS core.human_tx_proofs;
ALTER TABLE core.plugin_grants DROP COLUMN IF EXISTS human_tx;
