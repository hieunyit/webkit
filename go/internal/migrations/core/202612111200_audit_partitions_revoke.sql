-- +goose Up
-- +goose StatementBegin
-- SECREV-M5: the initial audit partitions inherited default privileges (webkit_app=arwd). Revoke UPDATE/DELETE/TRUNCATE
-- on the parent and every existing partition so audit stays append-only for the app role (AUD-07, SEC-14).
DO $$
DECLARE r record;
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') THEN
    REVOKE UPDATE, DELETE, TRUNCATE ON core.audit_events FROM webkit_app;
    FOR r IN
      SELECT c.relname FROM pg_inherits i
        JOIN pg_class c ON c.oid = i.inhrelid
        JOIN pg_class p ON p.oid = i.inhparent
        JOIN pg_namespace n ON n.oid = p.relnamespace
       WHERE n.nspname = 'core' AND p.relname = 'audit_events'
    LOOP
      EXECUTE format('REVOKE UPDATE, DELETE, TRUNCATE ON core.%I FROM webkit_app', r.relname);
      EXECUTE format('GRANT INSERT, SELECT ON core.%I TO webkit_app', r.relname);
    END LOOP;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
SELECT 1;
