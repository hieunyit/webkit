-- +goose Up
-- Runner identity managed by the core. A runner enrolled by a plugin no longer needs a service account that the
-- enrolling user owns and binds to <plugin>:runner: the machine credential itself is the identity, and it holds exactly
-- <plugin>:runner on the credential's scope, implied by the enrollment. The plugin must still declare that permission
-- (scoped, not global-only).
--
-- Who may enroll or revoke: a user who holds <plugin>:manage on exactly that scope (the human proof consumed here). No
-- role binding is created, so no one gains a permission they could hand on.
--
-- Lifetime: the credential belongs to the scope, not to the user who enrolled it. It ends when the plugin revokes it,
-- when it expires without renewal, or when the operator disables the plugin or withdraws machine_tx (machine_retire).
-- Disabling the enrolling user does not end it. enrolled_by records that user (no foreign key: the audit trail
-- already names them, and the row must outlive them).
--
-- service_account_id and owner_user_id stay (expand-only) but are no longer written; their retirement triggers go.
-- require_elevated of the human proof is no longer checked here: the host refuses an enrollment intent without
-- RequireElevated, and writes require_elevated only when policies.step_up is on (core_api.human_require enforces it).
ALTER TABLE core.machine_credentials ALTER COLUMN service_account_id DROP NOT NULL, ALTER COLUMN owner_user_id DROP NOT NULL;
ALTER TABLE core.machine_credentials ADD COLUMN IF NOT EXISTS enrolled_by uuid;
ALTER TABLE core.machine_tx_proofs ALTER COLUMN service_account_id DROP NOT NULL;
DROP TRIGGER IF EXISTS retire_machine_sa ON core.service_accounts;
DROP TRIGGER IF EXISTS retire_machine_owner ON core.users;
-- The fences of 202612290930 on role bindings and role permissions guarded the service-account binding; the
-- credential no longer depends on them. The plugin, grant and permission fences stay.
DROP TRIGGER IF EXISTS fence_machine_role_permission ON core.role_permissions;
DROP TRIGGER IF EXISTS fence_machine_role_permission_delete ON core.role_permissions;
DROP TRIGGER IF EXISTS fence_machine_binding ON core.role_bindings;
DROP TRIGGER IF EXISTS fence_machine_binding_delete ON core.role_bindings;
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
  END IF;
  RETURN NULL;
END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.machine_fence() FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.machine_retire() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
BEGIN
  IF TG_TABLE_NAME = 'plugins' THEN
    UPDATE core.machine_credentials SET revoked_at = clock_timestamp() WHERE plugin_id = OLD.id AND revoked_at IS NULL;
  ELSIF TG_TABLE_NAME = 'plugin_grants' THEN
    UPDATE core.machine_credentials SET revoked_at = clock_timestamp() WHERE plugin_id = OLD.plugin_id AND revoked_at IS NULL;
  END IF;
  RETURN NEW;
END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.machine_retire() FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core_api.machine_require(proof uuid) RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE
  g core.plugin_grants;
  p core.machine_tx_proofs;
  hp core.human_tx_proofs;
  human_user uuid;
  cred_expiry timestamptz;
