// Sinh tự động bởi web/scripts/gen-api.mjs từ core.openapi.yaml. KHÔNG sửa tay: chạy `npm run gen:api`.
// zod v4, mỗi schema một export (bọc /* @__PURE__ */ để tree-shake). Chỉ form nên import file này.
import { z } from 'zod';

export const MachineExchangeSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    plugin_id: z.string().min(1),
    runner_id: z.uuid(),
    csr_pem: z.string(),
  }))();

export const MachineCredentialSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    certificate_pem: z.string(),
    token: z.string(),
    generation: z.int(),
    expires_at: z.iso.datetime({ offset: true }),
    scope_id: z.uuid(),
    env: z.string(),
  }))();

export const NotificationPreferenceSchema = /* @__PURE__ */ (() =>
  z.object({
    type: z.string(),
    label: z.record(z.string(), z.string()).optional(),
    is_in_app_enabled: z.boolean().optional(),
    is_email_enabled: z.boolean().optional(),
    is_digest_enabled: z.boolean().optional(),
    is_mandatory: z.boolean().optional(),
  }))();

/** NotificationPreference phía request (bỏ trường readOnly). */
export const NotificationPreferenceInputSchema = /* @__PURE__ */ (() =>
  NotificationPreferenceSchema.omit({
    label: true,
    is_mandatory: true,
  }))();

export const EmailTemplateSchema = /* @__PURE__ */ (() =>
  z.object({
    code: z.string().optional(),
    locale: z.string().optional(),
    subject: z.string().optional(),
    body_text: z.string().optional(),
    body_html: z.string().optional(),
  }))();

/** EmailTemplate phía request (bỏ trường readOnly). */
export const EmailTemplateInputSchema = /* @__PURE__ */ (() =>
  EmailTemplateSchema.omit({
    code: true,
    locale: true,
  }))();

export const IdSchema = /* @__PURE__ */ (() =>
  z.uuid())();

export const TimestampSchema = /* @__PURE__ */ (() =>
  z.iso.datetime({ offset: true }))();

export const UrlSchema = /* @__PURE__ */ (() =>
  z.url().max(2048).regex(new RegExp('^https?://')))();

export const LabelsSchema = /* @__PURE__ */ (() =>
  z.record(z.string().regex(new RegExp('^[a-z0-9_.-]{1,63}$')), z.string().max(255)))();

export const I18nSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    vi: z.string(),
    en: z.string(),
  }))();

export const PageSchema = /* @__PURE__ */ (() =>
  z.object({
    items: z.array(z.unknown()),
    next_page_token: z.string().optional(),
    total_size: z.int().min(0).optional(),
    hidden_count: z.int().min(0).optional(),
  }))();

export const ErrorCodeSchema = /* @__PURE__ */ (() =>
  z.enum(['invalid_request', 'unauthenticated', 'mfa_required', 'session_expired', 'invalid_credentials', 'account_locked', 'csrf_failed', 'permission_denied', 'reauthentication_required', 'local_login_disabled', 'privacy_notice_required', 'not_found', 'method_not_allowed', 'already_exists', 'invalid_state_transition', 'in_use', 'immutable', 'last_super_admin', 'self_action_forbidden', 'idempotency_key_in_progress', 'not_ready', 'idp_managed', 'etag_mismatch', 'payload_too_large', 'unsupported_media_type', 'validation_failed', 'idempotency_key_reused', 'if_match_required', 'rate_limited', 'internal', 'unavailable', 'batch_too_large', 'batch_failed', 'plugin_disabled', 'plugin_unavailable', 'dependency_disabled', 'plugin_required_by', 'plugin_cannot_disable', 'plugin_failed', 'capability_not_approved', 'capability_hash_mismatch', 'storage_quota_exceeded', 'file_type_not_allowed', 'file_infected']))();

export const FieldErrorSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    pointer: z.string().optional(),
    parameter: z.string().optional(),
    code: z.enum(['required', 'invalid_format', 'too_short', 'too_long', 'out_of_range', 'not_in_enum', 'unknown_field', 'read_only_field', 'duplicate', 'not_found_reference', 'not_allowed_parent', 'not_allowed_type', 'invalid_token', 'weak_password', 'breached_password', 'forbidden', 'secret_env_only']),
    message: z.string(),
  }))();

export const ProblemSchema = /* @__PURE__ */ (() =>
  z.looseObject({
    type: z.url(),
    title: z.string(),
    status: z.int().min(400).max(599),
    detail: z.string().optional(),
    instance: z.string().optional(),
    code: z.string(),
    request_id: z.string(),
    errors: z.array(FieldErrorSchema).optional(),
    required_permission: z.string().optional(),
    required_role: z.string().optional(),
    conflicting_id: IdSchema.optional(),
    plugin: z.string().optional(),
    state: z.string().optional(),
    missing: z.array(z.string()).optional(),
    required_by: z.array(z.string()).optional(),
    is_maintenance: z.boolean().optional(),
    violating_count: z.int().optional(),
    count: z.int().min(0).optional(),
    max: z.int().min(1).optional(),
    max_rows: z.int().min(1).optional(),
  }))();

export const BatchIdsSchema = /* @__PURE__ */ (() =>
  z.array(IdSchema).min(1).max(200).refine((a) => new Set(a).size === a.length))();

export const BatchItemSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    version: z.int().min(1),
  }))();

export const BatchItemsSchema = /* @__PURE__ */ (() =>
  z.array(BatchItemSchema).min(1).max(200))();

export const BatchItemResultSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    status: z.enum(['ok', 'error']),
    code: z.string().optional(),
    message: z.string().optional(),
  }))();

export const BatchResultSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    batch_id: IdSchema,
    mode: z.enum(['all_or_nothing', 'per_item']),
    total: z.int().min(0),
    succeeded: z.int().min(0),
    failed: z.int().min(0),
    results: z.array(BatchItemResultSchema),
  }))();

export const BatchItemErrorSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    code: z.string(),
    message: z.string(),
  }))();

export const BatchFailedProblemSchema = /* @__PURE__ */ (() =>
  z.looseObject({
    type: z.url(),
    title: z.string(),
    status: z.literal(422),
    detail: z.string().optional(),
    instance: z.string().optional(),
    code: z.enum(['batch_failed']),
    request_id: z.string(),
    errors: z.array(BatchItemErrorSchema).min(1),
    count: z.int().min(0).optional(),
  }))();

export const UserRefSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    name: z.string(),
    email: z.email(),
  }))();

export const ScopeInputSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    module: z.string(),
    type: z.string(),
    id: IdSchema,
  }))();

export const ScopeKindSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    module: z.string(),
    type: z.string(),
    label: I18nSchema,
  }))();

export const ScopeRefSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    module: z.string(),
    type: z.string(),
    id: z.string(),
    name: z.string(),
    path: z.string().optional(),
  }))();

export const SessionSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    status: z.enum(['pending_mfa', 'mfa_enrollment_required', 'pending_link', 'active']),
    user: UserRefSchema.optional(),
    csrf_token: z.string(),
    created_at: TimestampSchema,
    idle_expires_at: TimestampSchema,
    expires_at: TimestampSchema,
    elevated_until: TimestampSchema.optional(),
    is_step_up_required: z.boolean().optional(),
    is_current: z.boolean().optional(),
    ip: z.string().optional(),
    user_agent: z.string().optional(),
    last_seen_at: TimestampSchema.optional(),
    mfa_types: z.array(z.enum(['totp', 'webauthn'])).optional(),
    recovery_codes: z.array(z.string()).optional(),
  }))();

