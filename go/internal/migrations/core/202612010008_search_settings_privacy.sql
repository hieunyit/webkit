-- +goose Up
ALTER TABLE core.users ADD COLUMN IF NOT EXISTS anonymized_at timestamptz;

CREATE TABLE core.saved_filters (
    id            uuid PRIMARY KEY,
    owner_user_id uuid NOT NULL,
    name          text NOT NULL,
    target        text NOT NULL,
    query         jsonb NOT NULL DEFAULT '{}',
    is_shared     bool NOT NULL DEFAULT false,
    version       bigint NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_user_id, target, name)
);
CREATE INDEX saved_filters_owner ON core.saved_filters (owner_user_id, target);
CREATE INDEX saved_filters_shared ON core.saved_filters (target) WHERE is_shared = true;

CREATE TABLE core.system_settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_by uuid,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE core.system_settings_meta (
    id         int PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    version    bigint NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO core.system_settings_meta (id, version) VALUES (1, 1) ON CONFLICT DO NOTHING;

CREATE TABLE core.privacy_notices (
    version      int PRIMARY KEY,
    content      text NOT NULL,
    published_by uuid,
    published_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE core.privacy_acknowledgements (
    user_id         uuid NOT NULL,
    notice_version  int NOT NULL REFERENCES core.privacy_notices(version),
    acknowledged_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, notice_version)
);

CREATE TABLE core.anonymization_requests (
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL,
    reason       text NOT NULL DEFAULT '',
    requested_by uuid,
    completed_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS core.anonymization_requests;
DROP TABLE IF EXISTS core.privacy_acknowledgements;
DROP TABLE IF EXISTS core.privacy_notices;
DROP TABLE IF EXISTS core.system_settings_meta;
DROP TABLE IF EXISTS core.system_settings;
DROP TABLE IF EXISTS core.saved_filters;
