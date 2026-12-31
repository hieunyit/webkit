-- +goose Up
-- Scope kinds whose scope id is a core group id (module.GroupScope), kept in step with the registered ScopeProviders
-- by rbac at startup. Deleting such a group revokes the machine credentials of those kinds on it in the same
-- transaction; machine authentication, renewal and machine_require refuse a credential whose group no longer exists.
CREATE TABLE core.machine_group_scopes (
    plugin_id text NOT NULL,
    scope_kind text NOT NULL,
    PRIMARY KEY (plugin_id, scope_kind)
);

-- +goose StatementBegin
CREATE FUNCTION core.machine_group_deleted() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
BEGIN
  -- The UPDATE waits for open machine transactions holding the credential row (FOR SHARE in machine_require).
  UPDATE core.machine_credentials c SET revoked_at = clock_timestamp()
    FROM core.machine_group_scopes gs
   WHERE gs.plugin_id = c.plugin_id AND gs.scope_kind = c.scope_kind AND c.scope_id = OLD.id AND c.revoked_at IS NULL;
  RETURN OLD;
END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.machine_group_deleted() FROM PUBLIC;
CREATE TRIGGER revoke_machine_group AFTER DELETE ON core.groups
    FOR EACH ROW EXECUTE FUNCTION core.machine_group_deleted();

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
    -- A credential of a group-backed scope kind lives only while its group exists (202612311000).
    PERFORM 1 FROM core.machine_group_scopes gs WHERE gs.plugin_id = p.plugin_id AND gs.scope_kind = p.scope_kind
       AND NOT EXISTS (SELECT 1 FROM core.groups gr WHERE gr.id = p.scope_id);
    IF FOUND THEN RAISE insufficient_privilege; END IF;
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
      -- Enrolling on a group-backed scope needs the group; the key-share lock makes a concurrent group delete wait for
      -- this transaction, so its trigger sees (and revokes) the credential written here.
      PERFORM 1 FROM core.machine_group_scopes gs WHERE gs.plugin_id = p.plugin_id AND gs.scope_kind = p.scope_kind;
      IF FOUND THEN
        PERFORM 1 FROM core.groups gr WHERE gr.id = p.scope_id FOR KEY SHARE;
        IF NOT FOUND THEN RAISE insufficient_privilege; END IF;
      END IF;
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
DROP TRIGGER IF EXISTS revoke_machine_group ON core.groups;
DROP FUNCTION IF EXISTS core.machine_group_deleted();
-- machine_require keeps its group check: with the table gone it would fail, so the table stays (empty) on Down.
TRUNCATE core.machine_group_scopes;
