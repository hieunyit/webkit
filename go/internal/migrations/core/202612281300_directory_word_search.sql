-- +goose Up
-- Plan v2 B1 (docs/DECISIONS.md "v2 B1"): the directory search finds a name by any of its words, not only by the start
-- of the name or its last word ("van" and "van an" find "Nguyễn Văn An"; "nguyen" still finds it by prefix).
--
-- Chosen by benchmark on 500,000 users / 50,000 groups (tools/core-api-bench/baselines/search-audit-pr15b/): a
-- word-suffix table. For each word of a folded name after the first, one row (suffix = the folded name from that word to
-- its end), indexed on (suffix, folded name, id): a search term is a prefix range of that index, exact, index-only, no
-- heap recheck. pg_trgm / FTS GIN indexes are smaller but recheck every candidate by recomputing the folded name
-- (7-27 us a row: a few thousand candidates cost 100+ ms), and ILIKE '%x%' is a full scan.
--
-- A term that is a common word (a surname, "van") matches thousands of rows that the word-suffix index returns in suffix
-- order, not in the (folded name, id) order of the contract, and sorting them all costs O(matches). So the function counts
-- the index entries of the term first (capped): a rare term is answered by the index exactly, with a small sort; a common
-- term is answered by walking the covering name index in order and keeping the first matches (a common word shows up
-- within a few hundred entries), and a walk that comes up short (matches bunched late in the order) falls back to the
-- index, which is exact whatever the term. Same contract as before: (folded name, id) order, keyset (p_after_name,
-- p_after_id), limit 1..100, accent and case folding (core.name_fold), uuid lookup, 22023 for a bad argument. The
-- last-word branch of 202612271000 is a special case of the word match (users_name_last_idx is dropped: no longer read,
-- one index less to write).
--
-- Words are the runs after a single ' ' of the folded name, as the walk's LIKE '% term%' reads them, so both paths agree.

CREATE TABLE core.user_name_words (
    user_id uuid NOT NULL REFERENCES core.users (id) ON DELETE CASCADE,
    pos     integer NOT NULL,
    suffix  text COLLATE "C" NOT NULL,
    key     text COLLATE "C" NOT NULL,
    PRIMARY KEY (user_id, pos)
);
CREATE TABLE core.group_name_words (
    group_id uuid NOT NULL REFERENCES core.groups (id) ON DELETE CASCADE,
    pos      integer NOT NULL,
    suffix   text COLLATE "C" NOT NULL,
    key      text COLLATE "C" NOT NULL,
    PRIMARY KEY (group_id, pos)
);
REVOKE ALL ON core.user_name_words, core.group_name_words FROM PUBLIC;

-- +goose StatementBegin
-- (position, suffix) of every word after the first of the folded name p.
CREATE OR REPLACE FUNCTION core.name_word_suffixes(p text) RETURNS TABLE (pos integer, suffix text)
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT i, pg_catalog.substr(p, i) FROM pg_catalog.generate_series(2, pg_catalog.length(p)) i
   WHERE pg_catalog.substr(p, i - 1, 1) = ' ' AND pg_catalog.substr(p, i, 1) <> ' '
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.name_word_suffixes(text) FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.user_name_words_sync() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE k text := core.name_fold(NEW.name);
BEGIN
  IF TG_OP = 'UPDATE' THEN
    DELETE FROM core.user_name_words WHERE user_id = NEW.id;
  END IF;
  INSERT INTO core.user_name_words (user_id, pos, suffix, key) SELECT NEW.id, w.pos, w.suffix, k FROM core.name_word_suffixes(k) w;
  RETURN NULL;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.user_name_words_sync() FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.group_name_words_sync() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE k text := core.name_fold(NEW.name);
BEGIN
  IF TG_OP = 'UPDATE' THEN
    DELETE FROM core.group_name_words WHERE group_id = NEW.id;
  END IF;
  INSERT INTO core.group_name_words (group_id, pos, suffix, key) SELECT NEW.id, w.pos, w.suffix, k FROM core.name_word_suffixes(k) w;
  RETURN NULL;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.group_name_words_sync() FROM PUBLIC;

