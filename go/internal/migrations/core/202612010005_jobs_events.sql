-- +goose Up
CREATE TABLE core.jobs (
    id               uuid PRIMARY KEY,
    name             text NOT NULL,
    module           text NOT NULL DEFAULT '',
    payload          jsonb NOT NULL DEFAULT '{}',
    dedupe_key       text,
    status           text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','succeeded','failed','cancelled')),
    attempt          int NOT NULL DEFAULT 0,
    max_attempts     int NOT NULL DEFAULT 5,
    run_at           timestamptz NOT NULL DEFAULT now(),
    started_at       timestamptz,
    finished_at      timestamptz,
    progress         int NOT NULL DEFAULT 0 CHECK (progress >= 0 AND progress <= 100),
    progress_message text NOT NULL DEFAULT '',
    result           jsonb,
    last_error       jsonb,
    cancellable      bool NOT NULL DEFAULT true,
    created_by       uuid,
    worker_id        text NOT NULL DEFAULT '',
    lease_until      timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX jobs_dedupe_active ON core.jobs (name, dedupe_key)
    WHERE dedupe_key IS NOT NULL AND status IN ('queued','running');
CREATE INDEX jobs_claim ON core.jobs (run_at, id) WHERE status = 'queued';
CREATE INDEX jobs_lease ON core.jobs (lease_until) WHERE status = 'running';
CREATE INDEX jobs_list ON core.jobs (created_at DESC, id DESC);
CREATE INDEX jobs_status ON core.jobs (status, created_at DESC);
CREATE INDEX jobs_name ON core.jobs (name, created_at DESC);

CREATE TABLE core.job_schedules (
    name        text PRIMARY KEY,
    cron_expr   text NOT NULL,
    last_run_at timestamptz,
    next_run_at timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE core.outbox_events (
    id          uuid PRIMARY KEY,
    type        text NOT NULL,
    source      text NOT NULL DEFAULT '',
    occurred_at timestamptz NOT NULL DEFAULT now(),
    data        jsonb NOT NULL DEFAULT '{}',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX outbox_events_created ON core.outbox_events (created_at DESC);

CREATE TABLE core.event_deliveries (
    event_id        uuid NOT NULL REFERENCES core.outbox_events(id) ON DELETE CASCADE,
    subscription    text NOT NULL,
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','running','delivered','failed')),
    attempt         int NOT NULL DEFAULT 0,
    max_attempts    int NOT NULL DEFAULT 5,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    delivered_at    timestamptz,
    last_error      text NOT NULL DEFAULT '',
    PRIMARY KEY (event_id, subscription)
);
CREATE INDEX event_deliveries_due ON core.event_deliveries (next_attempt_at) WHERE status = 'pending';

-- +goose Down
DROP TABLE IF EXISTS core.event_deliveries;
DROP TABLE IF EXISTS core.outbox_events;
DROP TABLE IF EXISTS core.job_schedules;
DROP TABLE IF EXISTS core.jobs;
