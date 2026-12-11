-- +goose Up
CREATE SCHEMA IF NOT EXISTS core;

-- users is shared with iam (A3): created here if absent so auth tables can reference it; iam adds its own columns with IF NOT EXISTS.
CREATE TABLE IF NOT EXISTS core.users (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email          citext NOT NULL UNIQUE,
    name           text NOT NULL DEFAULT '',
    status         text NOT NULL DEFAULT 'active',
    locale         text NOT NULL DEFAULT 'vi',
    is_super_admin boolean NOT NULL DEFAULT false,
    version        bigint NOT NULL DEFAULT 1,
    last_login_at  timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE core.users ADD COLUMN IF NOT EXISTS is_super_admin boolean NOT NULL DEFAULT false;
ALTER TABLE core.users ADD COLUMN IF NOT EXISTS last_login_at timestamptz;

CREATE TABLE core.credentials (
    user_id             uuid PRIMARY KEY REFERENCES core.users(id) ON DELETE CASCADE,
    password_hash       text NOT NULL,
    password_changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE core.mfa_factors (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    type           text NOT NULL CHECK (type IN ('totp','webauthn')),
    label          text NOT NULL DEFAULT '',
    secret_enc     bytea,
    key_version    int NOT NULL DEFAULT 0,
    last_used_step bigint NOT NULL DEFAULT 0,
    confirmed_at   timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mfa_factors_user ON core.mfa_factors(user_id);

CREATE TABLE core.webauthn_credentials (
    factor_id     uuid PRIMARY KEY REFERENCES core.mfa_factors(id) ON DELETE CASCADE,
    credential_id bytea NOT NULL UNIQUE,
    credential    jsonb NOT NULL
);

CREATE TABLE core.recovery_codes (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id   uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    code_hash bytea NOT NULL,
    used_at   timestamptz,
    UNIQUE (user_id, code_hash)
);

-- one-time links; kind: reset | reactivate | invite
CREATE TABLE core.password_resets (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('reset','reactivate')),
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);
CREATE TABLE core.invitations (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    revoked_at timestamptz
);
CREATE TABLE core.email_changes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    new_email  citext NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);

CREATE TABLE core.sessions (
    id_hash        bytea PRIMARY KEY,
    user_id        uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    state          text NOT NULL CHECK (state IN ('pending_mfa','mfa_enrollment_required','pending_link','active')),
    created_at     timestamptz NOT NULL DEFAULT now(),
    last_seen_at   timestamptz NOT NULL DEFAULT now(),
    expires_at     timestamptz NOT NULL,
    ip             text NOT NULL DEFAULT '',
    user_agent     text NOT NULL DEFAULT '',
    mfa_attempts   int NOT NULL DEFAULT 0,
    elevated_until timestamptz,
    auth_method    text NOT NULL DEFAULT 'password',
    amr            text[] NOT NULL DEFAULT '{}',
    sso_issuer     text,
    sso_sid        text,
    pending        jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX sessions_user ON core.sessions(user_id);
CREATE INDEX sessions_sso ON core.sessions(sso_issuer, sso_sid) WHERE sso_sid IS NOT NULL;

-- scope: ip (rate per IP/min), acct_ip (progressive delay), reauth, pwreset, oneshot
CREATE TABLE core.auth_throttle (
    scope           text NOT NULL,
    key             text NOT NULL,
    count           int NOT NULL DEFAULT 0,
    window_start    timestamptz NOT NULL DEFAULT now(),
    next_allowed_at timestamptz,
    PRIMARY KEY (scope, key)
);

CREATE TABLE core.known_devices (
    user_id    uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    fingerprint bytea NOT NULL,
    first_seen timestamptz NOT NULL DEFAULT now(),
    last_seen  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, fingerprint)
);

CREATE TABLE core.user_preferences (
    user_id uuid PRIMARY KEY REFERENCES core.users(id) ON DELETE CASCADE,
    data    jsonb NOT NULL DEFAULT '{}',
    version bigint NOT NULL DEFAULT 1
);

CREATE TABLE core.identities (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    provider_id   text NOT NULL,
    issuer        text NOT NULL,
    subject       text NOT NULL,
    email_at_link text NOT NULL DEFAULT '',
    linked_at     timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz,
    UNIQUE (issuer, subject)
);
CREATE INDEX identities_user ON core.identities(user_id);

CREATE TABLE core.idp_group_mappings (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id text NOT NULL,
    idp_group   text NOT NULL,
    group_id    uuid NOT NULL,
    UNIQUE (provider_id, idp_group, group_id)
);

CREATE TABLE core.scim_tokens (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text NOT NULL,
    token_hash   bytea NOT NULL UNIQUE,
    expires_at   timestamptz NOT NULL,
    revoked_at   timestamptz,
    last_used_at timestamptz,
    created_by   uuid,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- owner_type user | service_account (service_accounts table belongs to iam)
CREATE TABLE core.api_tokens (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_type   text NOT NULL CHECK (owner_type IN ('user','service_account')),
    owner_id     uuid NOT NULL,
    name         text NOT NULL,
    token_hash   bytea NOT NULL UNIQUE,
    permissions  text[] NOT NULL DEFAULT '{}',
    scope_module text,
    scope_id     uuid,
    expires_at   timestamptz NOT NULL,
    revoked_at   timestamptz,
    last_used_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX api_tokens_owner ON core.api_tokens(owner_type, owner_id);

CREATE TABLE core.login_events (
    id         bigserial PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    at         timestamptz NOT NULL DEFAULT now(),
    ip         text NOT NULL DEFAULT '',
    user_agent text NOT NULL DEFAULT '',
    method     text NOT NULL DEFAULT 'password'
);
CREATE INDEX login_events_user ON core.login_events(user_id, at DESC);

-- +goose Down
DROP TABLE core.login_events;
DROP TABLE core.api_tokens, core.scim_tokens, core.idp_group_mappings, core.identities, core.user_preferences,
  core.known_devices, core.auth_throttle, core.sessions, core.email_changes, core.invitations, core.password_resets,
  core.recovery_codes, core.webauthn_credentials, core.mfa_factors, core.credentials;
DROP TABLE IF EXISTS core.users;
