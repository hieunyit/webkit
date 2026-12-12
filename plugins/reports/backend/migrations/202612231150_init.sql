-- +goose Up
-- Saved report definitions (R2). A definition names datasets and queries only; the numbers are computed at run time
-- through the dataset registry as the viewer, so nothing here is personal data except the owner's id.
CREATE TABLE IF NOT EXISTS reports.reports (
    id            uuid PRIMARY KEY,
    name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    description   text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
    owner_user_id uuid,                                  -- NULL = built-in report (read-only)
    is_shared     boolean NOT NULL DEFAULT false,        -- visible to every reports:read holder
    definition    jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
    version       bigint NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- GET /reports: the caller's own reports, then the shared and built-in ones.
CREATE INDEX IF NOT EXISTS reports_owner_idx ON reports.reports (owner_user_id, updated_at DESC, id);
CREATE INDEX IF NOT EXISTS reports_shared_idx ON reports.reports (updated_at DESC, id) WHERE is_shared OR owner_user_id IS NULL;

-- Built-in report combining two sources: core users by status and inventory resources by kind. Each viewer sees
-- only the sources their own permissions allow (the other source answers permission_denied).
INSERT INTO reports.reports (id, name, description, owner_user_id, is_shared, definition)
VALUES ('01900000-0000-7000-8000-00000000a001', 'Overview: users and resources',
        'Users by status (core) next to resources by kind (inventory).', NULL, true,
        '{"chart": "bar", "sources": [
            {"dataset_id": "core.users_by_status", "query": {"metrics": ["count"], "group_by": ["status"]}},
            {"dataset_id": "inventory.resources", "query": {"metrics": ["count"], "group_by": ["kind"]}}
          ]}')
ON CONFLICT (id) DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS reports.reports;
