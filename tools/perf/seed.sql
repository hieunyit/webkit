-- Perf seed (G6): 50k users, 200k audit events, 50k jobs, 50k resources, 200 customers (scopes).
-- Idempotent enough for a throwaway DB: run once after `server migrate`. Params via psql -v: pwhash, tok_admin, tok_scoped.
\set ON_ERROR_STOP on
BEGIN;
INSERT INTO core.users(id,email,name,status,is_super_admin,locale)
SELECT '01900000-0000-7000-8000-00000000f001','perf-admin@example.test','Perf Admin','active',true,'en'
WHERE NOT EXISTS (SELECT 1 FROM core.users WHERE email='perf-admin@example.test');
INSERT INTO core.users(id,email,name,status,locale)
SELECT '01900000-0000-7000-8000-00000000f002','perf-scoped@example.test','Perf Scoped','active','en'
WHERE NOT EXISTS (SELECT 1 FROM core.users WHERE email='perf-scoped@example.test');
INSERT INTO core.credentials(user_id,password_hash) VALUES ('01900000-0000-7000-8000-00000000f001', :'pwhash') ON CONFLICT (user_id) DO UPDATE SET password_hash=EXCLUDED.password_hash;
INSERT INTO core.role_bindings(id,subject_type,subject_id,role_id)
SELECT gen_random_uuid(),'user','01900000-0000-7000-8000-00000000f001','01900000-0000-7000-8000-000000000001'
WHERE NOT EXISTS (SELECT 1 FROM core.role_bindings WHERE subject_id='01900000-0000-7000-8000-00000000f001');

-- 50k users
INSERT INTO core.users(id,email,name,status,locale,last_login_at,created_at,updated_at)
SELECT gen_random_uuid(), 'user'||g||'@example.test',
  (ARRAY['An','Binh','Chi','Dung','Hieu','Lan','Minh','Nam','Phuc','Quynh'])[1+g%10]||' '||(ARRAY['Nguyen','Tran','Le','Pham','Hoang'])[1+g%5]||' '||g,
  (ARRAY['active','active','active','active','invited','locked','disabled'])[1+g%7], 'vi',
  CASE WHEN g%4=0 THEN NULL ELSE now()-(g%400||' days')::interval END,
  now()-((50000-g)||' minutes')::interval, now()-((50000-g)||' minutes')::interval
FROM generate_series(1,50000) g;

-- groups + members (so group/role filters have data)
INSERT INTO core.groups(id,name) SELECT gen_random_uuid(),'group-'||g FROM generate_series(1,200) g;
INSERT INTO core.group_members(group_id,user_id)
SELECT gr.id,u.id FROM (SELECT id,row_number() over() rn FROM core.groups) gr
JOIN (SELECT id,row_number() over() rn FROM core.users) u ON u.rn%200 = gr.rn%200 AND u.rn<=20000 ON CONFLICT DO NOTHING;

-- customers (scope ids) and 50k resources
CREATE TEMP TABLE cust AS SELECT row_number() over() n, gen_random_uuid() id FROM generate_series(1,200);
INSERT INTO inventory.resources(id,name,kind,status,owner_user_id,labels,scope_id,created_at,updated_at,archived_at)
SELECT gen_random_uuid(),'res-'||g,(ARRAY['server','database','cluster'])[1+g%3],
  CASE WHEN g%10=0 THEN 'archived' ELSE 'active' END,
  (SELECT id FROM core.users WHERE email='perf-admin@example.test'),
  jsonb_build_object('env',(ARRAY['prod','stage','dev'])[1+g%3],'team','t'||(g%20)),
  (SELECT id FROM cust WHERE n=1+g%200), now()-((50000-g)||' minutes')::interval, now(), CASE WHEN g%10=0 THEN now() END
