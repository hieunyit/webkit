-- +goose Up
-- Defence in depth: core_api.human_require also checks that a scoped proof belongs to the calling plugin
-- (human_tx_proofs.scope_module = the plugin), as the host already does before it writes the proof. Body, locks,
-- errors (42501 / WK401), SECURITY DEFINER, search_path and grants are those of 202612290505; the only change is the
-- extra condition on the 'permission does not match the authorized scope' refusal. Same signature, so a binary
-- older than this migration keeps working during a rolling deploy (it never writes a proof scoped to another module).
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
  -- 202612290701: a scoped proof must name a scope of the calling plugin.
  IF NOT FOUND OR permission_module <> g.plugin_id OR (global_only AND p.scope_id IS NOT NULL)
     OR (p.scope_id IS NOT NULL AND p.scope_module IS DISTINCT FROM g.plugin_id) THEN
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
REVOKE ALL ON FUNCTION core_api.human_require(uuid) FROM PUBLIC;

-- +goose Down
-- Nothing to undo: the previous body (202612290505) only lacks the scope module check, and its Down restores the
-- 202612290504 function.
SELECT 1;
