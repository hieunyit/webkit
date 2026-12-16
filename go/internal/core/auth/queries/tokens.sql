-- name: TokenInsert :one
INSERT INTO core.api_tokens(owner_type,owner_id,name,token_hash,permissions,scope_module,scope_id,expires_at,prefix)
VALUES(@owner_type,@owner_id,@name,@token_hash,@permissions,NULLIF(@scope_module::text,''),@scope_id,@expires_at,@prefix) RETURNING id,created_at;

-- name: TokenByHash :one
-- One round trip per authenticated request: token + owner status + owner super flag (PERF G6b; was 3 queries).
-- owner_status is '' / owner_super false for non-user owners (service accounts).
SELECT t.id,t.name,t.prefix,t.owner_type,t.owner_id,t.permissions,t.scope_module,t.scope_id,t.last_used_at,
  COALESCE(u.status::text,'')::text AS owner_status, COALESCE(u.is_super_admin,false)::boolean AS owner_super,
  COALESCE(u.name,'')::text AS owner_name, COALESCE(u.email::text,'')::text AS owner_email
FROM core.api_tokens t
LEFT JOIN core.users u ON t.owner_type='user' AND u.id=t.owner_id
WHERE t.token_hash= @token_hash AND t.revoked_at IS NULL AND t.expires_at> @now;

-- name: TokenTouch :exec
UPDATE core.api_tokens SET last_used_at=now() WHERE id= @id;

-- name: TokenList :many
SELECT id,owner_type,owner_id,name,prefix,permissions,COALESCE(scope_module,'')::text AS scope_module,scope_id,expires_at,last_used_at,created_at FROM core.api_tokens
WHERE owner_type= @owner_type AND owner_id= @owner_id AND revoked_at IS NULL AND expires_at> @now ORDER BY created_at DESC;

-- name: TokenRevoke :execrows
UPDATE core.api_tokens SET revoked_at=now() WHERE id= @id AND owner_type= @owner_type AND owner_id= @owner_id AND revoked_at IS NULL;

-- name: TokenRevokeOwner :exec
UPDATE core.api_tokens SET revoked_at=now() WHERE owner_type= @owner_type AND owner_id= @owner_id AND revoked_at IS NULL;
