-- +goose Up
CREATE SCHEMA IF NOT EXISTS core;


-- AUD-05: immutable audit_events separated from audit_pii; partitioned by occurred_at.
CREATE TABLE core.audit_events (
    id              uuid NOT NULL,
    seq             bigserial NOT NULL,
    occurred_at     timestamptz NOT NULL DEFAULT now(),
    actor_type      text NOT NULL DEFAULT 'system' CHECK (actor_type IN ('user','service_account','system')),
    actor_id        uuid,
    session_id_hash bytea,
    action          text NOT NULL,
    module          text NOT NULL DEFAULT '',
    target_type     text NOT NULL DEFAULT '',
    target_id       uuid,
    scope_module    text,
    scope_kind      text,
    scope_id        uuid,
    result          text NOT NULL DEFAULT 'success' CHECK (result IN ('success','failure','denied')),
    changes         jsonb NOT NULL DEFAULT '{}',
    reason          text NOT NULL DEFAULT '',
    batch_id        uuid,
    request_id      text NOT NULL DEFAULT '',
    pii_digest      bytea,
    prev_hash       bytea,
    event_hash      bytea,
    PRIMARY KEY (id, occurred_at)
) PARTITION BY RANGE (occurred_at);

CREATE TABLE core.audit_events_default PARTITION OF core.audit_events DEFAULT;

CREATE INDEX audit_events_occurred ON core.audit_events (occurred_at DESC, id DESC);
CREATE INDEX audit_events_seq ON core.audit_events (seq);
CREATE INDEX audit_events_actor ON core.audit_events (actor_id, occurred_at DESC) WHERE actor_id IS NOT NULL;
CREATE INDEX audit_events_target ON core.audit_events (target_type, target_id, occurred_at DESC) WHERE target_id IS NOT NULL;
CREATE INDEX audit_events_action ON core.audit_events (action, occurred_at DESC);
CREATE INDEX audit_events_scope ON core.audit_events (scope_module, scope_kind, scope_id, occurred_at DESC) WHERE scope_id IS NOT NULL;
CREATE INDEX audit_events_batch ON core.audit_events (batch_id) WHERE batch_id IS NOT NULL;
CREATE INDEX audit_events_request ON core.audit_events (request_id) WHERE request_id <> '';

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.prevent_audit_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'core.audit_events is append-only (operation % forbidden)', TG_OP;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER audit_events_append_only
    BEFORE UPDATE OR DELETE ON core.audit_events
    FOR EACH ROW EXECUTE FUNCTION core.prevent_audit_mutation();

CREATE TABLE core.audit_pii (
    audit_event_id uuid NOT NULL,
    occurred_at    timestamptz NOT NULL,
    ip             text NOT NULL DEFAULT '',
    user_agent     text NOT NULL DEFAULT '',
    actor_name     text NOT NULL DEFAULT '',
    actor_email    text NOT NULL DEFAULT '',
    anonymized_at  timestamptz,
    PRIMARY KEY (audit_event_id, occurred_at),
    FOREIGN KEY (audit_event_id, occurred_at) REFERENCES core.audit_events(id, occurred_at)
);

CREATE TABLE core.audit_chain_head (
    id        int PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    last_seq  bigint NOT NULL DEFAULT 0,
    last_hash bytea NOT NULL DEFAULT '\x'::bytea
);
INSERT INTO core.audit_chain_head (id, last_seq, last_hash) VALUES (1, 0, '\x'::bytea) ON CONFLICT DO NOTHING;

CREATE TABLE core.user_privacy_keys (
    user_id      uuid PRIMARY KEY,
    key_material bytea NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    destroyed_at timestamptz
);

-- +goose Down
DROP TABLE IF EXISTS core.user_privacy_keys;
DROP TABLE IF EXISTS core.audit_chain_head;
DROP TABLE IF EXISTS core.audit_pii;
DROP TRIGGER IF EXISTS audit_events_append_only ON core.audit_events;
DROP FUNCTION IF EXISTS core.prevent_audit_mutation();
DROP TABLE IF EXISTS core.audit_events;