INSERT INTO core.user_name_words (user_id, pos, suffix, key)
SELECT u.id, w.pos, w.suffix, f.k FROM core.users u, LATERAL (SELECT core.name_fold(u.name) AS k) f, LATERAL core.name_word_suffixes(f.k) w;
INSERT INTO core.group_name_words (group_id, pos, suffix, key)
SELECT g.id, w.pos, w.suffix, f.k FROM core.groups g, LATERAL (SELECT core.name_fold(g.name) AS k) f, LATERAL core.name_word_suffixes(f.k) w;

-- after the backfill: built once, not row by row
CREATE INDEX user_name_words_suffix_idx ON core.user_name_words (suffix, key, user_id);
CREATE INDEX group_name_words_suffix_idx ON core.group_name_words (suffix, key, group_id);

CREATE TRIGGER user_name_words_ins AFTER INSERT ON core.users FOR EACH ROW EXECUTE FUNCTION core.user_name_words_sync();
CREATE TRIGGER user_name_words_upd AFTER UPDATE OF name ON core.users FOR EACH ROW
    WHEN (OLD.name IS DISTINCT FROM NEW.name) EXECUTE FUNCTION core.user_name_words_sync();
CREATE TRIGGER group_name_words_ins AFTER INSERT ON core.groups FOR EACH ROW EXECUTE FUNCTION core.group_name_words_sync();
CREATE TRIGGER group_name_words_upd AFTER UPDATE OF name ON core.groups FOR EACH ROW
    WHEN (OLD.name IS DISTINCT FROM NEW.name) EXECUTE FUNCTION core.group_name_words_sync();

DROP INDEX IF EXISTS core.users_name_last_idx;

-- +goose StatementBegin
-- Users whose folded name starts with the folded p_query, or has a word that starts with it ("van" and "van an" find
-- "Nguyễn Văn An", "mul" finds "Anna Müller"; a multi-word term matches consecutive words); a uuid finds that user (first
-- page only). Ordered by (folded name, id), keyset p_after_name / p_after_id. Columns of users_directory.
-- Plan: the prefix is a range scan of users_name_fold_idx (index-only, LIMIT n). The word match first counts, up to 1,500,
-- the entries of the word-suffix index for the term: fewer means a rare term, answered exactly by that index (DISTINCT,
-- sorted, n heap rows); otherwise the term is common and the answer is the first n matches of an in-order walk of
-- users_name_fold_idx, bounded at 20,000 entries (a common word is found within a few hundred); a walk that does not find n
-- falls back to the word-suffix index, which is exact whatever the term. seqscan / bitmapscan off as in 202612271000 (the
-- folded name is never recomputed per row).
CREATE OR REPLACE FUNCTION core_api.users_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)
RETURNS TABLE (id uuid, name text, status text, created_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
SET enable_seqscan = off SET enable_bitmapscan = off AS $fn$
DECLARE n integer; t text; c text; raw text; keyset text := ''; wkeyset text := ''; ukeyset text := '';
        cnt integer; ids uuid[] := '{}'; use_words boolean := true;
BEGIN
  IF NOT core.plugin_may_read('users_directory') THEN
    RAISE EXCEPTION 'core_api: users_search needs core_read users_directory' USING ERRCODE = '42501';
  END IF;
  n := core.core_api_limit(p_limit, 100);
  c := core.core_api_cursor(p_after_name, p_after_id);
  IF btrim(coalesce(p_query, '')) ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
    RETURN QUERY SELECT u.id, u.name, u.status, u.created_at FROM core.users u
                  WHERE u.id = btrim(p_query)::uuid AND p_after_id IS NULL;
    RETURN;
  END IF;
  t := core.core_api_search_term(p_query);
  raw := regexp_replace(t, '\\(.)', '\1', 'g'); -- the folded term without its LIKE escapes
  t := t || '%';
  IF c IS NOT NULL THEN
    keyset  := ' AND (core.name_fold(u.name) COLLATE "C", u.id) > ($2 COLLATE "C", $3)';
    wkeyset := ' WHERE (core.name_fold(u.name) COLLATE "C", u.id) > ($2 COLLATE "C", $3)';
    ukeyset := ' AND (w.key, w.user_id) > ($2 COLLATE "C", $3)';
  END IF;
  EXECUTE 'SELECT count(*) FROM (SELECT 1 FROM core.user_name_words w WHERE w.suffix LIKE $1 AND w.key NOT LIKE $1'
          || ukeyset || ' LIMIT 1500) s' INTO cnt USING t, c, p_after_id;
  IF cnt >= 1500 THEN
    EXECUTE 'SELECT coalesce(array_agg(h.id), ''{}'') FROM (
               SELECT w.id FROM (SELECT u.id, core.name_fold(u.name) COLLATE "C" AS k FROM core.users u' || wkeyset ||
            '    ORDER BY 2, 1 LIMIT 20000) w
                WHERE strpos(w.k, $4) > 0 AND w.k NOT LIKE $1 LIMIT $5) h'
      INTO ids USING t, c, p_after_id, ' ' || raw, n;
    use_words := cardinality(ids) < n;
  END IF;
  RETURN QUERY EXECUTE
    'SELECT s.id, s.name, s.status, s.created_at FROM (
       (SELECT u.id, u.name, u.status, u.created_at, core.name_fold(u.name) COLLATE "C" AS k
          FROM core.users u WHERE core.name_fold(u.name) COLLATE "C" LIKE $1' || keyset || ' ORDER BY 5, 1 LIMIT $4)
       UNION ALL (SELECT u.id, u.name, u.status, u.created_at, core.name_fold(u.name) COLLATE "C" FROM core.users u WHERE u.id = ANY($5))
       UNION ALL (SELECT u.id, u.name, u.status, u.created_at, x.key
                    FROM (SELECT DISTINCT w.key, w.user_id FROM core.user_name_words w
                           WHERE $6 AND w.suffix LIKE $1 AND w.key NOT LIKE $1' || ukeyset || '
                           ORDER BY 1, 2 LIMIT $4) x JOIN core.users u ON u.id = x.user_id)
     ) s ORDER BY s.k, s.id LIMIT $4'
    USING t, c, p_after_id, n, CASE WHEN use_words THEN '{}'::uuid[] ELSE ids END, use_words;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.users_search(text, text, uuid, integer) FROM PUBLIC;

