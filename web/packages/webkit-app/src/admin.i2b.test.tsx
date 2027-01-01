import React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from './index';

type Call = { method: string; path: string; search: string; body: any; headers: Record<string, string> };
type Handler = (c: Call) => Response;

const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  });

const perm = (code: string, module: string, g = false) => ({ code, module, is_global_only: g, description: { vi: `Mô tả ${code}`, en: code } });
const PERMS = [perm('user:manage', 'core'), perm('system:manage', 'core', true), perm('resource:read', 'inventory'), perm('resource:write', 'inventory')];
const custom = { id: 'r2', name: 'Vận hành', description: 'ops', permissions: ['user:manage', 'resource:read'], is_system: false };
const system = { id: 'r1', code: 'super_admin', name: 'Super admin', description: 'Toàn quyền hệ thống', permissions: ['system:manage'], is_system: true };
const binding = { id: 'b1', subject_type: 'user', subject_id: 'u9', role_id: 'r2', created_at: '2026-01-01T00:00:00Z' };
const event = {
  id: 'e1', occurred_at: '2026-02-01T10:00:00Z', actor: { type: 'user', id: 'u1', name: 'Alice' }, action: 'user.updated', module: 'core',
  target: { type: 'user', id: 'u2', name: 'Bob' }, result: 'success', request_id: 'req-123', ip: '10.1.2.3', user_agent: 'UA',
  changes: [{ field: 'name', before: 'A', after: 'B' }, { field: 'password', before: '***', after: '***' }, { field: 'locale', before: 'vi', after: 'vi' }],
};

function setup(entry: string, extra: Record<string, Handler> = {}, permissions = ['role:manage', 'member:manage', 'audit:read']) {
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const call: Call = {
      method, path, search: url.search,
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
      headers: (init?.headers ?? {}) as Record<string, string>,
    };
    calls.push(call);
    const h = extra[`${method} ${path}`];
    if (h) return h(call);
    if (method === 'GET' && path === '/permissions') return json({ items: PERMS });
    if (method === 'GET' && path === '/roles') return json({ items: [system, custom] });
    if (method === 'GET' && path === '/roles/r2') return json(custom, 200, { ETag: '"v4"' });
    if (method === 'GET' && path === '/roles/r1') return json(system, 200, { ETag: '"v1"' });
    if (method === 'GET' && path === '/role-bindings') return json({ items: [binding] });
    if (method === 'GET' && path === '/audit-actions') return json({ items: [{ code: 'user.updated', label: { vi: 'Cập nhật người dùng', en: 'User updated' }, module: 'core' }] });
    if (method === 'GET' && path === '/audit-events') return json({ items: [event] });
    if (method === 'GET' && path === '/audit-events/e1') return json(event);
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (method === 'GET') return json({ items: [] });
    return new Response(null, { status: 204 });
  };
  const history = createMemoryHistory({ initialEntries: [entry] });
  const { App, i18n } = createApp({
    modules: [],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history,
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      permissions,
    },
  });
  render(<App />);
  return { calls, i18n, history };
}

