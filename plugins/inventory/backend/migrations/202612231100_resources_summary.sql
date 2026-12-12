-- +goose Up
-- R2: the exported surface of inventory for other plugins (capabilities.exports: [resources_summary]; a reader
-- declares plugin_read: [inventory.resources_summary] and requires: [inventory]). Counts only: no name, owner or
-- label other than env. Owned by the plugin role, so it reads inventory.resources with inventory's privileges; the
-- reader only gets SELECT on this view (and USAGE on inventory_api while both plugins are enabled).
-- scope_id is kept so a reader can narrow to the customers its actor may see (module.Authz.ScopeFilter).
CREATE VIEW inventory_api.resources_summary WITH (security_barrier) AS
    SELECT r.kind, r.status, COALESCE(r.labels->>'env', '') AS env, r.scope_id, count(*)::bigint AS n
    FROM inventory.resources r
    GROUP BY r.kind, r.status, COALESCE(r.labels->>'env', ''), r.scope_id;

-- +goose Down
DROP VIEW IF EXISTS inventory_api.resources_summary;
