-- Bench-only copies of core_api.users_search / groups_search WITHOUT the function-level enable_seqscan/enable_bitmapscan
-- = off, to compare the planner hint (decision B1: a debt to verify on Large). Built from the installed definitions (so the
-- copies cannot drift), in the throwaway bench database only: the real functions are not touched. Run as the migrate role.
DO $do$
DECLARE f text; src text;
BEGIN
  FOREACH f IN ARRAY ARRAY['users_search', 'groups_search'] LOOP
    SELECT pg_get_functiondef(p.oid) INTO src FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
     WHERE n.nspname = 'core_api' AND p.proname = f;
    src := replace(src, 'core_api.' || f || '(', 'core_api.bench_' || f || '_default_planner(');
    src := regexp_replace(src, E'\\s+SET enable_seqscan TO ''off''', '');
    src := regexp_replace(src, E'\\s+SET enable_bitmapscan TO ''off''', '');
    IF src ~ 'enable_(seq|bitmap)scan' THEN RAISE EXCEPTION 'planner settings still in the copy of %', f; END IF;
    EXECUTE src;
    EXECUTE format('REVOKE ALL ON FUNCTION core_api.bench_%s_default_planner(text, text, uuid, integer) FROM PUBLIC', f);
    EXECUTE format('GRANT EXECUTE ON FUNCTION core_api.bench_%s_default_planner(text, text, uuid, integer) TO webkit_plugin_corebench', f);
  END LOOP;
END $do$;
