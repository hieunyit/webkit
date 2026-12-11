-- +goose Up
-- +goose StatementBegin
-- SEC-14/AUD-05: the app and the job queue never run DDL. Initial audit partitions (current + 3 months) are created
-- here, by the migrate role; afterwards the `partitions` CronJob keeps them ahead (spec 7.3).
DO $$
DECLARE
  m date;
  n text;
BEGIN
  FOR i IN 0..3 LOOP
    m := (date_trunc('month', now() AT TIME ZONE 'UTC') + make_interval(months => i))::date;
    n := 'audit_events_' || to_char(m, 'YYYY_MM');
    IF NOT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace s ON s.oid=c.relnamespace WHERE s.nspname='core' AND c.relname=n) THEN
      EXECUTE format('CREATE TABLE core.%I PARTITION OF core.audit_events FOR VALUES FROM (%L) TO (%L)',
        n, m::timestamptz, (m + interval '1 month')::timestamptz);
    END IF;
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
SELECT 1;
