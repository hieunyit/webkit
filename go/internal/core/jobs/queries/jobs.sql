-- name: InsertJob :one
-- Returns no row when an active job with the same (name, dedupe_key) already exists.
INSERT INTO core.jobs (id, name, module, payload, dedupe_key, status, run_at, created_by, created_at, updated_at)
VALUES (@id, @name, @module, @payload, @dedupe_key, 'queued', @run_at, @created_by, @now, @now)
ON CONFLICT (name, dedupe_key) WHERE dedupe_key IS NOT NULL AND status IN ('queued','running')
DO NOTHING
RETURNING id;

-- name: InsertOutboxEvent :exec
INSERT INTO core.outbox_events (id, type, source, occurred_at, data, created_at)
VALUES (@id, @type, @source, @occurred_at, @data, @occurred_at);

-- name: InsertEventDelivery :exec
INSERT INTO core.event_deliveries (event_id, subscription, status, next_attempt_at)
VALUES (@event_id, @subscription, 'pending', @next_attempt_at)
ON CONFLICT DO NOTHING;

-- name: UpdateJobProgress :execrows
-- worker_id '' = the caller is not a job handler; otherwise only the run that holds the claim may write.
UPDATE core.jobs SET progress = @progress, progress_message = @message, updated_at = @now
WHERE id = @id AND (@worker_id::text = '' OR (status = 'running' AND worker_id = @worker_id::text));

-- name: SetJobResult :execrows
UPDATE core.jobs SET result = @result, updated_at = @now
WHERE id = @id AND (@worker_id::text = '' OR (status = 'running' AND worker_id = @worker_id::text));

-- name: ReclaimExpiredLeases :many
-- A running job past its lease lost its worker (crash, OOM kill, SIGKILL). The attempt it used counts: queued again
-- while attempts remain, failed otherwise, so a job that kills its process stops after max_attempts processes.
-- Leases are written and judged with the database clock: pods whose clocks differ must agree on when one ends.
-- statement_timestamp(), not clock_timestamp(): it is stable within the statement, so jobs_lease can serve the range.
UPDATE core.jobs
SET status = CASE WHEN attempt >= max_attempts THEN 'failed' ELSE 'queued' END,
    finished_at = CASE WHEN attempt >= max_attempts THEN @now::timestamptz ELSE NULL END,
    last_error = CASE WHEN attempt >= max_attempts THEN @last_error::jsonb ELSE last_error END,
    worker_id = '', lease_until = NULL,
    redis_published_at = CASE WHEN attempt >= max_attempts THEN redis_published_at ELSE NULL END,
    updated_at = @now::timestamptz
WHERE status = 'running' AND lease_until IS NOT NULL AND lease_until < statement_timestamp()
RETURNING id, name, status, attempt, created_by;

-- name: ClaimDueJob :one
-- skip_names: jobs of plugins that are not enabled (or at their worker cap) stay queued (plugin gate, P1).
SELECT id, name, module, payload, attempt, max_attempts, created_by
FROM core.jobs
WHERE status = 'queued' AND run_at <= @now
  AND NOT (name = ANY(@skip_names::text[]))
ORDER BY run_at ASC, id ASC
FOR UPDATE SKIP LOCKED
LIMIT 1;

-- name: ClaimDueJobByID :one
-- A worker given a job id (a Redis stream entry) waits for the row lock instead of skipping it: the row is locked only
-- briefly (the dispatcher confirming its publish, or another worker starting the job), and a skipped row would drop
-- the entry. After the wait the conditions are checked again on the current row, so a job another worker started is
-- not returned.
SELECT id, name, module, payload, attempt, max_attempts, created_by
FROM core.jobs
WHERE id = @id AND status = 'queued' AND run_at <= @now
  AND NOT (name = ANY(@skip_names::text[]))
FOR UPDATE;

