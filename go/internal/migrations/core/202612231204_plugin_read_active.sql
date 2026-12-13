-- +goose Up
-- Review of wave R (P1): plugin_read was revoked only for a `missing` plugin, so a reader or target that is
-- tripped, failed or pending_approval kept its SELECT on the other plugin's <target>_api objects. Only an active,
-- enabled pair of plugins may read.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_read_apply() RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE r record; granted integer := 0; ok boolean;
BEGIN
  FOR r IN
    SELECT g.reader_id, g.target_id, g.object, 'webkit_plugin_' || g.reader_id AS role,
           g.target_id || '_api' AS sch,
           coalesce(rp.enabled AND rp.state = 'active', false)
             AND coalesce(tp.enabled AND tp.state = 'active', false)
             AND coalesce(rp.approved_capabilities -> 'plugin_read', '[]'::jsonb) ? (g.target_id || '.' || g.object)
             AND coalesce(tp.approved_capabilities -> 'exports', '[]'::jsonb) ? g.object AS allowed
      FROM core.plugin_read_grants g
      LEFT JOIN core.plugins rp ON rp.id = g.reader_id
      LEFT JOIN core.plugins tp ON tp.id = g.target_id
     ORDER BY 1, 2, 3
  LOOP
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r.role)
       OR NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = r.sch) THEN
      CONTINUE;
    END IF;
    ok := r.allowed AND to_regclass(format('%I.%I', r.sch, r.object)) IS NOT NULL;
    IF ok THEN
      EXECUTE format('GRANT USAGE ON SCHEMA %I TO %I', r.sch, r.role);
      EXECUTE format('GRANT SELECT ON %I.%I TO %I', r.sch, r.object, r.role);
      granted := granted + 1;
    ELSIF to_regclass(format('%I.%I', r.sch, r.object)) IS NOT NULL THEN
      EXECUTE format('REVOKE ALL ON %I.%I FROM %I', r.sch, r.object, r.role);
    END IF;
  END LOOP;
  FOR r IN
    SELECT DISTINCT g.target_id || '_api' AS sch, 'webkit_plugin_' || g.reader_id AS role
      FROM core.plugin_read_grants g
     WHERE EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_plugin_' || g.reader_id)
       AND EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = g.target_id || '_api')
  LOOP
    IF NOT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
                    WHERE n.nspname = r.sch AND has_table_privilege(r.role, c.oid, 'SELECT')) THEN
      EXECUTE format('REVOKE USAGE ON SCHEMA %I FROM %I', r.sch, r.role);
    END IF;
  END LOOP;
  RETURN granted;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_read_apply() FROM PUBLIC;

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_read_apply() RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE r record; granted integer := 0; ok boolean;
BEGIN
  FOR r IN
    SELECT g.reader_id, g.target_id, g.object, 'webkit_plugin_' || g.reader_id AS role,
           g.target_id || '_api' AS sch,
           coalesce(rp.enabled AND rp.state <> 'missing', false)
             AND coalesce(tp.enabled AND tp.state <> 'missing', false)
             AND coalesce(rp.approved_capabilities -> 'plugin_read', '[]'::jsonb) ? (g.target_id || '.' || g.object)
             AND coalesce(tp.approved_capabilities -> 'exports', '[]'::jsonb) ? g.object AS allowed
      FROM core.plugin_read_grants g
      LEFT JOIN core.plugins rp ON rp.id = g.reader_id
      LEFT JOIN core.plugins tp ON tp.id = g.target_id
     ORDER BY 1, 2, 3
  LOOP
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r.role)
       OR NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = r.sch) THEN
      CONTINUE;
    END IF;
    ok := r.allowed AND to_regclass(format('%I.%I', r.sch, r.object)) IS NOT NULL;
    IF ok THEN
      EXECUTE format('GRANT USAGE ON SCHEMA %I TO %I', r.sch, r.role);
      EXECUTE format('GRANT SELECT ON %I.%I TO %I', r.sch, r.object, r.role);
      granted := granted + 1;
    ELSIF to_regclass(format('%I.%I', r.sch, r.object)) IS NOT NULL THEN
      EXECUTE format('REVOKE ALL ON %I.%I FROM %I', r.sch, r.object, r.role);
    END IF;
  END LOOP;
  FOR r IN
    SELECT DISTINCT g.target_id || '_api' AS sch, 'webkit_plugin_' || g.reader_id AS role
      FROM core.plugin_read_grants g
     WHERE EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_plugin_' || g.reader_id)
       AND EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = g.target_id || '_api')
  LOOP
    IF NOT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
                    WHERE n.nspname = r.sch AND has_table_privilege(r.role, c.oid, 'SELECT')) THEN
      EXECUTE format('REVOKE USAGE ON SCHEMA %I FROM %I', r.sch, r.role);
    END IF;
  END LOOP;
  RETURN granted;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_read_apply() FROM PUBLIC;
