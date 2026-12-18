-- core-api-bench seed (plan v2 §8.2). Deterministic: every value is a function of the row number (md5-based
-- pseudo-random, no random()), so two runs of the same size produce the same rows; only timestamps are relative to the
-- run's day (the views filter on now(): expired memberships, the 30-day statistics windows).
-- Run as the migrate role (superuser in the compose DB) on a fresh, migrated wk_bench_* database:
--   psql -v users=50000 -v groups=5000 -v memberships=200000 -v resources=500000 -v audit_rows=1000000 \
--        -v audit_months=12 -v jobs=50000 -f seed.sql
-- Distribution (§8.2): duplicate and Vietnamese names (with and without diacritics, some NFD, some English), locked /
-- disabled / invited / anonymized users, one huge group (10% of memberships) and nine big ones, expired and expiring
-- memberships, resources concentrated on 1% of the users and on a few customers (skewed units), audit events over
-- audit_months months in monthly partitions.
\set ON_ERROR_STOP on
SET synchronous_commit = off;
SET maintenance_work_mem = '256MB';
SET max_parallel_workers_per_gather = 0; -- one deterministic insert order
SET TIME ZONE 'UTC';
SELECT set_config('wk.users', :'users', false) AS wk_u, set_config('wk.audit_months', :'audit_months', false) AS wk_m \gset