-- +goose StatementBegin
-- Groups whose folded name starts with the folded p_query or has a word that starts with it ("ha noi" finds "Phòng Hà Nội
-- 012", "noi" too). As users_search (count up to 600 entries, walk bounded at 10,000). Columns of groups_public.
CREATE OR REPLACE FUNCTION core_api.groups_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)
RETURNS TABLE (id uuid, name text, source text)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
SET enable_seqscan = off SET enable_bitmapscan = off AS $fn$
DECLARE n integer; t text; c text; raw text; keyset text := ''; wkeyset text := ''; ukeyset text := '';
        cnt integer; ids uuid[] := '{}'; use_words boolean := true;
BEGIN
  IF NOT core.plugin_may_read('groups_public') THEN
    RAISE EXCEPTION 'core_api: groups_search needs core_read groups_public' USING ERRCODE = '42501';
  END IF;
  n := core.core_api_limit(p_limit, 100);
  c := core.core_api_cursor(p_after_name, p_after_id);
  IF btrim(coalesce(p_query, '')) ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
    RETURN QUERY SELECT g.id, g.name, g.source FROM core.groups g WHERE g.id = btrim(p_query)::uuid AND p_after_id IS NULL;
    RETURN;
  END IF;
  t := core.core_api_search_term(p_query);
  raw := regexp_replace(t, '\\(.)', '\1', 'g');
  t := t || '%';
  IF c IS NOT NULL THEN
    keyset  := ' AND (core.name_fold(g.name) COLLATE "C", g.id) > ($2 COLLATE "C", $3)';
    wkeyset := ' WHERE (core.name_fold(g.name) COLLATE "C", g.id) > ($2 COLLATE "C", $3)';
    ukeyset := ' AND (w.key, w.group_id) > ($2 COLLATE "C", $3)';
  END IF;
  EXECUTE 'SELECT count(*) FROM (SELECT 1 FROM core.group_name_words w WHERE w.suffix LIKE $1 AND w.key NOT LIKE $1'
          || ukeyset || ' LIMIT 600) s' INTO cnt USING t, c, p_after_id;
  IF cnt >= 600 THEN
    EXECUTE 'SELECT coalesce(array_agg(h.id), ''{}'') FROM (
               SELECT w.id FROM (SELECT g.id, core.name_fold(g.name) COLLATE "C" AS k FROM core.groups g' || wkeyset ||
            '    ORDER BY 2, 1 LIMIT 10000) w
                WHERE strpos(w.k, $4) > 0 AND w.k NOT LIKE $1 LIMIT $5) h'
      INTO ids USING t, c, p_after_id, ' ' || raw, n;
    use_words := cardinality(ids) < n;
  END IF;
  RETURN QUERY EXECUTE
    'SELECT s.id, s.name, s.source FROM (
       (SELECT g.id, g.name, g.source, core.name_fold(g.name) COLLATE "C" AS k
          FROM core.groups g WHERE core.name_fold(g.name) COLLATE "C" LIKE $1' || keyset || ' ORDER BY 4, 1 LIMIT $4)
       UNION ALL (SELECT g.id, g.name, g.source, core.name_fold(g.name) COLLATE "C" FROM core.groups g WHERE g.id = ANY($5))
       UNION ALL (SELECT g.id, g.name, g.source, x.key
                    FROM (SELECT DISTINCT w.key, w.group_id FROM core.group_name_words w
                           WHERE $6 AND w.suffix LIKE $1 AND w.key NOT LIKE $1' || ukeyset || '
                           ORDER BY 1, 2 LIMIT $4) x JOIN core.groups g ON g.id = x.group_id)
     ) s ORDER BY s.k, s.id LIMIT $4'
    USING t, c, p_after_id, n, CASE WHEN use_words THEN '{}'::uuid[] ELSE ids END, use_words;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.groups_search(text, text, uuid, integer) FROM PUBLIC;

