-- +goose Up
-- Core-owned saved dashboards. A plugin-era install is copied once before the plugin role is retired.
CREATE TABLE IF NOT EXISTS core.reports (
    id            uuid PRIMARY KEY,
    name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    description   text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
    owner_user_id uuid,
    is_shared     boolean NOT NULL DEFAULT false,
    definition    jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
    version       bigint NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS reports_owner_idx ON core.reports (owner_user_id, updated_at DESC, id);
CREATE INDEX IF NOT EXISTS reports_shared_idx ON core.reports (updated_at DESC, id) WHERE is_shared OR owner_user_id IS NULL;

-- +goose StatementBegin
DO $$
DECLARE
    had_plugin_table boolean := to_regclass('reports.reports') IS NOT NULL;
BEGIN
    IF had_plugin_table THEN
        -- The migrate role has temporary membership of the old plugin role while upgrading. Copy all rows as-is so
        -- user dashboards, versions and intentional removal of built-ins are preserved.
        INSERT INTO core.reports (id, name, description, owner_user_id, is_shared, definition, version, created_at, updated_at)
        SELECT id, name, description, owner_user_id, is_shared, definition, version, created_at, updated_at
          FROM reports.reports
        ON CONFLICT (id) DO NOTHING;
    ELSE
        -- Fresh core install: seed the standard dashboards. On upgrades with an old plugin table, its own seed rows
        -- are copied above instead, and deleted built-ins are not recreated.
        INSERT INTO core.reports (id, name, description, owner_user_id, is_shared, definition)
        VALUES
          ('01900000-0000-7000-8000-00000000a001', 'Overview: users and resources',
           'Users by status (core) next to resources by kind (inventory).', NULL, true,
           '{"chart":"bar","sources":[{"dataset_id":"core.users_by_status","query":{"metrics":["count"],"group_by":["status"]}},{"dataset_id":"inventory.resources","query":{"metrics":["count"],"group_by":["kind"]}}]}'),
          ('01900000-0000-7000-8000-00000000a002', 'System Operations Dashboard',
           'Interactive executive overview combining KPI metrics, sign-in trends, asset breakdown, and recent audit activity.', NULL, true,
           '{"chart":"bar","range_days":30,"sources":[{"dataset_id":"core.users_by_status","title":"Accounts Overview","chart":"kpi","layout":{"col":1,"row":1,"w":3,"h":1},"query":{"metrics":["count"],"group_by":["status"]}},{"dataset_id":"inventory.resources","title":"Managed Resources","chart":"kpi","layout":{"col":4,"row":1,"w":3,"h":1},"query":{"metrics":["count"],"group_by":["kind"]}},{"dataset_id":"core.plugins","chart":"kpi","layout":{"col":7,"row":1,"w":3,"h":1},"query":{"metrics":["count"],"group_by":["state"]}},{"dataset_id":"core.jobs","chart":"kpi","layout":{"col":10,"row":1,"w":3,"h":1},"query":{"metrics":["count"],"group_by":["state"]}},{"dataset_id":"core.logins_daily","chart":"area","layout":{"col":1,"row":2,"w":8,"h":2},"query":{"metrics":["count"],"group_by":["day"]}},{"dataset_id":"core.users_by_status","chart":"donut","layout":{"col":9,"row":2,"w":4,"h":2},"query":{"metrics":["count"],"group_by":["status"]}},{"dataset_id":"inventory.resources","chart":"bar","layout":{"col":1,"row":4,"w":5,"h":2},"query":{"metrics":["count"],"group_by":["kind"]}},{"dataset_id":"core.audit_daily","chart":"table","layout":{"col":6,"row":4,"w":7,"h":2},"query":{"metrics":["count"],"group_by":["module","result"],"order_by":[{"field":"count","is_desc":true}],"limit":50}}]}');
    END IF;
END $$;
-- +goose StatementEnd

-- Retire the plugin installation and credentials after the core copy. Keep the old schema as a rollback snapshot,
-- but prevent its isolated login from continuing to access a second copy of dashboard data.
DELETE FROM core.plugin_read_grants WHERE reader_id = 'reports' OR target_id = 'reports';
DELETE FROM core.plugin_grants WHERE plugin_id = 'reports';
DELETE FROM core.plugins WHERE id = 'reports';
-- +goose StatementBegin
DO $$
BEGIN
    -- ALTER ROLE needs ADMIN OPTION on the role. A role created by a DBA (plugins.provisioning: external) may not give
    -- it to the migrate role: the upgrade must not fail on that, the DBA disables the login (docs/runbook.md).
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_plugin_reports') THEN
        IF pg_has_role(current_user, 'webkit_plugin_reports', 'MEMBER WITH ADMIN OPTION') THEN
            EXECUTE 'ALTER ROLE webkit_plugin_reports NOLOGIN';
        ELSE
            RAISE WARNING 'webkit: cannot disable the login of the retired role webkit_plugin_reports (no ADMIN OPTION); run as a superuser: ALTER ROLE webkit_plugin_reports NOLOGIN';
        END IF;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
-- A rollback to the plugin-era binary must retain changes made after the copy. Recreate the old storage contract,
-- copy everything back, then let that binary's normal plugin migration/provisioning restore its role and grants.
CREATE SCHEMA IF NOT EXISTS reports;
CREATE TABLE IF NOT EXISTS reports.reports (
    id            uuid PRIMARY KEY,
    name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    description   text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
    owner_user_id uuid,
    is_shared     boolean NOT NULL DEFAULT false,
    definition    jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
    version       bigint NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
INSERT INTO reports.reports (id, name, description, owner_user_id, is_shared, definition, version, created_at, updated_at)
SELECT id, name, description, owner_user_id, is_shared, definition, version, created_at, updated_at
FROM core.reports
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    owner_user_id = EXCLUDED.owner_user_id,
    is_shared = EXCLUDED.is_shared,
    definition = EXCLUDED.definition,
    version = EXCLUDED.version,
    updated_at = EXCLUDED.updated_at;
CREATE INDEX IF NOT EXISTS reports_owner_idx ON reports.reports (owner_user_id, updated_at DESC, id);
CREATE INDEX IF NOT EXISTS reports_shared_idx ON reports.reports (updated_at DESC, id) WHERE is_shared OR owner_user_id IS NULL;
DROP TABLE IF EXISTS core.reports;
