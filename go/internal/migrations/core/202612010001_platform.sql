-- +goose Up
CREATE SCHEMA IF NOT EXISTS core;

CREATE TABLE IF NOT EXISTS core.idempotency_keys (
    caller_key       text NOT NULL,
    key              text NOT NULL,
    fingerprint      bytea NOT NULL,
    status           text NOT NULL CHECK (status IN ('in_progress', 'completed')),
    response_status  int,
    response_headers jsonb,
    response_body    bytea,
    created_at       timestamptz NOT NULL DEFAULT now(),
    expires_at       timestamptz NOT NULL,
    PRIMARY KEY (caller_key, key)
);
CREATE INDEX IF NOT EXISTS idempotency_keys_expires_at_idx ON core.idempotency_keys (expires_at);

CREATE TABLE IF NOT EXISTS core.rate_limits (
    scope          text NOT NULL,
    key            text NOT NULL,
    count          int NOT NULL DEFAULT 0,
    window_start   timestamptz NOT NULL DEFAULT now(),
    window_seconds int NOT NULL,
    PRIMARY KEY (scope, key)
);
CREATE INDEX IF NOT EXISTS rate_limits_window_start_idx ON core.rate_limits (window_start);

-- +goose Down
DROP TABLE IF EXISTS core.rate_limits;
DROP TABLE IF EXISTS core.idempotency_keys;
