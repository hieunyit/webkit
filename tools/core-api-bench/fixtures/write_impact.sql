-- Write impact of the name-fold indexes (PR-07: core.users_name_fold_idx, core.users_name_last_idx; decision B1 asks for
-- "tác động tới thao tác ghi"). On the bench database, as the migrate role. For each round and each mode ("with" the
-- indexes, "without": both dropped inside the transaction), one transaction inserts 20000 users, renames 20000, changes the
-- status of 20000 users, reports ms and HOT updates, then ROLLBACK (the dataset is unchanged; the DROP INDEX is rolled
-- back too). Single session, no concurrent load: the numbers are the cost of the index maintenance alone.
-- usage: psql -d <bench db> -f write_impact.sql  (2>&1: the results are NOTICEs)
\set ON_ERROR_STOP on
SELECT current_database() AS db, pg_size_pretty(pg_relation_size('core.users')) AS heap,
       pg_size_pretty(pg_relation_size('core.users_name_fold_idx')) AS name_fold_idx,
       pg_size_pretty(pg_relation_size('core.users_name_last_idx')) AS name_last_idx,
       pg_size_pretty(pg_indexes_size('core.users')) AS all_indexes \gset
\echo db=:db heap=:heap users_name_fold_idx=:name_fold_idx users_name_last_idx=:name_last_idx all_indexes=:all_indexes

BEGIN;

DO $do$
DECLARE t0 timestamptz; t1 timestamptz; t2 timestamptz; t3 timestamptz; h0 bigint; h1 bigint; h2 bigint; u0 bigint; u1 bigint; u2 bigint;
        n integer := 20000; r text := 'with'; k integer := 1;
BEGIN
  t0 := clock_timestamp();
  INSERT INTO core.users (id, email, name, status, locale, created_at, updated_at)
  SELECT md5('wk_bench_write:' || k || ':' || r || ':' || i)::uuid, 'wi_' || k || r || i || '@bench.example.test',
         (ARRAY['Nguyễn Văn An', 'Trần Thị Hương', 'Lê Hoàng Nam', 'Phạm Minh Tuấn', 'Võ Thị Mai'])[1 + i % 5] || ' ' || i, 'active', 'vi', now(), now()
    FROM generate_series(1, n) i;
  t1 := clock_timestamp();
  UPDATE core.users SET name = name || ' (đổi)', updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id LIMIT n);
  t2 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u1, h1 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  UPDATE core.users SET status = CASE status WHEN 'active' THEN 'locked' ELSE 'active' END, updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id DESC LIMIT n);
  t3 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u2, h2 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  RAISE NOTICE 'round % % : insert % rows % ms (% us/row) | rename % rows % ms (% us/row, hot %/%) | status % rows % ms (% us/row, hot %/%)',
    k, r, n, round(extract(epoch FROM t1 - t0) * 1000), round(extract(epoch FROM t1 - t0) * 1e6 / n),
    n, round(extract(epoch FROM t2 - t1) * 1000), round(extract(epoch FROM t2 - t1) * 1e6 / n), h1, u1,
    n, round(extract(epoch FROM t3 - t2) * 1000), round(extract(epoch FROM t3 - t2) * 1e6 / n), h2 - h1, u2 - u1;
END $do$;
ROLLBACK;
VACUUM core.users;

BEGIN;
DROP INDEX core.users_name_fold_idx, core.users_name_last_idx;
DO $do$
DECLARE t0 timestamptz; t1 timestamptz; t2 timestamptz; t3 timestamptz; h0 bigint; h1 bigint; h2 bigint; u0 bigint; u1 bigint; u2 bigint;
        n integer := 20000; r text := 'without'; k integer := 1;
BEGIN
  t0 := clock_timestamp();
  INSERT INTO core.users (id, email, name, status, locale, created_at, updated_at)
  SELECT md5('wk_bench_write:' || k || ':' || r || ':' || i)::uuid, 'wi_' || k || r || i || '@bench.example.test',
         (ARRAY['Nguyễn Văn An', 'Trần Thị Hương', 'Lê Hoàng Nam', 'Phạm Minh Tuấn', 'Võ Thị Mai'])[1 + i % 5] || ' ' || i, 'active', 'vi', now(), now()
    FROM generate_series(1, n) i;
  t1 := clock_timestamp();
  UPDATE core.users SET name = name || ' (đổi)', updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id LIMIT n);
  t2 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u1, h1 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  UPDATE core.users SET status = CASE status WHEN 'active' THEN 'locked' ELSE 'active' END, updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id DESC LIMIT n);
  t3 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u2, h2 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  RAISE NOTICE 'round % % : insert % rows % ms (% us/row) | rename % rows % ms (% us/row, hot %/%) | status % rows % ms (% us/row, hot %/%)',
    k, r, n, round(extract(epoch FROM t1 - t0) * 1000), round(extract(epoch FROM t1 - t0) * 1e6 / n),
    n, round(extract(epoch FROM t2 - t1) * 1000), round(extract(epoch FROM t2 - t1) * 1e6 / n), h1, u1,
    n, round(extract(epoch FROM t3 - t2) * 1000), round(extract(epoch FROM t3 - t2) * 1e6 / n), h2 - h1, u2 - u1;