-- name: ClaimJobForRedisDispatch :one
-- The job row is the durable outbox. Timestamp leases prevent pods from repeatedly publishing the same due job;
-- stale timestamps are re-published after Redis restart/data loss. Duplicate messages are fenced by ClaimDueJob.
-- @claimed_at is the claim's stamp: back-dated so that a claim whose publish is never confirmed (the dispatcher died
-- between claim and publish) goes stale after the short claim timeout; ConfirmJobRedisDispatch moves it to the publish
-- time, which keeps the long redispatch window for a job that is on the stream.
WITH candidate AS (
    SELECT jobs.id FROM core.jobs AS jobs
    WHERE jobs.status = 'queued' AND jobs.run_at <= @now
      AND (jobs.redis_published_at IS NULL OR jobs.redis_published_at <= @retry_before::timestamptz)
      AND NOT (jobs.name = ANY(@skip_names::text[]))
    ORDER BY jobs.run_at ASC, jobs.id ASC
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
UPDATE core.jobs AS j SET redis_published_at = @claimed_at::timestamptz
FROM candidate AS c WHERE j.id = c.id
RETURNING j.id;

-- name: ConfirmJobRedisDispatch :execrows
-- The publish of the claim stamped @claimed_at succeeded: the job is on the stream until @published_at plus the
-- redispatch window. A claim taken over meanwhile (another stamp) or a job no longer queued is left alone.
UPDATE core.jobs SET redis_published_at = @published_at::timestamptz
WHERE id = @id AND status = 'queued' AND redis_published_at = @claimed_at::timestamptz;

-- name: ReleaseJobRedisDispatch :execrows
-- A worker that received the job's stream entry could not claim it (plugin gate or worker cap on that replica, or not
-- due by its clock): the entry is acknowledged and the job made publishable again after a short backoff (@retry_at is
-- now - redispatch + backoff), instead of after the redispatch window. The stamp only moves earlier, so a job is
-- published at most once per backoff even while replicas disagree on whether it can be claimed.
UPDATE core.jobs SET redis_published_at = @retry_at::timestamptz
WHERE id = @id AND status = 'queued' AND redis_published_at > @retry_at::timestamptz;

-- name: ResetJobRedisDispatch :execrows
UPDATE core.jobs SET redis_published_at = NULL
WHERE id = @id AND status = 'queued' AND redis_published_at = @attempt_at::timestamptz;

-- name: StartJob :exec
UPDATE core.jobs
SET status = 'running', attempt = @attempt, started_at = COALESCE(started_at, @now::timestamptz), worker_id = @worker_id,
    lease_until = statement_timestamp() + make_interval(secs => @lease_seconds::float8), unregistered_since = NULL,
    updated_at = @now::timestamptz
WHERE id = @id;

-- name: BounceJobs :many
-- The worker claimed (and holds the row lock of) job @id, whose handler its build does not register: a newer build's
-- kind during a rolling update, a plugin this pod lacks. The attempt is not used: that job, and up to 500 more due jobs
-- of the same name that no other session holds, go back to the queue in this one statement (one transaction, one
-- wake-up at most: the notify trigger skips rows bounced into the future), so a backlog of N such jobs costs about
-- N/500 transactions, not N. Each is due again after a delay: a quarter of the time it has been bouncing, at least
-- 30 s (a replica that registers it claims it on one of its next polls) and at most 5 min, plus up to 20% jitter.
-- unregistered_since keeps the first bounce (database clock). A job bounced for @fail_after_seconds is one no replica
-- runs (kind removed, a name nobody registers) and is failed with @last_error, unless its module is a plugin that
-- still has a core.plugins row (installed: disabled, or missing on some pods): that work keeps waiting.
-- The version is bumped by every bounce (jobs_bump_version), like any update of the row.
WITH batch AS (
    SELECT b.id FROM core.jobs b
    WHERE b.status = 'queued' AND b.name = @name AND b.run_at <= @now::timestamptz
    ORDER BY b.run_at, b.id
    LIMIT 500
    FOR UPDATE SKIP LOCKED
), ids AS (
    SELECT batch.id FROM batch UNION ALL SELECT @id::uuid
)
UPDATE core.jobs AS j
SET status = CASE WHEN (j.unregistered_since < statement_timestamp() - make_interval(secs => @fail_after_seconds::float8)
         AND NOT EXISTS (SELECT 1 FROM core.plugins p WHERE p.id = j.module)) THEN 'failed' ELSE j.status END,
    finished_at = CASE WHEN (j.unregistered_since < statement_timestamp() - make_interval(secs => @fail_after_seconds::float8)
         AND NOT EXISTS (SELECT 1 FROM core.plugins p WHERE p.id = j.module)) THEN @now::timestamptz ELSE j.finished_at END,
    last_error = CASE WHEN (j.unregistered_since < statement_timestamp() - make_interval(secs => @fail_after_seconds::float8)
         AND NOT EXISTS (SELECT 1 FROM core.plugins p WHERE p.id = j.module)) THEN @last_error::jsonb ELSE j.last_error END,
    run_at = CASE WHEN (j.unregistered_since < statement_timestamp() - make_interval(secs => @fail_after_seconds::float8)
         AND NOT EXISTS (SELECT 1 FROM core.plugins p WHERE p.id = j.module)) THEN j.run_at ELSE statement_timestamp() + LEAST(GREATEST((statement_timestamp() - COALESCE(j.unregistered_since, statement_timestamp())) / 4,
             interval '30 seconds'), interval '5 minutes') * (1 + random() * 0.2) END,
    unregistered_since = COALESCE(j.unregistered_since, statement_timestamp()),
    redis_published_at = NULL, updated_at = @now::timestamptz