CREATE SCHEMA IF NOT EXISTS bench;
-- h(salt, i): a uniform number in [0, 1) that only depends on (salt, i).
CREATE OR REPLACE FUNCTION bench.h(salt text, i bigint) RETURNS double precision
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$ SELECT ('x' || substr(md5(salt || ':' || i), 1, 8))::bit(32)::bigint / 4294967296.0 $$;
CREATE OR REPLACE FUNCTION bench.uid(kind text, i bigint) RETURNS uuid
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$ SELECT md5('wk_bench:' || kind || ':' || i)::uuid $$;
CREATE OR REPLACE FUNCTION bench.unaccent_vi(s text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT translate(s,
    'àáạảãâầấậẩẫăằắặẳẵèéẹẻẽêềếệểễìíịỉĩòóọỏõôồốộổỗơờớợởỡùúụủũưừứựửữỳýỵỷỹđ'
    || 'ÀÁẠẢÃÂẦẤẬẨẪĂẰẮẶẲẴÈÉẸẺẼÊỀẾỆỂỄÌÍỊỈĨÒÓỌỎÕÔỒỐỘỔỖƠỜỚỢỞỠÙÚỤỦŨƯỪỨỰỬỮỲÝỴỶỸĐ',
    repeat('a', 17) || repeat('e', 11) || repeat('i', 5) || repeat('o', 17) || repeat('u', 11) || repeat('y', 5) || 'd'
    || repeat('A', 17) || repeat('E', 11) || repeat('I', 5) || repeat('O', 17) || repeat('U', 11) || repeat('Y', 5) || 'D') $$;
DO $$ BEGIN
  IF bench.unaccent_vi('Nguyễn Thị Hương Đặng Ỷ') <> 'Nguyen Thi Huong Dang Y' THEN
    RAISE EXCEPTION 'bench.unaccent_vi mapping is wrong: %', bench.unaccent_vi('Nguyễn Thị Hương Đặng Ỷ');
  END IF;
END $$;

-- The parameters the query files bind ($1..), computed from the data below (runner: SELECT k, v FROM bench.params).
CREATE TABLE IF NOT EXISTS bench.params (k text PRIMARY KEY, v text NOT NULL);
TRUNCATE bench.params;
CREATE TABLE IF NOT EXISTS bench.dataset (k text PRIMARY KEY, v text NOT NULL);
TRUNCATE bench.dataset;
INSERT INTO bench.dataset VALUES ('users', :'users'), ('groups', :'groups'), ('memberships', :'memberships'),
  ('resources', :'resources'), ('audit_rows', :'audit_rows'), ('audit_months', :'audit_months'), ('jobs', :'jobs'),
  ('anchor_day', (now() AT TIME ZONE 'UTC')::date::text);

-- ---------------------------------------------------------------------------------------------------------------- users
-- Surnames by frequency (%), weighted middle names, 40 given names: duplicates are common, as in a real directory.
CREATE TEMP TABLE vn AS SELECT
  ARRAY(SELECT s FROM (VALUES ('Nguyễn',38),('Trần',11),('Lê',9),('Phạm',7),('Hoàng',5),('Huỳnh',4),('Phan',4),('Vũ',4),
        ('Võ',3),('Đặng',2),('Bùi',2),('Đỗ',2),('Hồ',2),('Ngô',2),('Dương',1),('Lý',1),('Trương',1),('Đinh',1),('Mai',1)) t(s, w),
        generate_series(1, w) ORDER BY w DESC, s) AS ho,
  ARRAY['Văn','Văn','Văn','Văn','Thị','Thị','Thị','Thị','Minh','Hữu','Đức','Ngọc','Thanh','Quốc','Thị Thu','Thị Thanh',
        'Hoàng','Xuân','Gia','Bảo','Anh','Kim'] AS dem,
  ARRAY['An','Anh','Bình','Châu','Cường','Dũng','Duy','Giang','Hà','Hải','Hạnh','Hiếu','Hoa','Hùng','Hương','Huy','Khánh',
        'Lan','Linh','Long','Mai','Minh','My','Nam','Ngọc','Nhung','Phong','Phương','Quân','Quang','Sơn','Tâm','Thảo',
        'Thắng','Trang','Trung','Tuấn','Tú','Vy','Yến'] AS ten,
  ARRAY['John Smith','Mary Johnson','David Lee','Sarah Kim','Michael Brown','Emily Chen','Daniel Park','Laura Wilson',
        'James Tan','Anna Müller','Olivier Dubois','Søren Ørsted'] AS en;

INSERT INTO core.users (id, email, name, status, locale, created_at, updated_at, last_login_at, locked_at, lock_reason,
                        disabled_at, disable_reason, anonymized_at)
SELECT bench.uid('user', i), 'user' || i || '@bench.example.test',
  CASE WHEN st = 'anonymized' THEN 'Người dùng ẩn danh'
       WHEN kind < 0.08 THEN vn.en[1 + floor(bench.h('en', i) * array_length(vn.en, 1))::int]
       WHEN kind < 0.15 THEN bench.unaccent_vi(vi)
       WHEN kind < 0.155 THEN normalize(vi, NFD) -- an IdP that sends decomposed Unicode
       ELSE vi END,
  st, CASE WHEN bench.h('loc', i) < 0.8 THEN 'vi' ELSE 'en' END,
  created, created,
  CASE WHEN st IN ('active', 'locked') THEN now() - make_interval(hours => (bench.h('login', i) * 24 * 60)::int) END,
  CASE WHEN st = 'locked' THEN created + interval '30 days' END, CASE WHEN st = 'locked' THEN 'too many failed logins' END,
  CASE WHEN st = 'disabled' THEN created + interval '60 days' END, CASE WHEN st = 'disabled' THEN 'left the company' END,
  CASE WHEN st = 'anonymized' THEN created + interval '90 days' END
FROM (
  SELECT i, vn.ho[1 + floor(bench.h('ho', i) * array_length(vn.ho, 1))::int] || ' '
            || vn.dem[1 + floor(bench.h('dem', i) * array_length(vn.dem, 1))::int] || ' '
            || vn.ten[1 + floor(bench.h('ten', i) * array_length(vn.ten, 1))::int] AS vi,
         bench.h('kind', i) AS kind,
         CASE WHEN s < 0.88 THEN 'active' WHEN s < 0.91 THEN 'locked' WHEN s < 0.96 THEN 'disabled'
              WHEN s < 0.99 THEN 'invited' ELSE 'anonymized' END AS st,
         -- created over 3 years, in id order (a directory grows over time)
         now() - make_interval(secs => (3 * 365 * 86400.0) * (1 - i::float8 / :users)) AS created
    FROM generate_series(1, :users) i, LATERAL (SELECT bench.h('status', i) AS s) x, vn
) u, vn;

-- --------------------------------------------------------------------------------------------------------------- groups
INSERT INTO core.groups (id, name, description, created_at, updated_at, source)
SELECT bench.uid('group', g),
  CASE WHEN g = 1 THEN 'Toàn công ty'
       WHEN g <= 10 THEN 'Khối ' || (ARRAY['Kinh doanh','Kỹ thuật','Vận hành','Tài chính','Nhân sự','Pháp chế',
                                            'Chăm sóc khách hàng','Sản phẩm','Hạ tầng'])[g - 1]
       ELSE (ARRAY['Phòng','Ban','Tổ','Nhóm','Dự án','Chi nhánh','Đội'])[1 + g % 7] || ' '
            || (ARRAY['Hà Nội','Hồ Chí Minh','Đà Nẵng','Cần Thơ','Hải Phòng','Huế','Nha Trang','Vũng Tàu'])[1 + (g / 7) % 8]
            || ' ' || lpad(g::text, 5, '0') END,
  '', now() - make_interval(days => (g % 900)), now(),
  CASE WHEN g % 10 < 6 THEN 'manual' WHEN g % 10 < 9 THEN 'idp' ELSE 'scim' END
FROM generate_series(1, :groups) g;

-- ---------------------------------------------------------------------------------------------------------- memberships
-- Exactly :memberships rows. Group 1 holds 10% of them, groups 2..10 3% each, the rest is spread over the other groups
-- with sizes varying 0.2x..1.8x of the mean. Member j of group g is user 1 + (g*7919 + j*104729) mod users: distinct
-- within a group as long as 104729 (a prime) does not divide users.
CREATE TEMP TABLE gsize AS
WITH p AS (SELECT :groups::int AS ng, :memberships::bigint AS m, :users::bigint AS u),
rest AS (
  SELECT g, floor(((p.m - floor(p.m * 0.10) - 9 * floor(p.m * 0.03)) / (p.ng - 10.0))
                  * (ARRAY[0.2, 0.6, 1.0, 1.4, 1.8])[1 + g % 5])::bigint AS n
    FROM p, generate_series(11, p.ng) g
)
SELECT g, least(n, (SELECT u FROM p)) AS n FROM rest
UNION ALL SELECT g, floor((SELECT m FROM p) * 0.03)::bigint FROM generate_series(2, 10) g;
INSERT INTO gsize SELECT 1, :memberships - (SELECT sum(n) FROM gsize);
DO $$ BEGIN
  IF (SELECT n FROM gsize WHERE g = 1) > current_setting('wk.users')::bigint THEN
    RAISE EXCEPTION 'group 1 would need more members than users';
  END IF;
END $$;

INSERT INTO core.group_members (group_id, user_id, source, expires_at, added_at)
SELECT bench.uid('group', s.g), bench.uid('user', 1 + (s.g * 7919::bigint + j * 104729::bigint) % :users),
  CASE WHEN s.g % 10 < 6 THEN 'manual' WHEN s.g % 10 < 9 THEN 'idp' ELSE 'scim' END,
  CASE WHEN e < 0.08 THEN now() - make_interval(days => 1 + (e * 4000)::int)          -- expired (8%)
       WHEN e < 0.12 THEN now() + make_interval(days => 1 + ((e - 0.08) * 9000)::int) -- expires later (4%)
  END,
  now() - make_interval(days => (j % 700)::int)
FROM gsize s, generate_series(0, s.n - 1) j, LATERAL (SELECT bench.h('exp', s.g * 1000003::bigint + j) AS e) x;

-- ------------------------------------------------------------------------------------------- plugin records (inventory)
-- Owners: half the rows belong to 1% of the users (team accounts), the rest uniform. Customers (scope_id): 200, skewed
-- (index ~ 200 * h^3: customer 1 holds ~20%), 10% without a customer. Unique active name (resources_name_active_uq).
INSERT INTO inventory.resources (id, name, kind, status, owner_user_id, labels, version, created_at, updated_at, scope_id,
                                 archived_at, archive_reason)
SELECT bench.uid('res', i), 'res-' || lpad(i::text, 8, '0'),
  (ARRAY['server','database','cluster'])[1 + i % 3],
  CASE WHEN bench.h('rst', i) < 0.92 THEN 'active' ELSE 'archived' END,
  bench.uid('user', CASE WHEN bench.h('own', i) < 0.5 THEN 1 + floor(bench.h('owh', i) * greatest(:users / 100, 1))::bigint
                         ELSE 1 + floor(bench.h('owu', i) * :users)::bigint END),
  jsonb_build_object('env', (ARRAY['prod','staging','dev'])[1 + floor(bench.h('env', i) * 3)::int]),
  1, c, c,
  CASE WHEN bench.h('scn', i) < 0.10 THEN NULL ELSE bench.uid('customer', 1 + floor(200 * power(bench.h('cus', i), 3))::int) END,
  CASE WHEN bench.h('rst', i) >= 0.92 THEN c + interval '10 days' END,
  CASE WHEN bench.h('rst', i) >= 0.92 THEN 'decommissioned' END
FROM generate_series(1, :resources) i,
     LATERAL (SELECT now() - make_interval(secs => (2 * 365 * 86400.0) * (1 - i::float8 / :resources)) AS c) t;

-- ------------------------------------------------------------------------------------------------------------- audit
-- Monthly partitions for the past months (the partition CronJob creates current + 3 ahead; these stand in for months
-- already written), then :audit_rows events evenly over :audit_months months up to now, in time order (as written).
DO $$
DECLARE m date;
BEGIN
  FOR i IN 1..current_setting('wk.audit_months')::int LOOP
    m := (date_trunc('month', now() AT TIME ZONE 'UTC') - make_interval(months => i))::date;
    EXECUTE format('CREATE TABLE IF NOT EXISTS core.%I PARTITION OF core.audit_events FOR VALUES FROM (%L) TO (%L)',
      'audit_events_' || to_char(m, 'YYYY_MM'), (m::timestamp AT TIME ZONE 'UTC'),
      ((m + interval '1 month')::timestamp AT TIME ZONE 'UTC'));
  END LOOP;
END $$;

INSERT INTO core.audit_events (id, occurred_at, actor_type, actor_id, action, module, target_type, target_id, result,
                               request_id, scope_module, scope_kind, scope_id, changes)
SELECT bench.uid('audit', g), t, CASE WHEN a.act LIKE 'job.%' THEN 'system' ELSE 'user' END,
  CASE WHEN a.act LIKE 'job.%' THEN NULL
       ELSE bench.uid('user', 1 + floor(power(bench.h('act', g), 2) * :users)::bigint) END,
  a.act, a.module, a.ttype, bench.uid('target', g % 100000),
  CASE WHEN a.act = 'auth.login_failed' THEN 'failure' WHEN bench.h('den', g) < 0.01 THEN 'denied' ELSE 'success' END,
  'req-' || g,
  CASE WHEN a.module = 'inventory' THEN 'inventory' END, CASE WHEN a.module = 'inventory' THEN 'customer' END,
  CASE WHEN a.module = 'inventory' THEN bench.uid('customer', 1 + floor(200 * power(bench.h('acus', g), 3))::int) END,
  CASE WHEN a.act LIKE '%.update' THEN jsonb_build_object('name', jsonb_build_object('before', 'a' || g, 'after', 'b' || g))
       ELSE '{}'::jsonb END
FROM generate_series(1, :audit_rows) g,
     LATERAL (SELECT now() - make_interval(secs => (:audit_months * 30.44 * 86400) * (1 - g::float8 / :audit_rows)) AS t,
                     bench.h('action', g) AS r) x,
     LATERAL (SELECT * FROM (VALUES
        (0.25, 'auth.login', 'auth', 'session'), (0.28, 'auth.login_failed', 'auth', 'session'),
        (0.33, 'sso.login', 'auth', 'session'), (0.40, 'auth.logout', 'auth', 'session'),
        (0.55, 'resource.update', 'inventory', 'resource'), (0.62, 'resource.create', 'inventory', 'resource'),
        (0.64, 'resource.archive', 'inventory', 'resource'), (0.74, 'user.update', 'iam', 'user'),
        (0.77, 'user.create', 'iam', 'user'), (0.80, 'group.member_add', 'iam', 'group'),
        (0.82, 'role.bind', 'rbac', 'role_binding'), (0.90, 'job.succeeded', 'jobs', 'job'),
        (0.93, 'export.created', 'exports', 'export'), (1.01, 'settings.update', 'settings', 'setting')
     ) v(upto, act, module, ttype) WHERE x.r < v.upto ORDER BY v.upto LIMIT 1) a
ORDER BY g;

-- ------------------------------------------------------------------------------------------------------------- jobs
INSERT INTO core.jobs (id, name, module, payload, status, attempt, run_at, started_at, finished_at, created_at, updated_at)
SELECT bench.uid('job', j), k.name, k.module, '{}'::jsonb, st, CASE WHEN st = 'failed' THEN 5 ELSE 1 END,
  c, c, CASE WHEN st IN ('succeeded','failed','cancelled') THEN c + interval '3 seconds' END, c, c
FROM generate_series(1, :jobs) j,
     LATERAL (SELECT now() - make_interval(secs => (90 * 86400.0) * (1 - j::float8 / :jobs)) AS c,
                     bench.h('jst', j) AS s) x,
     LATERAL (SELECT CASE WHEN x.s < 0.85 THEN 'succeeded' WHEN x.s < 0.90 THEN 'failed' WHEN x.s < 0.92 THEN 'cancelled'
                          WHEN x.s < 0.97 THEN 'queued' ELSE 'running' END AS st) y,
     LATERAL (SELECT (ARRAY['notify.send','notify.plugin_send','iam.inactive_scan','audit.forward','export.csv',
                            'import.csv','inventory.attachments_reconcile','retention.sweep','scim.sync','mail.digest',
                            'reports.refresh','search.reindex'])[1 + floor(power(bench.h('jk', j), 2) * 12)::int] AS name) n,
     LATERAL (SELECT n.name, split_part(n.name, '.', 1) AS module) k;

-- ---------------------------------------------------------------------------------------------- plugins (stats_plugins)
-- A few plugin rows in every state besides inventory / corebench (added by the runner after provisioning).
INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash, approved_capabilities)
SELECT 'benchp' || p, p % 4 <> 0, (ARRAY['active','active','active','failed','tripped','pending_approval','missing'])[1 + p % 7],
  '1.0.0', 'sha256:bench', '{}'::jsonb
