-- +goose Up
-- core_api.machine_require (action 'require') takes one row lock instead of eight. It used to lock FOR SHARE the
-- plugin, grant, credential, service account, owner, binding, role permission and permission rows: eight heap lock
-- WAL records per call, and under load a new multixact on every row shared by all runners of a plugin (plugin, grant,
-- owner, role permission, permission). Now it locks the credential row first and reads the other rows after that
-- lock, in later statements (READ COMMITTED: each sees every transaction committed before it started). The argument
-- needs READ COMMITTED, which the host enforces before it writes a proof (auth.machineAdapter.consume); under
-- REPEATABLE READ a fence that only locks would not raise a serialization error and the later reads would be stale.
--
-- The guarantee is unchanged: a change that would make the check fail either committed before the check read it
-- (and is seen), or waits until the machine transaction ends. Every such change takes a row lock on the affected
-- credential rows, which conflicts with the FOR SHARE lock that machine_require holds through commit:
--   * plugin disabled or machine_tx approval dropped, grant machine_tx removed or grant deleted, service account
--     disabled or owner changed, owner not active: core.machine_retire already revokes (UPDATE) the credentials;
--   * plugin or service account deleted: ON DELETE CASCADE deletes the credentials (the owner cannot be deleted while
--     it owns the service account: service_accounts_owner_user_id_fkey);
--   * plugin state leaving 'active', grant role or plugin changed, service-account binding updated or deleted,
--     '<plugin>:runner' role permission or permission updated or deleted: core.machine_fence (below) locks the
--     plugin's (or the service account's) live credentials FOR NO KEY UPDATE, without revoking them;
--   * TRUNCATE of any of these tables waits for the ACCESS SHARE lock of the machine transaction's reads.
-- The enroll and revoke branches keep their locks (rare, administrator writes).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.machine_fence() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
BEGIN
  IF TG_TABLE_NAME = 'plugins' THEN
    PERFORM 1 FROM core.machine_credentials WHERE plugin_id = OLD.id AND revoked_at IS NULL
     ORDER BY plugin_id, runner_id FOR NO KEY UPDATE;
  ELSIF TG_TABLE_NAME = 'plugin_grants' THEN
    PERFORM 1 FROM core.machine_credentials WHERE plugin_id = OLD.plugin_id AND revoked_at IS NULL
     ORDER BY plugin_id, runner_id FOR NO KEY UPDATE;
  ELSIF TG_TABLE_NAME = 'permissions' THEN
    PERFORM 1 FROM core.machine_credentials WHERE plugin_id = left(OLD.code, -7) AND revoked_at IS NULL
     ORDER BY plugin_id, runner_id FOR NO KEY UPDATE;
  ELSIF TG_TABLE_NAME = 'role_permissions' THEN
    PERFORM 1 FROM core.machine_credentials WHERE plugin_id = left(OLD.permission_code, -7) AND revoked_at IS NULL
     ORDER BY plugin_id, runner_id FOR NO KEY UPDATE;
  ELSE -- role_bindings of a service account
    PERFORM 1 FROM core.machine_credentials WHERE service_account_id = OLD.subject_id AND revoked_at IS NULL
     ORDER BY plugin_id, runner_id FOR NO KEY UPDATE;
  END IF;
  RETURN NULL;
END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.machine_fence() FROM PUBLIC;

-- Only the columns machine_require reads; a no-op upsert (SyncPermissions at start) or an unrelated column does not
-- fence. The retire triggers of 202612290505 cover enabled, approved machine_tx, grant machine_tx and deletion.
DROP TRIGGER IF EXISTS fence_machine_plugin ON core.plugins;
-- Only a plugin leaving 'active' can turn a passing check into a refusal: a check never passes while it is not active.
CREATE TRIGGER fence_machine_plugin AFTER UPDATE ON core.plugins FOR EACH ROW
  WHEN ((OLD.state = 'active' AND NEW.state IS DISTINCT FROM 'active') OR OLD.id IS DISTINCT FROM NEW.id)
  EXECUTE FUNCTION core.machine_fence();
