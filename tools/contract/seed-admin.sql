-- Contract-fuzz admin (H3): one super admin + API token. psql -v tok=wk_<32 hex> -f seed-admin.sql (after `server migrate`).
INSERT INTO core.users(id,email,name,status,is_super_admin,locale)
VALUES ('01900000-0000-7000-8000-00000000c001','contract-admin@example.test','Contract Admin','active',true,'en');
INSERT INTO core.api_tokens(owner_type,owner_id,name,token_hash,permissions,expires_at)
VALUES ('user','01900000-0000-7000-8000-00000000c001','contract',sha256(convert_to(:'tok','UTF8')),
  ARRAY['resource:read','resource:write','resource:archive','user:manage','group:manage','role:manage','system:manage','member:manage','audit:read','audit:export'], now()+interval '1 day');
-- Since the RBAC rework a user is super admin through the built-in super_admin role binding (is_super_admin alone grants nothing).
INSERT INTO core.role_bindings(subject_type,subject_id,role_id)
VALUES ('user','01900000-0000-7000-8000-00000000c001','01900000-0000-7000-8000-000000000001');
