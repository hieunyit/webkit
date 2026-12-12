-- +goose Up
-- P7 re-review (docs/review-ext/PLUGIN-SECURITY-REVIEW.md "Re-review (sau P7)"):
--  * replayed / duplicate plugin audit entries are refused at append time and never stall the queue: the core
--    quarantines a row it cannot chain (core.audit_plugin_quarantine, with the reason) instead of retrying it forever;
--  * a per-plugin queue depth limit (core.plugin_grants.audit_max_pending);
--  * core.plugin_migrating is keyed on (pid, backend_start), so a reused pid is never exempt from the watchdog;
--  * core.plugin_backends also reports the transaction age.

CREATE TABLE IF NOT EXISTS core.audit_plugin_quarantine (LIKE core.audit_plugin_pending INCLUDING DEFAULTS);
ALTER TABLE core.audit_plugin_quarantine ADD COLUMN IF NOT EXISTS quarantine_reason text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS quarantined_at timestamptz NOT NULL DEFAULT now();
CREATE INDEX IF NOT EXISTS audit_plugin_quarantine_id ON core.audit_plugin_quarantine (id);
CREATE INDEX IF NOT EXISTS audit_plugin_pending_plugin ON core.audit_plugin_pending (plugin_id);
REVOKE UPDATE, DELETE ON core.audit_plugin_quarantine FROM webkit_app;

ALTER TABLE core.plugin_grants ADD COLUMN IF NOT EXISTS audit_max_pending int NOT NULL DEFAULT 10000
    CHECK (audit_max_pending > 0);

ALTER TABLE core.plugin_migrating ADD COLUMN IF NOT EXISTS backend_start timestamptz;

-- +goose StatementBegin
-- Queues one audit entry of the calling plugin (H1). Same checks as before P7 (action prefix and allowlist, own scope,
-- AUD-04 changes, occurred_at near now), but no lock on the chain head and no hash: the core chains the entry after
-- verifying p_entry_mac (an HMAC the core audit service computed in Go; raw SQL cannot produce one), and takes the
-- actor from the entry it signed, not from a plugin argument.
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
  PERFORM pg_notify('webkit_audit_pending', '');
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text,
    jsonb, text, uuid, text, bytea, text, text, text, text, boolean, bytea) FROM PUBLIC;

DROP FUNCTION IF EXISTS core.plugin_backends();
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_backends()
RETURNS TABLE (pid int, role text, backend_start timestamptz, state text, state_secs double precision,
               xact_secs double precision, query_secs double precision, advisory boolean, blocks_core boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT a.pid, a.usename::text, a.backend_start, coalesce(a.state, ''),
         coalesce(extract(epoch FROM now() - a.state_change), 0)::double precision,
         coalesce(extract(epoch FROM now() - a.xact_start), 0)::double precision,
         coalesce(extract(epoch FROM now() - a.query_start), 0)::double precision,
         EXISTS (SELECT 1 FROM pg_locks l WHERE l.pid = a.pid AND l.locktype = 'advisory' AND l.granted),
         EXISTS (SELECT 1 FROM pg_stat_activity b
                  WHERE b.pid <> a.pid AND b.wait_event_type = 'Lock' AND b.usename NOT LIKE 'webkit\_plugin\_%'
                    AND a.pid = ANY (pg_blocking_pids(b.pid)))
    FROM pg_stat_activity a
   WHERE a.usename LIKE 'webkit\_plugin\_%' AND a.datname = current_database() AND a.pid <> pg_backend_pid()
     AND NOT EXISTS (SELECT 1 FROM core.plugin_migrating m WHERE m.pid = a.pid AND m.backend_start = a.backend_start)
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_backends() FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') THEN
    GRANT EXECUTE ON FUNCTION core.plugin_backends() TO webkit_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP INDEX IF EXISTS core.audit_plugin_pending_plugin;
DROP TABLE IF EXISTS core.audit_plugin_quarantine;
ALTER TABLE core.plugin_grants DROP COLUMN IF EXISTS audit_max_pending;
ALTER TABLE core.plugin_migrating DROP COLUMN IF EXISTS backend_start;
-- core_api.audit_append and core.plugin_backends: re-run 202612221000 Up to restore the previous bodies.