WHERE j.status = 'queued' AND j.id IN (SELECT ids.id FROM ids)
RETURNING j.id, j.status, j.created_by;

-- name: ExtendJobLease :execrows
UPDATE core.jobs SET lease_until = statement_timestamp() + make_interval(secs => @lease_seconds::float8)
WHERE id = @id AND status = 'running' AND worker_id = @worker_id AND attempt = @attempt;

-- name: MarkJobSucceeded :execrows
UPDATE core.jobs
-- last_error is cleared: an error of an earlier attempt does not describe a job that succeeded.
SET status = 'succeeded', progress = 100, finished_at = @done_at::timestamptz, lease_until = NULL, last_error = NULL,
    updated_at = @done_at::timestamptz
WHERE id = @id AND status = 'running' AND worker_id = @worker_id AND attempt = @attempt;

-- name: RequeueJob :exec
UPDATE core.jobs
SET status = 'queued', run_at = @run_at, last_error = @last_error, lease_until = NULL,
    redis_published_at = NULL, updated_at = @now
WHERE id = @id AND status = 'running' AND worker_id = @worker_id AND attempt = @attempt;

-- name: MarkJobFailed :execrows
UPDATE core.jobs
SET status = 'failed', finished_at = @done_at::timestamptz, last_error = @last_error, lease_until = NULL, updated_at = @done_at::timestamptz
WHERE id = @id AND status = 'running' AND worker_id = @worker_id AND attempt = @attempt;

-- name: ClaimDueDelivery :one
SELECT d.event_id, d.subscription, d.attempt, d.max_attempts, e.type, e.source, e.occurred_at, e.data
FROM core.event_deliveries d
JOIN core.outbox_events e ON e.id = d.event_id
WHERE d.status = 'pending' AND d.next_attempt_at <= @now
  AND NOT (d.subscription = ANY(@skip_subscriptions::text[])) -- deliveries of gated plugins stay pending (P1)
ORDER BY d.next_attempt_at ASC
FOR UPDATE OF d SKIP LOCKED
LIMIT 1;

-- name: StartDelivery :exec
UPDATE core.event_deliveries SET status = 'running', attempt = @attempt, started_at = @now::timestamptz, unregistered_since = NULL
WHERE event_id = @event_id AND subscription = @subscription;

-- name: StartDeliveries :exec
UPDATE core.event_deliveries SET status = 'running', attempt = attempt + 1, started_at = @now::timestamptz, unregistered_since = NULL
WHERE subscription = @subscription AND event_id = ANY(@event_ids::uuid[]);

