-- +goose Up
-- P5: core_api.users_contact (core_read: users_contact). users_public deliberately has no e-mail; a plugin whose API
-- returns a UserRef (id, name, email: inventory's owner_user) declares this view on top. It is a separate, explicit
-- capability: the Plugins page lists it as sensitive and a change of core_read needs a capability re-approval.
-- Same rows as users_public; never widen it beyond the UserRef fields.
CREATE OR REPLACE VIEW core_api.users_contact WITH (security_barrier) AS
    SELECT u.id, u.name, u.email, u.status FROM core.users u;
REVOKE ALL ON core_api.users_contact FROM PUBLIC;

-- +goose Down
DROP VIEW IF EXISTS core_api.users_contact;