export const SessionItemSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    created_at: TimestampSchema,
    last_seen_at: TimestampSchema,
    ip: z.string(),
    user_agent: z.string(),
    auth_method: z.string().optional(),
    is_current: z.boolean(),
  }))();

export const TotpEnrollmentSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    otpauth_uri: z.string(),
    secret: z.string(),
  }))();

export const PublicKeyCredentialRequestOptionsSchema = /* @__PURE__ */ (() =>
  z.record(z.string(), z.unknown()))();

export const PublicKeyCredentialCreationOptionsSchema = /* @__PURE__ */ (() =>
  z.record(z.string(), z.unknown()))();

export const UserGroupRefSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    name: z.string(),
  }))();

export const UserSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int().min(1).optional(),
    id: IdSchema,
    email: z.email(),
    name: z.string().max(120),
    locale: z.enum(['vi', 'en']),
    status: z.enum(['invited', 'active', 'locked', 'disabled']),
    is_mfa_enrolled: z.boolean(),
    disable_at: TimestampSchema.optional(),
    last_login_at: TimestampSchema.optional(),
    anonymized_at: TimestampSchema.optional(),
    groups: z.array(UserGroupRefSchema).optional(),
    auth_methods: z.array(z.string()).optional(),
    created_at: TimestampSchema,
    updated_at: TimestampSchema,
  }))();

/** User phía request (bỏ trường readOnly). */
export const UserInputSchema = /* @__PURE__ */ (() =>
  UserSchema.omit({
    version: true,
    id: true,
    email: true,
    status: true,
    is_mfa_enrolled: true,
    last_login_at: true,
    anonymized_at: true,
    groups: true,
    auth_methods: true,
    created_at: true,
    updated_at: true,
  }))();

export const MeSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    email: z.email(),
    name: z.string().max(120),
    locale: z.enum(['vi', 'en']),
    status: z.enum(['invited', 'active', 'locked', 'disabled']),
    is_mfa_enrolled: z.boolean(),
    disable_at: TimestampSchema.optional(),
    last_login_at: TimestampSchema.optional(),
    anonymized_at: TimestampSchema.optional(),
    created_at: TimestampSchema,
    updated_at: TimestampSchema,
    is_super_admin: z.boolean(),
    version: z.int(),
  }))();

/** Me phía request (bỏ trường readOnly). */
export const MeInputSchema = /* @__PURE__ */ (() =>
  MeSchema.omit({
    id: true,
    email: true,
    status: true,
    is_mfa_enrolled: true,
    last_login_at: true,
    anonymized_at: true,
    created_at: true,
    updated_at: true,
    is_super_admin: true,
    version: true,
  }))();

export const UserInviteRoleBindingSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    role_id: IdSchema,
    scope: z.string().optional(),
  }))();

export const UserInviteRequestSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    email: z.email().max(255),
    name: z.string().min(1).max(120),
    locale: z.enum(['vi', 'en']).optional(),
    group_ids: z.array(IdSchema).max(50).optional(),
    role_bindings: z.array(UserInviteRoleBindingSchema).max(50).optional(),
  }))();

export const TableColumnIdSchema = /* @__PURE__ */ (() =>
  z.string().regex(new RegExp('^[A-Za-z0-9_.:-]{1,64}$')))();

export const TableLayoutConfigSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    columns: z.array(TableColumnIdSchema).max(100).refine((a) => new Set(a).size === a.length),
    widths: z.record(z.string().regex(new RegExp('^[A-Za-z0-9_.:-]{1,64}$')), z.int().min(40).max(2000)).refine((o) => Object.keys(o).length <= 100).optional(),
    pinned: z.array(TableColumnIdSchema).max(100).refine((a) => new Set(a).size === a.length).optional(),
    hidden: z.array(TableColumnIdSchema).max(100).refine((a) => new Set(a).size === a.length).optional(),
  }))();

export const UserPreferencesSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    timezone: z.string(),
    date_format: z.enum(['dd/mm/yyyy', 'yyyy-mm-dd']),
    theme: z.enum(['system', 'light', 'dark']),
    table_density: z.enum(['comfortable', 'compact']),
    landing_page: z.string().max(255),
    is_sidebar_collapsed: z.boolean(),
    table_layouts: z.record(z.string().regex(new RegExp('^[A-Za-z0-9][A-Za-z0-9_.:-]{0,99}$')), TableLayoutConfigSchema).refine((o) => Object.keys(o).length <= 50),
    hidden_reports: z.array(IdSchema).max(100).refine((a) => new Set(a).size === a.length),
    notifications: z.record(z.string(), z.union([z.boolean(), z.enum(['off', 'weekly'])])),
    updated_at: TimestampSchema,
  }))();

/** UserPreferences phía request (bỏ trường readOnly). */
export const UserPreferencesInputSchema = /* @__PURE__ */ (() =>
  UserPreferencesSchema.omit({
    updated_at: true,
  }))();

export const UserPreferencesPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    timezone: z.string().optional(),
    date_format: z.enum(['dd/mm/yyyy', 'yyyy-mm-dd']).optional(),
    theme: z.enum(['system', 'light', 'dark']).optional(),
    table_density: z.enum(['comfortable', 'compact']).optional(),
    landing_page: z.string().max(255).optional(),
    is_sidebar_collapsed: z.boolean().optional(),
    table_layouts: z.record(z.string().regex(new RegExp('^[A-Za-z0-9][A-Za-z0-9_.:-]{0,99}$')), TableLayoutConfigSchema.nullable()).refine((o) => Object.keys(o).length <= 50).optional(),
    hidden_reports: z.array(IdSchema).max(100).refine((a) => new Set(a).size === a.length).optional(),
    notifications: z.record(z.string(), z.union([z.boolean(), z.enum(['off', 'weekly'])])).optional(),
  }))();

export const MfaFactorSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    type: z.enum(['totp', 'webauthn']),
    label: z.string().max(100),
    confirmed_at: TimestampSchema.optional(),
    last_used_at: TimestampSchema.optional(),
    created_at: TimestampSchema,
  }))();

/** MfaFactor phía request (bỏ trường readOnly). */
export const MfaFactorInputSchema = /* @__PURE__ */ (() =>
  MfaFactorSchema.omit({
    id: true,
    confirmed_at: true,
    last_used_at: true,
    created_at: true,
  }))();

export const ApiTokenSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    name: z.string().max(120),
    prefix: z.string(),
    permissions: z.array(z.string()),
    scope: ScopeRefSchema.optional(),
    expires_at: TimestampSchema,
    last_used_at: TimestampSchema.optional(),
    created_at: TimestampSchema,
  }))();

/** ApiToken phía request (bỏ trường readOnly). */
export const ApiTokenInputSchema = /* @__PURE__ */ (() =>
  ApiTokenSchema.omit({
    id: true,
    prefix: true,
    last_used_at: true,
    created_at: true,
  }))();

