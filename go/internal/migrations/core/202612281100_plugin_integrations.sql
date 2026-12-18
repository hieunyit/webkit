-- +goose Up
-- A4 (docs/guides/plugin-security-rules.md "Integration profiles"): the approved policy of each integration profile
-- (webkit.yaml plugins.integrations.<id>). A plugin uses only the intersection of approved_policy and the current configuration:
-- a configuration change that widens it is pending until approved here (audit plugin.integration_policy_approved).
-- approved_policy holds the credential reference (environment variable name), never a secret value. Every change is
-- NOTIFYed on webkit_plugins so all pods refresh their plugin cache at once.
CREATE TABLE core.plugin_integrations (
  id                   text        PRIMARY KEY CHECK (id ~ '^[a-z][a-z0-9_]{0,62}$'),
  approved_policy_hash text        NOT NULL,
  approved_policy      jsonb       NOT NULL CHECK (jsonb_typeof(approved_policy) = 'object'),
  approved_by          uuid,
  approved_at          timestamptz NOT NULL DEFAULT now(),
  version              bigint      NOT NULL DEFAULT 1
);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_integrations_notify() RETURNS trigger AS $$
BEGIN
  PERFORM pg_notify('webkit_plugins', 'integration:' || COALESCE(NEW.id, OLD.id));
  RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER plugin_integrations_notify AFTER INSERT OR UPDATE OR DELETE ON core.plugin_integrations
  FOR EACH ROW EXECUTE FUNCTION core.plugin_integrations_notify();

-- +goose Down
DROP TRIGGER IF EXISTS plugin_integrations_notify ON core.plugin_integrations;
DROP FUNCTION IF EXISTS core.plugin_integrations_notify();
DROP TABLE IF EXISTS core.plugin_integrations;