-- +goose Down
-- The definitions of 202612271000 (prefix and last-word search; no word-suffix tables), the last-word index back.
-- +goose StatementBegin
-- Users whose folded name starts with the folded p_query ("nguyen van" finds "Nguyễn Văn An" and "Nguyen Van Binh"),
-- or, for a one-word p_query, whose last word does ("an" finds "Nguyễn Văn An", "mul" finds "Anna Müller"); a
-- p_query that is a uuid finds that user (first page only). Ordered by (folded name, id); next page: p_after_name /
-- p_after_id = name / id of the last row. Columns of users_directory.
-- Plan: each branch is a range scan of its covering index (users_name_fold_idx, users_name_last_idx: index-only, the
-- folded keys are read from the index, never recomputed per row), LIMIT n each, then the union is cut to n. Planned
-- with the actual values (EXECUTE ... USING) so a range is a range, not a generic plan. enable_seqscan and
-- enable_bitmapscan off (this function only): both would read the heap and recompute the folded name of every row
-- they filter or sort (~7 us a row, 350 ms for a frequent letter at 50,000 users); the planner does not know an
-- index-only scan avoids that.
CREATE OR REPLACE FUNCTION core_api.users_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)
RETURNS TABLE (id uuid, name text, status text, created_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
SET enable_seqscan = off SET enable_bitmapscan = off AS $fn$
DECLARE n integer; t text; c text; keyset text := ''; last text := '';
BEGIN
  IF NOT core.plugin_may_read('users_directory') THEN
    RAISE EXCEPTION 'core_api: users_search needs core_read users_directory' USING ERRCODE = '42501';
  END IF;
  n := core.core_api_limit(p_limit, 100);
  c := core.core_api_cursor(p_after_name, p_after_id);
  IF btrim(coalesce(p_query, '')) ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
    RETURN QUERY SELECT u.id, u.name, u.status, u.created_at FROM core.users u
                  WHERE u.id = btrim(p_query)::uuid AND p_after_id IS NULL;
    RETURN;
  END IF;
  t := core.core_api_search_term(p_query) || '%';
  IF c IS NOT NULL THEN
    keyset := ' AND (core.name_fold(u.name) COLLATE "C", u.id) > ($2 COLLATE "C", $3)';
  END IF;
  IF position(' ' IN t) = 0 THEN
    last := ' UNION ALL (SELECT u.id, u.name, u.status, u.created_at, core.name_fold(u.name) COLLATE "C" AS k
        FROM core.users u WHERE core.name_fold_last(u.name) COLLATE "C" LIKE $1
         AND core.name_fold(u.name) COLLATE "C" NOT LIKE $1' || keyset || ' ORDER BY 5, 1 LIMIT $4)';
  END IF;
  RETURN QUERY EXECUTE
    'SELECT s.id, s.name, s.status, s.created_at FROM (
       (SELECT u.id, u.name, u.status, u.created_at, core.name_fold(u.name) COLLATE "C" AS k
          FROM core.users u WHERE core.name_fold(u.name) COLLATE "C" LIKE $1' || keyset || ' ORDER BY 5, 1 LIMIT $4)'
    || last || ') s ORDER BY s.k, s.id LIMIT $4'
    USING t, c, p_after_id, n;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.users_search(text, text, uuid, integer) FROM PUBLIC;