BEGIN
  g := core.plugin_caller();
  -- See 202612291000: the credential lock orders this check before any change only under READ COMMITTED.
  IF current_setting('transaction_isolation') <> 'read committed' THEN
    RAISE EXCEPTION 'machine_tx: the plugin transaction must use READ COMMITTED isolation'
      USING ERRCODE = 'inappropriate_isolation_level_for_branch_transaction', DETAIL = current_setting('transaction_isolation');
  END IF;
  DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id
    AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 'require' AND human_proof IS NULL))
    RETURNING * INTO p;
  IF NOT FOUND OR p.expires_at <= clock_timestamp() THEN RAISE insufficient_privilege; END IF;

  IF p.action = 'require' THEN
    -- The credential row lock comes first: every statement below reads after it (see 202612290930).
    SELECT c.expires_at INTO cred_expiry FROM core.machine_credentials c
     WHERE c.plugin_id = p.plugin_id AND c.runner_id = p.runner_id
       AND c.scope_kind = p.scope_kind AND c.scope_id = p.scope_id AND c.env = p.env AND c.protocol = p.protocol
       AND c.generation = p.generation AND c.revoked_at IS NULL AND c.certificate_hash IS NOT NULL
     FOR SHARE;
    IF NOT FOUND OR least(cred_expiry, p.expires_at) <= clock_timestamp() THEN RAISE insufficient_privilege; END IF;
    PERFORM 1 FROM core.plugins pl JOIN core.plugin_grants gr ON gr.plugin_id = pl.id
     WHERE pl.id = g.plugin_id AND gr.role_name = session_user AND gr.machine_tx AND pl.enabled AND pl.state = 'active'
       AND pl.approved_capabilities -> 'machine_tx' = 'true'::jsonb;
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    -- The implied permission: the plugin still declares <plugin>:runner as a scoped permission.
    PERFORM 1 FROM core.permissions pm
     WHERE pm.code = p.plugin_id || ':runner' AND pm.module = p.plugin_id AND NOT pm.is_global_only;
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
  ELSE
    PERFORM 1 FROM core.plugins pl JOIN core.plugin_grants gr ON gr.plugin_id = pl.id
     WHERE pl.id = g.plugin_id AND gr.role_name = session_user AND gr.machine_tx AND pl.enabled AND pl.state = 'active'
       AND pl.approved_capabilities -> 'machine_tx' = 'true'::jsonb FOR SHARE;
    IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    -- The human proof must be a <plugin>:manage proof for exactly this credential scope, consumed before any
    -- INSERT/UPDATE so a conflict never reveals anything before human authorization.
    SELECT * INTO hp FROM core.human_tx_proofs
     WHERE id = p.human_proof AND plugin_id = g.plugin_id AND transaction_id = txid_current();
    IF NOT FOUND OR hp.permission <> p.plugin_id || ':manage' OR hp.scope_module IS DISTINCT FROM p.plugin_id
       OR hp.scope_kind IS DISTINCT FROM p.scope_kind OR hp.scope_id IS DISTINCT FROM p.scope_id THEN
      RAISE insufficient_privilege;
    END IF;
    human_user := core_api.human_require(p.human_proof);
    IF p.action = 'revoke' THEN
      UPDATE core.machine_credentials SET revoked_at = coalesce(revoked_at, clock_timestamp())
       WHERE plugin_id = p.plugin_id AND runner_id = p.runner_id
        AND scope_kind = p.scope_kind AND scope_id = p.scope_id AND env = p.env AND protocol = p.protocol;
      IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
    ELSE
      PERFORM 1 FROM core.permissions pm
       WHERE pm.code = p.plugin_id || ':runner' AND pm.module = p.plugin_id AND NOT pm.is_global_only;
      IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
      -- A runner id is bound to one scope, env and protocol for good: re-enrolling it (after a revocation) must name
      -- the same ones, so a manager of another scope cannot take over a runner id.
      INSERT INTO core.machine_credentials AS c (plugin_id,runner_id,enrolled_by,scope_kind,scope_id,
          env,protocol,generation,token_hash,expires_at)
        VALUES(p.plugin_id,p.runner_id,human_user,p.scope_kind,p.scope_id,p.env,p.protocol,
          p.generation,p.token_hash,p.credential_expiry)
        ON CONFLICT(plugin_id,runner_id) DO UPDATE SET generation = excluded.generation, token_hash = excluded.token_hash,
           certificate_hash = NULL, expires_at = excluded.expires_at, revoked_at = NULL, enrolled_by = excluded.enrolled_by
         WHERE c.revoked_at IS NOT NULL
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
-- Down keeps the functions above and the nullable columns: the service-account form of 202612291000 cannot accept a
-- credential enrolled here (it has no service account). Restore that form with a forward migration if ever needed.
SELECT 1;
