-- +goose Up
-- N6 / EXT4 #4b: where a group comes from (manual = created by an admin, scim = created by POST /scim/v2/Groups,
-- idp reserved for groups created by an IdP sync), like group_members.source. Read-only in the API.
ALTER TABLE core.groups ADD COLUMN IF NOT EXISTS source text NOT NULL DEFAULT 'manual'
    CONSTRAINT groups_source_check CHECK (source IN ('manual','idp','scim'));
-- Backfill: groups SCIM created before this release (recorded by the scim.group_created audit event).
UPDATE core.groups g SET source = 'scim'
WHERE g.source = 'manual'
  AND EXISTS (SELECT 1 FROM core.audit_events e
              WHERE e.action = 'scim.group_created' AND e.target_type = 'group' AND e.target_id = g.id);

-- +goose Down
ALTER TABLE core.groups DROP COLUMN IF EXISTS source;
