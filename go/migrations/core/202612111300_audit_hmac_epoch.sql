-- +goose Up
-- SECREV-M5: from hmac_from_seq on, event_hash is HMAC-SHA256 (key WEBKIT_KEYS_AUDIT_HMAC) over every column of the
-- event; earlier rows keep their legacy unkeyed SHA-256 and are verified that way. The epoch is fixed here, at upgrade
-- time, and the app role may only read it, so an attacker holding the app credentials cannot declare new rows "legacy"
-- (which would let them forge hashes without the key).
CREATE TABLE core.audit_hash_epoch (
    id             int PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    hmac_from_seq  bigint NOT NULL
);
INSERT INTO core.audit_hash_epoch (id, hmac_from_seq)
SELECT 1, last_seq + 1 FROM core.audit_chain_head WHERE id = 1;

-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') THEN
    REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON core.audit_hash_epoch FROM webkit_app;
    GRANT SELECT ON core.audit_hash_epoch TO webkit_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE IF EXISTS core.audit_hash_epoch;
