import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { createWebkitI18n } from '@hieunyit/webkit-core';
import { enumKey, enumLabel } from './lib/enumLabel';
import adminVi from './i18n/admin.vi.json';
import adminEn from './i18n/admin.en.json';

describe('O2 C4: i18n', () => {
  it('TestO_C4_mockupOverridesMergedIntoBundles', async () => {
    expect(fs.existsSync(path.join(__dirname, 'i18n', 'mockupOverrides.ts'))).toBe(false);
    const i18n = createWebkitI18n('vi');
    await i18n.changeLanguage('vi');
    // Từ ngữ của mockup giờ nằm thẳng trong bundle (không cần addResourceBundle lúc chạy).
    expect(i18n.t('app.selectedCount', { count: 3 })).toBe('3 đã chọn');
    expect(i18n.t('admin.iamTitle')).toBe('Người dùng và nhóm');
    expect(i18n.t('validation.required')).toBe('Bắt buộc nhập.');
  });

  it('TestO_C4_overviewKeyNotNavHome', async () => {
    const i18n = createWebkitI18n('en');
    await i18n.changeLanguage('en');
    expect(i18n.t('app.overview')).toBe('Overview');
    await i18n.changeLanguage('vi');
    expect(i18n.t('app.overview')).toBe('Tổng quan');
    for (const f of ['pages/admin/AdminIamPage.tsx', 'pages/admin/groups/GroupDetail.tsx', 'pages/admin/service-accounts/ServiceAccountDetail.tsx']) {
      expect(fs.readFileSync(path.join(__dirname, f), 'utf8')).not.toMatch(/id: 'overview',\s*label: t\('nav\.home'\)/);
    }
  });

  it('TestO_C4_enumLabels', async () => {
    const i18n = createWebkitI18n('vi');
    // O3: các enum chỉ dùng ở trang quản trị nằm trong bundle admin (nạp lười), như RequireBundle làm khi vào /admin.
    i18n.addResourceBundle('vi', 'core', adminVi, true, true);
    i18n.addResourceBundle('en', 'core', adminEn, true, true);
    await i18n.changeLanguage('vi');
    const t = i18n.t.bind(i18n) as unknown as (k: string, o?: Record<string, unknown>) => string;
    expect(enumLabel(t, 'jobStatus', 'running')).toBe('Đang chạy');
    expect(enumLabel(t, 'importStatus', 'validating')).toBe('Đang kiểm tra');
    expect(enumLabel(t, 'importMode', 'upsert')).toBe('Tạo mới hoặc cập nhật');
    expect(enumLabel(t, 'subjectType', 'service_account')).toBe('Tài khoản dịch vụ');
    expect(enumLabel(t, 'notificationType', 'core.job_finished')).toBe('Tác vụ nền hoàn tất');
    expect(enumKey('notificationType', 'core.job_finished')).toBe('enums.notificationType.core_job_finished');
    // Giá trị enum mới (spec: client chịu được) hiện nguyên văn.
    expect(enumLabel(t, 'jobStatus', 'paused')).toBe('paused');
    await i18n.changeLanguage('en');
    expect(enumLabel(t, 'subjectType', 'group')).toBe('Group');
  });

  it('TestO_C4_glossaryAppliedInViBundles', () => {
    const read = (p: string) => fs.readFileSync(path.join(__dirname, p), 'utf8');
    const vi = read('i18n/admin.vi.json') + read('../../webkit-core/src/i18n/vi.json');
    expect(vi).not.toMatch(/Role binding|role binding/);
    expect(vi).not.toMatch(/"[^"]*\bphân quyền\b[^"]*"/); // "Phân quyền" (viết hoa) chỉ là tên khu vực RBAC
    expect(vi).not.toMatch(/Loại đối tượng|ID đối tượng/);
  });
});