export const UnusedApiTokenSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    owner_type: z.enum(['user', 'service_account']),
    owner_id: IdSchema,
    owner_name: z.string(),
    name: z.string().max(120),
    prefix: z.string(),
    expires_at: TimestampSchema,
    last_used_at: TimestampSchema.optional(),
    created_at: TimestampSchema,
    idle_days: z.int().min(0),
  }))();

/** UnusedApiToken phía request (bỏ trường readOnly). */
export const UnusedApiTokenInputSchema = /* @__PURE__ */ (() =>
  UnusedApiTokenSchema.omit({
    id: true,
    prefix: true,
    last_used_at: true,
    created_at: true,
    idle_days: true,
  }))();

export const UserApiTokenSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    name: z.string().max(120),
    prefix: z.string(),
    permissions: z.array(z.string()),
    scope_module: z.string().optional(),
    scope_id: IdSchema.optional(),
    expires_at: TimestampSchema,
    last_used_at: TimestampSchema.optional(),
    created_at: TimestampSchema,
    version: z.int(),
  }))();

/** UserApiToken phía request (bỏ trường readOnly). */
export const UserApiTokenInputSchema = /* @__PURE__ */ (() =>
  UserApiTokenSchema.omit({
    id: true,
    prefix: true,
    last_used_at: true,
    created_at: true,
    version: true,
  }))();

export const ApiTokenCreatedSchema = /* @__PURE__ */ (() =>
  ApiTokenSchema.extend({
    token: z.string(),
  }))();

export const SavedFilterSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int().min(1),
    id: IdSchema,
    name: z.string().max(100),
    target: z.string(),
    query: z.string(),
    is_shared: z.boolean(),
    owner_user_id: IdSchema,
  }))();

/** SavedFilter phía request (bỏ trường readOnly). */
export const SavedFilterInputSchema = /* @__PURE__ */ (() =>
  SavedFilterSchema.omit({
    version: true,
    id: true,
    owner_user_id: true,
  }))();

export const NotificationSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    type: z.string(),
    title: z.string(),
    body: z.string().optional(),
    link_path: z.string().optional(),
    is_read: z.boolean(),
    created_at: TimestampSchema,
  }))();

export const GroupSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int().min(1).optional(),
    id: IdSchema,
    name: z.string().max(120),
    description: z.string().max(500).optional(),
    member_count: z.int().min(0),
    source: z.enum(['manual', 'idp', 'scim']),
    created_at: TimestampSchema,
    updated_at: TimestampSchema,
  }))();

/** Group phía request (bỏ trường readOnly). */
export const GroupInputSchema = /* @__PURE__ */ (() =>
  GroupSchema.omit({
    version: true,
    id: true,
    member_count: true,
    source: true,
    created_at: true,
    updated_at: true,
  }))();

export const GroupMemberSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    user: UserRefSchema,
    expires_at: TimestampSchema.optional(),
    source: z.enum(['manual', 'idp', 'scim']),
    added_by: IdSchema,
    added_at: TimestampSchema,
  }))();

/** GroupMember phía request (bỏ trường readOnly). */
export const GroupMemberInputSchema = /* @__PURE__ */ (() =>
  GroupMemberSchema.omit({
    user: true,
    source: true,
    added_by: true,
    added_at: true,
  }))();

export const ServiceAccountSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int().min(1),
    id: IdSchema,
    name: z.string().max(120),
    description: z.string().max(500).optional(),
    owner_user_id: IdSchema,
    owner_name: z.string().optional(),
    status: z.enum(['active', 'disabled']),
    created_at: TimestampSchema,
    updated_at: TimestampSchema,
  }))();

/** ServiceAccount phía request (bỏ trường readOnly). */
export const ServiceAccountInputSchema = /* @__PURE__ */ (() =>
  ServiceAccountSchema.omit({
    version: true,
    id: true,
    owner_name: true,
    status: true,
    created_at: true,
    updated_at: true,
  }))();

export const PermissionSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    code: z.string(),
    description: I18nSchema,
    module: z.string(),
    is_global_only: z.boolean(),
    plugin: z.string().optional(),
    is_plugin_disabled: z.boolean().optional(),
  }))();

export const PermissionSourceRoleSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    code: z.string().optional(),
    name: z.string(),
    is_system: z.boolean(),
  }))();

export const PermissionSourceSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    role: PermissionSourceRoleSchema,
    permissions: z.array(z.string()),
    scope: ScopeRefSchema.optional(),
    via: z.looseObject({
      type: z.enum(['direct', 'group']),
      binding_id: IdSchema,
      group_id: IdSchema.optional(),
      group_name: z.string().optional(),
    }),
    expires_at: TimestampSchema.optional(),
  }))();

export const RoleSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    name: z.string().max(120),
    description: z.string().max(500).optional(),
    permissions: z.array(z.string()),
    is_system: z.boolean(),
    code: z.string().optional(),
    version: z.int().optional(),
    created_at: TimestampSchema.optional(),
    updated_at: TimestampSchema.optional(),
  }))();

/** Role phía request (bỏ trường readOnly). */
export const RoleInputSchema = /* @__PURE__ */ (() =>
  RoleSchema.omit({
    id: true,
    is_system: true,
    code: true,
    version: true,
    created_at: true,
    updated_at: true,
  }))();

export const RoleDryRunSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    dry_run: z.boolean(),
    role: RoleSchema,
    affected_bindings_count: z.int(),
    affected_users_count: z.int(),
    added_permissions: z.array(z.string()),
    removed_permissions: z.array(z.string()),
  }))();

export const RoleBindingSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    version: z.int(),
    subject_type: z.enum(['user', 'group', 'service_account']),
    subject_id: IdSchema,
    subject_name: z.string().optional(),
    role_id: IdSchema,
    scope: ScopeRefSchema.optional(),
    expires_at: TimestampSchema.optional(),
    created_by: IdSchema.optional(),
    created_at: TimestampSchema,
  }))();

/** RoleBinding phía request (bỏ trường readOnly). */
export const RoleBindingInputSchema = /* @__PURE__ */ (() =>
  RoleBindingSchema.omit({
    id: true,
    version: true,
    subject_name: true,
    created_by: true,
    created_at: true,
  }))();

export const LoginEventSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    occurred_at: TimestampSchema,
    ip: z.string(),
    user_agent: z.string(),
    method: z.string(),
  }))();

export const AuditActorSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    type: z.enum(['user', 'service_account', 'system', 'machine']),
    id: IdSchema.optional(),
    name: z.string(),
    email: z.string().optional(),
  }))();

export const AuditTargetSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    type: z.string(),
    id: IdSchema,
    name: z.string(),
  }))();

export const AuditChangeSchema = /* @__PURE__ */ (() =>
  z.object({
    field: z.string(),
    before: z.unknown().optional(),
    after: z.unknown().optional(),
  }))();

export const AuditEventSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    seq: z.int().optional(),
    occurred_at: TimestampSchema,
    actor: AuditActorSchema,
    action: z.string(),
    module: z.string(),
    target: AuditTargetSchema.optional(),
    scope: ScopeRefSchema.optional(),
    result: z.enum(['success', 'denied', 'failure']),
    changes: z.array(AuditChangeSchema).optional(),
    reason: z.string().optional(),
    batch_id: IdSchema.optional(),
    request_id: z.string(),
    ip: z.string(),
    user_agent: z.string(),
    anonymized_at: TimestampSchema.optional(),
  }))();

