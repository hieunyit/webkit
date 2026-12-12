-- +goose Up
-- R1 (plugin-contract §R.4): three isolation levels. For `isolated` plugins:
--   * plugin_read: a reader plugin may SELECT the objects another plugin exports in schema <target>_api. The migrate job
--     records the declared pairs here (from the compiled manifests); core.plugin_read_apply() grants/revokes USAGE on
--     the schema and SELECT on the object, only while both plugins are enabled, present, and the pair is approved
--     (reader approved_capabilities.plugin_read and target approved_capabilities.exports). The core calls it after
--     :enable/:disable/:approveCapabilities and at startup; the migrate job after provisioning.
--   * two more core_api views (no e-mail): users_directory and group_member_counts.
CREATE TABLE IF NOT EXISTS core.plugin_read_grants (
    reader_id  text NOT NULL,
    target_id  text NOT NULL,
    object     text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (reader_id, target_id, object),
    CHECK (reader_id <> target_id),
    CHECK (target_id ~ '^[a-z][a-z0-9_]{1,30}$' AND object ~ '^[a-z][a-z0-9_]{0,62}$')
);
REVOKE ALL ON core.plugin_read_grants FROM PUBLIC;

-- +goose StatementBegin
-- Applies core.plugin_read_grants (see above). SECURITY DEFINER: the migrate role owns it, owns every <id>_api schema
-- and is a member of every plugin role, so it may grant on the plugins' objects. Identifiers come from validated
-- columns and are quoted with %I. Returns the number of (reader, object) pairs granted.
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
  -- USAGE on a foreign <target>_api schema only while at least one of the reader's pairs on it is granted.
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

-- Directory of users without contact data: what a plugin needs to show "created by" / pickers. Same row filter as
-- users_public (approved core_read), never an e-mail, phone or login.
CREATE OR REPLACE VIEW core_api.users_directory WITH (security_barrier) AS
    SELECT u.id, u.name, u.status, u.created_at FROM core.users u WHERE (SELECT core.plugin_may_read('users_directory'));
REVOKE ALL ON core_api.users_directory FROM PUBLIC;

-- Member count per group (non-expired memberships), no member identities.
CREATE OR REPLACE VIEW core_api.group_member_counts WITH (security_barrier) AS
    SELECT m.group_id, count(*)::bigint AS n FROM core.group_members m
     WHERE (m.expires_at IS NULL OR m.expires_at > now()) AND (SELECT core.plugin_may_read('group_member_counts'))
     GROUP BY m.group_id;
REVOKE ALL ON core_api.group_member_counts FROM PUBLIC;

-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') THEN
    GRANT EXECUTE ON FUNCTION core.plugin_read_apply() TO webkit_app;
    GRANT SELECT ON core.plugin_read_grants TO webkit_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP VIEW IF EXISTS core_api.group_member_counts;
DROP VIEW IF EXISTS core_api.users_directory;
DROP FUNCTION IF EXISTS core.plugin_read_apply();
DROP TABLE IF EXISTS core.plugin_read_grants;
