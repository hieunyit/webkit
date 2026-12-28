-- EXPLAIN (ANALYZE, BUFFERS) for every list/filter/sort/keyset/lookup query shape (G6). Literal values stand in for binds.
-- Run: tools/perf/explain.sh  (writes .orch/g6/explain-<label>.txt and prints a summary table).
\set ON_ERROR_STOP off
\set u '''01900000-0000-7000-8000-00000000f001'''
\echo @@ U1 users default sort, page 1
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name,u.status,EXISTS(SELECT 1 FROM core.mfa_factors f WHERE f.user_id=u.id AND f.confirmed_at IS NOT NULL),u.created_at FROM core.users u WHERE TRUE AND TRUE ORDER BY u.created_at DESC,u.id ASC LIMIT 51;
\echo @@ U2 users default sort, deep keyset page (OR-form seek, current code)
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u WHERE ((u.created_at < now()-interval '25000 minutes') OR (u.created_at = now()-interval '25000 minutes' AND u.id > '01900000-0000-7000-8000-00000000f001')) ORDER BY u.created_at DESC,u.id ASC LIMIT 51;
\echo @@ U2b users deep keyset page with sargable leading bound
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u WHERE u.created_at <= now()-interval '25000 minutes' AND ((u.created_at < now()-interval '25000 minutes') OR (u.created_at = now()-interval '25000 minutes' AND u.id > '01900000-0000-7000-8000-00000000f001')) ORDER BY u.created_at DESC,u.id ASC LIMIT 51;
\echo @@ U3 users status filter + default sort
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u WHERE u.status = ANY('{locked,disabled}') ORDER BY u.created_at DESC,u.id ASC LIMIT 51;
\echo @@ U3b users status=active filter + default sort
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u WHERE u.status = ANY('{active}') ORDER BY u.created_at DESC,u.id ASC LIMIT 51;
\echo @@ U4 users search ILIKE
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u WHERE (u.name ILIKE '%user1234%' OR u.email::text ILIKE '%user1234%') ORDER BY u.created_at DESC,u.id ASC LIMIT 51;
\echo @@ U5 users order_by=name
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u ORDER BY lower(u.name) ASC,u.id ASC LIMIT 51;
\echo @@ U6 users order_by=email
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u ORDER BY lower(u.email::text) ASC,u.id ASC LIMIT 51;
\echo @@ U7 users order_by=-last_login_at (NULLS LAST)
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u ORDER BY u.last_login_at DESC NULLS LAST,u.id ASC LIMIT 51;
\echo @@ U8 users group_id filter
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u WHERE EXISTS(SELECT 1 FROM core.group_members gm WHERE gm.user_id=u.id AND gm.group_id=(SELECT id FROM core.groups LIMIT 1) AND (gm.expires_at IS NULL OR gm.expires_at>now())) ORDER BY u.created_at DESC,u.id LIMIT 51;
\echo @@ U9 users role_id filter (direct + via group)
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u WHERE EXISTS(SELECT 1 FROM core.role_bindings rb WHERE rb.role_id='01900000-0000-7000-8000-000000000005' AND (rb.expires_at IS NULL OR rb.expires_at>now()) AND ((rb.subject_type='user' AND rb.subject_id=u.id) OR (rb.subject_type='group' AND rb.subject_id IN (SELECT gm.group_id FROM core.group_members gm WHERE gm.user_id=u.id AND (gm.expires_at IS NULL OR gm.expires_at>now()))))) ORDER BY u.created_at DESC,u.id LIMIT 51;
\echo @@ U9b users role_id filter (G6b shape: IN (UNION of bound subjects), current code)
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.email,u.name FROM core.users u WHERE u.id IN (SELECT rb.subject_id FROM core.role_bindings rb WHERE rb.role_id='01900000-0000-7000-8000-000000000005' AND rb.subject_type='user' AND (rb.expires_at IS NULL OR rb.expires_at>now()) UNION SELECT gm.user_id FROM core.group_members gm WHERE (gm.expires_at IS NULL OR gm.expires_at>now()) AND gm.group_id IN (SELECT rb.subject_id FROM core.role_bindings rb WHERE rb.role_id='01900000-0000-7000-8000-000000000005' AND rb.subject_type='group' AND (rb.expires_at IS NULL OR rb.expires_at>now()))) ORDER BY u.created_at DESC,u.id LIMIT 51;
\echo @@ U10 users inactive_days
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id FROM core.users u WHERE u.status='active' AND COALESCE(u.last_login_at,u.created_at) <= now()-interval '90 days' ORDER BY u.created_at DESC,u.id LIMIT 51;
\echo @@ U11 users count(*) include_total, no filter
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM core.users u WHERE TRUE;
\echo @@ U12 users count with status filter
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM core.users u WHERE u.status = ANY('{active}');
\echo @@ G1 groups list by name
EXPLAIN (ANALYZE, BUFFERS) SELECT g.id,g.name,(SELECT count(*) FROM core.group_members gm WHERE gm.group_id=g.id AND (gm.expires_at IS NULL OR gm.expires_at>now())) FROM core.groups g ORDER BY lower(g.name),g.id LIMIT 51;
\echo @@ G2 group members list
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id,u.name,u.email,gm.source FROM core.group_members gm JOIN core.users u ON u.id=gm.user_id WHERE gm.group_id=(SELECT id FROM core.groups LIMIT 1) ORDER BY lower(u.name),u.id LIMIT 51;
\echo @@ G3 groups by member user
EXPLAIN (ANALYZE, BUFFERS) SELECT g.id FROM core.groups g WHERE EXISTS(SELECT 1 FROM core.group_members gm WHERE gm.group_id=g.id AND gm.user_id=(SELECT user_id FROM core.group_members LIMIT 1)) ORDER BY lower(g.name),g.id LIMIT 51;
\echo @@ R1 roles list
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id,r.name,COALESCE(array_agg(rp.permission_code),'{}') FROM core.roles r LEFT JOIN core.role_permissions rp ON rp.role_id=r.id GROUP BY r.id ORDER BY r.is_system DESC,lower(r.name),r.id LIMIT 51;
\echo @@ R2 permissions list
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.permissions ORDER BY module,code LIMIT 51;
\echo @@ R3 role bindings list default
EXPLAIN (ANALYZE, BUFFERS) SELECT rb.* FROM core.role_bindings rb WHERE (rb.expires_at IS NULL OR rb.expires_at>now()) ORDER BY rb.created_at DESC,rb.id LIMIT 51;
\echo @@ R4 role bindings by subject
EXPLAIN (ANALYZE, BUFFERS) SELECT rb.* FROM core.role_bindings rb WHERE (rb.expires_at IS NULL OR rb.expires_at>now()) AND rb.subject_type='user' AND rb.subject_id='01900000-0000-7000-8000-00000000f002' ORDER BY rb.created_at DESC,rb.id LIMIT 51;
\echo @@ R5 role bindings by scope
EXPLAIN (ANALYZE, BUFFERS) SELECT rb.* FROM core.role_bindings rb WHERE rb.scope_module='inventory' AND rb.scope_kind='customer' AND rb.scope_id=(SELECT scope_id FROM core.role_bindings WHERE scope_id IS NOT NULL LIMIT 1) ORDER BY rb.created_at DESC,rb.id LIMIT 51;
\echo @@ R6 role bindings by role
EXPLAIN (ANALYZE, BUFFERS) SELECT rb.* FROM core.role_bindings rb WHERE rb.role_id='01900000-0000-7000-8000-000000000005' ORDER BY rb.created_at DESC,rb.id LIMIT 51;
\echo @@ A1 audit default (last 30d), page 1
EXPLAIN (ANALYZE, BUFFERS) SELECT e.*,p.ip FROM core.audit_events e LEFT JOIN core.audit_pii p ON p.audit_event_id=e.id AND p.occurred_at=e.occurred_at WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now() ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ A2 audit deep cursor
EXPLAIN (ANALYZE, BUFFERS) SELECT e.*,p.ip FROM core.audit_events e LEFT JOIN core.audit_pii p ON p.audit_event_id=e.id AND p.occurred_at=e.occurred_at WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now() AND (e.occurred_at,e.id)<(now()-interval '5 days','ffffffff-ffff-ffff-ffff-ffffffffffff') ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ A3 audit action filter
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id FROM core.audit_events e WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now() AND e.action='user.update' ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ A4 audit action prefix filter (LIKE)
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id FROM core.audit_events e WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now() AND e.action LIKE 'user.%' ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ A5 audit actor filter
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id FROM core.audit_events e WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now() AND e.actor_id=(SELECT actor_id FROM core.audit_events WHERE actor_id IS NOT NULL LIMIT 1) ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ A6 audit target filter
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id FROM core.audit_events e WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now() AND e.target_id=(SELECT target_id FROM core.audit_events LIMIT 1) ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ A7 audit scoped auditor (scope_kind+scope_id ANY)
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id FROM core.audit_events e WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now() AND ((e.scope_kind='customer' AND e.scope_id=ANY(ARRAY(SELECT scope_id FROM core.role_bindings WHERE scope_id IS NOT NULL LIMIT 5)))) ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ A8 audit module filter
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id FROM core.audit_events e WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now() AND e.module='inventory' ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ A9 audit result filter
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id FROM core.audit_events e WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now() AND e.result='failure' ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ A10 audit count (include_total)
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM core.audit_events e WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now();
\echo @@ A11 audit by request_id
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id FROM core.audit_events e WHERE e.occurred_at>=now()-interval '30 days' AND e.occurred_at<=now() AND e.request_id='req1234' ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ J1 jobs list page 1
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.jobs WHERE TRUE ORDER BY created_at DESC,id DESC LIMIT 51;
\echo @@ J2 jobs kind filter
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.jobs WHERE name='mail.send' ORDER BY created_at DESC,id DESC LIMIT 51;
\echo @@ J3 jobs status filter
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.jobs WHERE status=ANY('{failed}') ORDER BY created_at DESC,id DESC LIMIT 51;
\echo @@ J4 jobs kind+status
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.jobs WHERE name='mail.send' AND status=ANY('{failed}') ORDER BY created_at DESC,id DESC LIMIT 51;
\echo @@ J5 jobs module filter
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.jobs WHERE module='inventory' ORDER BY created_at DESC,id DESC LIMIT 51;
\echo @@ J6 jobs deep cursor
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.jobs WHERE (created_at,id)<(now()-interval '12 hours','ffffffff-ffff-ffff-ffff-ffffffffffff') ORDER BY created_at DESC,id DESC LIMIT 51;
\echo @@ J7 jobs count
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM core.jobs WHERE TRUE;
\echo @@ J8 jobs claim next
EXPLAIN (ANALYZE, BUFFERS) SELECT id FROM core.jobs WHERE status='queued' AND run_at<=now() ORDER BY run_at,id FOR UPDATE SKIP LOCKED LIMIT 1;
\echo @@ N1 notifications list (user with none)
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.notifications WHERE user_id=:u ORDER BY created_at DESC,id DESC LIMIT 51;
\echo @@ E1 exports list by creator
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.exports WHERE created_by=:u ORDER BY created_at DESC,id DESC LIMIT 51;
\echo @@ I1 imports list
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.imports WHERE created_by=:u ORDER BY created_at DESC,id DESC LIMIT 51;
\echo @@ S1 me sessions
EXPLAIN (ANALYZE, BUFFERS) SELECT id_hash FROM core.sessions s WHERE user_id=:u AND state='active' AND expires_at>now() ORDER BY s.last_seen_at DESC,s.id_hash LIMIT 51;
\echo @@ S2 me login events
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM core.login_events le WHERE user_id=:u AND at>now()-interval '30 days' ORDER BY at DESC,id LIMIT 51;
\echo @@ X1 search users (trgm)
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,GREATEST(similarity(name,'user1234'),similarity(email::text,'user1234')) AS score FROM core.users WHERE name % 'user1234' OR name ILIKE '%user1234%' OR email::text ILIKE '%user1234%' ORDER BY score DESC,name ASC LIMIT 5;
\echo @@ X2 search groups
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,similarity(name,'group-12') FROM core.groups WHERE name % 'group-12' OR name ILIKE '%group-12%' ORDER BY 3 DESC,name LIMIT 5;
\echo @@ X3 user directory search
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,email FROM core.users WHERE status IN ('active','invited','locked') AND (name ILIKE '%user1234%' OR email::text ILIKE '%user1234%') ORDER BY lower(name),id LIMIT 20;
\echo @@ Z1 scim users list by email
EXPLAIN (ANALYZE, BUFFERS) SELECT id FROM core.users WHERE email='user1234@example.test'::citext ORDER BY created_at LIMIT 100 OFFSET 0;
\echo @@ Z2 scim users list no filter (OFFSET)
EXPLAIN (ANALYZE, BUFFERS) SELECT id,email,name,status,created_at,updated_at FROM core.users ORDER BY created_at LIMIT 100 OFFSET 20000;
\echo @@ H1 hot: token lookup
EXPLAIN (ANALYZE, BUFFERS) SELECT id FROM core.api_tokens WHERE token_hash=sha256('x') AND revoked_at IS NULL AND expires_at>now();
\echo @@ H2 hot: user has global perm
EXPLAIN (ANALYZE, BUFFERS) SELECT EXISTS(SELECT 1 FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id=rb.role_id WHERE rb.subject_type='user' AND rb.subject_id=:u AND rb.scope_id IS NULL AND rp.permission_code='resource:read');
\echo @@ H3 hot: login lookup by email
EXPLAIN (ANALYZE, BUFFERS) SELECT id FROM core.users WHERE email='perf-admin@example.test';
\echo @@ H4 hot: session by hash
EXPLAIN (ANALYZE, BUFFERS) SELECT user_id FROM core.sessions WHERE id_hash='\x01';
\echo @@ H5 hot: users by id (GetMany)
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,email FROM core.users WHERE id=ANY(ARRAY(SELECT id FROM core.users LIMIT 50));
\echo @@ IR1 resources default page 1
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id,r.name FROM inventory.resources r ORDER BY r.created_at DESC,r.id ASC LIMIT 51;
\echo @@ IR2 resources deep keyset (OR-form)
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id,r.name FROM inventory.resources r WHERE ((r.created_at < now()-interval '25000 minutes') OR (r.created_at = now()-interval '25000 minutes' AND r.id > '01900000-0000-7000-8000-00000000f001')) ORDER BY r.created_at DESC,r.id ASC LIMIT 51;
\echo @@ IR2b resources deep keyset + sargable bound
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id,r.name FROM inventory.resources r WHERE r.created_at <= now()-interval '25000 minutes' AND ((r.created_at < now()-interval '25000 minutes') OR (r.created_at = now()-interval '25000 minutes' AND r.id > '01900000-0000-7000-8000-00000000f001')) ORDER BY r.created_at DESC,r.id ASC LIMIT 51;
\echo @@ IR3 resources kind+status filter
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id FROM inventory.resources r WHERE r.kind='server' AND r.status='active' ORDER BY r.created_at DESC,r.id LIMIT 51;
\echo @@ IR4 resources q=name ILIKE
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id FROM inventory.resources r WHERE r.name ILIKE '%res-123%' ORDER BY r.created_at DESC,r.id LIMIT 51;
\echo @@ IR5 resources label filter
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id FROM inventory.resources r WHERE r.labels @> '{"env":"prod"}' ORDER BY r.created_at DESC,r.id LIMIT 51;
\echo @@ IR6 resources scoped actor (scope_id = ANY)
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id FROM inventory.resources r WHERE r.scope_id = ANY(ARRAY(SELECT scope_id FROM core.role_bindings WHERE scope_id IS NOT NULL LIMIT 5)) ORDER BY r.created_at DESC,r.id LIMIT 51;
\echo @@ IR7 resources owner filter
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id FROM inventory.resources r WHERE r.owner_user_id='01900000-0000-7000-8000-00000000f001' ORDER BY r.created_at DESC,r.id LIMIT 51;
\echo @@ IR8 resources order_by=name
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id FROM inventory.resources r ORDER BY r.name ASC,r.id ASC LIMIT 51;
\echo @@ IR9 resources order_by=kind,name
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id FROM inventory.resources r ORDER BY r.kind ASC,r.id ASC LIMIT 51;
\echo @@ IR10 resources order_by=updated_at
EXPLAIN (ANALYZE, BUFFERS) SELECT r.id FROM inventory.resources r ORDER BY r.updated_at DESC,r.id LIMIT 51;
\echo @@ IR11 resources count (include_total)
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM inventory.resources r;
\echo @@ IR12 resources count scoped
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM inventory.resources r WHERE r.scope_id = ANY(ARRAY(SELECT scope_id FROM core.role_bindings WHERE scope_id IS NOT NULL LIMIT 5));
\echo @@ IR13 resources export stream (status filter, ORDER BY created_at,id)
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,kind,status,owner_user_id,created_at FROM inventory.resources WHERE ('' = '' OR status = '') AND (true OR scope_id = ANY('{}'::uuid[])) ORDER BY created_at DESC, id;
\echo @@ IR14 resources search (cmd palette)
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,kind FROM inventory.resources WHERE status='active' AND name ILIKE '%res-123%' ORDER BY name,id LIMIT 5;
\echo @@ IR15 resources by name (unique lookup)
EXPLAIN (ANALYZE, BUFFERS) SELECT id FROM inventory.resources WHERE lower(name)=lower('res-12345') AND status='active';
\echo @@ IR16 resources owned by user count
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM inventory.resources WHERE owner_user_id='01900000-0000-7000-8000-00000000f001' AND status='active';
-- ===== Q1 additions (2M audit rows over 5 monthly partitions, hot tables seeded by seed_scale.sql) =====
\set a '''00000000-0000-0000-0000-000000000000'''
\echo @@ Q-A12 audit count, 7-day default window (include_total)
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM core.audit_events e WHERE e.occurred_at>=now()-interval '7 days' AND e.occurred_at<=now();
\echo @@ Q-A13 audit count, 92-day max window (include_total)
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM core.audit_events e WHERE e.occurred_at>=now()-interval '92 days' AND e.occurred_at<=now();
\echo @@ Q-A14 audit count, 92 days + action filter
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM core.audit_events e WHERE e.occurred_at>=now()-interval '92 days' AND e.occurred_at<=now() AND e.action='user.update';
\echo @@ Q-A15 audit count, 92 days + scoped auditor (5 scopes)
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM core.audit_events e WHERE e.occurred_at>=now()-interval '92 days' AND e.occurred_at<=now() AND ((e.scope_kind='customer' AND e.scope_id=ANY(ARRAY(SELECT DISTINCT scope_id FROM inventory.resources LIMIT 5))));
\echo @@ Q-A16 audit capped count (stop at 10001 rows), 92 days
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM (SELECT 1 FROM core.audit_events e WHERE e.occurred_at>=now()-interval '92 days' AND e.occurred_at<=now() LIMIT 10001) c;
\echo @@ Q-A17 audit page 1, 92 days, scoped auditor
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id FROM core.audit_events e WHERE e.occurred_at>=now()-interval '92 days' AND e.occurred_at<=now() AND ((e.scope_kind='customer' AND e.scope_id=ANY(ARRAY(SELECT DISTINCT scope_id FROM inventory.resources LIMIT 5)))) ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ Q-A18 audit page 1, 92 days, result=failure (rare)
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id FROM core.audit_events e WHERE e.occurred_at>=now()-interval '92 days' AND e.occurred_at<=now() AND e.result='denied' ORDER BY e.occurred_at DESC,e.id DESC LIMIT 51;
\echo @@ Q-A19 audit GetEvent by id only (no occurred_at)
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id,p.ip FROM core.audit_events e LEFT JOIN core.audit_pii p ON p.audit_event_id=e.id AND p.occurred_at=e.occurred_at WHERE e.id=(SELECT id FROM core.audit_events_2026_09 LIMIT 1);
\echo @@ Q-A20 audit verify: the whole chain in one query
EXPLAIN (ANALYZE, BUFFERS) SELECT e.id,e.seq,p.ip FROM core.audit_events e LEFT JOIN core.audit_pii p ON p.audit_event_id=e.id AND p.occurred_at=e.occurred_at WHERE e.event_hash IS NOT NULL ORDER BY e.seq,e.occurred_at,e.id;
\echo @@ Q-A21 audit verify: anonymize markers
EXPLAIN (ANALYZE, BUFFERS) SELECT target_id, bool_or(event_hash IS NOT NULL) FROM core.audit_events WHERE action='privacy.anonymize' AND result='success' AND target_id IS NOT NULL GROUP BY target_id;
\echo @@ Q-A22 rbac ServiceAccountControlledBy (heavy actor, ~2000 events)
EXPLAIN (ANALYZE, BUFFERS) SELECT (EXISTS(SELECT 1 FROM core.service_accounts sa WHERE sa.id=:a AND sa.owner_user_id=(SELECT actor_id FROM core.audit_events_2026_12 LIMIT 1)) OR EXISTS(SELECT 1 FROM core.audit_events ae WHERE ae.actor_type='user' AND ae.actor_id=(SELECT actor_id FROM core.audit_events_2026_12 LIMIT 1) AND ((ae.action='service_account.created' AND ae.target_type='service_account' AND ae.target_id=:a) OR (ae.action='service_account.token_created' AND ae.changes->>'service_account_id'=(:a::uuid)::text))));
\echo @@ Q-A23 audit retention DeletePIIRange (rolled back)
BEGIN; EXPLAIN (ANALYZE, BUFFERS) DELETE FROM core.audit_pii WHERE occurred_at >= date_trunc('month', now()) - interval '4 months' AND occurred_at < date_trunc('month', now()) - interval '3 months'; ROLLBACK;
\echo @@ Q-U13 super admins FOR UPDATE (current shape)
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id FROM core.users u WHERE u.status='active' AND (u.is_super_admin OR EXISTS(SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON r.id=rb.role_id WHERE rb.subject_type='user' AND rb.subject_id=u.id AND r.code='super_admin')) ORDER BY u.id FOR UPDATE;
\echo @@ Q-U13b super admins FOR UPDATE (Q1 shape: IN (flag UNION binding))
EXPLAIN (ANALYZE, BUFFERS) SELECT u.id FROM core.users u WHERE u.status='active' AND u.id IN (SELECT su.id FROM core.users su WHERE su.is_super_admin UNION SELECT rb.subject_id FROM core.role_bindings rb JOIN core.roles r ON r.id=rb.role_id WHERE rb.subject_type='user' AND r.code='super_admin') ORDER BY u.id FOR UPDATE OF u;
\echo @@ Q-U14 SuperAdminEmails
EXPLAIN (ANALYZE, BUFFERS) SELECT email FROM core.users WHERE is_super_admin AND status='active';
\echo @@ Q-U15 InvitationRevokeOpen (rolled back)
BEGIN; EXPLAIN (ANALYZE, BUFFERS) UPDATE core.invitations SET revoked_at=now() WHERE user_id=(SELECT user_id FROM core.invitations LIMIT 1) AND used_at IS NULL AND revoked_at IS NULL; ROLLBACK;
\echo @@ Q-X4 search users 'user7' (email visible)
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,GREATEST(similarity(name,'user7'),similarity(email::text,'user7')) AS score FROM core.users WHERE name % 'user7' OR name ILIKE '%user7%' OR email::text ILIKE '%user7%' ORDER BY score DESC,name LIMIT 10;
\echo @@ Q-X5 search users 'an nguyen' (common name, wide candidate set)
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,GREATEST(similarity(name,'an nguyen'),similarity(email::text,'an nguyen')) AS score FROM core.users WHERE name % 'an nguyen' OR name ILIKE '%an nguyen%' OR email::text ILIKE '%an nguyen%' ORDER BY score DESC,name LIMIT 10;
\echo @@ Q-X6 search groups 'group-1' (current: name, index on lower(name))
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,similarity(name,'group-1') FROM core.groups WHERE name % 'group-1' OR name ILIKE '%group-1%' ORDER BY 3 DESC,name LIMIT 10;
\echo @@ Q-X4b search users 'user7', Q1 shape (GiST KNN, 50 candidates per branch)
EXPLAIN (ANALYZE, BUFFERS) WITH c AS ((SELECT u.id FROM core.users u WHERE u.name % 'user7' OR u.name ILIKE '%user7%' ORDER BY u.name <-> 'user7' LIMIT 50) UNION (SELECT u.id FROM core.users u WHERE true AND u.email::text ILIKE '%user7%' ORDER BY u.email::text <-> 'user7' LIMIT 50)) SELECT u.id,u.name,GREATEST(similarity(u.name,'user7'),similarity(u.email::text,'user7')) AS score FROM core.users u JOIN c ON c.id=u.id ORDER BY score DESC,u.name LIMIT 10;
\echo @@ Q-X5b search users 'an nguyen', Q1 shape (GiST KNN, 50 candidates per branch)
EXPLAIN (ANALYZE, BUFFERS) WITH c AS ((SELECT u.id FROM core.users u WHERE u.name % 'an nguyen' OR u.name ILIKE '%an nguyen%' ORDER BY u.name <-> 'an nguyen' LIMIT 50) UNION (SELECT u.id FROM core.users u WHERE true AND u.email::text ILIKE '%an nguyen%' ORDER BY u.email::text <-> 'an nguyen' LIMIT 50)) SELECT u.id,u.name,GREATEST(similarity(u.name,'an nguyen'),similarity(u.email::text,'an nguyen')) AS score FROM core.users u JOIN c ON c.id=u.id ORDER BY score DESC,u.name LIMIT 10;
\echo @@ Q-X6b search groups 'group-1', Q1 shape (lower(name), groups_name_trgm)
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,similarity(lower(name),lower('group-1')) AS score FROM core.groups WHERE lower(name) % lower('group-1') OR lower(name) ILIKE '%group-1%' ORDER BY score DESC,name LIMIT 10;
\echo @@ Q-H7b retention: login_events, steady state (one day past 90 days; BRIN)
BEGIN; EXPLAIN (ANALYZE, BUFFERS) DELETE FROM core.login_events WHERE at < now()-interval '179 days'; ROLLBACK;
\echo @@ Q-X7 search resources 'res-4'
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,kind FROM inventory.resources WHERE status='active' AND name ILIKE '%res-4%' ORDER BY name,id LIMIT 10;
\echo @@ Q-X8 search resources no match 'zzqx'
EXPLAIN (ANALYZE, BUFFERS) SELECT id,name,kind FROM inventory.resources WHERE status='active' AND name ILIKE '%zzqx%' ORDER BY name,id LIMIT 10;
\echo @@ Q-H6 retention: expired sessions (rolled back)
BEGIN; EXPLAIN (ANALYZE, BUFFERS) DELETE FROM core.sessions WHERE expires_at < now()-interval '24 hours'; ROLLBACK;
\echo @@ Q-H7 retention: login_events > 90 days (rolled back)
BEGIN; EXPLAIN (ANALYZE, BUFFERS) DELETE FROM core.login_events WHERE at < now()-interval '90 days'; ROLLBACK;
\echo @@ Q-H8 retention: stale auth_throttle (rolled back)
BEGIN; EXPLAIN (ANALYZE, BUFFERS) DELETE FROM core.auth_throttle WHERE window_start < now()-interval '48 hours' AND (next_allowed_at IS NULL OR next_allowed_at < now()); ROLLBACK;
\echo @@ Q-H9 retention: delivered outbox events > 30 days (rolled back)
BEGIN; EXPLAIN (ANALYZE, BUFFERS) DELETE FROM core.outbox_events e WHERE e.created_at < now()-interval '30 days' AND NOT EXISTS (SELECT 1 FROM core.event_deliveries d WHERE d.event_id=e.id AND d.status IN ('pending','running')); ROLLBACK;
\echo @@ Q-H10 retention: notifications > 90 days (rolled back)
BEGIN; EXPLAIN (ANALYZE, BUFFERS) DELETE FROM core.notifications WHERE created_at < now()-interval '90 days'; ROLLBACK;
\echo @@ Q-H11 retention: idempotency keys (rolled back)
BEGIN; EXPLAIN (ANALYZE, BUFFERS) DELETE FROM core.idempotency_keys WHERE expires_at < now()-interval '24 hours'; ROLLBACK;
\echo @@ Q-H12 delivery claim
EXPLAIN (ANALYZE, BUFFERS) SELECT d.event_id FROM core.event_deliveries d JOIN core.outbox_events e ON e.id=d.event_id WHERE d.status='pending' AND d.next_attempt_at<=now() ORDER BY d.next_attempt_at FOR UPDATE OF d SKIP LOCKED LIMIT 1;
\echo @@ Q-H13 audit forward outbox stats (metrics scrape)
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FILTER (WHERE d.status IN ('pending','running')), count(*) FILTER (WHERE d.status='failed') FROM core.event_deliveries d JOIN core.outbox_events e ON e.id=d.event_id WHERE d.subscription='audit.forward';
\echo @@ Q-H13b audit forward outbox stats, Q1 shape (open + failed only)
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FILTER (WHERE d.status IN ('pending','running')), count(*) FILTER (WHERE d.status='failed') FROM core.event_deliveries d JOIN core.outbox_events e ON e.id=d.event_id WHERE d.subscription='audit.forward' AND d.status IN ('pending','running','failed');
\echo @@ Q-N2 notifications unread count (user with 10 notifications)
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM core.notifications WHERE user_id=(SELECT user_id FROM core.notifications LIMIT 1) AND is_read=false;
\echo @@ Q-S3 session lookup + user join (every cookie request)
EXPLAIN (ANALYZE, BUFFERS) SELECT s.user_id,u.name FROM core.sessions s JOIN core.users u ON u.id=s.user_id WHERE s.id_hash=sha256(convert_to('sess77','UTF8'));
\echo @@ Q-S4 me login events count 30d
EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM core.login_events WHERE user_id=(SELECT user_id FROM core.login_events LIMIT 1) AND at > now()-interval '30 days';
