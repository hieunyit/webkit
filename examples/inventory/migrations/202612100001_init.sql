-- +goose Up
CREATE TABLE IF NOT EXISTS inventory.resources (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    kind text NOT NULL,
    status text NOT NULL DEFAULT 'active',
    owner_user_id uuid NOT NULL,
    labels jsonb NOT NULL DEFAULT '{}'::jsonb,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_resources_status ON inventory.resources (status);
CREATE INDEX IF NOT EXISTS idx_resources_owner ON inventory.resources (owner_user_id);

-- +goose Down
DROP TABLE IF EXISTS inventory.resources;