-- name: BounceDeliveries :many
-- As BounceJobs, for the claimed pending delivery (@event_id, @subscription) whose subscription this build does not
-- register (for example the subscription row of an uninstalled plugin in core.event_subscriptions) and up to 500 more
-- due deliveries of that subscription. Dead-lettered (last_error unregistered_subscription) after @fail_after_seconds,
-- unless the subscription's prefix (the part before the first dot: plugins name their subscriptions <plugin>.<name>,
-- a convention, not enforced) is a plugin with a core.plugins row.
WITH batch AS (
    SELECT b.event_id FROM core.event_deliveries b
    WHERE b.status = 'pending' AND b.subscription = @subscription AND b.next_attempt_at <= @now::timestamptz
    ORDER BY b.next_attempt_at
    LIMIT 500
    FOR UPDATE SKIP LOCKED
), ids AS (
    SELECT batch.event_id FROM batch UNION ALL SELECT @event_id::uuid
)
UPDATE core.event_deliveries AS d
SET status = CASE WHEN (d.unregistered_since < statement_timestamp() - make_interval(secs => @fail_after_seconds::float8)
         AND NOT EXISTS (SELECT 1 FROM core.plugins p WHERE p.id = split_part(d.subscription, '.', 1))) THEN 'failed' ELSE d.status END,
    last_error = CASE WHEN (d.unregistered_since < statement_timestamp() - make_interval(secs => @fail_after_seconds::float8)
         AND NOT EXISTS (SELECT 1 FROM core.plugins p WHERE p.id = split_part(d.subscription, '.', 1))) THEN 'unregistered_subscription' ELSE d.last_error END,
    next_attempt_at = CASE WHEN (d.unregistered_since < statement_timestamp() - make_interval(secs => @fail_after_seconds::float8)
         AND NOT EXISTS (SELECT 1 FROM core.plugins p WHERE p.id = split_part(d.subscription, '.', 1))) THEN d.next_attempt_at ELSE statement_timestamp() + LEAST(GREATEST((statement_timestamp() - COALESCE(d.unregistered_since, statement_timestamp())) / 4,
             interval '30 seconds'), interval '5 minutes') * (1 + random() * 0.2) END,
    unregistered_since = COALESCE(d.unregistered_since, statement_timestamp())
WHERE d.subscription = @subscription AND d.status = 'pending'
  AND d.event_id IN (SELECT ids.event_id FROM ids)
RETURNING d.event_id, d.status;

-- name: ExtendDeliveryLeases :execrows
-- The dispatcher renews the lease of the deliveries whose handler is still running: started_at moves to @now. Only
-- rows still held under @started_at are touched, so a delivery that was reclaimed meanwhile is not taken back.
UPDATE core.event_deliveries SET started_at = @now::timestamptz
WHERE subscription = @subscription AND event_id = ANY(@event_ids::uuid[])
  AND status = 'running' AND started_at = @started_at::timestamptz;

-- name: ReclaimStuckDeliveries :execrows
-- N2: a delivery 'running' whose lease was not renewed since @cutoff lost its dispatcher (crash, kill). The attempt it
-- used counts: retry now when attempts remain, dead-letter (failed) otherwise.
UPDATE core.event_deliveries
SET status = CASE WHEN attempt >= max_attempts THEN 'failed' ELSE 'pending' END,
    next_attempt_at = @now::timestamptz, started_at = NULL, last_error = 'delivery_lease_expired'
WHERE status = 'running' AND (started_at IS NULL OR started_at < @cutoff::timestamptz);

-- name: MarkDeliveryDelivered :execrows
-- started_at is the claim (as last renewed): a dispatcher that was presumed dead (ReclaimStuckDeliveries) and reports late writes nothing.
-- Same for the five below.
UPDATE core.event_deliveries SET status = 'delivered', delivered_at = @delivered_at::timestamptz, last_error = ''
WHERE event_id = @event_id AND subscription = @subscription
  AND status = 'running' AND started_at = @started_at::timestamptz;

-- name: MarkDeliveriesDelivered :execrows
UPDATE core.event_deliveries SET status = 'delivered', delivered_at = @delivered_at::timestamptz, last_error = ''
WHERE subscription = @subscription AND event_id = ANY(@event_ids::uuid[])
  AND status = 'running' AND started_at = @started_at::timestamptz;