describe('I2b: RBAC', () => {
  it('role hệ thống dịch mô tả sang tiếng Anh khi chọn en', async () => {
    const { i18n } = setup('/admin/rbac');
    expect(await screen.findByText('Toàn quyền hệ thống')).toBeInTheDocument();
    await i18n.changeLanguage('en');
    expect(await screen.findByText('Full system access')).toBeInTheDocument();
    expect(screen.queryByText('Toàn quyền hệ thống')).toBeNull();
  });

  it('cột Quyền: super_admin hiện "Toàn quyền", role thường hiện số quyền', async () => {
    setup('/admin/rbac');
    const superRow = (await screen.findByText('Toàn quyền hệ thống')).closest('tr')!;
    expect(within(superRow).getByText('Toàn quyền')).toBeInTheDocument();
    expect(within(superRow).queryByText('1')).toBeNull();
    const customRow = screen.getAllByText('Vận hành')[0]!.closest('tr')!;
    expect(within(customRow).getByText('2')).toBeInTheDocument();
  });

  it('role hệ thống: chỉ xem, nút sửa/xoá bị khoá', async () => {
    setup('/admin/rbac?role=r1');
    expect(await screen.findByRole('heading', { name: 'Super admin' })).toBeInTheDocument();
    expect(await screen.findByText('system:manage')).toBeInTheDocument();
    expect(screen.getByText('Chỉ toàn hệ thống')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Sửa vai trò/ })).toBeDisabled();
    expect(screen.getByRole('button', { name: /Xoá vai trò/ })).toBeDisabled();
  });

  it('sửa role: xem trước dry_run rồi PATCH kèm If-Match', async () => {
    const dry = { dry_run: true, role: custom, affected_bindings_count: 3, affected_users_count: 7, added_permissions: ['resource:write'], removed_permissions: [] };
    const { calls } = setup('/admin/rbac?role=r2', {
      'PATCH /roles/r2': (c) => (c.search.includes('dry_run=true') ? json(dry) : json({ ...custom, name: 'Vận hành 2' }, 200, { ETag: '"v5"' })),
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Sửa vai trò/ }));
    const dlg = await screen.findByRole('dialog');
    await user.click(await within(dlg).findByRole('checkbox', { name: 'resource:write' }));
    await user.click(within(dlg).getByRole('button', { name: /Xem trước ảnh hưởng/ }));
    expect(await within(dlg).findByText(/7 người dùng bị ảnh hưởng/)).toBeInTheDocument();
    expect(within(dlg).getByText('+ resource:write')).toBeInTheDocument();
    await user.click(within(dlg).getByRole('button', { name: /Lưu thay đổi/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && !c.search.includes('dry_run'))).toBe(true));
    const real = calls.find((c) => c.method === 'PATCH' && !c.search.includes('dry_run'))!;
    expect(real.headers['If-Match']).toBe('"v4"');
    expect(real.body.permissions).toEqual(expect.arrayContaining(['user:manage', 'resource:read', 'resource:write']));
  });

  it('xoá role đang dùng: hiện lỗi rõ ràng', async () => {
    const { calls } = setup('/admin/rbac?role=r2', {
      'DELETE /roles/r2': () => json({ type: 'about:blank', title: 'Conflict', status: 409, code: 'conflict', detail: 'còn 2 binding', request_id: 'r' }, 409),
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Xoá vai trò/ }));
    const dlg = await screen.findByRole('dialog');
    await user.click(within(dlg).getByRole('button', { name: /Xoá vai trò/ }));
    expect(await within(dlg).findByText(/đang được sử dụng/)).toBeInTheDocument();
    expect(calls.find((c) => c.method === 'DELETE')!.headers['If-Match']).toBe('"v4"');
  });

  it('bộ chọn quyền: nhóm theo module, tìm kiếm, global-only; tạo role gửi quyền đã chọn', async () => {
    const { calls } = setup('/admin/rbac');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Tạo vai trò/ }));
    const dlg = await screen.findByRole('dialog');
    await within(dlg).findByRole('checkbox', { name: 'resource:read' });
    expect(within(dlg).getByText('inventory')).toBeInTheDocument();
    expect(within(dlg).getByText('Chỉ toàn hệ thống')).toBeInTheDocument();
    await user.type(within(dlg).getByRole('searchbox'), 'write');
    expect(within(dlg).queryByRole('checkbox', { name: 'resource:read' })).toBeNull();
    await user.click(within(dlg).getByRole('checkbox', { name: 'resource:write' }));
    await user.type(within(dlg).getByRole('textbox', { name: /Tên/ }), 'Mới');
    await user.click(within(dlg).getByRole('button', { name: /^Tạo mới$/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.path === '/roles')).toBe(true));
    expect(calls.find((c) => c.method === 'POST')!.body).toMatchObject({ name: 'Mới', permissions: ['resource:write'] });
  });

  it('danh mục quyền chỉ xem', async () => {
    setup('/admin/rbac?tab=permissions');
    expect(await screen.findByText('Mô tả resource:write')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Tạo/ })).toBeNull();
  });

  it('lịch sử role', async () => {
    setup('/admin/rbac?role=r2', { 'GET /roles/r2/history': () => json({ items: [event] }) });
    // O3: RoleDetail dùng DetailPage — lịch sử là một tab.
    await userEvent.setup().click(await screen.findByRole('tab', { name: /Lịch sử/ }));
    expect(await screen.findByText('Lịch sử thay đổi')).toBeInTheDocument();
    expect(await screen.findByRole('link', { name: 'user.updated' })).toBeInTheDocument();
  });

  it('role binding: lọc theo URL, sửa hạn và thu hồi có If-Match', async () => {
    const { calls } = setup('/admin/rbac?tab=bindings&bsubject=user&brole=r2');
    const user = userEvent.setup();
    await screen.findByText('u9');
    const list = calls.find((c) => c.path === '/role-bindings')!;
    expect(list.search).toContain('subject_type=user');
    expect(list.search).toContain('role_id=r2');
    await user.click(screen.getByRole('button', { name: /Sửa hạn/ }));
    let dlg = await screen.findByRole('dialog');
    await user.type(within(dlg).getByLabelText(/Hết hạn lúc/), '2030-01-01T10:00');
    await user.click(within(dlg).getByRole('button', { name: /^Lưu$/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.path === '/role-bindings/b1')).toBe(true));
    const patch = calls.find((c) => c.method === 'PATCH')!;
    expect(patch.headers['If-Match']).toBeTruthy();
    expect(patch.body.expires_at).toMatch(/^2030-01-01/);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: /Thu hồi/ }));
    dlg = await screen.findByRole('dialog');
    await user.click(within(dlg).getByRole('button', { name: /Thu hồi/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.path === '/role-bindings/b1')).toBe(true));
    expect(calls.find((c) => c.method === 'DELETE')!.headers['If-Match']).toBeTruthy();
  });
});

