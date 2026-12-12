-- +goose Up
-- P1 (PLATFORM-EXT-PLAN §1.3, docs/plans/plugin-contract.md §3): state of every compiled plugin.
-- enabled is the admin intent; state carries what the core decided at startup or runtime:
--   active (enabled/disabled per `enabled`) | failed | tripped | missing | pending_approval.
-- approved_capabilities(_hash) is the capability set last approved (first install = the deploy); a different hash at
-- startup puts the plugin in pending_approval. Every change is NOTIFYed on webkit_plugins so all pods refresh their
-- in-memory gate at once (30 s TTL as the fallback).
CREATE TABLE core.plugins (
  id                         text PRIMARY KEY,
  enabled                    boolean     NOT NULL,
  state                      text        NOT NULL DEFAULT 'active'
                             CHECK (state IN ('active', 'failed', 'tripped', 'missing', 'pending_approval')),
  state_reason               text        NOT NULL DEFAULT '',
  violations                 jsonb       NOT NULL DEFAULT '[]',
  version_installed          text        NOT NULL,
  approved_capabilities_hash text        NOT NULL,
  approved_capabilities      jsonb       NOT NULL,
  tripped_at                 timestamptz,
  updated_by                 uuid,
  updated_at                 timestamptz NOT NULL DEFAULT now(),
  version                    bigint      NOT NULL DEFAULT 1
);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugins_notify() RETURNS trigger AS $$
BEGIN
  PERFORM pg_notify('webkit_plugins', COALESCE(NEW.id, OLD.id));
  RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER plugins_notify AFTER INSERT OR UPDATE OR DELETE ON core.plugins
  FOR EACH ROW EXECUTE FUNCTION core.plugins_notify();

-- +goose Down
DROP TRIGGER IF EXISTS plugins_notify ON core.plugins;
DROP FUNCTION IF EXISTS core.plugins_notify();
DROP TABLE IF EXISTS core.plugins;
