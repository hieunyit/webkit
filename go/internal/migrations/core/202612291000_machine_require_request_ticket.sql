-- +goose Up
-- A runner request costs two transactions instead of five (docs/PERF.md, "Gộp transaction của request máy"). The host
-- used to write the machine proof on its own connection after the plugin transaction started (the proof names that
-- transaction id), one more transaction per request after the authentication query. Now the authentication query
-- also writes a request ticket: a machine_tx_proofs row with transaction_id NULL and a random id, in the same
-- statement (auth.machineAuthSQL), and the plugin transaction consumes it in core_api.machine_require.
--
-- Why a ticket keeps the guarantees of a transaction-bound proof:
--   * only the host's application role writes the table; a plugin role reaches it only through this function and
--     cannot read it, so it cannot learn a ticket id, and a ticket names the authenticated credential, generation and
--     scope exactly like a proof;
--   * the host sends a ticket id only on a transaction it opened itself (plugins.Manager.DrainingTx, which tracks the
--     transaction it hands to the plugin), never on a transaction value the plugin passed in: for any other
--     transaction the host writes a transaction-bound proof as before;
--   * single use: the DELETE below consumes it; when that transaction does not commit (refusal, rollback, error) the
--     host deletes the ticket right after the rollback, and a ticket the request never used is deleted when the
--     request ends; whatever is left expires after 15 seconds like a proof;
--   * the checks are unchanged: the credential row lock first, every other row read after it, under READ COMMITTED,
--     now also checked here for every proof.
-- transaction_id becomes nullable for tickets only (CHECK). Rolling deploys: an older host keeps writing
-- transaction-bound proofs, which this body still accepts.
ALTER TABLE core.machine_tx_proofs ALTER COLUMN transaction_id DROP NOT NULL;
ALTER TABLE core.machine_tx_proofs ADD CONSTRAINT machine_tx_proofs_ticket
  CHECK (transaction_id IS NOT NULL OR (action = 'require' AND human_proof IS NULL));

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
  -- The credential lock below orders this check before any change only under READ COMMITTED (202612290930). The host
  -- checks the isolation before it writes a transaction-bound proof; a request ticket is written before the plugin
  -- transaction exists, so the check is repeated here for every proof.
  IF current_setting('transaction_isolation') <> 'read committed' THEN
    RAISE EXCEPTION 'machine_tx: the plugin transaction must use READ COMMITTED isolation'
      USING ERRCODE = 'inappropriate_isolation_level_for_branch_transaction', DETAIL = current_setting('transaction_isolation');
  END IF;
  -- A proof is bound to this transaction (transaction_id) or is the request ticket the host wrote with the request's
  -- authentication (transaction_id NULL, 'require' only): see the header of 202612291000.
  DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id
    AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 'require' AND human_proof IS NULL))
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
DELETE FROM core.machine_tx_proofs WHERE transaction_id IS NULL;
-- Restore the 202612290930 body before the column is NOT NULL again.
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
ALTER TABLE core.machine_tx_proofs DROP CONSTRAINT IF EXISTS machine_tx_proofs_ticket;
ALTER TABLE core.machine_tx_proofs ALTER COLUMN transaction_id SET NOT NULL;
