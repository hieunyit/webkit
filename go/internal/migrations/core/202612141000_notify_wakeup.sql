-- +goose Up
-- P4b: wake the job workers and the event dispatcher with LISTEN/NOTIFY instead of waiting for the next poll.
-- pg_notify inside a trigger is queued and delivered only when the transaction COMMITs (never on rollback), and
-- identical notifications of one transaction are folded into one, so a bulk insert wakes listeners once.
-- Channels: webkit_jobs (a job became queued: enqueue, retry, reschedule, lease reclaim) and webkit_events (a delivery
-- became pending: publish or retry). The payload is empty: listeners re-claim with FOR UPDATE SKIP LOCKED as before.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.notify_wakeup() RETURNS trigger AS $$
BEGIN
  PERFORM pg_notify(TG_ARGV[0], '');
  RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER jobs_notify_wakeup AFTER INSERT OR UPDATE OF status, run_at ON core.jobs
  FOR EACH ROW WHEN (NEW.status = 'queued') EXECUTE FUNCTION core.notify_wakeup('webkit_jobs');

CREATE TRIGGER event_deliveries_notify_wakeup AFTER INSERT OR UPDATE OF status, next_attempt_at ON core.event_deliveries
  FOR EACH ROW WHEN (NEW.status = 'pending') EXECUTE FUNCTION core.notify_wakeup('webkit_events');

-- +goose Down
DROP TRIGGER IF EXISTS event_deliveries_notify_wakeup ON core.event_deliveries;
DROP TRIGGER IF EXISTS jobs_notify_wakeup ON core.jobs;
DROP FUNCTION IF EXISTS core.notify_wakeup();