export const AuditEventPageSchema = /* @__PURE__ */ (() =>
  PageSchema.extend({
    items: z.array(AuditEventSchema).optional(),
  }))();

export const JobStatusSchema = /* @__PURE__ */ (() =>
  z.enum(['queued', 'running', 'succeeded', 'failed', 'cancelled', 'expired']))();

export const JobProgressSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    total: z.int().min(0),
    processed: z.int().min(0),
  }))();

export const JobSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int().min(1).optional(),
    id: IdSchema,
    kind: z.string(),
    module: z.string(),
    status: JobStatusSchema,
    progress: JobProgressSchema,
    result: z.unknown().optional(),
    error: ProblemSchema.optional(),
    created_by: IdSchema.optional(),
    created_at: TimestampSchema,
    finished_at: TimestampSchema.optional(),
    updated_at: TimestampSchema.optional(),
    started_at: TimestampSchema.optional(),
    run_at: TimestampSchema.optional(),
    attempt: z.int().optional(),
    max_attempts: z.int().optional(),
    is_cancellable: z.boolean().optional(),
    payload: z.unknown().optional(),
    progress_message: z.string().optional(),
  }))();

export const ImportSummarySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    to_create: z.int().min(0),
    to_update: z.int().min(0),
    unchanged: z.int().min(0),
    errors: z.int().min(0),
  }))();

export const ImportSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int().min(1),
    id: IdSchema,
    kind: z.string(),
    scope: ScopeRefSchema.optional(),
    mode: z.enum(['create_only', 'upsert']),
    status: z.enum(['validating', 'ready', 'committing', 'succeeded', 'failed', 'cancelled', 'expired']),
    summary: ImportSummarySchema.optional(),
    created_by: IdSchema,
    created_at: TimestampSchema,
    expires_at: TimestampSchema,
  }))();

export const ImportRowChangeSchema = /* @__PURE__ */ (() =>
  z.object({
    field: z.string(),
    before: z.unknown().optional(),
    after: z.unknown().optional(),
  }))();

export const ImportRowSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    line: z.int().min(1),
    status: z.enum(['create', 'update', 'unchanged', 'error']),
    target_id: IdSchema.optional(),
    changes: z.array(ImportRowChangeSchema),
    errors: z.array(FieldErrorSchema),
  }))();

export const ExportSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    kind: z.string(),
    format: z.enum(['csv', 'json']),
    status: JobStatusSchema,
    row_count: z.int().min(0).optional(),
    created_by: IdSchema,
    created_at: TimestampSchema,
    expires_at: TimestampSchema,
  }))();

export const SearchResultSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    type: z.string(),
    module: z.string(),
    id: IdSchema,
    title: z.string(),
    subtitle: z.string().optional(),
    scope: ScopeRefSchema.optional(),
    link_path: z.string(),
  }))();

export const DatasetMetricSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string(),
    label: I18nSchema,
    type: z.enum(['integer', 'number']),
    aggregation: z.enum(['count', 'count_distinct', 'sum', 'avg', 'min', 'max']),
  }))();

export const DatasetFieldTypeSchema = /* @__PURE__ */ (() =>
  z.enum(['string', 'integer', 'number', 'boolean', 'date', 'uuid']))();

export const DatasetDimensionSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string(),
    label: I18nSchema,
    type: DatasetFieldTypeSchema,
    values: z.array(z.string()).optional(),
    value_labels: z.record(z.string(), I18nSchema).optional(),
  }))();

export const DatasetFilterSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string(),
    label: I18nSchema,
    type: DatasetFieldTypeSchema,
    ops: z.array(z.enum(['eq', 'ne', 'in', 'gte', 'lte'])).optional(),
    values: z.array(z.string()).optional(),
  }))();

export const DatasetDrillDownParamSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    param: z.string(),
    dimension: z.string(),
  }))();

export const DatasetDrillDownSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    path: z.string().regex(new RegExp('^(/[a-z0-9][a-z0-9_-]*)+$')),
    query: z.record(z.string(), z.string()).optional(),
    params: z.array(DatasetDrillDownParamSchema).min(1),
    from_param: z.string().optional(),
    to_param: z.string().optional(),
  }))();

export const DatasetSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.string(),
    module: z.string(),
    title: I18nSchema,
    description: I18nSchema.optional(),
    metrics: z.array(DatasetMetricSchema),
    dimensions: z.array(DatasetDimensionSchema),
    filters: z.array(DatasetFilterSchema),
    permissions: z.array(z.string()),
    is_scoped: z.boolean(),
    time_dimension: z.string().optional(),
    default_days: z.int().min(0).optional(),
    max_days: z.int().min(0).optional(),
    max_rows: z.int().min(1),
    row_level_permission: z.string().optional(),
    timeout_ms: z.int().min(1),
    drill_down: DatasetDrillDownSchema.optional(),
  }))();

/** Dataset phía request (bỏ trường readOnly). */
export const DatasetInputSchema = /* @__PURE__ */ (() =>
  DatasetSchema.omit({
    id: true,
  }))();

export const DatasetQueryFilterSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    field: z.string().max(63),
    op: z.enum(['eq', 'ne', 'in', 'gte', 'lte']).optional(),
    values: z.array(z.string().max(200)).min(1).max(100),
  }))();

export const DatasetQueryOrderBySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    field: z.string(),
    is_desc: z.boolean().optional(),
  }))();

export const DatasetQuerySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    metrics: z.array(z.string().max(63)).max(20).optional(),
    group_by: z.array(z.string().max(63)).max(5).optional(),
    filters: z.array(DatasetQueryFilterSchema).max(20).optional(),
    start_at: z.iso.datetime({ offset: true }).optional(),
    end_at: z.iso.datetime({ offset: true }).optional(),
    limit: z.int().min(0).max(10000).optional(),
    order_by: z.array(DatasetQueryOrderBySchema).max(5).optional(),
    is_row_level: z.boolean().optional(),
  }))();

export const DatasetColumnSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string(),
    type: DatasetFieldTypeSchema,
    role: z.enum(['dimension', 'metric']),
  }))();

export const DatasetResultSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    dataset_id: z.string(),
    columns: z.array(DatasetColumnSchema),
    rows: z.array(z.array(z.union([z.string(), z.number(), z.boolean()]).nullable())),
    is_truncated: z.boolean(),
    start_at: z.iso.datetime({ offset: true }).optional(),
    end_at: z.iso.datetime({ offset: true }).optional(),
  }))();

export const MetaModuleSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string(),
    version: z.string(),
  }))();

export const MetaKindSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    kind: z.string(),
    label: I18nSchema,
    permission: z.string(),
  }))();

export const MetaBannersNoticeSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    level: z.enum(['info', 'warning', 'critical']),
    message: I18nSchema,
  }))();

export const MetaBannersSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    is_maintenance: z.boolean().optional(),
    maintenance_message: I18nSchema.optional(),
    is_relaxed_security: z.boolean().optional(),
    relaxed_security_message: I18nSchema.optional(),
    notice: MetaBannersNoticeSchema.optional(),
  }))();

export const BrandSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().optional(),
    logo: z.string().optional(),
    primary: z.string().optional(),
  }))();

