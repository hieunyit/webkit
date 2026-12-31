import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from './index';

type Call = { method: string; path: string; query: URLSearchParams; body: unknown; headers: Record<string, string> };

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
      query: url.searchParams,
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
      headers: (init?.headers ?? {}) as Record<string, string>,
    };
    calls.push(call);
    const key = `${method} ${path}`;
    if (opts.extra?.[key]) return opts.extra[key]!(call);
    if (method === 'GET' && path === '/users/u2') return json(opts.user ?? activeUser, 200, { ETag: '"v3"' });
    if (method === 'GET' && path === '/users') return json({ items: [opts.user ?? activeUser], total_size: 1 });
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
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

describe('G2: quản trị người dùng', () => {
  it('khoá người dùng: gửi POST :lock kèm lý do', async () => {
    const { calls } = setup({ entry: '/admin/iam?user=u2', permissions: ['user:manage'] });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Thêm thao tác/ }));
    await user.click(await screen.findByRole('menuitem', { name: /^Khoá$/ }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByRole('textbox'), 'nghi ngờ lộ mật khẩu');
    await user.click(within(dialog).getByRole('button', { name: /^Khoá$/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.path === '/users/u2:lock')).toBe(true));
    const c = calls.find((x) => x.path === '/users/u2:lock')!;
    expect(c.body).toEqual({ reason: 'nghi ngờ lộ mật khẩu' });
    expect(c.headers['If-Match']).toBe('"v3"');
  });

  it('mở khoá người dùng bị khoá: POST :unlock', async () => {
    const { calls } = setup({ entry: '/admin/iam?user=u2', permissions: ['user:manage'], user: lockedUser });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Thêm thao tác/ }));
    await user.click(await screen.findByRole('menuitem', { name: /Mở khoá/ }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: /Mở khoá/ }));
    await waitFor(() => expect(calls.some((c) => c.path === '/users/u2:unlock')).toBe(true));
  });

  it('đặt lại MFA: POST :resetMfa kèm lý do', async () => {
    const { calls } = setup({ entry: '/admin/iam?user=u2', permissions: ['user:manage'] });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Thêm thao tác/ }));
    await user.click(await screen.findByRole('menuitem', { name: /Đặt lại MFA/ }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByRole('textbox'), 'mất điện thoại');
    await user.click(within(dialog).getByRole('button', { name: /Đặt lại MFA/ }));
    await waitFor(() => expect(calls.find((c) => c.path === '/users/u2:resetMfa')?.body).toEqual({ reason: 'mất điện thoại' }));
  });

  it('sửa người dùng: PATCH với tên mới', async () => {
    const { calls } = setup({ entry: '/admin/iam?user=u2', permissions: ['user:manage'] });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /^Sửa$/ }));
    const dialog = await screen.findByRole('dialog');
    const name = within(dialog).getByRole('textbox');
    await user.clear(name);
    await user.type(name, 'Bob Mới');
    await user.click(within(dialog).getByRole('button', { name: /Lưu/ }));
    await waitFor(() => expect(calls.find((c) => c.method === 'PATCH' && c.path === '/users/u2')?.body).toMatchObject({ name: 'Bob Mới' }));
  });

  it('không có quyền quản trị IAM nào: route trả trang 403 (group:manage thì vào được, xem TestEXT_F3)', async () => {
    setup({ entry: '/admin/iam?user=u2', permissions: ['resource:read'] });
    expect(await screen.findByTestId('wk-page-403')).toBeInTheDocument();
  });
});

