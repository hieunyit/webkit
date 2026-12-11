-- +goose Up
-- SEC-14, AUD-05, PRIV-04: separate DB roles. The app login role must be a member of webkit_app (operators run
-- `GRANT webkit_app TO <app login>`); the privacy job login is a member of webkit_privacy; DDL stays with the migrate role.
-- +goose StatementBegin
DO $$
BEGIN
    BEGIN
        CREATE ROLE webkit_app NOLOGIN;
    EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL;
    END;
    BEGIN
        CREATE ROLE webkit_privacy NOLOGIN;
    EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL;
    END;
END
$$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA core TO webkit_app, webkit_privacy;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA core TO webkit_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA core TO webkit_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA core GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO webkit_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA core GRANT USAGE, SELECT ON SEQUENCES TO webkit_app;

-- App: append-only on audit (INSERT, SELECT only; no UPDATE/DELETE/TRUNCATE, never owner so no DROP).
REVOKE UPDATE, DELETE, TRUNCATE ON core.audit_events, core.audit_events_default, core.audit_pii FROM webkit_app;

-- Privacy job: only scrub the PII columns of audit_pii.
REVOKE ALL ON ALL TABLES IN SCHEMA core FROM webkit_privacy;
GRANT SELECT ON core.audit_events, core.audit_events_default, core.audit_pii TO webkit_privacy;
GRANT UPDATE (ip, user_agent, actor_name, actor_email, anonymized_at) ON core.audit_pii TO webkit_privacy;

-- +goose Down
REVOKE ALL ON ALL TABLES IN SCHEMA core FROM webkit_privacy;
ALTER DEFAULT PRIVILEGES IN SCHEMA core REVOKE SELECT, INSERT, UPDATE, DELETE ON TABLES FROM webkit_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA core REVOKE USAGE, SELECT ON SEQUENCES FROM webkit_app;
REVOKE ALL ON ALL TABLES IN SCHEMA core FROM webkit_app;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA core FROM webkit_app;
REVOKE USAGE ON SCHEMA core FROM webkit_app, webkit_privacy;