export const MetaSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.string(),
    commit: z.string(),
    built_at: TimestampSchema,
    deploy_env: z.string(),
    brand: BrandSchema.optional(),
    modules: z.array(MetaModuleSchema),
    features: z.record(z.string(), z.boolean()),
    locales: z.array(z.enum(['vi', 'en'])),
    import_kinds: z.array(MetaKindSchema),
    export_kinds: z.array(MetaKindSchema),
    enabled_plugins: z.array(z.string()),
    banners: MetaBannersSchema.optional(),
  }))();

export const PluginCapabilitiesPublicRouteSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    method: z.string(),
    path: z.string(),
    reason: z.string(),
  }))();

export const PluginCapabilitiesEgressSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    host: z.string(),
    ports: z.array(z.int()),
  }))();

export const PluginCapabilitiesStorageSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    quota_mb: z.int().min(1),
    max_object_mb: z.int().min(1),
    max_objects: z.int().min(0),
  }))();

export const PluginCapabilitiesSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    routes: z.array(z.string()),
    public_routes: z.array(PluginCapabilitiesPublicRouteSchema),
    permissions: z.array(z.string()),
    resources: z.array(z.string()),
    audit_actions: z.array(z.string()),
    events_publish: z.array(z.string()),
    events_subscribe: z.array(z.string()),
    jobs: z.array(z.string()),
    core_read: z.array(z.string()),
    egress: z.array(PluginCapabilitiesEgressSchema),
    secrets: z.array(z.string()),
    personal_data: z.boolean(),
    csv_exports: z.array(z.string()),
    search: z.boolean(),
    saved_filters: z.array(z.string()),
    slots: z.array(z.string()),
    settings: z.array(z.string()),
    notify: z.boolean(),
    machine_tx: z.boolean().optional(),
    human_tx: z.boolean().optional(),
    plugin_read: z.array(z.string()).optional(),
    exports: z.array(z.string()).optional(),
    core_references: z.array(z.enum(['users', 'groups'])).optional(),
    datasets: z.array(z.string()).optional(),
    datasets_read: z.array(z.string()).optional(),
    mcp_tools: z.array(z.string().regex(new RegExp('^[a-z][a-z0-9_]{1,30}\\\\.[a-z][a-z0-9_]{1,50}$'))).optional(),
    integrations: z.array(z.string().regex(new RegExp('^[a-z][a-z0-9_]{0,62}$'))).optional(),
    storage: PluginCapabilitiesStorageSchema.optional(),
  }))();

export const IntegrationPolicyHostSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    host: z.string(),
    ports: z.array(z.int()),
  }))();

export const IntegrationPolicyAuthSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    type: z.enum(['bearer', 'basic', 'header']),
    secret_ref: z.string(),
    header: z.string().optional(),
    username: z.string().optional(),
  }))();

export const IntegrationPolicySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    hosts: z.array(IntegrationPolicyHostSchema),
    allow_private: z.boolean(),
    allowed_cidrs: z.array(z.string()),
    allow_http: z.boolean(),
    auth: IntegrationPolicyAuthSchema.nullable(),
    timeout_ms: z.int(),
    max_response_mb: z.int(),
  }))();

export const IntegrationPolicyChangeSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    field: z.enum(['hosts', 'ports', 'allow_private', 'allowed_cidrs', 'allow_http', 'auth', 'timeout_ms', 'max_response_mb']),
    value: z.string(),
    kind: z.enum(['widen', 'narrow']),
  }))();

export const IntegrationPolicyStatusSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.string(),
    status: z.enum(['approved', 'pending', 'unapproved']),
    is_configured: z.boolean(),
    policy: IntegrationPolicySchema.nullable(),
    policy_hash: z.string(),
    approved_policy: IntegrationPolicySchema.nullable(),
    approved_policy_hash: z.string(),
    effective_policy: IntegrationPolicySchema.nullable(),
    changes: z.array(IntegrationPolicyChangeSchema),
    used_by: z.array(z.string()),
    approved_by: z.uuid().nullable(),
    approved_at: z.iso.datetime({ offset: true }).nullable(),
  }))();

export const PluginViolationSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    kind: z.string(),
    value: z.string(),
  }))();

export const PluginLimitsSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    tier: z.enum(['light', 'standard', 'heavy']),
    concurrency: z.int(),
    timeout_ms: z.int(),
    db_pool: z.int(),
    job_workers: z.int(),
    rate_limit: z.number(),
    burst: z.int(),
  }))();

export const PluginPermissionSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    code: z.string(),
    description: z.record(z.string(), z.string()),
    is_plugin_disabled: z.boolean(),
  }))();

export const PluginRouteSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    method: z.string(),
    path: z.string(),
    permissions: z.array(z.string()),
    is_public: z.boolean(),
    is_authenticated: z.boolean(),
  }))();

export const PluginJobSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    kind: z.string(),
    schedule: z.string(),
  }))();

export const PluginSubscriptionSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string(),
    event: z.string(),
  }))();

export const PluginSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.string().regex(new RegExp('^[a-z][a-z0-9_]{1,30}$')),
    isolation: z.enum(['trusted', 'isolated', 'remote']),
    approval_mode: z.enum(['git', 'ui']),
    tier: z.enum(['light', 'standard', 'heavy']),
    name: z.record(z.string(), z.string()),
    description: z.record(z.string(), z.string()),
    plugin_version: z.string(),
    version_installed: z.string(),
    state: z.enum(['enabled', 'disabled', 'failed', 'tripped', 'missing', 'pending_approval']),
    state_reason: z.enum(['init_failed', 'deps_failed', 'capability_violation', 'incompatible', 'dependency_missing', 'breaker_tripped', 'breaker_exhausted']).optional(),
    is_enabled: z.boolean(),
    is_disableable: z.boolean(),
    is_critical: z.boolean(),
    is_security_relevant: z.boolean(),
    is_default_enabled: z.boolean(),
    requires: z.array(z.string()),
    required_by: z.array(z.string()),
    violations: z.array(PluginViolationSchema).optional(),
    tripped_at: z.iso.datetime({ offset: true }).nullable().optional(),
    tripped_until: z.iso.datetime({ offset: true }).nullable().optional(),
    capabilities: PluginCapabilitiesSchema,
    capabilities_hash: z.string(),
    approved_capabilities: PluginCapabilitiesSchema.nullable().optional(),
    approved_capabilities_hash: z.string(),
    limits: PluginLimitsSchema,
    permissions: z.array(PluginPermissionSchema),
    routes: z.array(PluginRouteSchema),
    jobs: z.array(PluginJobSchema),
    subscriptions: z.array(PluginSubscriptionSchema),
    settings_schema: z.record(z.string(), z.unknown()).nullable().optional(),
    updated_by: IdSchema.nullable().optional(),
    updated_at: TimestampSchema,
    version: z.int(),
  }))();

/** Plugin phía request (bỏ trường readOnly). */
export const PluginInputSchema = /* @__PURE__ */ (() =>
  PluginSchema.omit({
    id: true,
    isolation: true,
    approval_mode: true,
    tier: true,
    updated_at: true,
    version: true,
  }))();

export const PluginSettingsSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    values: z.record(z.string(), z.unknown()),
    version: z.int(),
  }))();