describe('G2: SSO, ánh xạ nhóm và token SCIM', () => {
  const sso = {
    'GET /sso-providers': () => json({ items: [{ id: 'okta', name: 'Okta', issuer: 'https://okta.example', status: 'ok' }] }),
    'GET /sso-group-mappings': () =>
      json({ items: [{ id: 'm1', provider_id: 'okta', idp_group: 'eng', group_id: '00000000-0000-4000-8000-0000000000a1', group_name: 'Kỹ sư', version: 7 }] }),
    'GET /groups': () => json({ items: [{ id: '00000000-0000-4000-8000-0000000000a1', name: 'Kỹ sư', created_at: '2026-01-01T00:00:00Z' }] }),
  };

  it('hướng dẫn cấu hình SSO và không cho thêm ánh xạ khi chưa có nhà cung cấp', async () => {
    setup({ entry: '/admin/security?tab=sso', permissions: ['system:manage', 'group:manage'] });
    expect(await screen.findByText(/Chưa cấu hình nhà cung cấp SSO/)).toBeVisible();
    expect(screen.queryByRole('button', { name: /Thêm ánh xạ/ })).not.toBeInTheDocument();
  });

  it('giữ luồng nhập ID nhà cung cấp cho người chỉ có quyền quản lý nhóm', async () => {
    setup({ entry: '/admin/security?tab=sso', permissions: ['group:manage'] });
    await userEvent.click(await screen.findByRole('button', { name: /Thêm ánh xạ/ }));
    expect(within(await screen.findByRole('dialog')).getByRole('textbox', { name: /Nhà cung cấp/ })).toBeVisible();
  });

  it('tạo ánh xạ với IdP ở trang sau và nhóm tìm qua API, xoá ánh xạ ở trang sau theo version', async () => {
    const { calls } = setup({
      entry: '/admin/security?tab=sso',
      permissions: ['audit:read', 'system:manage', 'group:manage'],
      extra: {
        'GET /sso-providers': ({ query }) => query.get('page_token') === 'more-providers'
          ? sso['GET /sso-providers']()
          : json({ items: [{ id: 'local', name: 'Local', status: 'ok' }], next_page_token: 'more-providers' }),
        'GET /sso-group-mappings': ({ query }) => query.get('page_token') === 'more-mappings'
          ? sso['GET /sso-group-mappings']()
          : json({ items: [{ id: 'first', provider_id: 'local', idp_group: 'first', group_id: 'g0' }], next_page_token: 'more-mappings' }),
        'GET /groups': ({ query }) => query.get('q') === 'Kỹ' ? sso['GET /groups']() : json({ items: [] }),
        'DELETE /sso-group-mappings/m1': () => new Response(null, { status: 204 }),
      },
    });
    const user = userEvent.setup();
    expect((await screen.findAllByText('Okta')).length).toBeGreaterThan(0);
    await user.click(await screen.findByRole('button', { name: /Thêm ánh xạ/ }));
    const dialog = await screen.findByRole('dialog');
    await user.selectOptions(within(dialog).getByLabelText(/Nhà cung cấp/), 'okta');
    await user.type(within(dialog).getByLabelText(/Nhóm IdP/), 'ops');
    await user.type(within(dialog).getByLabelText(/Nhóm nội bộ/), 'Kỹ');
    await user.click(await within(dialog).findByRole('option', { name: /Kỹ sư/ }));
    await user.click(within(dialog).getByRole('button', { name: /Lưu/ }));
    await waitFor(() =>
      expect(calls.find((c) => c.method === 'POST' && c.path === '/sso-group-mappings')?.body).toEqual({
        provider_id: 'okta',
        idp_group: 'ops',
        group_id: '00000000-0000-4000-8000-0000000000a1',
      }),
    );
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const nextMappingPage = screen.getAllByRole('button', { name: 'Trang sau' }).find((b) => !b.hasAttribute('disabled'));
    await user.click(nextMappingPage!);
    expect(await screen.findByText('eng')).toBeInTheDocument();
    await user.click(await screen.findByRole('button', { name: /Xoá ánh xạ/ }));
    const confirm = await screen.findByRole('dialog');
    await user.click(within(confirm).getByRole('button', { name: /Xác nhận/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.path === '/sso-group-mappings/m1')).toBe(true));
    expect(calls.find((c) => c.method === 'DELETE')!.headers['If-Match']).toBe('"v7"');
  });

  it('kiểm tra kết nối IdP gọi :test', async () => {
    const { calls } = setup({
      entry: '/admin/security?tab=sso',
      permissions: ['audit:read', 'system:manage', 'group:manage'],
      extra: { ...sso, 'POST /sso-providers/okta:test': () => json({ checks: [{ name: 'discovery', status: 'ok' }] }) },
    });
    fireEvent.click(await screen.findByRole('button', { name: /Kiểm tra kết nối/ }));
    await waitFor(() => expect(calls.some((c) => c.path === '/sso-providers/okta:test')).toBe(true));
  });

  it('tạo token SCIM: hiện token đúng một lần; thu hồi gọi DELETE', async () => {
    const { calls } = setup({
      entry: '/admin/security?tab=scim',
      permissions: ['audit:read', 'system:manage'],
      extra: {
        'GET /scim-tokens': ({ query }) => query.get('page_token') === 'older'
          ? json({ items: [{ id: 't1', name: 'okta-sync', prefix: 'scim_ab', expires_at: '2027-01-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z' }] })
          : json({ items: [{ id: 't3', name: 'recent-sync' }], next_page_token: 'older' }),
        'POST /scim-tokens': (c) =>
          json({ id: 't2', name: (c.body as { name: string }).name, expires_at: '2027-01-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z', token: 'scim_SECRET_VALUE' }, 201),
        'DELETE /scim-tokens/t1': () => new Response(null, { status: 204 }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Tạo token SCIM/ }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText(/Tên token/), 'azure');
    await user.click(within(dialog).getByRole('button', { name: /Lưu/ }));
    expect(await screen.findByText('scim_SECRET_VALUE')).toBeInTheDocument();
    const body = calls.find((c) => c.method === 'POST' && c.path === '/scim-tokens')!.body as { expires_at: string };
    expect(new Date(body.expires_at).getTime()).toBeGreaterThan(Date.now());
    await user.click(within(await screen.findByRole('dialog')).getAllByRole('button', { name: /Đóng/ })[0]!);
    await waitFor(() => expect(screen.queryByText('scim_SECRET_VALUE')).toBeNull());
    await user.click(screen.getByRole('button', { name: 'Trang sau' }));
    expect(await screen.findByText('okta-sync')).toBeInTheDocument();
    await user.click(await screen.findByRole('button', { name: /^Thu hồi$/ }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /Thu hồi/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.path === '/scim-tokens/t1')).toBe(true));
  });

  it('thiếu system:manage: ẩn tab token SCIM', async () => {
    setup({ entry: '/admin/security', permissions: ['audit:read', 'group:manage'] });
    await screen.findByRole('tab', { name: /SSO/ });
    expect(screen.queryByRole('tab', { name: /Token SCIM/ })).toBeNull();
  });
});

describe('G2: trang phiên hết hạn', () => {
  it('hiện trang phiên hết hạn và nút đăng nhập lại về /login kèm return_to', async () => {
    const history = createMemoryHistory({ initialEntries: ['/session-expired?return_to=%2Fadmin%2Fiam'] });
    const { App } = createApp({
      modules: [],
      brand: { name: 'T' },
      apiClient: createApiClient({ fetchImpl: (async () => json({ items: [] })) as typeof fetch }),
      history,
      initialAuth: { skipInitialFetch: true },
    });
    render(<App />);
    expect(await screen.findByTestId('wk-page-session-expired')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Đăng nhập lại/ }));
    await waitFor(() => expect(history.location.pathname).toBe('/login'));
  });

  it('401 giữa phiên đang hoạt động chuyển sang /session-expired', async () => {
    const history = createMemoryHistory({ initialEntries: ['/admin/iam'] });
    let fail = false;
    const fetchImpl = async (input: RequestInfo | URL) => {
      const path = new URL(String(input), 'http://t.local').pathname;
      if (fail && path.endsWith('/users')) return json({ type: 'about:blank', title: 'x', status: 401, code: 'unauthenticated' }, 401);
      return json({ items: [], unread_count: 0 });
    };
    const api = createApiClient({ fetchImpl: fetchImpl as typeof fetch });
    const { App } = createApp({
      modules: [],
      brand: { name: 'T' },
      apiClient: api,
      history,
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 'c' },
        user: { id: 'u1', email: 'a@x.io', name: 'A', status: 'active', created_at: '2026-01-01T00:00:00Z' },
        permissions: ['user:manage'],
      },
    });
    render(<App />);
    await screen.findByRole('heading', { level: 1 });
    fail = true;
    await api.get('/users').catch(() => undefined);
    await waitFor(() => expect(history.location.pathname).toBe('/session-expired'));
    vi.restoreAllMocks();
  });
});
