import '@testing-library/jest-dom/vitest';
import { describe, expect, it } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { axe } from 'vitest-axe';
import { renderModule } from '@hieunyit/webkit-testkit';
import inventory from '@webkit-plugin/inventory';

HTMLCanvasElement.prototype.getContext = (() => null) as never; // axe dò ligature icon qua canvas

// jsdom không tính được tương phản/layout: color-contrast kiểm trong e2e Playwright (trình duyệt thật).
const AXE_OPTS = { rules: { 'color-contrast': { enabled: false }, region: { enabled: false } } };

const users = {
  items: [
    { id: 'usr_1', name: 'Nguyễn Minh Anh', email: 'minh.anh@fci.vn', status: 'active', created_at: '2026-01-01T00:00:00Z', version: 1 },
    { id: 'usr_2', name: 'Trần Quốc Bảo', email: 'bao.tran@fci.vn', status: 'locked', created_at: '2026-01-01T00:00:00Z', version: 1 },
  ],
};
const ALL = ['user:manage', 'role:manage', 'audit:read', 'system:manage', 'resource:read', 'resource:write'];

async function expectNoViolations(container: HTMLElement) {
  const r = await axe(container, AXE_OPTS);
  const msg = r.violations.map((v) => `${v.id}: ${v.help} (${v.nodes.map((n) => n.target.join(' ')).join('; ')})`);
  expect(msg).toEqual([]);
}

describe('UI-10 axe: trang chuẩn không có vi phạm', () => {
  const pages: Array<[string, string, string[], string | RegExp]> = [
    ['home', '/', [], 'Test User'],
    ['admin users list', '/admin/iam', ALL, 'minh.anh@fci.vn'],
    ['admin security (audit)', '/admin/security', ALL, /audit|Nhật ký|Kiểm toán/i],
    ['admin security SSO chưa cấu hình', '/admin/security?tab=sso', ALL, /Chưa cấu hình nhà cung cấp SSO|No SSO providers are configured/i],
    ['admin security SSO + ánh xạ', '/admin/security?tab=sso', [...ALL, 'group:manage'], /Ánh xạ nhóm IdP|IdP group mappings/i],
    ['admin security SCIM', '/admin/security?tab=scim', ALL, /Tạo token SCIM|Create SCIM token/i],
    ['admin user detail', '/admin/iam?user=usr_2', ALL, /Bị khoá|Locked/i],
    ['session expired', '/session-expired', [], /./],
    ['admin rbac', '/admin/rbac', ALL, /Vai trò|Roles/i],
    ['admin rbac role detail', '/admin/rbac?role=r2', ALL, /Quyền \(2\)|Permissions \(2\)/],
    ['admin rbac permissions', '/admin/rbac?tab=permissions', ALL, /Mô tả user:manage/],
    ['admin audit detail', '/admin/security?event=e1', ALL, /10\.1\.2\.3/],
    ['settings profile', '/settings/profile', [], /Hồ sơ|Profile/i],
    ['module list page', '/resources', ALL, 'pg-main-01'],
    ['403 page', '/admin/iam', [], /./],
  ];
  for (const [name, path, perms, text] of pages) {
    it(name, async () => {
      const { container } = renderModule(inventory, {
        path,
        permissions: perms,
        api: {
          '/users': users,
          '/users/usr_2': users.items[1],
          '/roles/r2': { id: 'r2', name: 'Vận hành', permissions: ['user:manage', 'resource:read'], is_system: false },
          '/permissions': { items: [{ code: 'user:manage', module: 'core', is_global_only: false, description: { vi: 'Mô tả user:manage', en: 'x' } }, { code: 'resource:read', module: 'inventory', is_global_only: true, description: { vi: 'đọc', en: 'read' } }] },
          '/audit-events/e1': { id: 'e1', occurred_at: '2026-02-01T10:00:00Z', actor: { type: 'user', id: 'u1', name: 'Alice' }, action: 'user.updated', module: 'core', result: 'success', request_id: 'req-1', ip: '10.1.2.3', user_agent: 'UA', changes: [{ field: 'name', before: 'A', after: 'B' }, { field: 'pw', before: '***', after: '***' }] },
          '/resources': { items: [{ id: 'r1', name: 'pg-main-01', kind: 'server', status: 'active', labels: { env: 'prod' } }] },
        },
      });
      if (name === 'session expired') await screen.findByTestId('wk-page-session-expired');
      else if (name === '403 page') await screen.findByTestId('wk-page-403');
      else await waitFor(() => expect(container.textContent).toMatch(text instanceof RegExp ? text : new RegExp(text)), { timeout: 4000 });
      await expectNoViolations(container);
    });
  }
});
