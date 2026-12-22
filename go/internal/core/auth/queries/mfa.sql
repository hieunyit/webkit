-- name: FactorList :many
SELECT id,type,label,(confirmed_at IS NOT NULL)::boolean AS confirmed,created_at FROM core.mfa_factors WHERE user_id= @user_id ORDER BY created_at;

-- name: FactorHasConfirmed :one
SELECT EXISTS(SELECT 1 FROM core.mfa_factors WHERE user_id= @user_id AND confirmed_at IS NOT NULL);

-- name: FactorCount :one
SELECT count(*) FROM core.mfa_factors WHERE user_id= @user_id;

-- name: FactorInsertTOTP :exec
INSERT INTO core.mfa_factors(id,user_id,type,label,secret_enc,key_version) VALUES(@id,@user_id,'totp',@label,@secret_enc,@key_version);

-- name: FactorInsertWebAuthn :exec
INSERT INTO core.mfa_factors(id,user_id,type,label) VALUES(@id,@user_id,'webauthn',@label);

-- name: FactorPendingSecret :one
SELECT secret_enc,key_version FROM core.mfa_factors WHERE id= @id AND user_id= @user_id AND type='totp' AND confirmed_at IS NULL;

-- name: FactorConfirmTOTP :exec
UPDATE core.mfa_factors SET confirmed_at=now(), last_used_step= @step WHERE id= @id;

-- name: FactorPendingID :one
SELECT id FROM core.mfa_factors WHERE user_id= @user_id AND type='totp' AND confirmed_at IS NULL ORDER BY created_at DESC LIMIT 1;

-- name: FactorConfirmedTOTP :many
SELECT id,secret_enc,key_version,last_used_step FROM core.mfa_factors WHERE user_id= @user_id AND type='totp' AND confirmed_at IS NOT NULL;

-- name: FactorAdvanceStep :execrows
UPDATE core.mfa_factors SET last_used_step= @step WHERE id= @id AND last_used_step < @step;

-- name: FactorDeletePendingTOTP :exec
DELETE FROM core.mfa_factors WHERE user_id= @user_id AND type='totp' AND confirmed_at IS NULL;

-- name: FactorDeleteAll :exec
DELETE FROM core.mfa_factors WHERE user_id= @user_id;

-- name: FactorIsConfirmed :one
SELECT (confirmed_at IS NOT NULL)::boolean AS confirmed FROM core.mfa_factors WHERE id= @id AND user_id= @user_id;

-- name: FactorOtherConfirmedCount :one
SELECT count(*) FROM core.mfa_factors WHERE user_id= @user_id AND confirmed_at IS NOT NULL AND id<> @id;

-- name: FactorDelete :exec
DELETE FROM core.mfa_factors WHERE id= @id;

-- name: FactorConfirmWebAuthn :execrows
UPDATE core.mfa_factors SET confirmed_at=now() WHERE id= @id AND user_id= @user_id AND type='webauthn';

-- name: RecoveryDeleteAll :exec
DELETE FROM core.recovery_codes WHERE user_id= @user_id;

-- name: RecoveryInsert :exec
INSERT INTO core.recovery_codes(user_id,code_hash) VALUES(@user_id,@code_hash);

-- name: RecoveryUseAny :execrows
-- Spends at most one unused code of the user whose hash is any of the candidates (keyed under each key version, legacy sha256).
UPDATE core.recovery_codes SET used_at=now()
WHERE id = (SELECT c.id FROM core.recovery_codes c WHERE c.user_id= @user_id AND c.code_hash = ANY(@code_hashes::bytea[]) AND c.used_at IS NULL LIMIT 1 FOR UPDATE)
  AND used_at IS NULL;

-- name: WebAuthnCredentials :many
SELECT w.credential FROM core.webauthn_credentials w JOIN core.mfa_factors f ON f.id=w.factor_id WHERE f.user_id= @user_id AND f.confirmed_at IS NOT NULL;

-- name: WebAuthnCredentialInsert :exec
INSERT INTO core.webauthn_credentials(factor_id,credential_id,credential) VALUES(@factor_id,@credential_id,@credential);

-- name: WebAuthnCredentialUpdate :exec
UPDATE core.webauthn_credentials SET credential= @credential WHERE credential_id= @credential_id;