-- +goose StatementBegin
-- Groups whose folded name starts with the folded p_query or has a word that does ("ha noi" finds "Phòng Hà Nội 012");
-- a uuid finds that group. Ordered and paged as users_search. Columns of groups_public. Groups are few (thousands):
-- the plan walks groups_name_fold_idx in order, index-only (the folded name is read from the index), up to the limit;
-- seq and bitmap scans off for the same reason as users_search (a search without match: 2.6 ms instead of 135 ms).
CREATE OR REPLACE FUNCTION core_api.groups_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)
RETURNS TABLE (id uuid, name text, source text)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
SET enable_seqscan = off SET enable_bitmapscan = off AS $fn$
DECLARE n integer; t text; c text; keyset text := '';
BEGIN
  IF NOT core.plugin_may_read('groups_public') THEN
    RAISE EXCEPTION 'core_api: groups_search needs core_read groups_public' USING ERRCODE = '42501';
  END IF;
  n := core.core_api_limit(p_limit, 100);
  c := core.core_api_cursor(p_after_name, p_after_id);
  IF btrim(coalesce(p_query, '')) ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
    RETURN QUERY SELECT g.id, g.name, g.source FROM core.groups g WHERE g.id = btrim(p_query)::uuid AND p_after_id IS NULL;
    RETURN;
  END IF;
  t := core.core_api_search_term(p_query);
  IF c IS NOT NULL THEN
    keyset := ' AND (core.name_fold(g.name) COLLATE "C", g.id) > ($3 COLLATE "C", $4)';
  END IF;
  RETURN QUERY EXECUTE
    'SELECT g.id, g.name, g.source FROM core.groups g
      WHERE (core.name_fold(g.name) COLLATE "C" LIKE $1 OR core.name_fold(g.name) COLLATE "C" LIKE $2)' || keyset ||
    ' ORDER BY core.name_fold(g.name) COLLATE "C", g.id LIMIT $5'
    USING t || '%', '% ' || t || '%', c, p_after_id, n;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.groups_search(text, text, uuid, integer) FROM PUBLIC;

DROP TRIGGER IF EXISTS group_name_words_upd ON core.groups;
DROP TRIGGER IF EXISTS group_name_words_ins ON core.groups;
DROP TRIGGER IF EXISTS user_name_words_upd ON core.users;
DROP TRIGGER IF EXISTS user_name_words_ins ON core.users;
DROP FUNCTION IF EXISTS core.group_name_words_sync();
DROP FUNCTION IF EXISTS core.user_name_words_sync();
DROP TABLE IF EXISTS core.group_name_words;
DROP TABLE IF EXISTS core.user_name_words;
DROP FUNCTION IF EXISTS core.name_word_suffixes(text);
CREATE INDEX IF NOT EXISTS users_name_last_idx ON core.users ((core.name_fold_last(name) COLLATE "C"),
    (core.name_fold(name) COLLATE "C"), id) INCLUDE (name, status, created_at);
