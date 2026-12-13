-- name: InvitationRevokeOpen :exec
UPDATE core.invitations SET revoked_at=now() WHERE user_id= @user_id AND used_at IS NULL AND revoked_at IS NULL;

-- name: InvitationInsert :exec
INSERT INTO core.invitations(user_id,token_hash,expires_at) VALUES(@user_id,@token_hash,@expires_at);

-- name: InvitationOpenUser :one
SELECT user_id FROM core.invitations WHERE token_hash= @token_hash AND used_at IS NULL AND revoked_at IS NULL AND expires_at> @now;

-- name: InvitationUse :execrows
UPDATE core.invitations SET used_at=now() WHERE token_hash= @token_hash AND used_at IS NULL AND revoked_at IS NULL AND expires_at> @now;

-- name: PasswordResetInsert :exec
INSERT INTO core.password_resets(user_id,kind,token_hash,expires_at) VALUES(@user_id,@kind,@token_hash,@expires_at);

-- name: PasswordResetOpen :one
SELECT user_id,kind FROM core.password_resets WHERE token_hash= @token_hash AND used_at IS NULL AND expires_at> @now;

-- name: PasswordResetUse :execrows
UPDATE core.password_resets SET used_at=now() WHERE token_hash= @token_hash AND used_at IS NULL AND expires_at> @now;

-- name: PasswordResetDeleteOpen :exec
DELETE FROM core.password_resets WHERE user_id= @user_id AND used_at IS NULL;

-- name: EmailChangeDeleteOpen :exec
DELETE FROM core.email_changes WHERE user_id= @user_id AND used_at IS NULL;

-- name: EmailChangeInsert :exec
INSERT INTO core.email_changes(user_id,new_email,token_hash,expires_at) VALUES(@user_id,@new_email,@token_hash,@expires_at);

-- name: EmailChangeOpenUser :one
SELECT user_id FROM core.email_changes WHERE token_hash= @token_hash AND used_at IS NULL AND expires_at> @now;

-- name: EmailChangeUse :one
UPDATE core.email_changes SET used_at=now() WHERE token_hash= @token_hash AND used_at IS NULL AND expires_at> @now RETURNING user_id,new_email;

-- name: InvitationInsertMany :exec
-- P3b: one statement for every invitation of a :batchInvite (users are new, so there is nothing to revoke).
INSERT INTO core.invitations(user_id,token_hash,expires_at)
SELECT unnest(@user_ids::uuid[]), unnest(@token_hashes::bytea[]), @expires_at;
