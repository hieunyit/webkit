-- +goose Up
-- Keep the same permission query and role semantics. PL/pgSQL can reuse
-- the statement plan in a PostgreSQL session across lookup requests.
-- Each call still reads the current transaction's grants and approval.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_may_read(p_view text) RETURNS boolean
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
BEGIN
  RETURN (SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role
              WHEN p.id IS NULL THEN false -- A2: no core.plugins row approves nothing
              ELSE p_view = ANY (core.plugin_approved_list(g.core_read, p.approved_capabilities -> 'core_read'))
                   AND ((p.enabled AND p.state = 'active')
                        OR p_view IN ('users_public', 'users_contact', 'users_directory', 'groups_public', 'group_members_public'))
              END, false)
    FROM (SELECT 1) one
    LEFT JOIN core.plugin_grants g ON g.role_name = session_user::text
    LEFT JOIN core.plugins p ON p.id = g.plugin_id);
END;
$fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.plugin_may_read(p_view text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role
              WHEN p.id IS NULL THEN false -- A2: no core.plugins row approves nothing
              ELSE p_view = ANY (core.plugin_approved_list(g.core_read, p.approved_capabilities -> 'core_read'))
                   AND ((p.enabled AND p.state = 'active')
                        OR p_view IN ('users_public', 'users_contact', 'users_directory', 'groups_public', 'group_members_public'))
              END, false)
    FROM (SELECT 1) one
    LEFT JOIN core.plugin_grants g ON g.role_name = session_user::text
    LEFT JOIN core.plugins p ON p.id = g.plugin_id
$fn$;
-- +goose StatementEnd
