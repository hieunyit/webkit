import React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from './index';

type Call = { method: string; path: string; body: unknown; headers: Record<string, string> };

const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  });

const lockedUser = { id: 'u2', email: 'bob@x.io', name: 'Bob', status: 'locked', locale: 'vi', created_at: '2026-01-01T00:00:00Z' };
const activeUser = { ...lockedUser, status: 'active' };

function setup(opts: { entry: string; permissions: string[]; user?: unknown; extra?: Record<string, (c: Call) => Response> }) {
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const call: Call = {
      method,
      path,
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
      headers: (init?.headers ?? {}) as Record<string, string>,
    };
    calls.push(call);
    const key = `${method} ${path}`;
    if (opts.extra?.[key]) return opts.extra[key]!(call);
    if (method === 'GET' && path === '/users/u2') return json(opts.user ?? activeUser, 200, { ETag: '"v3"' });
    if (method === 'GET' && path === '/users') return json({ items: [opts.user ?? activeUser], total_size: 1 });
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (method === 'GET' && path === '/me/saved-filters') return json({ items: [{ id: 'sf1', name: 'Đang bị khoá', target: 'admin.users', query: 'status=locked', is_shared: false, owner_user_id: 'u1' }] });
    if (method === 'GET' && path === '/groups') return json({ items: [{ id: 'g1', name: 'Vận hành', member_count: 3, created_at: '2026-01-01T00:00:00Z' }], total_size: 4 });
    if (method === 'GET') return json({ items: [] });
    return json({ ...(opts.user ?? activeUser) });
  };
  const { App } = createApp({
    modules: [],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: [opts.entry] }),
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      permissions: opts.permissions,
    },
  });
  render(<App />);
  return { calls };
}

describe('G2b: danh sách và chi tiết người dùng', () => {
  it('hiện đếm trên tab, cột MFA, Xuất CSV ở header và áp bộ lọc đã lưu thành chip', async () => {
    setup({ entry: '/admin/iam', permissions: ['user:manage'], user: { ...activeUser, is_mfa_enrolled: true } });
    const user = userEvent.setup();
    expect(await screen.findByRole('tab', { name: /Nhóm\s*4/ })).toBeInTheDocument();
    expect(await screen.findByText('Đã đăng ký')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Xuất CSV/ })).toBeInTheDocument();
    // Menu nạp lười: nút giữ chỗ bị disabled cho tới khi chunk sẵn sàng.
    await waitFor(() => expect(screen.getByRole('button', { name: /Bộ lọc đã lưu/ })).toBeEnabled());
    await user.click(screen.getByRole('button', { name: /Bộ lọc đã lưu/ }));
    await user.click(await screen.findByRole('menuitem', { name: 'Đang bị khoá' }));
    expect(await screen.findByRole('button', { name: /Bỏ lọc Trạng thái/ })).toBeInTheDocument();
  });

  it('lưu bộ lọc hiện tại: POST /me/saved-filters', async () => {
    const { calls } = setup({ entry: '/admin/iam?status=active', permissions: ['user:manage'] });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Lưu bộ lọc/ }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByRole('textbox'), 'Đang hoạt động');
    await user.click(within(dialog).getByRole('button', { name: /^Lưu$/ }));
    await waitFor(() => expect(calls.find((c) => c.method === 'POST' && c.path === '/me/saved-filters')?.body).toEqual({ name: 'Đang hoạt động', target: 'admin.users', query: 'status=active', is_shared: false }));
  });

  it('chi tiết người dùng bị khoá có banner cảnh báo', async () => {
    setup({ entry: '/admin/iam?user=u2', permissions: ['user:manage'], user: lockedUser });
    expect(await screen.findByTestId('wk-locked-banner')).toHaveTextContent(/đang bị khoá/);
  });

  it('chi tiết: thẻ Đang sở hữu, tab Quyền hiệu lực và Phiên (thu hồi tất cả)', async () => {
    const { calls } = setup({
      entry: '/admin/iam?user=u2',
      permissions: ['user:manage'],
      extra: {
        'GET /users/u2/ownerships': () => json({ items: [{ kind: 'service_account', module: 'core', ref: { id: 'sa1', name: 'ci-bot' } }] }),
        'GET /users/u2/effective-permissions': () => json({ items: [{ role: { id: 'r1', name: 'Quản trị viên', is_system: true }, permissions: [], via: { type: 'group', binding_id: 'b1', group_id: 'g1', group_name: 'Vận hành' } }] }),
        'GET /users/u2/sessions': () => json({ items: [{ id: 'sess1', user_agent: 'Firefox', ip: '10.0.0.5', created_at: '2026-01-01T00:00:00Z' }] }),
        'POST /users/u2/sessions:revokeAll': () => json({ revoked_count: 1 }),
      },
    });
    const user = userEvent.setup();
    expect(await screen.findByText('service_account')).toBeInTheDocument();
    await user.click(await screen.findByRole('tab', { name: 'Quyền hiệu lực' }));
    expect(await screen.findByText('Vận hành')).toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: 'Phiên' }));
    expect(await screen.findByText('Firefox')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Thu hồi tất cả phiên' }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: /Xác nhận/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.path === '/users/u2/sessions:revokeAll')).toBe(true));
  });
  it('H1: cột Nhóm và Đăng nhập lấy từ groups[] và auth_methods[]', async () => {
    setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      user: {
        ...activeUser,
        groups: [{ id: 'gx1', name: 'Kỹ thuật' }, { id: 'gx2', name: 'Kế toán' }, { id: 'g3', name: 'Khách' }],
        auth_methods: ['password', 'sso:google', 'mfa:totp'],
      },
    });
    expect(await screen.findByRole('columnheader', { name: 'Nhóm' })).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: 'Đăng nhập' })).toBeInTheDocument();
    expect(await screen.findByText('Kỹ thuật')).toBeInTheDocument();
    expect(screen.getByText('+1')).toBeInTheDocument();
    expect(screen.getByText('Mật khẩu')).toBeInTheDocument();
    expect(screen.getByText('SSO google')).toBeInTheDocument();
    expect(screen.queryByText('MFA totp')).not.toBeInTheDocument();
  });

  it('H1: tab Token liệt kê metadata và thu hồi có xác nhận (DELETE kèm If-Match)', async () => {
    const { calls } = setup({
      entry: '/admin/iam?user=u2',
      permissions: ['user:manage'],
      extra: {
        'GET /users/u2/api-tokens': () =>
          json({ items: [{ id: 't1', name: 'ci-token', prefix: 'wkt_abcd', permissions: ['user:read'], expires_at: '2027-01-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z', version: 4 }] }),
        'DELETE /users/u2/api-tokens/t1': () => new Response(null, { status: 204 }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: 'Token' }));
    expect(await screen.findByText('ci-token')).toBeInTheDocument();
    expect(screen.getByText('wkt_abcd')).toBeInTheDocument();
    expect(screen.getByText('Chưa dùng')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Thu hồi' }));
    const dialog = await screen.findByRole('dialog');
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false); // phải xác nhận trước
    await user.click(within(dialog).getByRole('button', { name: /Xác nhận/ }));
    await waitFor(() => {
      const del = calls.find((c) => c.method === 'DELETE' && c.path === '/users/u2/api-tokens/t1');
      expect(del?.headers['If-Match']).toBe('"v4"');
    });
  });
});
