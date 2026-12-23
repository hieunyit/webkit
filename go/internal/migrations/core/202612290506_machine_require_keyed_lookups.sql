-- +goose Up
-- core_api.machine_require (action 'require'): replace the 6-table join that revalidates the credential with keyed
-- lookups. Under load the planner spent 80-140 ms per call exploring join orders of that join; the checks, the locks
-- (FOR SHARE on credential, service account, owner, binding, role permission and permission rows) and the error
-- (insufficient_privilege) are unchanged. Same signature, so rolling deploys and the grants stay as they are.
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
    -- Keyed lookups instead of one 6-table join: the planner explores every join order of the join (80-140 ms of
    -- planning measured under load), while each statement below touches one or two tables by key. The same rows are
    -- locked FOR SHARE and every condition of the join is kept; c comes first, as in the exchange query's lock order.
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
-- Nothing to undo: the previous body (202612290505) is behaviourally identical, and its Down drops the function.
SELECT 1;