FROM generate_series(1, 12) p
ON CONFLICT (id) DO NOTHING;

-- ------------------------------------------------------------------------------------------------------- parameters
INSERT INTO bench.params (k, v) VALUES
  ('user_one', bench.uid('user', 4242 % :users + 1)::text),
  ('user_missing', bench.uid('user', -1)::text),
  ('user_ids_100', (SELECT array_agg(bench.uid('user', 1 + (k * (:users / 100)) + 7))::text FROM generate_series(0, 99) k)),
  ('search_selective', 'Trương Gia'),    -- ~1% x 1/22 of the Vietnamese names
  ('search_low', 'Nguyễn'),              -- ~38% of the Vietnamese names: low selectivity
  ('search_empty', 'Zyxw'),              -- no match
  ('search_unaccented', 'Nguyen Van'),   -- the unaccented spelling (only the unaccented rows match a prefix search)
  ('search_contains', 'Hương'),          -- substring (pg_trgm territory)
  ('group_search', 'Phòng Hà'),
  ('owner_name_prefix', 'Trần'),
  ('group_huge', bench.uid('group', 1)::text),
  ('group_small', bench.uid('group', :groups)::text),
  ('groups_10', (SELECT array_agg(bench.uid('group', g))::text FROM generate_series(1, 10) g));
