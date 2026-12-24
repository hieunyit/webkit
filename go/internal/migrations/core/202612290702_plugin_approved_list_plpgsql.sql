-- +goose Up
-- core.plugin_approved_list: the same result for every input, computed in plpgsql over simple expressions only.
-- The previous body (202612231005) is an SQL function with SET search_path, which PostgreSQL never inlines: every call
-- ran its SELECT through the SQL-function executor, which plans it again on each call whatever plan_cache_mode says.
-- core.plugin_caller() calls it five times, so every core_api function (core_api.machine_require and
-- core_api.human_require included) paid five plannings per call. plpgsql keeps the plan of a simple expression for
-- the session, so the body below is never planned per call. Same signature, volatility, owner and grants (CREATE OR
-- REPLACE keeps them), so rolling deploys are unaffected. The equivalence over edge cases (NULL list or approval, a
-- non-array approval, NULL elements, wildcards, duplicates, order) is checked against the old body by
-- TestPluginApprovedListMatchesSQLBody (go/internal/platform/pluginiso).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_approved_list(list text[], approved jsonb) RETURNS text[]
LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE
  res text[] := '{}';
  e text;
  a text;
  n integer;
BEGIN
  IF list IS NULL OR approved IS NULL OR jsonb_typeof(approved) <> 'array' THEN
    RETURN res; -- a missing (NULL) or non-array approval approves nothing (202612231005)
  END IF;
  n := jsonb_array_length(approved);
  FOREACH e IN ARRAY list LOOP
    FOR i IN 0 .. n - 1 LOOP
      a := approved ->> i; -- the text of element i, NULL for a JSON null (as jsonb_array_elements_text)
      IF a = e OR (right(e, 1) <> '*' AND right(a, 2) IN ('.*', ':*')
                   AND left(e, length(a) - 1) = left(a, length(a) - 1)) THEN
        res := res || e;
        EXIT;
      END IF;
    END LOOP;
  END LOOP;
  RETURN res;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_approved_list(text[], jsonb) FROM PUBLIC;

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_approved_list(list text[], approved jsonb) RETURNS text[]
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT coalesce((
    SELECT array_agg(e) FROM unnest(list) e
     WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN approved ELSE '[]' END) a
                    WHERE a = e OR (right(e, 1) <> '*' AND right(a, 2) IN ('.*', ':*')
                                    AND left(e, length(a) - 1) = left(a, length(a) - 1)))), '{}')
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_approved_list(text[], jsonb) FROM PUBLIC;
