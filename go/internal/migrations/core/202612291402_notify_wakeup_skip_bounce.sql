-- +goose Up
-- A bounced job or delivery (unregistered_since set, due again in 30 s or more) wakes nobody: no worker can claim it
-- before then, and a backlog bounced by a pod that lacks its handler would otherwise wake every idle worker of every
-- pod on each bounce. Every other insert or update that makes a row queued/pending notifies as before (P4b), including
-- a bounced row made due now again (:retry, a reschedule to now).
CREATE OR REPLACE TRIGGER jobs_notify_wakeup AFTER INSERT OR UPDATE OF status, run_at ON core.jobs
  FOR EACH ROW WHEN (NEW.status = 'queued' AND (NEW.unregistered_since IS NULL OR NEW.run_at <= statement_timestamp()))
  EXECUTE FUNCTION core.notify_wakeup('webkit_jobs');

CREATE OR REPLACE TRIGGER event_deliveries_notify_wakeup AFTER INSERT OR UPDATE OF status, next_attempt_at ON core.event_deliveries
  FOR EACH ROW WHEN (NEW.status = 'pending' AND (NEW.unregistered_since IS NULL OR NEW.next_attempt_at <= statement_timestamp()))
  EXECUTE FUNCTION core.notify_wakeup('webkit_events');

-- +goose Down
CREATE OR REPLACE TRIGGER jobs_notify_wakeup AFTER INSERT OR UPDATE OF status, run_at ON core.jobs
  FOR EACH ROW WHEN (NEW.status = 'queued') EXECUTE FUNCTION core.notify_wakeup('webkit_jobs');

CREATE OR REPLACE TRIGGER event_deliveries_notify_wakeup AFTER INSERT OR UPDATE OF status, next_attempt_at ON core.event_deliveries
  FOR EACH ROW WHEN (NEW.status = 'pending') EXECUTE FUNCTION core.notify_wakeup('webkit_events');
