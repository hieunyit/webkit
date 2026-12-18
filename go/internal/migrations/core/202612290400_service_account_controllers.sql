-- +goose Up
-- review2 B3: "who controls a service account" (EXT3 R2-S2, the IAM-09 self-grant rule of POST/PATCH /role-bindings)
-- was derived from core.audit_events: the creator (`service_account.created`) and every user who minted one of its
-- tokens (`service_account.token_created`). Audit partitions are detached/dropped by retention, so control (and the
-- self-grant block) silently disappeared with them. The relation is now business data, written in the same
-- transaction as the SA / token. The check reads this table OR the old audit condition (union): never narrower than
-- before, and SAs/tokens made by pods still on the previous release during a rolling deploy stay controlled.
--
-- Semantics are unchanged: controlled = current owner (core.service_accounts.owner_user_id, not stored here)
-- OR a row here. Rows are sticky: an owner transfer, a token revoke or expiry does not remove them; they go only with
-- the service account or the user (ON DELETE CASCADE).
CREATE TABLE core.service_account_controllers (
    service_account_id uuid NOT NULL REFERENCES core.service_accounts(id) ON DELETE CASCADE,
    user_id            uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    relation           text NOT NULL CHECK (relation IN ('creator', 'token_minter')),
    created_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (service_account_id, user_id, relation)
);
CREATE INDEX service_account_controllers_user_idx ON core.service_account_controllers(user_id);

-- Backfill: exactly the rows the old query matched (actor_type 'user', same actions, same target / changes key), limited
-- to service accounts and users that still exist (the old query could only ever be asked about an existing SA by an
-- authenticated, hence existing, user).
INSERT INTO core.service_account_controllers (service_account_id, user_id, relation, created_at)
SELECT sa.id, u.id, 'creator', min(ae.occurred_at)
FROM core.audit_events ae
JOIN core.service_accounts sa ON sa.id = ae.target_id
JOIN core.users u ON u.id = ae.actor_id
WHERE ae.actor_type = 'user' AND ae.action = 'service_account.created' AND ae.target_type = 'service_account'
GROUP BY sa.id, u.id
ON CONFLICT DO NOTHING;

INSERT INTO core.service_account_controllers (service_account_id, user_id, relation, created_at)
SELECT sa.id, u.id, 'token_minter', min(ae.occurred_at)
FROM core.audit_events ae
JOIN core.service_accounts sa ON sa.id::text = ae.changes->>'service_account_id'
JOIN core.users u ON u.id = ae.actor_id
WHERE ae.actor_type = 'user' AND ae.action = 'service_account.token_created'
GROUP BY sa.id, u.id
ON CONFLICT DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS core.service_account_controllers;