-- name: RetryDelivery :execrows
UPDATE core.event_deliveries SET status = 'pending', next_attempt_at = @next_attempt_at, last_error = @last_error
WHERE event_id = @event_id AND subscription = @subscription
  AND status = 'running' AND started_at = @started_at::timestamptz;

-- name: RetryDeliveries :execrows
UPDATE core.event_deliveries SET status = 'pending', next_attempt_at = @next_attempt_at::timestamptz, last_error = @last_error
WHERE subscription = @subscription AND event_id = ANY(@event_ids::uuid[])
  AND status = 'running' AND started_at = @started_at::timestamptz;

-- name: MarkDeliveryFailed :execrows
UPDATE core.event_deliveries SET status = 'failed', last_error = @last_error
WHERE event_id = @event_id AND subscription = @subscription
  AND status = 'running' AND started_at = @started_at::timestamptz;

-- name: MarkDeliveriesFailed :execrows
UPDATE core.event_deliveries SET status = 'failed', last_error = @last_error
WHERE subscription = @subscription AND event_id = ANY(@event_ids::uuid[])
  AND status = 'running' AND started_at = @started_at::timestamptz;

-- name: UpsertSchedule :exec
INSERT INTO core.job_schedules (name, cron_expr, next_run_at, updated_at)
VALUES (@name, @cron_expr, @next_run_at, @updated_at)
ON CONFLICT (name) DO UPDATE SET cron_expr = EXCLUDED.cron_expr, updated_at = EXCLUDED.updated_at;

