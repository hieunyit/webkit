import { describe, expect, it } from 'vitest';
import vi from './i18n/vi.json';
import en from './i18n/en.json';
import {
  ApiError,
  ERROR_CODES,
  SSO_ERROR_CODES,
  canonicalErrorCode,
  createWebkitI18n,
  describeError,
  describeFieldError,
  errorText,
  normalizeBulkError,
  translateErrorCode,
} from './index';

// O1 (docs/internal/review-ext/O1-codes.md) + spec 6.2 + apierr registry (go/internal/platform/errors, auth component).
const PROBLEM_CODES = [
  ...Object.values(ERROR_CODES),
  'batch_too_large',
  'batch_failed',
  'weak_password',
  'breached_password',
  'invalid_token',
];
const FIELD_CODES = [
  'required', 'invalid_format', 'too_short', 'too_long', 'out_of_range', 'not_in_enum', 'unknown_field', 'read_only_field',
  'duplicate', 'not_found_reference', 'not_allowed_parent', 'not_allowed_type', 'invalid_token', 'weak_password',
  'breached_password', 'forbidden',
];

const apiErr = (status: number, problem: Record<string, unknown>) =>
  new ApiError({ status, problem: { type: 'about:blank', title: 'English title', status, request_id: 'req-1', ...problem } as never });

describe('O2: error display by code', () => {
  it('TestO_D_everyCodeHasViAndEnKey', () => {
    const bundles = { vi, en } as unknown as Record<string, { errors: Record<string, unknown>; validation: Record<string, unknown> }>;
    for (const [lang, b] of Object.entries(bundles)) {
      for (const c of PROBLEM_CODES) expect(typeof b.errors[c], `${lang} errors.${c}`).toBe('string');
      for (const c of FIELD_CODES) expect(typeof b.validation[c], `${lang} validation.${c}`).toBe('string');
      for (const c of SSO_ERROR_CODES) expect(typeof (b.errors.sso as Record<string, unknown>)[c], `${lang} errors.sso.${c}`).toBe('string');
      expect(typeof b.validation.invalid).toBe('string');
    }
  });

  it('TestO_D_localizedMessageNeverEnglishDetailInVi', async () => {
    const i18n = createWebkitI18n('vi');
    await i18n.changeLanguage('vi');
    const d = describeError(apiErr(409, { code: 'already_exists', detail: 'A user with this email already exists' }));
    expect(d.message).toBe('Đã tồn tại một mục trùng.');
    expect(d.detail).toBe('A user with this email already exists');
    expect(d.requestId).toBe('req-1');
    await i18n.changeLanguage('en');
    expect(errorText(apiErr(409, { code: 'already_exists' }))).toBe('A matching item already exists.');
  });

  it('TestO_D_unknownCodeFallsBackToStatusThenGeneric', async () => {
    const i18n = createWebkitI18n('vi');
    await i18n.changeLanguage('vi');
    expect(errorText(apiErr(404, { code: 'weird_code', detail: 'English' }))).toBe('Không tìm thấy.');
    expect(errorText(apiErr(418, { code: 'weird_code', detail: 'English' }))).toBe('Đã có lỗi xảy ra');
    expect(describeError(apiErr(418, { code: 'weird_code', detail: 'English' })).detail).toBe('English');
  });

  it('TestO_D_networkErrorLocalized', async () => {
    const i18n = createWebkitI18n('vi');
    await i18n.changeLanguage('vi');
    const net = new ApiError({
      status: 0,
      isNetworkError: true,
      problem: { type: 'about:blank', title: 'Network error', status: 0, code: 'network_error', detail: 'Failed to fetch' },
    });
    expect(errorText(net)).toBe('Không kết nối được tới máy chủ. Kiểm tra mạng rồi thử lại.');
  });

  it('TestO_D_requiredPermissionAndRequiredRole', async () => {
    const i18n = createWebkitI18n('vi');
    await i18n.changeLanguage('vi');
    expect(errorText(apiErr(403, { code: 'permission_denied', required_permission: 'user:manage' }))).toBe(
      'Bạn cần quyền user:manage để thực hiện thao tác này.',
    );
    expect(errorText(apiErr(403, { code: 'permission_denied', required_role: 'super_admin' }))).toBe('Thao tác này cần vai trò super admin.');
    expect(errorText(apiErr(409, { code: 'in_use', violating_count: 3 }))).toContain('3');
  });

  it('TestO_D_moduleCodeUsesModuleNamespace', async () => {
    const i18n = createWebkitI18n('vi');
    i18n.addResourceBundle('vi', 'inventory', { errors: { already_archived: 'Đã lưu trữ.' } });
    await i18n.changeLanguage('vi');
    expect(translateErrorCode('inventory.already_archived')).toBe('Đã lưu trữ.');
    expect(errorText(apiErr(409, { code: 'inventory.unknown' }))).toBe('Xung đột với dữ liệu hiện có.');
  });

  it('TestO_D_fieldErrorsByCode', async () => {
    const i18n = createWebkitI18n('vi');
    await i18n.changeLanguage('vi');
    expect(describeFieldError({ pointer: '/email', code: 'required', message: 'is required' })).toBe('Bắt buộc nhập.');
    expect(describeFieldError({ pointer: '/x', code: 'brand_new', message: 'English only' })).toBe('Giá trị không hợp lệ.');
  });

  it('TestO_D_preconditionFailedIsEtagMismatchAlias', () => {
    expect(canonicalErrorCode('precondition_failed')).toBe('etag_mismatch');
    const err = apiErr(422, { code: 'batch_failed', errors: [{ id: 'a', code: 'precondition_failed', message: 'stale' }] });
    expect(normalizeBulkError(['a'], err)[0]?.code).toBe('etag_mismatch');
  });
});