export const SettingsBrandSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(80),
    logo: z.string().max(262144),
    primary: z.string().max(7).regex(new RegExp('^$|^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$')),
  }))();

export const SettingsPasswordPolicySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    min_length: z.int().min(8).max(128),
    check_breached: z.boolean(),
    max_age_days: z.int().min(0).max(3650),
  }))();

export const SettingsSessionSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    idle_timeout_seconds: z.int().min(60).max(86400),
    absolute_timeout_seconds: z.int().min(300).max(604800),
    mfa_required: z.boolean(),
  }))();

export const SettingsSmtpSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    host: z.string().max(253).regex(new RegExp('^$|^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$')),
    port: z.int().min(1).max(65535),
    username: z.string().max(256),
    from: z.union([z.email().max(254), z.string().max(0)]),
    tls_mode: z.enum(['starttls', 'tls', 'none']),
    has_password: z.boolean(),
  }))();

/** SettingsSmtp phía request (bỏ trường readOnly). */
export const SettingsSmtpInputSchema = /* @__PURE__ */ (() =>
  SettingsSmtpSchema.omit({
    has_password: true,
  }))();

export const SettingsMessageSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    vi: z.string().max(500),
    en: z.string().max(500),
  }))();

export const SettingsBannerSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    enabled: z.boolean(),
    level: z.enum(['info', 'warning', 'critical']),
    message: SettingsMessageSchema,
  }))();

export const SettingsMaintenanceSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    enabled: z.boolean(),
    message: SettingsMessageSchema,
  }))();

export const SettingsAuditSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    retention_months: z.int().min(1).max(120),
    tamper_evidence: z.boolean(),
    forward: z.boolean(),
  }))();

export const SettingsPrivacySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    notice_enabled: z.boolean(),
  }))();

export const SettingsMcpSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    is_enabled: z.boolean(),
  }))();

export const SettingsCoreSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    brand: SettingsBrandSchema,
    password_policy: SettingsPasswordPolicySchema,
    session: SettingsSessionSchema,
    smtp: SettingsSmtpSchema,
    banner: SettingsBannerSchema,
    maintenance: SettingsMaintenanceSchema,
    audit: SettingsAuditSchema,
    privacy: SettingsPrivacySchema,
    mcp: SettingsMcpSchema,
  }))();

export const SettingsPoliciesSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    inactive_lock_days: z.int().min(0).max(3650),
  }))();

export const SettingsWarningSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    code: z.string(),
    setting: z.string(),
    message: I18nSchema,
  }))();

export const SettingsSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    sections: z.object({
      core: SettingsCoreSchema,
      policies: SettingsPoliciesSchema.optional(),
    }).catchall(z.record(z.string(), z.unknown())),
    warnings: z.array(SettingsWarningSchema),
    version: z.int(),
  }))();

export const SettingsBrandPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(80).optional(),
    logo: z.string().max(262144).optional(),
    primary: z.string().max(7).regex(new RegExp('^$|^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$')).optional(),
  }).nullable())();

export const SettingsPasswordPolicyPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    min_length: z.int().min(8).max(128).optional(),
    check_breached: z.boolean().optional(),
    max_age_days: z.int().min(0).max(3650).optional(),
  }).nullable())();

export const SettingsSessionPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    idle_timeout_seconds: z.int().min(60).max(86400).optional(),
    absolute_timeout_seconds: z.int().min(300).max(604800).optional(),
    mfa_required: z.boolean().optional(),
  }).nullable())();

export const SettingsSmtpPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    host: z.string().max(253).regex(new RegExp('^$|^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$')).optional(),
    port: z.int().min(1).max(65535).optional(),
    username: z.string().max(256).optional(),
    from: z.union([z.email().max(254), z.string().max(0)]).optional(),
    tls_mode: z.enum(['starttls', 'tls', 'none']).optional(),
  }).nullable())();

export const SettingsMessagePatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    vi: z.string().max(500).optional(),
    en: z.string().max(500).optional(),
  }))();

export const SettingsBannerPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    enabled: z.boolean().optional(),
    level: z.enum(['info', 'warning', 'critical']).optional(),
    message: SettingsMessagePatchSchema.optional(),
  }).nullable())();

export const SettingsMaintenancePatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    enabled: z.boolean().optional(),
    message: SettingsMessagePatchSchema.optional(),
  }).nullable())();

export const SettingsAuditPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    retention_months: z.int().min(1).max(120).optional(),
    tamper_evidence: z.boolean().optional(),
    forward: z.boolean().optional(),
  }).nullable())();

export const SettingsPrivacyPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    notice_enabled: z.boolean().optional(),
  }).nullable())();

export const SettingsMcpPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    is_enabled: z.boolean().optional(),
  }).nullable())();

export const SettingsCorePatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    brand: SettingsBrandPatchSchema.optional(),
    password_policy: SettingsPasswordPolicyPatchSchema.optional(),
    session: SettingsSessionPatchSchema.optional(),
    smtp: SettingsSmtpPatchSchema.optional(),
    banner: SettingsBannerPatchSchema.optional(),
    maintenance: SettingsMaintenancePatchSchema.optional(),
    audit: SettingsAuditPatchSchema.optional(),
    privacy: SettingsPrivacyPatchSchema.optional(),
    mcp: SettingsMcpPatchSchema.optional(),
  }))();

export const SettingsPoliciesPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    inactive_lock_days: z.int().min(0).max(3650).nullable().optional(),
  }))();

export const SettingsPatchSchema = /* @__PURE__ */ (() =>
  z.object({
    core: SettingsCorePatchSchema.optional(),
    policies: SettingsPoliciesPatchSchema.optional(),
  }).catchall(z.record(z.string(), z.unknown())))();

export const SsoProviderSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.string(),
    name: z.string(),
    issuer: UrlSchema,
    status: z.enum(['ok', 'discovery_failed', 'jwks_failed']),
    last_checked_at: TimestampSchema.optional(),
    last_login_at: TimestampSchema.optional(),
  }))();

export const IdentitySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int().optional(),
    id: IdSchema,
    provider_id: z.string(),
    issuer: UrlSchema,
    subject: z.string(),
    email_at_link: z.email(),
    linked_at: TimestampSchema,
    last_login_at: TimestampSchema.optional(),
  }))();

export const IdpGroupMappingSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int().optional(),
    id: IdSchema,
    provider_id: z.string(),
    idp_group: z.string(),
    group_id: IdSchema,
    created_by: IdSchema,
    created_at: TimestampSchema,
  }))();

/** IdpGroupMapping phía request (bỏ trường readOnly). */
export const IdpGroupMappingInputSchema = /* @__PURE__ */ (() =>
  IdpGroupMappingSchema.omit({
    version: true,
    id: true,
    created_by: true,
    created_at: true,
  }))();

export const ScimTokenSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    name: z.string().max(120),
    prefix: z.string(),
    expires_at: TimestampSchema,
    last_used_at: TimestampSchema.optional(),
    created_at: TimestampSchema,
  }))();

/** ScimToken phía request (bỏ trường readOnly). */
export const ScimTokenInputSchema = /* @__PURE__ */ (() =>
  ScimTokenSchema.omit({
    id: true,
    prefix: true,
    last_used_at: true,
    created_at: true,
  }))();