DROP TRIGGER IF EXISTS fence_machine_grant ON core.plugin_grants;
CREATE TRIGGER fence_machine_grant AFTER UPDATE ON core.plugin_grants FOR EACH ROW
  WHEN (OLD.role_name IS DISTINCT FROM NEW.role_name OR OLD.plugin_id IS DISTINCT FROM NEW.plugin_id)
  EXECUTE FUNCTION core.machine_fence();
DROP TRIGGER IF EXISTS fence_machine_permission ON core.permissions;
CREATE TRIGGER fence_machine_permission AFTER UPDATE ON core.permissions FOR EACH ROW
  WHEN (OLD.code LIKE '%:runner' AND (OLD.code IS DISTINCT FROM NEW.code OR OLD.module IS DISTINCT FROM NEW.module
        OR OLD.is_global_only IS DISTINCT FROM NEW.is_global_only))
  EXECUTE FUNCTION core.machine_fence();
DROP TRIGGER IF EXISTS fence_machine_permission_delete ON core.permissions;
CREATE TRIGGER fence_machine_permission_delete AFTER DELETE ON core.permissions FOR EACH ROW
  WHEN (OLD.code LIKE '%:runner') EXECUTE FUNCTION core.machine_fence();
DROP TRIGGER IF EXISTS fence_machine_role_permission ON core.role_permissions;
CREATE TRIGGER fence_machine_role_permission AFTER UPDATE ON core.role_permissions FOR EACH ROW
  WHEN (OLD.permission_code LIKE '%:runner' AND (OLD.permission_code IS DISTINCT FROM NEW.permission_code
        OR OLD.role_id IS DISTINCT FROM NEW.role_id))
  EXECUTE FUNCTION core.machine_fence();
DROP TRIGGER IF EXISTS fence_machine_role_permission_delete ON core.role_permissions;
CREATE TRIGGER fence_machine_role_permission_delete AFTER DELETE ON core.role_permissions FOR EACH ROW
  WHEN (OLD.permission_code LIKE '%:runner') EXECUTE FUNCTION core.machine_fence();
DROP TRIGGER IF EXISTS fence_machine_binding ON core.role_bindings;
CREATE TRIGGER fence_machine_binding AFTER UPDATE ON core.role_bindings FOR EACH ROW
  WHEN (OLD.subject_type = 'service_account' AND (OLD.subject_type IS DISTINCT FROM NEW.subject_type
        OR OLD.subject_id IS DISTINCT FROM NEW.subject_id OR OLD.role_id IS DISTINCT FROM NEW.role_id
        OR OLD.scope_module IS DISTINCT FROM NEW.scope_module OR OLD.scope_kind IS DISTINCT FROM NEW.scope_kind
        OR OLD.scope_id IS DISTINCT FROM NEW.scope_id OR OLD.expires_at IS DISTINCT FROM NEW.expires_at))
  EXECUTE FUNCTION core.machine_fence();
DROP TRIGGER IF EXISTS fence_machine_binding_delete ON core.role_bindings;
CREATE TRIGGER fence_machine_binding_delete AFTER DELETE ON core.role_bindings FOR EACH ROW
  WHEN (OLD.subject_type = 'service_account') EXECUTE FUNCTION core.machine_fence();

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
  cred_expiry timestamptz;
  cred_owner uuid;
