-- PR-15B (decision B3): one round of the write cost of audit_events_range_idx (core.audit_events (occurred_at) INCLUDE
-- (module, action, result)): inserts 200000 audit rows into the current partition after :prelude (the DROP INDEX of the
-- "without" mode), reports ms, ROLLBACK. Run by write_impact_audit.sh. Single session: the index maintenance alone.
\set ON_ERROR_STOP on
BEGIN;
SELECT set_config('wk.mode', :mode, true), set_config('wk.prelude', :prelude, true) \gset
DO $do$
DECLARE t0 timestamptz; t1 timestamptz; n integer := 200000;
BEGIN
  EXECUTE current_setting('wk.prelude');
  t0 := clock_timestamp();
  INSERT INTO core.audit_events (id, occurred_at, actor_type, action, module, target_type, result, request_id)
  SELECT gen_random_uuid(), now() - make_interval(secs => g * 0.01), 'user', (ARRAY['auth.login', 'resource.update', 'user.update', 'job.succeeded'])[1 + g % 4],
         (ARRAY['auth', 'inventory', 'iam', 'jobs'])[1 + g % 4], 'x', 'success', 'wi-' || g
    FROM generate_series(1, n) g;
  t1 := clock_timestamp();
  RAISE NOTICE '% : insert % rows % ms (% us/row)', current_setting('wk.mode'), n, round(extract(epoch FROM t1 - t0) * 1000), round(extract(epoch FROM t1 - t0) * 1e6 / n);
END $do$;
ROLLBACK;
