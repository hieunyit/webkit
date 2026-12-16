-- +goose Up
-- Redis is the worker transport, while PostgreSQL remains the canonical job store and outbox.
ALTER TABLE core.jobs ADD COLUMN redis_published_at timestamptz;
CREATE INDEX jobs_redis_dispatch ON core.jobs (run_at, redis_published_at, id) WHERE status = 'queued';

-- +goose Down
DROP INDEX IF EXISTS core.jobs_redis_dispatch;
ALTER TABLE core.jobs DROP COLUMN IF EXISTS redis_published_at;