END $do$;
ROLLBACK;
VACUUM core.users;

BEGIN;

DO $do$
DECLARE t0 timestamptz; t1 timestamptz; t2 timestamptz; t3 timestamptz; h0 bigint; h1 bigint; h2 bigint; u0 bigint; u1 bigint; u2 bigint;
        n integer := 20000; r text := 'with'; k integer := 2;
BEGIN
  t0 := clock_timestamp();
  INSERT INTO core.users (id, email, name, status, locale, created_at, updated_at)
  SELECT md5('wk_bench_write:' || k || ':' || r || ':' || i)::uuid, 'wi_' || k || r || i || '@bench.example.test',
         (ARRAY['Nguyễn Văn An', 'Trần Thị Hương', 'Lê Hoàng Nam', 'Phạm Minh Tuấn', 'Võ Thị Mai'])[1 + i % 5] || ' ' || i, 'active', 'vi', now(), now()
    FROM generate_series(1, n) i;
  t1 := clock_timestamp();
  UPDATE core.users SET name = name || ' (đổi)', updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id LIMIT n);
  t2 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u1, h1 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  UPDATE core.users SET status = CASE status WHEN 'active' THEN 'locked' ELSE 'active' END, updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id DESC LIMIT n);
  t3 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u2, h2 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  RAISE NOTICE 'round % % : insert % rows % ms (% us/row) | rename % rows % ms (% us/row, hot %/%) | status % rows % ms (% us/row, hot %/%)',
    k, r, n, round(extract(epoch FROM t1 - t0) * 1000), round(extract(epoch FROM t1 - t0) * 1e6 / n),
    n, round(extract(epoch FROM t2 - t1) * 1000), round(extract(epoch FROM t2 - t1) * 1e6 / n), h1, u1,
    n, round(extract(epoch FROM t3 - t2) * 1000), round(extract(epoch FROM t3 - t2) * 1e6 / n), h2 - h1, u2 - u1;
END $do$;
ROLLBACK;
VACUUM core.users;

BEGIN;
DROP INDEX core.users_name_fold_idx, core.users_name_last_idx;
DO $do$
DECLARE t0 timestamptz; t1 timestamptz; t2 timestamptz; t3 timestamptz; h0 bigint; h1 bigint; h2 bigint; u0 bigint; u1 bigint; u2 bigint;
        n integer := 20000; r text := 'without'; k integer := 2;
BEGIN
  t0 := clock_timestamp();
  INSERT INTO core.users (id, email, name, status, locale, created_at, updated_at)
  SELECT md5('wk_bench_write:' || k || ':' || r || ':' || i)::uuid, 'wi_' || k || r || i || '@bench.example.test',
         (ARRAY['Nguyễn Văn An', 'Trần Thị Hương', 'Lê Hoàng Nam', 'Phạm Minh Tuấn', 'Võ Thị Mai'])[1 + i % 5] || ' ' || i, 'active', 'vi', now(), now()
    FROM generate_series(1, n) i;
  t1 := clock_timestamp();
  UPDATE core.users SET name = name || ' (đổi)', updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id LIMIT n);
  t2 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u1, h1 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  UPDATE core.users SET status = CASE status WHEN 'active' THEN 'locked' ELSE 'active' END, updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id DESC LIMIT n);
  t3 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u2, h2 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  RAISE NOTICE 'round % % : insert % rows % ms (% us/row) | rename % rows % ms (% us/row, hot %/%) | status % rows % ms (% us/row, hot %/%)',
    k, r, n, round(extract(epoch FROM t1 - t0) * 1000), round(extract(epoch FROM t1 - t0) * 1e6 / n),
    n, round(extract(epoch FROM t2 - t1) * 1000), round(extract(epoch FROM t2 - t1) * 1e6 / n), h1, u1,
    n, round(extract(epoch FROM t3 - t2) * 1000), round(extract(epoch FROM t3 - t2) * 1e6 / n), h2 - h1, u2 - u1;
