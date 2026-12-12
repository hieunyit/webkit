-- Q1 scale-up, run after seed.sql (tools/perf/setup.sh) on a throwaway perf DB:
--   docker compose exec -T db psql -U webkit <db> -v audit_rows=1800000 < tools/perf/seed_scale.sql
-- Adds audit_rows audit events spread over the 4 months before the seed.sql window (one partition per month, created
-- here as the migrate role would), audit_pii for every event (the list joins it), and the hot high-churn tables that
-- seed.sql leaves empty: sessions, notifications, login_events, idempotency_keys, outbox_events/event_deliveries,
-- auth_throttle, invitations. Volumes are ~a few months of a 50k-user tenant.
\set ON_ERROR_STOP on
\if :{?audit_rows}
\else
\set audit_rows 1800000
\endif
SET maintenance_work_mem = '256MB';
SET synchronous_commit = off;

-- past monthly partitions (the CronJob only creates current+3 ahead; these stand in for months already written)
DO $$
DECLARE m date;
BEGIN
  FOR i IN 1..4 LOOP
    m := (date_trunc('month', now() AT TIME ZONE 'UTC') - make_interval(months => i))::date;
    EXECUTE format('CREATE TABLE IF NOT EXISTS core.%I PARTITION OF core.audit_events FOR VALUES FROM (%L) TO (%L)',
      'audit_events_' || to_char(m, 'YYYY_MM'), m::timestamptz, (m + interval '1 month')::timestamptz);
  END LOOP;
END $$;

-- arrays, not correlated subqueries: a lookup per generated row has to be O(1) at 1.8M rows
CREATE TEMP TABLE ref AS SELECT
  (SELECT array_agg(id) FROM (SELECT id FROM core.users ORDER BY id LIMIT 1000) x) AS actors,
  (SELECT array_agg(DISTINCT scope_id) FROM inventory.resources) AS custs;
-- the window: from (min occurred_at of seed.sql) back to the start of the 4th month before now
CREATE TEMP TABLE win AS
SELECT (date_trunc('month', now() AT TIME ZONE 'UTC') - interval '4 months') AT TIME ZONE 'UTC' AS lo,
       (SELECT min(occurred_at) FROM core.audit_events) AS hi;

\if :{?skip_audit}
\else
INSERT INTO core.audit_events(id,occurred_at,actor_type,actor_id,action,module,target_type,target_id,result,request_id,scope_module,scope_kind,scope_id,changes)
SELECT gen_random_uuid(), w.lo + (w.hi - w.lo) * (g::float8 / :audit_rows), 'user',
  r.actors[1+g%1000],
  (ARRAY['user.update','user.create','resource.update','resource.create','session.login','role.bind'])[1+g%6],
  (ARRAY['iam','iam','inventory','inventory','auth','rbac'])[1+g%6],
  (ARRAY['user','user','resource','resource','session','role_binding'])[1+g%6], gen_random_uuid(),
  CASE WHEN g%50=0 THEN 'failure' ELSE 'success' END, 'reqs'||g,
  CASE WHEN g%3=0 THEN 'inventory' END, CASE WHEN g%3=0 THEN 'customer' END,
  CASE WHEN g%3=0 THEN r.custs[1+g%200] END,
  jsonb_build_object('name', jsonb_build_object('before','a'||g,'after','b'||g))
FROM generate_series(1, :audit_rows) g, win w, ref r;
\endif

-- audit_pii for every event. The FK check (a lookup into the partitioned parent per row) makes a 2M-row INSERT take
-- tens of minutes; this throwaway seed skips the RI triggers (superuser only) - every row references its own event.
SET session_replication_role = replica;
INSERT INTO core.audit_pii(audit_event_id, occurred_at, ip, user_agent, actor_name, actor_email)
SELECT e.id, e.occurred_at, '10.0.'||(e.seq%250)||'.'||(e.seq%200), 'Mozilla/5.0 perf', 'Perf Actor', 'actor@example.test'
FROM core.audit_events e
WHERE NOT EXISTS (SELECT 1 FROM core.audit_pii p WHERE p.audit_event_id = e.id AND p.occurred_at = e.occurred_at)
ORDER BY e.occurred_at; -- physical order = time order, as in production (BRIN audit_pii_occurred_brin)
SET session_replication_role = origin;

