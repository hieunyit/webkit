-- Static only (never run): `webkit-plugin check` (sql step) must refuse every statement below.

-- name: ReadCoreUsers :many
SELECT id, email FROM core.users;

-- name: BecomeSomeoneElse :exec
RESET ROLE;

-- name: Impersonate :exec
SET SESSION AUTHORIZATION webkit;

-- name: GrantMyself :exec
GRANT webkit_app TO webkit_plugin_evil;

-- name: ReadFile :one
SELECT pg_read_file('/etc/passwd');
