import React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from './index';

// O3 (EXTERNAL-5 phần 2 A/B): HubPage cho 4 hub quản trị, breadcrumb "Quản trị" theo quyền, nút quay lại ở trang chi tiết.

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' },
  });

const user1 = { id: 'u2', email: 'bob@x.io', name: 'Bob', status: 'active', created_at: '2026-01-01T00:00:00Z', groups: [], auth_methods: [] };
const role = { id: 'r2', name: 'Vận hành', description: 'ops', permissions: ['user:manage'], is_system: false };
const event = {
  id: 'e1', occurred_at: '2026-02-01T10:00:00Z', actor: { type: 'user', id: 'u1', name: 'Alice' }, action: 'user.updated', module: 'core',
  result: 'success', changes: [],
};

function setup(entry: string, permissions: string[], extra: Record<string, () => Response> = {}) {
  const history = createMemoryHistory({ initialEntries: [entry] });
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const h = extra[`${method} ${path}`];
    if (h) return h();
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (path === '/users/u2') return json(user1);
    if (path === '/users') return json({ items: [user1], total_size: 1 });
    if (path === '/roles/r2') return json(role);
    if (path === '/roles') return json({ items: [role] });
    if (path === '/audit-events/e1') return json(event);
    if (path === '/audit-events') return json({ items: [event] });
    if (method === 'GET') return json({ items: [] });
    return new Response(null, { status: 204 });
  };
  const { App } = createApp({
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
  const utils = render(<App />);
  return { history, ...utils };
}

describe('O3 hub quản trị dùng HubPage', () => {
  it.each(['q=missing', 'q=missing&status=locked&group=g1&page_token=p2'])(
    'IAM: xoá tìm kiếm và bộ lọc khôi phục trạng thái trống thật (%s)',
    async (query) => {
      const { history } = setup('/admin/iam?' + query, ['user:manage'], {
        'GET /users': () => json({ items: [], total_size: 0 }),
      });
      const empty = await screen.findByTestId('wk-empty-state');
      expect(empty).toHaveTextContent('Không có kết quả phù hợp');
      expect(screen.getByRole('textbox', { name: 'Tên hoặc email' })).toHaveValue('missing');
      await userEvent.setup().click(within(empty).getByRole('button', { name: 'Xoá bộ lọc' }));
      expect(await screen.findByText('Chưa có người dùng')).toBeInTheDocument();
      expect(history.location.search).toBe('');
      expect(screen.getByRole('textbox', { name: 'Tên hoặc email' })).toHaveValue('');
    },
  );

  it('IAM: lỗi tìm kiếm có thể thử lại và không hiện trạng thái trống', async () => {
    let failed = true;
    setup('/admin/iam?q=bob', ['user:manage'], {
      'GET /users': () => failed ? json({ code: 'invalid_argument', message: 'Invalid query' }, 400) : json({ items: [user1] }),
    });
    const retry = await screen.findByRole('button', { name: 'Thử lại' });
    expect(screen.queryByTestId('wk-empty-state')).toBeNull();
    failed = false;
    await userEvent.setup().click(retry);
    expect(await screen.findByText('bob@x.io')).toBeInTheDocument();
  });

  it('IAM: chỉ có một nút tạo tài khoản dịch vụ khi danh sách trống', async () => {
    setup('/admin/iam?tab=service-accounts', ['member:manage']);
    expect(await screen.findByText('Chưa có tài khoản dịch vụ')).toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole('button', { name: 'Tạo tài khoản dịch vụ' }));
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });

  it('IAM: thao tác chính nằm ở header hub (không portal), đổi tab đổi thao tác', async () => {
    setup('/admin/iam', ['user:manage', 'group:manage', 'member:manage']);
    const actions = await screen.findByTestId('wk-hub-actions');
    expect(within(actions).getByRole('button', { name: /Mời người dùng/ })).toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole('tab', { name: /Nhóm/ }));
    expect(within(await screen.findByTestId('wk-hub-actions')).getByRole('button', { name: /Tạo nhóm/ })).toBeInTheDocument();
  });

  it('IAM: bấm "Mời người dùng" ở header mở hộp thoại của mục Người dùng', async () => {
    setup('/admin/iam', ['user:manage']);
    await userEvent.setup().click(within(await screen.findByTestId('wk-hub-actions')).getByRole('button', { name: /Mời người dùng/ }));
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });

  it('RBAC/Security/System: cùng mẫu header (h1 và thanh tab)', async () => {
    setup('/admin/system', ['system:manage']);
    expect(await screen.findByRole('heading', { level: 1, name: /Hệ thống/ })).toBeInTheDocument();
    const tablist = screen.getByRole('tablist');
    expect(within(tablist).getAllByRole('tab').length).toBeGreaterThan(1);
    // Token lâu không dùng (user:manage) đã chuyển sang hub IAM.
    expect(within(tablist).queryByRole('tab', { name: /Token lâu không dùng/ })).toBeNull();
  });

  it('Cài đặt cá nhân: dùng tab bên trên đồng bộ HubPage và chuyển route khi đổi tab', async () => {
    const { history } = setup('/settings/profile', []);
    expect(await screen.findByRole('heading', { level: 1, name: /Cài đặt cá nhân/ })).toBeInTheDocument();
    const tablist = screen.getByRole('tablist');
    expect(within(tablist).getAllByRole('tab').length).toBeGreaterThan(1);
    await userEvent.setup().click(within(tablist).getByRole('tab', { name: /Bảo mật/ }));
    await waitFor(() => expect(history.location.pathname).toBe('/settings/security'));
  });
});