export const ScimErrorSchema = /* @__PURE__ */ (() =>
  z.object({
    schemas: z.array(z.string()),
    status: z.string(),
    scimType: z.string().optional(),
    detail: z.string().optional(),
  }))();

export const PrivacyNoticeSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int(),
    content: z.string(),
    published_at: TimestampSchema,
  }))();

/** PrivacyNotice phía request (bỏ trường readOnly). */
export const PrivacyNoticeInputSchema = /* @__PURE__ */ (() =>
  PrivacyNoticeSchema.omit({
    version: true,
    published_at: true,
  }))();

export const ChartTypeSchema = /* @__PURE__ */ (() =>
  z.enum(['table', 'bar', 'line', 'area', 'donut', 'kpi']))();

export const WidgetLayoutSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    col: z.int().min(1).max(12),
    row: z.int().min(1).max(100),
    w: z.int().min(2).max(12),
    h: z.int().min(1).max(8),
  }))();

export const ReportSourceSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    dataset_id: z.string().max(94),
    query: DatasetQuerySchema,
    title: z.string().max(120).optional(),
    chart: ChartTypeSchema.optional(),
    layout: WidgetLayoutSchema.optional(),
    column_widths: z.record(z.string(), z.int().min(60).max(900)).optional(),
    has_previous_period: z.boolean().optional(),
  }))();

export const DashboardFilterSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    field: z.string().max(63).regex(new RegExp('^[a-z][a-z0-9_]*$')),
    values: z.array(z.string().min(1).max(200)).min(1).max(20),
  }))();

export const ReportDefinitionSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    chart: ChartTypeSchema,
    range_days: z.int().min(0).max(366).optional(),
    sources: z.array(ReportSourceSchema).min(1).max(12),
  }))();

export const ReportCreateSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120),
    description: z.string().max(500).optional(),
    is_shared: z.boolean().optional(),
    definition: ReportDefinitionSchema,
  }))();

export const ReportSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: IdSchema,
    name: z.string(),
    description: z.string(),
    owner_user_id: z.uuid().nullable(),
    is_shared: z.boolean(),
    is_builtin: z.boolean(),
    is_mine: z.boolean(),
    definition: ReportDefinitionSchema,
    version: z.int(),
    created_at: TimestampSchema,
    updated_at: TimestampSchema,
  }))();

/** Report phía request (bỏ trường readOnly). */
export const ReportInputSchema = /* @__PURE__ */ (() =>
  ReportSchema.omit({
    id: true,
    owner_user_id: true,
    is_builtin: true,
    is_mine: true,
    version: true,
    created_at: true,
    updated_at: true,
  }))();

export const ReportSourcePreviousResultSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    start_at: z.iso.datetime({ offset: true }),
    end_at: z.iso.datetime({ offset: true }),
    columns: z.array(DatasetColumnSchema),
    rows: z.array(z.array(z.union([z.string(), z.number(), z.boolean()]).nullable())),
    is_truncated: z.boolean(),
  }))();

export const ReportSourceErrorSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    code: z.enum(['permission_denied', 'not_found', 'validation_failed', 'unavailable']),
    required_permission: z.string().optional(),
    detail: z.string().optional(),
  }))();

export const ReportSourceResultSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    dataset_id: z.string(),
    title: I18nSchema.optional(),
    columns: z.array(DatasetColumnSchema).optional(),
    rows: z.array(z.array(z.union([z.string(), z.number(), z.boolean()]).nullable())).optional(),
    is_truncated: z.boolean().optional(),
    start_at: z.iso.datetime({ offset: true }).optional(),
    end_at: z.iso.datetime({ offset: true }).optional(),
    previous: ReportSourcePreviousResultSchema.optional(),
    ignored_filters: z.array(z.string()).optional(),
    error: ReportSourceErrorSchema.optional(),
  }))();

export const ReportRunSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    report_id: IdSchema.optional(),
    chart: ChartTypeSchema,
    sources: z.array(ReportSourceResultSchema),
  }))();

/** Body của POST /auth/sessions. */
export const CreateSessionBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    email: z.email().max(255),
    password: z.string().min(1).max(256),
  }))();

/** Body của POST /auth/sessions/current:verifyMfa. */
export const VerifySessionMfaBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    code: z.string().min(6).max(12).optional(),
    recovery_code: z.string().max(64).optional(),
    webauthn_assertion: z.record(z.string(), z.unknown()).optional(),
  }))();

/** Body của POST /auth/sessions/current:confirmMfa. */
export const ConfirmSessionMfaBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    code: z.string().min(6).max(12),
  }))();

/** Body của POST /auth/sessions/current:reauthenticate. */
export const ReauthenticateSessionBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    code: z.string().max(12).optional(),
    recovery_code: z.string().max(64).optional(),
    password: z.string().max(1024).optional(),
    webauthn_assertion: z.record(z.string(), z.unknown()).optional(),
  }))();

/** Body của POST /auth/sessions/current:confirmLink. */
export const ConfirmSsoLinkBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    password: z.string().min(1),
    code: z.string().max(12).optional(),
  }))();

/** Body của POST /auth/password-reset-requests. */
export const RequestPasswordResetBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    email: z.email().max(255),
  }))();

/** Body của POST /auth/password-resets. */
export const ResetPasswordBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    token: z.string().min(16).max(256),
    new_password: z.string().min(12).max(256),
  }))();

/** Body của POST /auth/invitation-acceptances. */
export const AcceptInvitationBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    token: z.string().min(16).max(256),
    password: z.string().min(12).max(256),
    name: z.string().min(1).max(120).optional(),
  }))();

/** Body của POST /auth/email-change-confirmations. */
export const ConfirmEmailChangeBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    token: z.string().min(16).max(256),
  }))();

/** Body của PATCH /me. */
export const UpdateMeBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120).optional(),
    locale: z.enum(['vi', 'en']).optional(),
  }))();

/** Body của POST /me/email-changes. */
export const RequestEmailChangeBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    new_email: z.email().max(255),
  }))();

/** Body của PUT /me/password. */
export const ChangeMyPasswordBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    current_password: z.string().min(1),
    new_password: z.string().min(12).max(256),
  }))();

/** Body của POST /me/mfa-factors. */
export const CreateMyMfaFactorBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    type: z.enum(['totp', 'webauthn']),
    label: z.string().min(1).max(100),
  }))();

/** Body của POST /me/mfa-factors/{factor_id}:confirm. */
export const ConfirmMyMfaFactorBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    code: z.string().min(6).max(12).optional(),
    attestation: z.record(z.string(), z.unknown()).optional(),
  }))();

/** Body của POST /me/api-tokens. */
export const CreateMyApiTokenBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120),
    permissions: z.array(z.string()).min(1).max(200),
    scope: z.string().optional(),
    expires_at: TimestampSchema,
  }))();

/** Body của POST /me/saved-filters. */
export const CreateMySavedFilterBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(100),
    target: z.string().max(100),
    query: z.string().max(2000),
    is_shared: z.boolean().optional(),
  }))();

/** Body của PATCH /me/saved-filters/{saved_filter_id}. */
export const UpdateMySavedFilterBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(100).optional(),
    query: z.string().max(2000).optional(),
    is_shared: z.boolean().optional(),
  }))();

