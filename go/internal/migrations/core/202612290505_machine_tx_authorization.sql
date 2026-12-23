-- +goose Up
-- Machine authorization (machine_tx): host-issued machine proofs consumed by core_api.machine_require inside the
-- plugin's own transaction, machine credentials and their retirement triggers. core_api.human_require keeps the
-- 202612290504 locking and adds the recorded idle timeout and SQLSTATE WK401 for a missing elevation.
-- Rolling deploy: every statement is guarded (IF NOT EXISTS / OR REPLACE); a binary older than this migration writes
-- human proofs without idle_seconds, which the function accepts, and never provisions machine_tx.
-- Only a core connection can mint a proof. Even the random proof id is
-- useless on another connection, in another transaction or under another role.
ALTER TABLE core.human_tx_proofs ADD COLUMN IF NOT EXISTS idle_seconds integer;
ALTER TABLE core.plugin_grants ADD COLUMN IF NOT EXISTS machine_tx boolean NOT NULL DEFAULT false;
CREATE SEQUENCE IF NOT EXISTS core.machine_generation;
CREATE TABLE IF NOT EXISTS core.machine_credentials (
    plugin_id text NOT NULL REFERENCES core.plugins(id) ON DELETE CASCADE,
    runner_id uuid NOT NULL,
    service_account_id uuid NOT NULL REFERENCES core.service_accounts(id) ON DELETE CASCADE,
    owner_user_id uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    scope_kind text NOT NULL,
    scope_id uuid NOT NULL,
    env text NOT NULL,
    protocol text NOT NULL,
    generation bigint NOT NULL UNIQUE,
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    certificate_hash bytea UNIQUE CHECK (octet_length(certificate_hash) = 32),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    PRIMARY KEY (plugin_id, runner_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS machine_sa ON core.machine_credentials(service_account_id) WHERE revoked_at IS NULL;
CREATE TABLE IF NOT EXISTS core.machine_tx_proofs (
    id uuid PRIMARY KEY,
    plugin_id text NOT NULL,
    transaction_id bigint NOT NULL,
    action text NOT NULL CHECK (action IN ('require','enroll','revoke')),
    runner_id uuid NOT NULL,
    service_account_id uuid NOT NULL,
    scope_kind text NOT NULL,
    scope_id uuid NOT NULL,
    env text NOT NULL,
    protocol text NOT NULL,
    generation bigint NOT NULL,
    human_proof uuid,
    token_hash bytea,
    credential_expiry timestamptz,
    expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS machine_proofs_expiry ON core.machine_tx_proofs(expires_at);
REVOKE ALL ON core.machine_credentials, core.machine_tx_proofs FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') THEN
    GRANT USAGE ON SEQUENCE core.machine_generation TO webkit_app;
    GRANT SELECT, INSERT, DELETE ON core.machine_tx_proofs TO webkit_app;
    GRANT SELECT, UPDATE ON core.machine_credentials TO webkit_app;
    GRANT SELECT ON core.human_tx_proofs TO webkit_app;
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
  last_seen TIMESTAMPTZ;
BEGIN
  g := core.plugin_caller();
  SELECT g.human_tx AND enabled AND state = 'active' AND approved_capabilities -> 'human_tx' = 'true'::jsonb
    INTO active FROM core.plugins WHERE id = g.plugin_id FOR SHARE;
  IF NOT coalesce(active, FALSE) THEN
    RAISE EXCEPTION 'human authorization capability is inactive' USING ERRCODE = '42501';
  END IF;

  -- No lock yet: a refused proof stays unlocked so the host can delete it at once. The proof is bound to this
  -- transaction id, so no other transaction can consume it; the DELETE below takes the row.
  SELECT * INTO p FROM core.human_tx_proofs WHERE id = proof;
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
  -- FOR SHARE blocks a revocation (UPDATE or DELETE) until commit and lets concurrent checks share the rows.
  PERFORM 1 FROM core.group_members gm
   WHERE gm.user_id = p.user_id AND (gm.expires_at IS NULL OR gm.expires_at > now_at)
   ORDER BY gm.group_id FOR SHARE;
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
     ORDER BY rb.id FOR SHARE OF rb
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

  -- FOR KEY SHARE: a session is revoked by DELETE, which waits until commit; touching last_seen_at does not.
  SELECT s.elevated_until, s.last_seen_at INTO elevated_until, last_seen FROM core.sessions s
   WHERE s.id_hash = p.session_id_hash AND s.user_id = p.user_id AND s.state = 'active'
     AND s.expires_at > now_at FOR KEY SHARE;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'human session is inactive' USING ERRCODE = '42501';
  END IF;
  -- 202612290505: the idle timeout the host recorded on the proof is re-checked here (NULL = a proof written by a
  -- binary older than this migration: the middleware already checked idleness at request start).
  IF p.idle_seconds IS NOT NULL AND (p.idle_seconds <= 0 OR
     last_seen + make_interval(secs => p.idle_seconds) <= clock_timestamp()) THEN
    RAISE EXCEPTION 'human session is idle' USING ERRCODE = '42501';
  END IF;
  -- WK401 lets the host answer reauthentication_required instead of a plain permission denial.
  IF p.require_elevated AND (elevated_until IS NULL OR elevated_until <= now_at) THEN
    RAISE EXCEPTION 'reauthentication required' USING ERRCODE = 'WK401';
  END IF;
  -- FOR SHARE: a status change (lock, disable) waits until commit; an FK insert referencing the user (KEY SHARE)
  -- does not.
  PERFORM 1 FROM core.users u WHERE u.id = p.user_id AND u.status = 'active' FOR SHARE;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'human user is inactive' USING ERRCODE = '42501';
  END IF;

  DELETE FROM core.human_tx_proofs WHERE id = p.id AND transaction_id = txid_current();
  IF NOT FOUND THEN
    RAISE EXCEPTION 'invalid or expired human authorization proof' USING ERRCODE = '42501';
  END IF;
  RETURN p.user_id;
END
$fn$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core_api.machine_require(proof uuid) RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE
  g core.plugin_grants;
  p core.machine_tx_proofs;
  owner_id uuid;
  deadline timestamptz;
  hp core.human_tx_proofs;
  human_user uuid;
BEGIN
  g := core.plugin_caller();
  PERFORM 1 FROM core.plugins pl JOIN core.plugin_grants gr ON gr.plugin_id = pl.id
   WHERE pl.id = g.plugin_id AND gr.role_name = session_user AND gr.machine_tx AND pl.enabled AND pl.state = 'active'
     AND pl.approved_capabilities -> 'machine_tx' = 'true'::jsonb FOR SHARE;
  IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
  DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND transaction_id = txid_current()
    RETURNING * INTO p;
  IF NOT FOUND OR p.expires_at <= clock_timestamp() THEN RAISE insufficient_privilege; END IF;

  IF p.action = 'require' THEN
    SELECT least(c.expires_at, rb.expires_at, p.expires_at) INTO deadline
      FROM core.machine_credentials c
      JOIN core.service_accounts sa ON sa.id = c.service_account_id AND sa.status = 'active' AND sa.owner_user_id = c.owner_user_id
      JOIN core.users u ON u.id = c.owner_user_id AND u.status = 'active'
      JOIN core.role_bindings rb ON rb.subject_type = 'service_account' AND rb.subject_id = sa.id
         AND rb.scope_module = c.plugin_id AND rb.scope_kind = c.scope_kind AND rb.scope_id = c.scope_id
      JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_code = c.plugin_id || ':runner'
      JOIN core.permissions pm ON pm.code = rp.permission_code AND pm.module = c.plugin_id AND NOT pm.is_global_only
      WHERE c.plugin_id = p.plugin_id AND c.runner_id = p.runner_id AND c.service_account_id = p.service_account_id
        AND c.scope_kind = p.scope_kind AND c.scope_id = p.scope_id AND c.env = p.env AND c.protocol = p.protocol
        AND c.generation = p.generation AND c.revoked_at IS NULL AND c.certificate_hash IS NOT NULL
        AND (rb.expires_at IS NULL OR rb.expires_at > clock_timestamp())
      FOR SHARE;
    IF NOT FOUND OR deadline <= clock_timestamp() THEN RAISE insufficient_privilege; END IF;
  ELSE
    -- M-A: the human proof must be an elevated <plugin>:manage proof for exactly this credential scope, and it is
    -- consumed before any INSERT/UPDATE so a conflict never reveals anything before human authorization.
    SELECT * INTO hp FROM core.human_tx_proofs
     WHERE id = p.human_proof AND plugin_id = g.plugin_id AND transaction_id = txid_current();
    IF NOT FOUND OR hp.permission <> p.plugin_id || ':manage' OR hp.scope_module IS DISTINCT FROM p.plugin_id
       OR hp.scope_kind IS DISTINCT FROM p.scope_kind OR hp.scope_id IS DISTINCT FROM p.scope_id
       OR NOT hp.require_elevated THEN
      RAISE insufficient_privilege;
    END IF;
    human_user := core_api.human_require(p.human_proof);
    IF p.action = 'revoke' THEN
      UPDATE core.machine_credentials SET revoked_at = coalesce(revoked_at, clock_timestamp())
       WHERE plugin_id = p.plugin_id AND runner_id = p.runner_id AND service_account_id = p.service_account_id
        AND scope_kind = p.scope_kind AND scope_id = p.scope_id AND env = p.env AND protocol = p.protocol;
      IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    ELSE
      -- H-A: a user binds a runner only to a service account they own; another user's account is refused before
      -- it can occupy the machine_sa slot.
      SELECT sa.owner_user_id INTO owner_id FROM core.service_accounts sa JOIN core.users u ON u.id = sa.owner_user_id
       WHERE sa.id = p.service_account_id AND sa.owner_user_id = human_user AND sa.status = 'active' AND u.status = 'active' FOR SHARE;
      IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
      INSERT INTO core.machine_credentials AS c (plugin_id,runner_id,service_account_id,owner_user_id,scope_kind,scope_id,
          env,protocol,generation,token_hash,expires_at)
        VALUES(p.plugin_id,p.runner_id,p.service_account_id,owner_id,p.scope_kind,p.scope_id,p.env,p.protocol,
          p.generation,p.token_hash,p.credential_expiry)
        ON CONFLICT(plugin_id,runner_id) DO UPDATE SET generation = excluded.generation, token_hash = excluded.token_hash,
           certificate_hash = NULL, expires_at = excluded.expires_at, revoked_at = NULL
         WHERE c.revoked_at IS NOT NULL AND c.service_account_id = p.service_account_id AND c.owner_user_id = owner_id
           AND c.scope_kind = p.scope_kind AND c.scope_id = p.scope_id AND c.env = p.env AND c.protocol = p.protocol;
      IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    END IF;
  END IF;
  RETURN p.runner_id;
END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.machine_require(uuid) FROM PUBLIC;

-- Disable followed by re-enable must never revive earlier credentials.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.machine_retire() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
BEGIN
  IF TG_TABLE_NAME = 'plugins' THEN
    UPDATE core.machine_credentials SET revoked_at = clock_timestamp() WHERE plugin_id = OLD.id AND revoked_at IS NULL;
  ELSIF TG_TABLE_NAME = 'plugin_grants' THEN
    UPDATE core.machine_credentials SET revoked_at = clock_timestamp() WHERE plugin_id = OLD.plugin_id AND revoked_at IS NULL;
  ELSIF TG_TABLE_NAME = 'service_accounts' THEN
    UPDATE core.machine_credentials SET revoked_at = clock_timestamp() WHERE service_account_id = OLD.id AND revoked_at IS NULL;
  ELSE
    UPDATE core.machine_credentials SET revoked_at = clock_timestamp() WHERE owner_user_id = OLD.id AND revoked_at IS NULL;
  END IF;
  RETURN NEW;
END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.machine_retire() FROM PUBLIC;
DROP TRIGGER IF EXISTS retire_machine_plugin ON core.plugins;
-- Only an operator decision retires credentials: disabling the plugin or dropping the machine_tx approval. A transient
-- state (tripped, failed, missing on a replica during a rolling deploy, pending_approval) does not: machine_require
-- joins pl.state = 'active', so such a plugin cannot use its credentials until it is active again.
CREATE TRIGGER retire_machine_plugin AFTER UPDATE ON core.plugins FOR EACH ROW
  WHEN (NOT NEW.enabled OR (NEW.approved_capabilities -> 'machine_tx') IS DISTINCT FROM 'true'::jsonb)
  EXECUTE FUNCTION core.machine_retire();
-- The runtime role cannot lock plugin_grants directly. These triggers serialize
-- credential retirement with the credential row lock held during issuance.
DROP TRIGGER IF EXISTS retire_machine_grant ON core.plugin_grants;
CREATE TRIGGER retire_machine_grant AFTER UPDATE OF machine_tx ON core.plugin_grants FOR EACH ROW
  WHEN (OLD.machine_tx AND NOT NEW.machine_tx) EXECUTE FUNCTION core.machine_retire();
DROP TRIGGER IF EXISTS retire_machine_grant_delete ON core.plugin_grants;
CREATE TRIGGER retire_machine_grant_delete AFTER DELETE ON core.plugin_grants FOR EACH ROW
  EXECUTE FUNCTION core.machine_retire();
DROP TRIGGER IF EXISTS retire_machine_sa ON core.service_accounts;
CREATE TRIGGER retire_machine_sa AFTER UPDATE ON core.service_accounts FOR EACH ROW
  WHEN (NEW.status <> 'active' OR NEW.owner_user_id <> OLD.owner_user_id) EXECUTE FUNCTION core.machine_retire();
DROP TRIGGER IF EXISTS retire_machine_owner ON core.users;
CREATE TRIGGER retire_machine_owner AFTER UPDATE ON core.users FOR EACH ROW
  WHEN (NEW.status <> 'active') EXECUTE FUNCTION core.machine_retire();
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
  IF g.machine_tx AND coalesce(a -> 'machine_tx' = 'true'::jsonb, false) THEN caps := caps || 'machine_tx'::text; END IF;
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
    ('core_api.machine_require(uuid)', 'machine_tx'),
    ('core_api.human_require(uuid)', 'human_tx')
  ) m(signature, capability)
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_function_grants() FROM PUBLIC;


-- +goose Down
DROP TRIGGER IF EXISTS retire_machine_grant_delete ON core.plugin_grants;
DROP TRIGGER IF EXISTS retire_machine_grant ON core.plugin_grants;
DROP TRIGGER IF EXISTS retire_machine_owner ON core.users;
DROP TRIGGER IF EXISTS retire_machine_sa ON core.service_accounts;
DROP TRIGGER IF EXISTS retire_machine_plugin ON core.plugins;
DROP FUNCTION IF EXISTS core.machine_retire();
DROP FUNCTION IF EXISTS core_api.machine_require(uuid);
DROP TABLE IF EXISTS core.machine_tx_proofs, core.machine_credentials;
DROP SEQUENCE IF EXISTS core.machine_generation;
ALTER TABLE core.plugin_grants DROP COLUMN IF EXISTS machine_tx;
ALTER TABLE core.human_tx_proofs DROP COLUMN IF EXISTS idle_seconds;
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

  -- No lock yet: a refused proof stays unlocked so the host can delete it at once. The proof is bound to this
  -- transaction id, so no other transaction can consume it; the DELETE below takes the row.
  SELECT * INTO p FROM core.human_tx_proofs WHERE id = proof;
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
  -- FOR SHARE blocks a revocation (UPDATE or DELETE) until commit and lets concurrent checks share the rows.
  PERFORM 1 FROM core.group_members gm
   WHERE gm.user_id = p.user_id AND (gm.expires_at IS NULL OR gm.expires_at > now_at)
   ORDER BY gm.group_id FOR SHARE;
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
     ORDER BY rb.id FOR SHARE OF rb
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

  -- FOR KEY SHARE: a session is revoked by DELETE, which waits until commit; touching last_seen_at does not.
  SELECT s.elevated_until INTO elevated_until FROM core.sessions s
   WHERE s.id_hash = p.session_id_hash AND s.user_id = p.user_id AND s.state = 'active'
     AND s.expires_at > now_at FOR KEY SHARE;
  IF NOT FOUND OR (p.require_elevated AND (elevated_until IS NULL OR elevated_until <= now_at)) THEN
    RAISE EXCEPTION 'human session is inactive or not elevated' USING ERRCODE = '42501';
  END IF;
  -- FOR SHARE: a status change (lock, disable) waits until commit; an FK insert referencing the user (KEY SHARE)
  -- does not.
  PERFORM 1 FROM core.users u WHERE u.id = p.user_id AND u.status = 'active' FOR SHARE;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'human user is inactive' USING ERRCODE = '42501';
  END IF;

  DELETE FROM core.human_tx_proofs WHERE id = p.id AND transaction_id = txid_current();
  IF NOT FOUND THEN
    RAISE EXCEPTION 'invalid or expired human authorization proof' USING ERRCODE = '42501';
  END IF;
  RETURN p.user_id;
END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.human_require(uuid) FROM PUBLIC;

-- Restore the 202612290503 definitions (unchanged by 202612290504).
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