describe('I2b: Audit', () => {
  it('lọc action bằng dropdown từ /audit-actions, lưu trên URL, truyền lên API', async () => {
    const { calls } = setup('/admin/security?action=user.updated');
    // O3: một mẫu lọc — bộ lọc đã áp dụng hiện chip (nhãn từ /audit-actions), không còn dropdown song song.
    await waitFor(() => expect(screen.getByTestId('wk-filter-chip-action')).toHaveTextContent(/Cập nhật người dùng/));
    await waitFor(() => expect(calls.some((c) => c.path === '/audit-events' && c.search.includes('action=user.updated'))).toBe(true));
    expect(screen.queryByRole('combobox', { name: 'Hành động' })).toBeNull();
  });

  it('danh sách có link sang chi tiết; chi tiết hiện diff, che giá trị nhạy cảm', async () => {
    const { history } = setup('/admin/security?page_token=cursor-two');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('link', { name: /user\.updated/ }));
    expect(await screen.findByText('10.1.2.3')).toBeInTheDocument();
    expect(screen.getByText('req-123')).toBeInTheDocument();
    expect(screen.getByText(/Bob/)).toBeInTheDocument();
    const rows = screen.getAllByRole('row');
    const pw = rows.find((r) => within(r).queryByText('password'))!;
    expect(within(pw).getAllByText('••••')).toHaveLength(2);
    const name = rows.find((r) => within(r).queryByText('name'))!;
    expect(name).toHaveAttribute('data-changed', 'true');
    const locale = rows.find((r) => within(r).queryByText('locale'))!;
    expect(locale).toHaveAttribute('data-changed', 'false');
    await user.click(screen.getByRole('button', { name: /Quay lại nhật ký/ }));
    expect(await screen.findByRole('combobox', { name: 'Hành động' })).toBeInTheDocument();
    expect(new URLSearchParams(history.location.search).get('page_token')).toBe('cursor-two');
  });

  it('sự kiện không tồn tại: báo không tìm thấy', async () => {
    setup('/admin/security?event=zz', {
      'GET /audit-events/zz': () => json({ type: 'about:blank', title: 'Not found', status: 404, code: 'not_found', request_id: 'r' }, 404),
    });
    expect(await screen.findByText('Không tìm thấy sự kiện')).toBeInTheDocument();
  });
});