/** Body của POST /me/notifications:markRead. */
export const MarkMyNotificationsReadBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    ids: z.array(IdSchema).max(200).optional(),
    all: z.boolean().optional(),
  }))();

/** Body của PATCH /me/notification-preferences. */
export const PatchMyNotificationPreferencesBodySchema = /* @__PURE__ */ (() =>
  z.object({
    preferences: z.array(NotificationPreferenceSchema).max(200),
  }))();

/** Body của POST /me/privacy-notice:acknowledge. */
export const AcknowledgePrivacyNoticeBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int().min(1),
  }))();

/** Body của POST /users:batchInvite. */
export const BatchInviteUsersBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: z.array(UserInviteRequestSchema).min(1).max(200),
  }))();

/** Body của POST /users:batchDisable. */
export const BatchDisableUsersBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: BatchItemsSchema,
    reason: z.string().min(1).max(500),
  }))();

/** Body của POST /users:batchEnable. */
export const BatchEnableUsersBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: BatchItemsSchema,
  }))();

/** Body của POST /users:batchResendInvitation. */
export const BatchResendUserInvitationsBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: BatchItemsSchema,
  }))();

/** Body của PATCH /users/{user_id}. */
export const UpdateUserBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120).optional(),
    locale: z.enum(['vi', 'en']).optional(),
    disable_at: TimestampSchema.nullable().optional(),
  }))();

/** Body của POST /users/{user_id}:lock. */
export const LockUserBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    reason: z.string().min(1).max(500),
  }))();

/** Body của POST /users/{user_id}:disable. */
export const DisableUserBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    reason: z.string().min(1).max(500),
    transfer_to_user_id: IdSchema.optional(),
  }))();

/** Body của POST /users/{user_id}:resetMfa. */
export const ResetUserMfaBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    reason: z.string().min(1).max(500),
  }))();

/** Body của POST /users/{user_id}:anonymize. */
export const AnonymizeUserBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    reason: z.string().min(1).max(500),
  }))();

/** Body của POST /groups. */
export const CreateGroupBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120),
    description: z.string().max(500).optional(),
  }))();

/** Body của PATCH /groups/{group_id}. */
export const UpdateGroupBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120).optional(),
    description: z.string().max(500).nullable().optional(),
  }))();

/** Body của POST /groups/{group_id}/members. */
export const AddGroupMemberBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    user_id: IdSchema,
    expires_at: TimestampSchema.optional(),
  }))();

/** Body của POST /groups/{group_id}/members:batchAdd. */
export const BatchAddGroupMembersBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    ids: BatchIdsSchema,
    expires_at: TimestampSchema.optional(),
  }))();

/** Body của POST /groups/{group_id}/members:batchRemove. */
export const BatchRemoveGroupMembersBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    ids: BatchIdsSchema,
  }))();

/** Body của PATCH /groups/{group_id}/members/{user_id}. */
export const UpdateGroupMemberBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    expires_at: TimestampSchema.nullable().optional(),
  }))();

/** Body của POST /service-accounts. */
export const CreateServiceAccountBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120),
    description: z.string().max(500).optional(),
    owner_user_id: IdSchema,
  }))();

/** Body của PATCH /service-accounts/{service_account_id}. */
export const UpdateServiceAccountBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120).optional(),
    description: z.string().max(500).nullable().optional(),
    owner_user_id: IdSchema.optional(),
  }))();

/** Body của POST /service-accounts/{service_account_id}:disable. */
export const DisableServiceAccountBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    reason: z.string().min(1).max(500),
  }))();

/** Body của POST /service-accounts/{service_account_id}/tokens. */
export const CreateServiceAccountTokenBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120),
    permissions: z.array(z.string()).max(200).optional(),
    expires_at: TimestampSchema,
  }))();

/** Body của POST /roles. */
export const CreateRoleBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120),
    description: z.string().max(500).optional(),
    permissions: z.array(z.string()).min(1).max(200),
  }))();

/** Body của PATCH /roles/{role_id}. */
export const UpdateRoleBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120).optional(),
    description: z.string().max(500).nullable().optional(),
    permissions: z.array(z.string()).max(200).optional(),
  }))();

/** Body của POST /role-bindings. */
export const CreateRoleBindingBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    subject_type: z.enum(['user', 'group', 'service_account']),
    subject_id: IdSchema,
    role_id: IdSchema,
    scope: ScopeInputSchema.optional(),
    expires_at: TimestampSchema.optional(),
  }))();

/** Body của POST /role-bindings:batchDelete. */
export const BatchDeleteRoleBindingsBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: BatchItemsSchema,
  }))();

/** Body của PATCH /role-bindings/{role_binding_id}. */
export const UpdateRoleBindingBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    expires_at: TimestampSchema.nullable().optional(),
  }))();

/** Body của POST /imports/{import_id}:commit. */
export const CommitImportBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    skip_errors: z.boolean().optional(),
  }))();

/** Body của POST /exports. */
export const CreateExportBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    kind: z.string(),
    format: z.enum(['csv', 'json']),
    filter: z.record(z.string(), z.unknown()).optional(),
  }))();

/** Body của POST /jobs:batchCancel. */
export const BatchCancelJobsBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: BatchItemsSchema,
  }))();

/** Body của POST /jobs:batchRetry. */
export const BatchRetryJobsBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: BatchItemsSchema,
  }))();

/** Body của POST /plugins/{plugin_id}:approveCapabilities. */
export const ApprovePluginCapabilitiesBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    capabilities_hash: z.string().regex(new RegExp('^sha256(v2)?:[0-9a-f]{64}$')),
  }))();

/** Body của POST /integration-policies/{integration_id}:approve. */
export const ApproveIntegrationPolicyBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    policy_hash: z.string().regex(new RegExp('^sha256:[0-9a-f]{64}$')),
  }))();

/** Body của PATCH /plugins/{plugin_id}/settings. */
export const UpdatePluginSettingsBodySchema = /* @__PURE__ */ (() =>
  z.record(z.string(), z.unknown()))();

/** Body của POST /settings:testEmail. */
export const SendTestEmailBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    to: z.email(),
  }))();

/** Body của POST /sso-group-mappings. */
export const CreateSsoGroupMappingBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    provider_id: z.string(),
    idp_group: z.string().min(1).max(255),
    group_id: IdSchema,
  }))();

/** Body của POST /scim-tokens. */
export const CreateScimTokenBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120),
    expires_at: TimestampSchema,
  }))();

/** Body của PUT /privacy-notice. */
export const PublishPrivacyNoticeBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    content: z.string().min(1).max(50000),
  }))();

/** Body của POST /client-errors. */
export const ReportClientErrorBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    message: z.string().max(2000),
    stack: z.string().max(10000).optional(),
    url_path: z.string().max(1024),
    app_version: z.string().max(64),
  }))();

/** Body của POST /reports:preview. */
export const PreviewReportBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    definition: ReportDefinitionSchema,
    filters: z.array(DashboardFilterSchema).max(10).optional(),
  }))();

/** Body của PATCH /reports/{report_id}. */
export const UpdateReportBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120).optional(),
    description: z.string().max(500).optional(),
    is_shared: z.boolean().optional(),
    definition: ReportDefinitionSchema.optional(),
  }))();
