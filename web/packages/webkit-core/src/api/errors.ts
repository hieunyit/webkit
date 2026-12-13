import type { ApiProblem, ErrorCode } from './types';

export const ERROR_CODES = {
  INVALID_REQUEST: 'invalid_request',
  UNAUTHENTICATED: 'unauthenticated',
  MFA_REQUIRED: 'mfa_required',
  SESSION_EXPIRED: 'session_expired',
  INVALID_CREDENTIALS: 'invalid_credentials',
  ACCOUNT_LOCKED: 'account_locked',
  CSRF_FAILED: 'csrf_failed',
  PERMISSION_DENIED: 'permission_denied',
  REAUTH_REQUIRED: 'reauthentication_required',
  PRIVACY_NOTICE_REQUIRED: 'privacy_notice_required',
  LOCAL_LOGIN_DISABLED: 'local_login_disabled',
  NOT_FOUND: 'not_found',
  METHOD_NOT_ALLOWED: 'method_not_allowed',
  ALREADY_EXISTS: 'already_exists',
  INVALID_STATE_TRANSITION: 'invalid_state_transition',
  IN_USE: 'in_use',
  IMMUTABLE: 'immutable',
  LAST_SUPER_ADMIN: 'last_super_admin',
  SELF_ACTION_FORBIDDEN: 'self_action_forbidden',
  IDEMPOTENCY_IN_PROGRESS: 'idempotency_key_in_progress',
  NOT_READY: 'not_ready',
  IDP_MANAGED: 'idp_managed',
  ETAG_MISMATCH: 'etag_mismatch',
  PAYLOAD_TOO_LARGE: 'payload_too_large',
  UNSUPPORTED_MEDIA_TYPE: 'unsupported_media_type',
  VALIDATION_FAILED: 'validation_failed',
  IDEMPOTENCY_REUSED: 'idempotency_key_reused',
  IF_MATCH_REQUIRED: 'if_match_required',
  RATE_LIMITED: 'rate_limited',
  INTERNAL: 'internal',
  UNAVAILABLE: 'unavailable',
  BATCH_TOO_LARGE: 'batch_too_large',
  BATCH_FAILED: 'batch_failed',
  PLUGIN_DISABLED: 'plugin_disabled',
  PLUGIN_UNAVAILABLE: 'plugin_unavailable',
  // Mã chỉ có ở trang quản trị plugin (dependency_disabled, capability_*...) có chuỗi trong bundle i18n nạp lười
  // `plugins` của webkit-app, nên không nằm ở đây: mọi mã trong bảng này phải có chuỗi ở bundle core.
  STORAGE_QUOTA_EXCEEDED: 'storage_quota_exceeded',
  FILE_TYPE_NOT_ALLOWED: 'file_type_not_allowed',
  FILE_INFECTED: 'file_infected',
  NETWORK_ERROR: 'network_error',
} as const satisfies Record<string, ErrorCode | 'network_error'>; // mã phải thuộc enum ErrorCode của spec

export const SSO_ERROR_CODES = [
  'sso_state_mismatch',
  'sso_invalid_token',
  'sso_email_not_verified',
  'sso_not_provisioned',
  'sso_domain_not_allowed',
  'sso_mfa_not_satisfied',
  'sso_link_failed',
  'sso_idp_error',
] as const;

export type SsoErrorCode = (typeof SSO_ERROR_CODES)[number];

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly problem: ApiProblem;
  readonly requestId?: string;
  readonly retryAfterSeconds?: number;
  readonly etag?: string;
  readonly isNetworkError: boolean;

  constructor(options: {
    status: number;
    problem: ApiProblem;
    requestId?: string;
    retryAfterSeconds?: number;
    etag?: string;
    isNetworkError?: boolean;
  }) {
    super(options.problem.detail || options.problem.title || options.problem.code);
    this.name = 'ApiError';
    this.status = options.status;
    this.code = options.problem.code;
    this.problem = options.problem;
    this.requestId = options.requestId ?? options.problem.request_id;
    this.retryAfterSeconds = options.retryAfterSeconds;
    this.etag = options.etag;
    this.isNetworkError = Boolean(options.isNetworkError);
  }
}

export function isApiError(value: unknown): value is ApiError {
  return value instanceof ApiError;
}

export function parseRetryAfter(header: string | null): number | undefined {
  if (!header) return undefined;
  const trimmed = header.trim();
  if (/^\d+$/.test(trimmed)) {
    return Number.parseInt(trimmed, 10);
  }
  const timestamp = Date.parse(trimmed);
  if (!Number.isNaN(timestamp)) {
    return Math.max(0, Math.ceil((timestamp - Date.now()) / 1000));
  }
  return undefined;
}
