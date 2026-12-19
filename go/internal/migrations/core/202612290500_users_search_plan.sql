-- +goose Up
-- Keep the covering indexes and word-search strategy of 202612281300.
-- Explicit prefix ranges let PL/pgSQL reuse the plans even when the query
-- and cursor change. Dynamic LIKE queries needed planning on every call.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core_api.users_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)
RETURNS TABLE (id uuid, name text, status text, created_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
SET plan_cache_mode = force_generic_plan SET enable_seqscan = off SET enable_bitmapscan = off AS $fn$
DECLARE
  n integer;
  raw text;
  hi text;
  last_cp integer;
  c text;
  cursor_id uuid;
  min_id constant uuid := '00000000-0000-0000-0000-000000000000';
  ids uuid[];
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
  raw := regexp_replace(core.core_api_search_term(p_query), '\\(.)', '\1', 'g');
  -- Explicit half-open prefix bounds keep cached plans indexable. Under C
  -- collation UTF-8 sorts by code point. Carry past U+10FFFF and skip surrogates.
  hi := rtrim(raw, chr(1114111));
  IF hi = '' THEN
    -- Only maximal code points. Use the last keys in this snapshot.
    SELECT greatest((SELECT w.suffix FROM core.user_name_words w ORDER BY 1 DESC LIMIT 1),
                    (SELECT core.name_fold(u.name) COLLATE "C" FROM core.users u ORDER BY 1 DESC LIMIT 1))
           || ' ' INTO hi;
  ELSE
    last_cp := ascii(right(hi, 1));
    hi := left(hi, -1) || chr(CASE WHEN last_cp = 55295 THEN 57344 ELSE last_cp + 1 END);
  END IF;

  -- Empty folded names cannot match the nonempty search term.
  c := coalesce(c, '');
  cursor_id := coalesce(p_after_id, min_id);

  -- At 1,500 word matches, try a bounded walk in directory order. Include
  -- name prefixes too, so a full page is final and needs no second merge.
  IF EXISTS (SELECT 1 FROM core.user_name_words w WHERE w.suffix >= raw AND w.suffix < hi
        AND NOT starts_with(w.key, raw) AND (w.key, w.user_id) > (c, cursor_id) OFFSET 1499) THEN
    SELECT array_agg(h.id ORDER BY h.k, h.id) INTO ids FROM (
      SELECT w.id, w.k FROM (
        SELECT u.id, core.name_fold(u.name) COLLATE "C" AS k FROM core.users u
          WHERE (core.name_fold(u.name) COLLATE "C", u.id) > (c, cursor_id)
          ORDER BY 2, 1 LIMIT 20000
      ) w WHERE strpos(w.k, ' ' || raw) > 0 OR starts_with(w.k, raw)
      ORDER BY w.k, w.id LIMIT n
    ) h;
    IF cardinality(ids) = n THEN
      RETURN QUERY SELECT u.id, u.name, u.status, u.created_at
                     FROM unnest(ids) WITH ORDINALITY AS hit(uid, pos)
                     JOIN core.users u ON u.id = hit.uid ORDER BY hit.pos;
      RETURN;
    END IF;
  END IF;

  -- Rare term or incomplete walk. Seek directly to the greater of the
  -- prefix start and cursor, excluding only the exact cursor tuple.
  RETURN QUERY
    SELECT s.id, s.name, s.status, s.created_at FROM (
       (SELECT u.id, u.name, u.status, u.created_at, core.name_fold(u.name) COLLATE "C" AS k
          FROM core.users u
         WHERE (core.name_fold(u.name) COLLATE "C", u.id) >=
               (greatest(raw COLLATE "C", c), CASE WHEN c COLLATE "C" >= raw THEN cursor_id ELSE min_id END)
            AND core.name_fold(u.name) COLLATE "C" < hi
            AND (core.name_fold(u.name) COLLATE "C", u.id) <> (c, cursor_id)
          ORDER BY 5, 1 LIMIT n)
       UNION ALL (SELECT u.id, u.name, u.status, u.created_at, x.key
                    FROM (SELECT DISTINCT w.key, w.user_id FROM core.user_name_words w
                           WHERE w.suffix >= raw AND w.suffix < hi AND NOT starts_with(w.key, raw)
                             AND (w.key, w.user_id) > (c, cursor_id)
                           ORDER BY 1, 2 LIMIT n) x JOIN core.users u ON u.id = x.user_id)
     ) s ORDER BY s.k, s.id LIMIT n;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.users_search(text, text, uuid, integer) FROM PUBLIC;


-- +goose Down
-- +goose StatementBegin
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
