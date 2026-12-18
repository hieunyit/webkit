-- PR-15B (decision B1): write cost of the middle-word search candidates. On the bench database, as the migrate role. One
-- round = one transaction that applies :prelude (DDL of the candidate, rolled back with the rest), inserts 20000 users,
-- renames 20000 of them, reports ms, then ROLLBACK (the dataset is unchanged). Single session, no concurrent load.
-- usage: psql -d <bench db> -v mode="'baseline'" -v prelude="'SELECT 1'" -f write_impact_words.sql 2>&1
-- (the harness tools/core-api-bench/fixtures/write_impact_words.sh runs the modes; the results are NOTICEs)
\set ON_ERROR_STOP on
BEGIN;
SELECT set_config('wk.mode', :mode, true), set_config('wk.prelude', :prelude, true) \gset
DO $do$
DECLARE t0 timestamptz; t1 timestamptz; t2 timestamptz; n integer := 20000; mode text := current_setting('wk.mode');
BEGIN
  EXECUTE current_setting('wk.prelude');
  t0 := clock_timestamp();
  INSERT INTO core.users (id, email, name, status, locale, created_at, updated_at)
  SELECT md5('wk_bench_write:' || mode || ':' || i)::uuid, 'wi_' || mode || i || '@bench.example.test',
         (ARRAY['Nguyễn Văn An', 'Trần Thị Hương', 'Lê Hoàng Nam', 'Phạm Minh Tuấn', 'Võ Thị Mai'])[1 + i % 5] || ' ' || i, 'active', 'vi', now(), now()
    FROM generate_series(1, n) i;
  t1 := clock_timestamp();
  UPDATE core.users SET name = name || ' (đổi)', updated_at = now() WHERE id IN (SELECT id FROM core.users ORDER BY id LIMIT n);
  t2 := clock_timestamp();
  RAISE NOTICE '% : insert % rows % ms (% us/row) | rename % rows % ms (% us/row)', mode, n, round(extract(epoch FROM t1 - t0) * 1000),
    round(extract(epoch FROM t1 - t0) * 1e6 / n), n, round(extract(epoch FROM t2 - t1) * 1000), round(extract(epoch FROM t2 - t1) * 1e6 / n);
END $do$;
ROLLBACK;
VACUUM core.users;
