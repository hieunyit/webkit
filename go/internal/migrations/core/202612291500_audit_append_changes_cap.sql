-- +goose Up
-- core_api.audit_append refuses a plugin audit entry whose changes are larger than 1 MiB (1048576 bytes, fixed). An
-- audit entry records what changed (ids, fields, short summaries), not whole documents; without a bound one entry can
-- make the queue row, the chained event and every forwarded copy arbitrarily large. Nothing else changes: same
-- checks in the same order after the cap, same queue row, same MAC. Same signature, so the grants and the function
-- signature registry are unaffected; the core's own audit writer does not go through this function.
-- +goose StatementBegin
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
  -- Size cap before the per-field scan, so an oversized value is refused without walking it. Measured as
  -- octet_length(p_changes::text): the canonical jsonb text output, the same bytes for the same value whatever its
  -- storage (pg_column_size depends on compression and TOAST, so it is not deterministic). One linear pass, cheaper
  -- than the recursive scan below. A NULL changes is left to that scan, as before.
  IF octet_length(p_changes::text) > 1048576 THEN
    RAISE EXCEPTION 'core_api.audit_append: changes too large (max 1048576 bytes)' USING ERRCODE = '22023';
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
  -- P7 re-review: an id is single-use. A replayed (captured and re-sent) or double-submitted entry is refused here,
  -- whether it is still queued (primary key), already chained, or quarantined.
  IF EXISTS (SELECT 1 FROM core.audit_events e WHERE e.id = p_id AND e.occurred_at = p_occurred_at)
     OR EXISTS (SELECT 1 FROM core.audit_plugin_quarantine q WHERE q.id = p_id) THEN
    RAISE EXCEPTION 'core_api.audit_append: entry % was already recorded', p_id USING ERRCODE = '23505';
  END IF;
  -- Queue depth per plugin (flood guard): the core chains at most a bounded batch per plugin per pass, and a plugin
  -- cannot queue more than audit_max_pending entries.
  IF (SELECT count(*) FROM (SELECT 1 FROM core.audit_plugin_pending p WHERE p.plugin_id = g.plugin_id
       LIMIT g.audit_max_pending) s) >= g.audit_max_pending THEN
    RAISE EXCEPTION 'core_api.audit_append: plugin % has % audit entries queued', g.plugin_id, g.audit_max_pending
      USING ERRCODE = '54000';
  END IF;
  INSERT INTO core.audit_plugin_pending (id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action,
      target_type, target_id, scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id,
      pii_digest, ip, user_agent, actor_name, actor_email, forward, entry_mac)
  VALUES (p_id, g.plugin_id, p_occurred_at, coalesce(p_actor_type, 'system'), p_actor_id, p_session_id_hash, p_action,
      coalesce(p_target_type, ''), p_target_id, p_scope_module, p_scope_kind, p_scope_id, coalesce(p_result, 'success'),
      p_changes, coalesce(p_reason, ''), p_batch_id, coalesce(p_request_id, ''), p_pii_digest, coalesce(p_ip, ''),
      coalesce(p_user_agent, ''), coalesce(p_actor_name, ''), coalesce(p_actor_email, ''), coalesce(p_forward, false),
      p_entry_mac);
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text,
    jsonb, text, uuid, text, bytea, text, text, text, text, boolean, bytea) FROM PUBLIC;

-- +goose Down
-- +goose StatementBegin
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
  -- P7 re-review: an id is single-use. A replayed (captured and re-sent) or double-submitted entry is refused here,
  -- whether it is still queued (primary key), already chained, or quarantined.
  IF EXISTS (SELECT 1 FROM core.audit_events e WHERE e.id = p_id AND e.occurred_at = p_occurred_at)
     OR EXISTS (SELECT 1 FROM core.audit_plugin_quarantine q WHERE q.id = p_id) THEN
    RAISE EXCEPTION 'core_api.audit_append: entry % was already recorded', p_id USING ERRCODE = '23505';
  END IF;
  -- Queue depth per plugin (flood guard): the core chains at most a bounded batch per plugin per pass, and a plugin
  -- cannot queue more than audit_max_pending entries.
  IF (SELECT count(*) FROM (SELECT 1 FROM core.audit_plugin_pending p WHERE p.plugin_id = g.plugin_id
       LIMIT g.audit_max_pending) s) >= g.audit_max_pending THEN
    RAISE EXCEPTION 'core_api.audit_append: plugin % has % audit entries queued', g.plugin_id, g.audit_max_pending
      USING ERRCODE = '54000';
  END IF;
  INSERT INTO core.audit_plugin_pending (id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action,
      target_type, target_id, scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id,
      pii_digest, ip, user_agent, actor_name, actor_email, forward, entry_mac)
  VALUES (p_id, g.plugin_id, p_occurred_at, coalesce(p_actor_type, 'system'), p_actor_id, p_session_id_hash, p_action,
      coalesce(p_target_type, ''), p_target_id, p_scope_module, p_scope_kind, p_scope_id, coalesce(p_result, 'success'),
      p_changes, coalesce(p_reason, ''), p_batch_id, coalesce(p_request_id, ''), p_pii_digest, coalesce(p_ip, ''),
      coalesce(p_user_agent, ''), coalesce(p_actor_name, ''), coalesce(p_actor_email, ''), coalesce(p_forward, false),
      p_entry_mac);
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text,
    jsonb, text, uuid, text, bytea, text, text, text, text, boolean, bytea) FROM PUBLIC;