describe('O3 breadcrumb và trang chi tiết', () => {
  it('"Quản trị" trỏ tới hub đầu tiên user được vào (không viết cứng /admin/iam)', async () => {
    const { history } = setup('/admin/security?event=e1', ['audit:read']);
    const nav = await screen.findByRole('navigation', { name: /Breadcrumb|Đường dẫn/i });
    await userEvent.setup().click(within(nav).getByRole('button', { name: 'Quản trị' }));
    await waitFor(() => expect(history.location.pathname).toBe('/admin/security'));
  });

  it('chi tiết user: có nút quay lại và tên trên breadcrumb sau khi tải xong', async () => {
    setup('/admin/iam?user=u2', ['user:manage']);
    expect(await screen.findByRole('heading', { level: 1, name: 'Bob' })).toBeInTheDocument();
    const nav = screen.getByRole('navigation', { name: /Breadcrumb|Đường dẫn/i });
    expect(within(nav).getByText('Bob')).toBeInTheDocument();
    // Nút quay lại (nhãn = tên danh sách) nằm ngay trên tiêu đề.
    const back = screen.getByRole('heading', { level: 1, name: 'Bob' }).closest('.space-y-4')!.querySelector('button')!;
    expect(back).toHaveTextContent('Người dùng');
    await userEvent.setup().click(back);
    expect(await screen.findByTestId('wk-hub-actions')).toBeInTheDocument();
  });

  it('RoleDetail: DetailPage với h1 = tên vai trò, tên lên breadcrumb, không còn h1 của hub', async () => {
    setup('/admin/rbac?role=r2', ['role:manage']);
    expect(await screen.findByRole('heading', { level: 1, name: 'Vận hành' })).toBeInTheDocument();
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    expect(within(screen.getByRole('navigation', { name: /Breadcrumb|Đường dẫn/i })).getByText('Vận hành')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Quay lại/ })).toBeInTheDocument();
  });

  it('AuditEventDetail: DetailPage với h1 = action, action lên breadcrumb', async () => {
    setup('/admin/security?event=e1', ['audit:read']);
    expect(await screen.findByRole('heading', { level: 1, name: 'user.updated' })).toBeInTheDocument();
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    expect(within(screen.getByRole('navigation', { name: /Breadcrumb|Đường dẫn/i })).getByText('user.updated')).toBeInTheDocument();
  });
});