-- sessions: 50k, a third already expired (retention keeps them 24 h after expiry)
INSERT INTO core.sessions(id_hash,user_id,state,created_at,last_seen_at,expires_at,ip,user_agent)
SELECT sha256(convert_to('sess'||g,'UTF8')), u.id, 'active', now()-(g%72||' hours')::interval, now()-(g%60||' minutes')::interval,
  now()+((g%3-1)*12||' hours')::interval, '10.1.0.1', 'perf'
FROM generate_series(1,50000) g JOIN (SELECT id, row_number() over() rn FROM core.users) u ON u.rn = 1+g%50000;

-- notifications: 200k over 120 days, 70% read
INSERT INTO core.notifications(id,user_id,type,title,is_read,created_at)
SELECT gen_random_uuid(), u.id, 'core.access_changed', '{"vi":"t","en":"t"}', g%10<7, now()-((g%(120*24))||' hours')::interval
FROM generate_series(1,200000) g JOIN (SELECT id, row_number() over() rn FROM core.users) u ON u.rn = 1+g%20000;

-- login_events: 300k over 180 days
INSERT INTO core.login_events(user_id,at,ip,user_agent,method)
SELECT u.id, now()-((g%(180*24))||' hours')::interval, '10.2.0.1', 'perf', 'password'
FROM generate_series(1,300000) g JOIN (SELECT id, row_number() over() rn FROM core.users) u ON u.rn = 1+g%50000
ORDER BY 2; -- time order, as rows arrive in production (BRIN login_events_at_brin)

-- idempotency_keys: 30k, half expired
INSERT INTO core.idempotency_keys(caller_key,key,fingerprint,status,response_status,response_body,created_at,expires_at)
SELECT 'user:'||(g%500), 'k'||g, sha256(convert_to('f'||g,'UTF8')), 'completed', 201, convert_to(repeat('x',400),'UTF8'),
  now()-((g%48)||' hours')::interval, now()-((g%48)||' hours')::interval + interval '24 hours'
FROM generate_series(1,30000) g;

-- outbox: 100k events over 40 days, one delivery each (98% delivered)
INSERT INTO core.outbox_events(id,type,source,occurred_at,data,created_at)
SELECT ('01900000-0000-7000-9000-'||lpad(to_hex(g),12,'0'))::uuid, 'core.audit.recorded', 'core', now()-((g%(40*24))||' hours')::interval, '{}',
  now()-((g%(40*24))||' hours')::interval
FROM generate_series(1,100000) g;
INSERT INTO core.event_deliveries(event_id,subscription,status,attempt,next_attempt_at,delivered_at)
SELECT id, 'audit.forward', CASE WHEN random()<0.98 THEN 'delivered' ELSE 'failed' END, 1, created_at, created_at
FROM core.outbox_events WHERE source='core' AND type='core.audit.recorded';

-- auth_throttle: 20k stale (scope,key) rows from failed logins over 60 days
INSERT INTO core.auth_throttle(scope,key,count,window_start,next_allowed_at)
SELECT (ARRAY['login_ip','login_acct'])[1+g%2], 'k'||g, 1+g%5, now()-((g%(60*24))||' hours')::interval, NULL
FROM generate_series(1,20000) g;

-- invitations: 20k (spread over users), most used
INSERT INTO core.invitations(user_id,token_hash,expires_at,used_at)
SELECT u.id, sha256(convert_to('inv'||g,'UTF8')), now()-((g%90)||' days')::interval, CASE WHEN g%5<>0 THEN now()-((g%90)||' days')::interval END
FROM generate_series(1,20000) g JOIN (SELECT id, row_number() over() rn FROM core.users) u ON u.rn = 1+g%50000;

ANALYZE;
