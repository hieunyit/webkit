import React from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from './index';

// Nền web đợt 2: tổng số người dùng thật, tab tổng quan có ích, trạng thái rỗng nói rõ, lịch sử dùng tên hành động.

const ALICE = '11111111-1111-4111-8111-111111111111';
const alice = { id: ALICE, email: 'alice@x.io', name: 'Alice Nguyen', status: 'active', version: 1, created_at: '2026-01-01T00:00:00Z' };
const json = (body: unknown) => new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } });

function start(entry: string, permissions: string[], routes: Record<string, (q: URLSearchParams) => unknown>) {
  const calls: Array<{ path: string; query: URLSearchParams }> = [];
  const fetchImpl = async (input: RequestInfo | URL) => {
    const url = new URL(String(input), 'http://t.local');
    const path = url.pathname.replace(/^\/api\/v1/, '');
    calls.push({ path, query: url.searchParams });
    return json(routes[path]?.(url.searchParams) ?? (path.endsWith(':count') ? { unread_count: 0 } : { items: [] }));
  };
  const { App } = createApp({
    modules: [],
    brand: { name: 'T' } as never,
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: [entry] }),
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { ...alice, id: 'u1' } as never,
      permissions,
    },
  });
  render(<App />);
  return calls;
}

afterEach(() => localStorage.clear());

describe('Danh sách người dùng', () => {
  // Server thật chỉ trả total_size khi có include_total=true.
  const users = (q: URLSearchParams) => ({
    items: [alice],
    next_page_token: 't2',
    ...(q.get('include_total') === 'true' ? { total_size: 61 } : {}),
  });
  it('nhiều trang: hiện tổng thật và cho chọn tất cả', async () => {
    start('/admin/iam?tab=users&status=active', ['user:manage'], { '/users': users });
    expect(await screen.findByText('61 mục')).toBeInTheDocument();
    await userEvent.click(within(await screen.findByRole('table')).getAllByRole('checkbox')[0]!);
    expect(await screen.findByRole('button', { name: /tất cả 61/i })).toBeInTheDocument();
  });
  it('một trang: đếm từ chính trang đó, không gọi đếm thêm cho danh sách', async () => {
    const calls = start('/admin/iam?tab=users&status=active', ['user:manage'], { '/users': () => ({ items: [alice] }) });
    expect(await screen.findByText('1 mục')).toBeInTheDocument();
    expect(calls.filter((c) => c.path === '/users' && c.query.get('include_total') && c.query.get('status'))).toHaveLength(0);
  });
});

describe('Trang chi tiết người dùng', () => {
  const routes = (status: string) => ({
    [`/users/${ALICE}`]: () => ({ ...alice, status, is_mfa_enrolled: true, auth_methods: ['password'], groups: [{ id: 'g1', name: 'Vận hành' }] }),
    [`/users/${ALICE}/effective-permissions`]: () => ({
      items: [{ role: { id: 'r1', name: 'Quản lý', is_system: false }, permissions: [], via: { type: 'group', binding_id: 'b1', group_id: 'g1', group_name: 'Vận hành' } }],
      hidden_count: 0,
    }),
    [`/users/${ALICE}/history`]: () => ({
      items: [{ id: 'e1', occurred_at: '2026-12-02T00:00:00Z', actor: { type: 'user', id: ALICE, name: '' }, action: 'user.updated', module: 'iam', result: 'success', seq: 1, changes: [] }],
    }),
    '/audit-actions': () => ({ items: [{ code: 'user.updated', label: { vi: 'Cập nhật người dùng', en: 'User updated' }, module: 'iam' }] }),
  });
  it('tổng quan có cách đăng nhập, nhóm và vai trò kèm nguồn cấp; lịch sử hiện tên hành động, không hiện UUID', async () => {
    start(`/admin/iam?tab=users&user=${ALICE}`, ['user:manage', 'audit:read'], routes('active'));
    const role = await screen.findByText('Quản lý');
    expect(role.closest('li')).toHaveTextContent('Quản lý (Vận hành)');
    expect(screen.getByText('Mật khẩu')).toBeInTheDocument();
    expect(screen.getByText('Đã đăng ký')).toBeInTheDocument();
    expect(await screen.findByText('Không sở hữu tài nguyên nào')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Vô hiệu hoá' })).toBeInTheDocument();

    await userEvent.click(screen.getByRole('tab', { name: /Lịch sử/ }));
    expect(await screen.findByText('Cập nhật người dùng')).toBeInTheDocument();
    expect(screen.getByText('11111111…')).toBeInTheDocument();
  });
  it('người đã vô hiệu hoá: không còn nút Vô hiệu hoá', async () => {
    start(`/admin/iam?tab=users&user=${ALICE}`, ['user:manage'], routes('disabled'));
    await screen.findByText('Quản lý');
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Vô hiệu hoá' })).toBeNull());
  });
});

it('danh sách rỗng nói rõ thứ đang thiếu và dùng để làm gì', async () => {
  start('/admin/iam?tab=service-accounts', ['member:manage'], {});
  expect(await screen.findByText('Chưa có tài khoản dịch vụ')).toBeInTheDocument();
  expect(screen.getByText(/phần mềm gọi API/)).toBeInTheDocument();
});