ANALYZE;
-- cursors: the middle of the directory and of the huge group, the user in most groups
INSERT INTO bench.params (k, v)
SELECT 'dir_cursor_name', lower(name) FROM core.users ORDER BY lower(name), id OFFSET (:users / 2) LIMIT 1;
INSERT INTO bench.params (k, v)
SELECT 'dir_cursor_id', id::text FROM core.users ORDER BY lower(name), id OFFSET (:users / 2) LIMIT 1;
INSERT INTO bench.params (k, v)
SELECT 'members_cursor', user_id::text FROM core.group_members WHERE group_id = bench.uid('group', 1)
 ORDER BY user_id OFFSET (SELECT n / 2 FROM gsize WHERE g = 1) LIMIT 1;
INSERT INTO bench.params (k, v)
SELECT 'user_many_groups', user_id::text FROM core.group_members GROUP BY user_id ORDER BY count(*) DESC, user_id LIMIT 1;

-- PR-15B (decision B1): the synthetic names above use ~64 distinct words, all frequent. A middle-word search has to be
-- measured on a rare word too: these words sit after the first word of a user (a group) name, at fixed frequencies
-- (users 40 / 400 / 1,500 / 4,000 of the rows, groups 30 / 600), so the cost curve of a search by word frequency is known.
UPDATE core.users u SET name = split_part(u.name, ' ', 1) || ' ' || v.w || substr(u.name, length(split_part(u.name, ' ', 1)) + 1)
  FROM (VALUES ('Aurelian', 40, 1000), ('Bellamy', 400, 2000), ('Corvina', 1500, 5000), ('Dorrance', 4000, 10000)) v(w, n, base),
       LATERAL generate_series(1, v.n) g
 WHERE u.id = bench.uid('user', LEAST(v.base + g, :users)) AND :users >= 20000;
