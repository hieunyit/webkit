-- +goose Up
CREATE SCHEMA IF NOT EXISTS core;

-- core.users is owned by 202612010002_auth.sql; IAM only adds columns.

ALTER TABLE core.users ADD COLUMN IF NOT EXISTS disable_at timestamptz;
ALTER TABLE core.users ADD COLUMN IF NOT EXISTS disabled_at timestamptz;
ALTER TABLE core.users ADD COLUMN IF NOT EXISTS locked_at timestamptz;
ALTER TABLE core.users ADD COLUMN IF NOT EXISTS lock_reason text;
ALTER TABLE core.users ADD COLUMN IF NOT EXISTS disable_reason text;
ALTER TABLE core.users ADD COLUMN IF NOT EXISTS scim_managed boolean NOT NULL DEFAULT false;
ALTER TABLE core.users ADD COLUMN IF NOT EXISTS inactive_warned_at timestamptz;

-- +goose StatementBegin
DO $$
BEGIN
    ALTER TABLE core.users ADD CONSTRAINT users_status_check
        CHECK (status IN ('invited','active','locked','disabled','anonymized'));
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;
-- +goose StatementEnd

CREATE INDEX IF NOT EXISTS users_status_idx ON core.users(status);
CREATE INDEX IF NOT EXISTS users_name_trgm ON core.users USING gin (name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS users_email_trgm ON core.users USING gin ((email::text) gin_trgm_ops);
CREATE INDEX IF NOT EXISTS users_disable_at_idx ON core.users(disable_at) WHERE disable_at IS NOT NULL AND status <> 'disabled';
CREATE INDEX IF NOT EXISTS users_last_login_idx ON core.users(last_login_at) WHERE status = 'active';

-- Groups and group members (IAM-07, shared with SSO/SCIM via source)
CREATE TABLE core.groups (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    version     bigint NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX groups_name_lower_uidx ON core.groups (lower(name));
CREATE INDEX groups_name_trgm ON core.groups USING gin (lower(name) gin_trgm_ops);

CREATE TABLE core.group_members (
    group_id   uuid NOT NULL REFERENCES core.groups(id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    source     text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual','idp','scim')),
    expires_at timestamptz,
    added_by   uuid REFERENCES core.users(id),
    added_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX group_members_user_idx ON core.group_members(user_id);
CREATE INDEX group_members_expires_idx ON core.group_members(expires_at) WHERE expires_at IS NOT NULL;

-- Service accounts (IAM-08)
CREATE TABLE core.service_accounts (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name           text NOT NULL,
    description    text NOT NULL DEFAULT '',
    owner_user_id  uuid NOT NULL REFERENCES core.users(id),
    status         text NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled')),
    disable_reason text,
    version        bigint NOT NULL DEFAULT 1,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX service_accounts_name_lower_uidx ON core.service_accounts (lower(name));
CREATE INDEX service_accounts_owner_idx ON core.service_accounts(owner_user_id);
CREATE INDEX service_accounts_status_idx ON core.service_accounts(status);

-- RBAC: permissions, roles, role_permissions, role_bindings (RBAC-01..08)
CREATE TABLE core.permissions (
    code           text PRIMARY KEY,
    description    jsonb NOT NULL DEFAULT '{}',
    module         text NOT NULL,
    is_global_only boolean NOT NULL DEFAULT false,
    default_roles  text[] NOT NULL DEFAULT '{}',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE core.roles (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code        text UNIQUE,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    is_system   boolean NOT NULL DEFAULT false,
    version     bigint NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX roles_name_lower_uidx ON core.roles (lower(name));

CREATE TABLE core.role_permissions (
    role_id         uuid NOT NULL REFERENCES core.roles(id) ON DELETE CASCADE,
    permission_code text NOT NULL REFERENCES core.permissions(code) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_code)
);
CREATE INDEX role_permissions_perm_idx ON core.role_permissions(permission_code);

CREATE TABLE core.role_bindings (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    subject_type text NOT NULL CHECK (subject_type IN ('user','group','service_account')),
    subject_id   uuid NOT NULL,
    role_id      uuid NOT NULL REFERENCES core.roles(id),
    scope_module text,
    scope_kind   text,
    scope_id     uuid,
    expires_at   timestamptz,
    version      bigint NOT NULL DEFAULT 1,
    created_by   uuid REFERENCES core.users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK (
        (scope_module IS NULL AND scope_kind IS NULL AND scope_id IS NULL) OR
        (scope_module IS NOT NULL AND scope_kind IS NOT NULL AND scope_id IS NOT NULL)
    )
);
CREATE UNIQUE INDEX role_bindings_unique_idx ON core.role_bindings (
    subject_type,
    subject_id,
    role_id,
    COALESCE(scope_module, ''),
    COALESCE(scope_kind, ''),
    COALESCE(scope_id, '00000000-0000-0000-0000-000000000000'::uuid)
);
CREATE INDEX role_bindings_subject_idx ON core.role_bindings(subject_type, subject_id);
CREATE INDEX role_bindings_role_idx ON core.role_bindings(role_id);
CREATE INDEX role_bindings_scope_idx ON core.role_bindings(scope_module, scope_kind, scope_id) WHERE scope_id IS NOT NULL;
CREATE INDEX role_bindings_expires_idx ON core.role_bindings(expires_at) WHERE expires_at IS NOT NULL;

-- Seed default system roles (RBAC-03)
INSERT INTO core.roles(id, code, name, description, is_system) VALUES
    ('01900000-0000-7000-8000-000000000001', 'super_admin', 'Super admin', 'Toàn quyền hệ thống', true),
    ('01900000-0000-7000-8000-000000000002', 'owner',       'Owner',       'Quản trị phạm vi và thành viên', true),
    ('01900000-0000-7000-8000-000000000003', 'editor',      'Editor',      'Chỉnh sửa dữ liệu nghiệp vụ', true),
    ('01900000-0000-7000-8000-000000000004', 'auditor',     'Auditor',     'Xem và xuất nhật ký kiểm toán', true),
    ('01900000-0000-7000-8000-000000000005', 'viewer',      'Viewer',      'Chỉ xem dữ liệu', true)
ON CONFLICT (code) DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS core.role_bindings;
DROP TABLE IF EXISTS core.role_permissions;
DROP TABLE IF EXISTS core.roles;
DROP TABLE IF EXISTS core.permissions;
DROP TABLE IF EXISTS core.service_accounts;
DROP TABLE IF EXISTS core.group_members;
DROP TABLE IF EXISTS core.groups;