-- name: ClaimDueSchedule :one
-- Only schedules this build registers: a row for a job it does not know (a newer build's, after a rollback) must not
-- be the "earliest due" row that every tick claims first and cannot run.
SELECT name, next_run_at FROM core.job_schedules
WHERE next_run_at <= @now AND name = ANY(@names::text[])
ORDER BY next_run_at ASC
FOR UPDATE SKIP LOCKED
LIMIT 1;

-- name: ListUnregisteredDueSchedules :many
SELECT name FROM core.job_schedules
WHERE next_run_at <= @now AND NOT (name = ANY(@names::text[]))
ORDER BY name
LIMIT 100;

-- name: AdvanceSchedule :exec
UPDATE core.job_schedules SET last_run_at = @now::timestamptz, next_run_at = @next_run_at, updated_at = @now::timestamptz WHERE name = @name;

-- name: DeleteFinishedJobs :execrows
DELETE FROM core.jobs WHERE ctid IN (
    SELECT j.ctid FROM core.jobs j WHERE j.status IN ('succeeded','failed','cancelled') AND j.finished_at < @cutoff::timestamptz LIMIT @max_rows::int
);

-- name: DeleteDeliveredEvents :execrows
DELETE FROM core.outbox_events WHERE ctid IN (
    SELECT e.ctid FROM core.outbox_events e
    WHERE e.created_at < @cutoff
      AND NOT EXISTS (SELECT 1 FROM core.event_deliveries d WHERE d.event_id = e.id AND d.status IN ('pending','running'))
    LIMIT @max_rows::int
);

-- name: DeleteExpiredSessions :execrows
DELETE FROM core.sessions WHERE ctid IN (
    SELECT s.ctid FROM core.sessions s WHERE s.expires_at < @cutoff LIMIT @max_rows::int
);

-- name: DeleteExpiredIdempotencyKeys :execrows
DELETE FROM core.idempotency_keys WHERE ctid IN (
    SELECT k.ctid FROM core.idempotency_keys k WHERE k.expires_at < @cutoff LIMIT @max_rows::int
);

-- name: DeleteOldLoginEvents :execrows
-- Q1: login history (personal data: IP, user agent) is shown for 30 days and kept 90 (DECISIONS 2026-12-21); the
-- session.login audit events stay for audit.retention_months. BRIN login_events_at_brin serves the range.
DELETE FROM core.login_events WHERE ctid IN (
    SELECT l.ctid FROM core.login_events l WHERE l.at < @cutoff LIMIT @max_rows::int
);

-- name: DeleteStaleAuthThrottle :execrows
-- Q1: one row per (scope, key) ever throttled, including every client IP that logged in. A row whose window started
-- before @cutoff (longer than the longest window, 24 h) and that holds no pending delay is equivalent to no row.
DELETE FROM core.auth_throttle WHERE ctid IN (
    SELECT a.ctid FROM core.auth_throttle a WHERE a.window_start < @cutoff AND (a.next_allowed_at IS NULL OR a.next_allowed_at < @now::timestamptz) LIMIT @max_rows::int
);

-- name: DeleteExpiredPasswordResets :execrows
-- Q1: one-time tokens past expiry are never valid again (spec 7.4: 24 h after expiry); same for the two below.
DELETE FROM core.password_resets WHERE ctid IN (
    SELECT p.ctid FROM core.password_resets p WHERE p.expires_at < @cutoff LIMIT @max_rows::int
);

-- name: DeleteExpiredEmailChanges :execrows
DELETE FROM core.email_changes WHERE ctid IN (
    SELECT c.ctid FROM core.email_changes c WHERE c.expires_at < @cutoff LIMIT @max_rows::int
);

-- name: DeleteExpiredInvitations :execrows
DELETE FROM core.invitations WHERE ctid IN (
    SELECT i.ctid FROM core.invitations i WHERE i.expires_at < @cutoff LIMIT @max_rows::int
);

-- name: GetJob :one
SELECT id, name, module, payload, status, attempt, max_attempts, run_at, started_at, finished_at,
       progress, progress_message, result, last_error, cancellable, created_by, created_at, updated_at, version
FROM core.jobs WHERE id = @id;

-- name: GetJobVersion :one
SELECT version FROM core.jobs WHERE id = @id;

-- name: ListJobs :many
-- Optional filters (empty = no filter); keyset cursor on (created_at, id), after_* NULL for the first page.
SELECT id, name, module, payload, status, attempt, max_attempts, run_at, started_at, finished_at,
       progress, progress_message, result, last_error, cancellable, created_by, created_at, updated_at, version
FROM core.jobs
WHERE (@kind::text = '' OR name = @kind)
  AND (COALESCE(cardinality(@statuses::text[]), 0) = 0 OR status = ANY(@statuses::text[]))
  AND (@module::text = '' OR module = @module)
  AND (sqlc.narg('after_created_at')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @max_rows;

-- name: CountJobs :one
SELECT count(*) FROM core.jobs
WHERE (@kind::text = '' OR name = @kind)
  AND (COALESCE(cardinality(@statuses::text[]), 0) = 0 OR status = ANY(@statuses::text[]))
  AND (@module::text = '' OR module = @module);

-- name: CancelJob :execrows
UPDATE core.jobs SET status = 'cancelled', finished_at = @now::timestamptz, lease_until = NULL, updated_at = @now::timestamptz
WHERE id = @id AND status IN ('queued','running') AND cancellable = true;

-- name: RetryJob :execrows
UPDATE core.jobs
SET status = 'queued', attempt = 0, run_at = @now, finished_at = NULL, last_error = NULL, lease_until = NULL,
    redis_published_at = NULL, updated_at = @now
WHERE id = @id AND status = 'failed';

-- name: NextJobDue :one
-- P4b: when the next queued job is due, so an idle worker with a live LISTEN connection sleeps exactly until then.
SELECT run_at FROM core.jobs WHERE status = 'queued' ORDER BY run_at LIMIT 1;

-- name: NextDeliveryDue :one
SELECT next_attempt_at FROM core.event_deliveries WHERE status = 'pending' ORDER BY next_attempt_at LIMIT 1;

-- name: ClaimDueDeliveriesForSubscription :many
-- M1: the extra deliveries of a batch subscription (audit.forward), claimed with the first one.
SELECT d.event_id, d.subscription, d.attempt, d.max_attempts, e.type, e.source, e.occurred_at, e.data
FROM core.event_deliveries d
JOIN core.outbox_events e ON e.id = d.event_id
WHERE d.status = 'pending' AND d.subscription = @subscription AND d.next_attempt_at <= @now AND d.event_id <> @exclude
ORDER BY d.next_attempt_at ASC
FOR UPDATE OF d SKIP LOCKED
LIMIT @lim;