UPDATE core.groups gr SET name = split_part(gr.name, ' ', 1) || ' ' || v.w || substr(gr.name, length(split_part(gr.name, ' ', 1)) + 1)
  FROM (VALUES ('Aurelian', 30, 100), ('Bellamy', 600, 1000)) v(w, n, base),
       LATERAL generate_series(1, v.n) g
 WHERE gr.id = bench.uid('group', LEAST(v.base + g, :groups)) AND :groups >= 5000;
INSERT INTO bench.params (k, v) VALUES
  ('word_f40', 'Aurelian'), ('word_f400', 'Bellamy'), ('word_f1500', 'Corvina'), ('word_f4000', 'Dorrance'),
  ('group_word_f30', 'Aurelian'), ('group_word_f600', 'Bellamy'), ('group_word_common', 'Nha'),
  ('word_common', 'Văn'), ('words_common', 'Văn An'), ('word_one_char', 'a'), ('words_rare_pair', 'Aurelian An');
ANALYZE core.users;
ANALYZE core.groups;

SELECT 'seeded' AS status, (SELECT count(*) FROM core.users) AS users, (SELECT count(*) FROM core.groups) AS groups,
  (SELECT count(*) FROM core.group_members) AS memberships, (SELECT count(*) FROM inventory.resources) AS resources,
  (SELECT count(*) FROM core.audit_events) AS audit_events, (SELECT count(*) FROM core.jobs) AS jobs;