FROM generate_series(1,50000) g;
-- scoped viewer: customers 1..5
INSERT INTO core.role_bindings(id,subject_type,subject_id,role_id,scope_module,scope_kind,scope_id)
SELECT gen_random_uuid(),'user','01900000-0000-7000-8000-00000000f002','01900000-0000-7000-8000-000000000005','inventory','customer',id FROM cust WHERE n<=5;

-- 200k audit events over ~10 days
CREATE TEMP TABLE actors AS SELECT row_number() over() n, id FROM (SELECT id FROM core.users LIMIT 1000) x;
INSERT INTO core.audit_events(id,occurred_at,actor_type,actor_id,action,module,target_type,target_id,result,request_id,scope_module,scope_kind,scope_id)
SELECT gen_random_uuid(), now()-(g*4||' seconds')::interval,'user',
  (SELECT id FROM actors WHERE n=1+g%1000),
  (ARRAY['user.update','user.create','resource.update','resource.create','session.login','role.bind'])[1+g%6],
  (ARRAY['iam','iam','inventory','inventory','auth','rbac'])[1+g%6],
  (ARRAY['user','user','resource','resource','session','role_binding'])[1+g%6], gen_random_uuid(),
  CASE WHEN g%50=0 THEN 'failure' ELSE 'success' END,'req'||g,
  CASE WHEN g%3=0 THEN 'inventory' END, CASE WHEN g%3=0 THEN 'customer' END,
  CASE WHEN g%3=0 THEN (SELECT id FROM cust WHERE n=1+g%200) END
FROM generate_series(1,200000) g;

-- 50k jobs
INSERT INTO core.jobs(id,name,module,status,run_at,created_at,finished_at,created_by)
SELECT gen_random_uuid(),(ARRAY['mail.send','audit.partitions','export.run','import.run'])[1+g%4],'core',
  (ARRAY['succeeded','succeeded','succeeded','failed','cancelled'])[1+g%5], now()-((g)||' seconds')::interval, now()-((g)||' seconds')::interval, now(),
  '01900000-0000-7000-8000-00000000f001'
FROM generate_series(1,50000) g;

-- API tokens (sha256 of raw)
INSERT INTO core.api_tokens(owner_type,owner_id,name,token_hash,permissions,expires_at)
VALUES ('user','01900000-0000-7000-8000-00000000f001','perf-admin',sha256(convert_to(:'tok_admin','UTF8')),
  ARRAY['resource:read','resource:write','resource:archive','user:manage','group:manage','role:manage','system:manage','member:manage','audit:read','audit:export'], now()+interval '30 days'),
 ('user','01900000-0000-7000-8000-00000000f002','perf-scoped',sha256(convert_to(:'tok_scoped','UTF8')),
  ARRAY['resource:read'], now()+interval '30 days');
-- 25 extra super admins, one token each (wk_perfsearch<i padded to 22>): search is rate limited per actor (60/min), so the
-- load test spreads its requests over several actors.
INSERT INTO core.users(id,email,name,status,is_super_admin,locale)
SELECT ('01900000-0000-7000-8000-0000000fa'||lpad(g::text,3,'0'))::uuid,'perf-s'||g||'@example.test','Perf S'||g,'active',true,'en' FROM generate_series(1,25) g;
INSERT INTO core.role_bindings(id,subject_type,subject_id,role_id)
SELECT gen_random_uuid(),'user',('01900000-0000-7000-8000-0000000fa'||lpad(g::text,3,'0'))::uuid,'01900000-0000-7000-8000-000000000001' FROM generate_series(1,25) g;
INSERT INTO core.api_tokens(owner_type,owner_id,name,token_hash,permissions,expires_at)
SELECT 'user',('01900000-0000-7000-8000-0000000fa'||lpad(g::text,3,'0'))::uuid,'perf-search-'||g,
  sha256(convert_to('wk_perfsearch'||lpad(g::text,22,'0'),'UTF8')),
  ARRAY['resource:read','user:manage','group:manage'], now()+interval '30 days' FROM generate_series(1,25) g;
COMMIT;
ANALYZE;