BEGIN
  g := core.plugin_caller();
  DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND transaction_id = txid_current()
    RETURNING * INTO p;
  IF NOT FOUND OR p.expires_at <= clock_timestamp() THEN RAISE insufficient_privilege; END IF;

  IF p.action = 'require' THEN
    -- The credential row lock comes first: every statement below reads after it (see the header of 202612290930).
    -- Same conditions and error as 202612290506; only the FOR SHARE clauses of the other rows are gone.
    SELECT c.expires_at, c.owner_user_id INTO cred_expiry, cred_owner FROM core.machine_credentials c
     WHERE c.plugin_id = p.plugin_id AND c.runner_id = p.runner_id AND c.service_account_id = p.service_account_id
       AND c.scope_kind = p.scope_kind AND c.scope_id = p.scope_id AND c.env = p.env AND c.protocol = p.protocol
       AND c.generation = p.generation AND c.revoked_at IS NULL AND c.certificate_hash IS NOT NULL
     FOR SHARE;
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    PERFORM 1 FROM core.plugins pl JOIN core.plugin_grants gr ON gr.plugin_id = pl.id
     WHERE pl.id = g.plugin_id AND gr.role_name = session_user AND gr.machine_tx AND pl.enabled AND pl.state = 'active'
       AND pl.approved_capabilities -> 'machine_tx' = 'true'::jsonb;
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    PERFORM 1 FROM core.service_accounts sa
     WHERE sa.id = p.service_account_id AND sa.status = 'active' AND sa.owner_user_id = cred_owner;
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    PERFORM 1 FROM core.users u WHERE u.id = cred_owner AND u.status = 'active';
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    SELECT least(cred_expiry, rb.expires_at, p.expires_at) INTO deadline
      FROM core.role_bindings rb
      JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_code = p.plugin_id || ':runner'
      JOIN core.permissions pm ON pm.code = rp.permission_code AND pm.module = p.plugin_id AND NOT pm.is_global_only
      WHERE rb.subject_type = 'service_account' AND rb.subject_id = p.service_account_id
        AND rb.scope_module = p.plugin_id AND rb.scope_kind = p.scope_kind AND rb.scope_id = p.scope_id
        AND (rb.expires_at IS NULL OR rb.expires_at > clock_timestamp());
    IF NOT FOUND OR deadline <= clock_timestamp() THEN RAISE insufficient_privilege; END IF;
  ELSE
    PERFORM 1 FROM core.plugins pl JOIN core.plugin_grants gr ON gr.plugin_id = pl.id
     WHERE pl.id = g.plugin_id AND gr.role_name = session_user AND gr.machine_tx AND pl.enabled AND pl.state = 'active'
       AND pl.approved_capabilities -> 'machine_tx' = 'true'::jsonb FOR SHARE;
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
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

-- +goose Down
-- Restore the 202612290506 body (locks every row) before dropping the fences it does not need.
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
  cred_expiry timestamptz;
  cred_owner uuid;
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
    SELECT c.expires_at, c.owner_user_id INTO cred_expiry, cred_owner FROM core.machine_credentials c
     WHERE c.plugin_id = p.plugin_id AND c.runner_id = p.runner_id AND c.service_account_id = p.service_account_id
       AND c.scope_kind = p.scope_kind AND c.scope_id = p.scope_id AND c.env = p.env AND c.protocol = p.protocol
       AND c.generation = p.generation AND c.revoked_at IS NULL AND c.certificate_hash IS NOT NULL
     FOR SHARE;
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    PERFORM 1 FROM core.service_accounts sa
     WHERE sa.id = p.service_account_id AND sa.status = 'active' AND sa.owner_user_id = cred_owner FOR SHARE;
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    PERFORM 1 FROM core.users u WHERE u.id = cred_owner AND u.status = 'active' FOR SHARE;
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    SELECT least(cred_expiry, rb.expires_at, p.expires_at) INTO deadline
      FROM core.role_bindings rb
      JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_code = p.plugin_id || ':runner'
      JOIN core.permissions pm ON pm.code = rp.permission_code AND pm.module = p.plugin_id AND NOT pm.is_global_only
      WHERE rb.subject_type = 'service_account' AND rb.subject_id = p.service_account_id
        AND rb.scope_module = p.plugin_id AND rb.scope_kind = p.scope_kind AND rb.scope_id = p.scope_id
        AND (rb.expires_at IS NULL OR rb.expires_at > clock_timestamp())
      FOR SHARE;
    IF NOT FOUND OR deadline <= clock_timestamp() THEN RAISE insufficient_privilege; END IF;
  ELSE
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
DROP TRIGGER IF EXISTS fence_machine_binding_delete ON core.role_bindings;
DROP TRIGGER IF EXISTS fence_machine_binding ON core.role_bindings;
DROP TRIGGER IF EXISTS fence_machine_role_permission_delete ON core.role_permissions;
DROP TRIGGER IF EXISTS fence_machine_role_permission ON core.role_permissions;
DROP TRIGGER IF EXISTS fence_machine_permission_delete ON core.permissions;
DROP TRIGGER IF EXISTS fence_machine_permission ON core.permissions;
DROP TRIGGER IF EXISTS fence_machine_grant ON core.plugin_grants;
DROP TRIGGER IF EXISTS fence_machine_plugin ON core.plugins;
DROP FUNCTION IF EXISTS core.machine_fence();