END $do$;
ROLLBACK;
VACUUM core.users;

BEGIN;

DO $do$
DECLARE t0 timestamptz; t1 timestamptz; t2 timestamptz; t3 timestamptz; h0 bigint; h1 bigint; h2 bigint; u0 bigint; u1 bigint; u2 bigint;
        n integer := 20000; r text := 'with'; k integer := 3;
BEGIN
  t0 := clock_timestamp();
  INSERT INTO core.users (id, email, name, status, locale, created_at, updated_at)
  SELECT md5('wk_bench_write:' || k || ':' || r || ':' || i)::uuid, 'wi_' || k || r || i || '@bench.example.test',
         (ARRAY['Nguyễn Văn An', 'Trần Thị Hương', 'Lê Hoàng Nam', 'Phạm Minh Tuấn', 'Võ Thị Mai'])[1 + i % 5] || ' ' || i, 'active', 'vi', now(), now()
    FROM generate_series(1, n) i;
  t1 := clock_timestamp();
  UPDATE core.users SET name = name || ' (đổi)', updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id LIMIT n);
  t2 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u1, h1 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  UPDATE core.users SET status = CASE status WHEN 'active' THEN 'locked' ELSE 'active' END, updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id DESC LIMIT n);
  t3 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u2, h2 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  RAISE NOTICE 'round % % : insert % rows % ms (% us/row) | rename % rows % ms (% us/row, hot %/%) | status % rows % ms (% us/row, hot %/%)',
    k, r, n, round(extract(epoch FROM t1 - t0) * 1000), round(extract(epoch FROM t1 - t0) * 1e6 / n),
    n, round(extract(epoch FROM t2 - t1) * 1000), round(extract(epoch FROM t2 - t1) * 1e6 / n), h1, u1,
    n, round(extract(epoch FROM t3 - t2) * 1000), round(extract(epoch FROM t3 - t2) * 1e6 / n), h2 - h1, u2 - u1;
END $do$;
ROLLBACK;
VACUUM core.users;

BEGIN;
DROP INDEX core.users_name_fold_idx, core.users_name_last_idx;
DO $do$
DECLARE t0 timestamptz; t1 timestamptz; t2 timestamptz; t3 timestamptz; h0 bigint; h1 bigint; h2 bigint; u0 bigint; u1 bigint; u2 bigint;
        n integer := 20000; r text := 'without'; k integer := 3;
BEGIN
  t0 := clock_timestamp();
  INSERT INTO core.users (id, email, name, status, locale, created_at, updated_at)
  SELECT md5('wk_bench_write:' || k || ':' || r || ':' || i)::uuid, 'wi_' || k || r || i || '@bench.example.test',
         (ARRAY['Nguyễn Văn An', 'Trần Thị Hương', 'Lê Hoàng Nam', 'Phạm Minh Tuấn', 'Võ Thị Mai'])[1 + i % 5] || ' ' || i, 'active', 'vi', now(), now()
    FROM generate_series(1, n) i;
  t1 := clock_timestamp();
  UPDATE core.users SET name = name || ' (đổi)', updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id LIMIT n);
  t2 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u1, h1 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  UPDATE core.users SET status = CASE status WHEN 'active' THEN 'locked' ELSE 'active' END, updated_at = now()
   WHERE id IN (SELECT id FROM core.users ORDER BY id DESC LIMIT n);
  t3 := clock_timestamp();
  SELECT n_tup_upd, n_tup_hot_upd INTO u2, h2 FROM pg_stat_xact_user_tables WHERE relid = 'core.users'::regclass;
  RAISE NOTICE 'round % % : insert % rows % ms (% us/row) | rename % rows % ms (% us/row, hot %/%) | status % rows % ms (% us/row, hot %/%)',
    k, r, n, round(extract(epoch FROM t1 - t0) * 1000), round(extract(epoch FROM t1 - t0) * 1e6 / n),
    n, round(extract(epoch FROM t2 - t1) * 1000), round(extract(epoch FROM t2 - t1) * 1e6 / n), h1, u1,
    n, round(extract(epoch FROM t3 - t2) * 1000), round(extract(epoch FROM t3 - t2) * 1e6 / n), h2 - h1, u2 - u1;
END $do$;
ROLLBACK;
VACUUM core.users;
