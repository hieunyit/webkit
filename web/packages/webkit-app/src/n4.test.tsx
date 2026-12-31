import React from 'react';
import { describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { ApiError, createApiClient, type PreferencesSeed } from '@hieunyit/webkit-core';
import { createApp } from './index';
import { createMutationCache } from './lib/mutationErrors';

type Call = { method: string; path: string; body: any; headers: Record<string, string> };
const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  });
const precondition = () =>
  json({ type: 'about:blank', title: 'Precondition failed', status: 412, code: 'etag_mismatch', detail: 'ETag cũ' }, 412);

function setup(opts: {
  entry: string;
  permissions: string[];
  preferences?: PreferencesSeed;
  extra?: Record<string, (c: Call) => Response>;
}) {
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const call: Call = { method, path, body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined, headers: (init?.headers ?? {}) as Record<string, string> };
    calls.push(call);
    const hit = opts.extra?.[`${method} ${path}`];
    if (hit) return hit(call);
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (method === 'GET') return json({ items: [] });
    return json({});
  };
  const history = createMemoryHistory({ initialEntries: [opts.entry] });
  const { App } = createApp({
    modules: [],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history,
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'alice@x.io', name: 'Alice', status: 'active', locale: 'vi', created_at: '2026-01-01T00:00:00Z' },
      permissions: opts.permissions,
      preferences: opts.preferences,
    },
  });
  render(<App />);
  return { calls, history };
}

const group = { id: 'g1', name: 'Vận hành', description: 'Nhóm ops', member_count: 0, version: 7, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-02T00:00:00Z' };

it('chuyển /settings tới trang cài đặt cá nhân mặc định', async () => {
  const { history } = setup({ entry: '/settings', permissions: [] });
  await waitFor(() => expect(history.location.pathname).toBe('/settings/profile'));
  expect(await screen.findByRole('heading', { name: 'Cài đặt cá nhân' })).toBeInTheDocument();
  expect(screen.queryByTestId('wk-page-404')).not.toBeInTheDocument();
});

it('chọn chế độ hiển thị cập nhật nút đang chọn và lưu đúng một lần', async () => {
  const { calls } = setup({
    entry: '/settings/appearance',
    permissions: [],
    preferences: { theme: 'light' },
    extra: { 'PATCH /me/preferences': ({ body }) => json(body) },
  });
  const modes = within(await screen.findByRole('group', { name: 'Chế độ hiển thị' }));
  const dark = modes.getByRole('button', { name: 'Tối' });
  const user = userEvent.setup();
  await user.click(dark);
  await waitFor(() => expect(dark).toHaveAttribute('aria-pressed', 'true'));
  expect(modes.getByRole('button', { name: 'Sáng' })).toHaveAttribute('aria-pressed', 'false');
  await user.click(dark);
  expect(calls.filter((c) => c.method === 'PATCH' && c.path === '/me/preferences').map((c) => c.body)).toEqual([{ theme: 'dark' }]);
});

it('chuyển từ múi giờ đã lưu sang múi giờ trình duyệt', async () => {
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const saved = tz === 'Europe/Paris' ? 'Asia/Tokyo' : 'Europe/Paris';
  const { calls } = setup({
    entry: '/settings/appearance',
    permissions: [],
    preferences: { timezone: saved },
    extra: { 'PATCH /me/preferences': ({ body }) => json(body) },
  });
  const select = await screen.findByRole('combobox', { name: 'Múi giờ' });
  expect(select).toHaveValue(saved);
  const auto = within(select).getByRole('option', { name: `Theo trình duyệt (${tz})` });
  await userEvent.setup().selectOptions(select, auto);
  await waitFor(() => expect(select).toHaveValue(''));
  expect(calls.find((c) => c.method === 'PATCH' && c.path === '/me/preferences')?.body).toEqual({ timezone: '' });
  expect(localStorage.getItem('wk.timezone')).toBeNull();
  expect(screen.getByText(`Đang hiển thị giờ theo ${tz}`)).toBeInTheDocument();
});

describe('N4 UI-07: 412 trong form sửa của module lõi', () => {
  it('TestN_10_GroupEdit412_ShowsCompareDialogAndRetriesWithLatestVersion', async () => {
    let gets = 0;
    let patches = 0;
    const { calls } = setup({
      entry: '/admin/iam?tab=groups&gid=g1',
      permissions: ['group:manage', 'member:manage', 'audit:read'],
      extra: {
        'GET /groups/g1': () => {
          gets += 1;
          // Lần GET thứ hai trở đi: người khác đã đổi tên nhóm (version 9).
          return gets === 1 ? json(group, 200, { ETag: '"v7"' }) : json({ ...group, name: 'Vận hành (mới)', version: 9 }, 200, { ETag: '"v9"' });
        },
        'PATCH /groups/g1': () => {
          patches += 1;
          return patches === 1 ? precondition() : json({ ...group, name: 'Ops', version: 10 });
        },
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Sửa/ }));
    const dialog = await screen.findByRole('dialog');
    const name = within(dialog).getAllByRole('textbox')[0]!;
    await user.clear(name);
    await user.type(name, 'Ops');
    await user.click(within(dialog).getByRole('button', { name: /^Lưu$/ }));

    // If-Match là version người dùng đã thấy (không GET lại trước khi ghi).
    await waitFor(() => expect(calls.find((c) => c.method === 'PATCH')?.headers['If-Match']).toBe('"v7"'));
    expect(await screen.findByText('Bản mới nhất', { selector: 'th' })).toBeInTheDocument();
    expect(screen.getByText('Vận hành (mới)')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Tải bản mới nhất/ }));
    await waitFor(() => expect(screen.queryByText('Bản mới nhất', { selector: 'th' })).not.toBeInTheDocument());
    const form = screen.getByRole('dialog');
    expect(within(form).getAllByRole('textbox')[0]).toHaveValue('Vận hành (mới)');
    await user.click(within(form).getByRole('button', { name: /^Lưu$/ }));
    await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')[1]?.headers['If-Match']).toBe('"v9"'));
  });

  it('TestN_10_MutationCache412_UsesConflictMessage', () => {
    const got: string[] = [];
    const cache = createMutationCache({ current: (m, d) => got.push(d ? `${m} | ${d}` : m) }, { conflictMessage: () => 'Dữ liệu đã đổi' });
    const apiError = (status: number) =>
      new ApiError({ status, problem: { type: 'about:blank', title: 'x', status, code: 'etag_mismatch', detail: 'chi tiết server' } as never });
    const mutation = { options: {}, meta: undefined } as never;
    cache.config.onError?.(apiError(412), undefined, undefined, mutation, undefined as never);
    cache.config.onError?.(apiError(422), undefined, undefined, mutation, undefined as never);
    // O2: 422 không còn hiện detail làm thông điệp chính: dịch theo code, detail là dòng phụ.
    expect(got).toEqual(['Dữ liệu đã đổi', 'Người khác vừa sửa mục này. Hãy tải lại rồi thử lại. | chi tiết server']);
  });
});

describe('N4: chặn rời trang khi form chưa lưu (useBlocker)', () => {
  it('TestN_10_UnsavedProfile_BlocksInAppNavigationWithConfirm', async () => {
    const { history } = setup({ entry: '/settings/profile', permissions: [] });
    const user = userEvent.setup();
    const name = await screen.findByLabelText(/Họ và tên|Họ tên|Tên/);
    await user.type(name, ' X');

    history.push('/');
    expect(await screen.findByText('Rời trang khi chưa lưu?')).toBeInTheDocument();
    // Ở lại: vẫn ở trang hồ sơ, giá trị đang nhập còn nguyên.
    await user.click(screen.getByRole('button', { name: 'Huỷ' }));
    await waitFor(() => expect(screen.queryByText('Rời trang khi chưa lưu?')).not.toBeInTheDocument());
    expect(history.location.pathname).toBe('/settings/profile');
    expect(screen.getByLabelText(/Họ và tên|Họ tên|Tên/)).toHaveValue('Alice X');

    history.push('/');
    await user.click(await screen.findByRole('button', { name: 'Rời trang' }));
    await waitFor(() => expect(history.location.pathname).toBe('/'));
  });

  it('TestN_10_CleanForm_DoesNotBlock', async () => {
    const { history } = setup({ entry: '/settings/profile', permissions: [] });
    await screen.findByLabelText(/Họ và tên|Họ tên|Tên/);
    history.push('/');
    await waitFor(() => expect(history.location.pathname).toBe('/'));
    expect(screen.queryByText('Rời trang khi chưa lưu?')).not.toBeInTheDocument();
  });

  it('TestN_10_Profile412_ShowsCompareDialog', async () => {
    setup({
      entry: '/settings/profile',
      permissions: [],
      extra: {
        'PATCH /me': () => precondition(),
        'GET /me': () => json({ id: 'u1', email: 'alice@x.io', name: 'Alice (tab khác)', status: 'active', locale: 'vi', version: 4, created_at: '2026-01-01T00:00:00Z' }),
      },
    });
    const user = userEvent.setup();
    const name = await screen.findByLabelText(/Họ và tên|Họ tên|Tên/);
    await user.clear(name);
    await user.type(name, 'Alice mới');
    await user.click(screen.getByRole('button', { name: /^Lưu$/ }));
    expect(await screen.findByText('Bản mới nhất', { selector: 'th' })).toBeInTheDocument();
    expect(screen.getByText('Alice (tab khác)')).toBeInTheDocument();
    expect(screen.getByText('Alice mới')).toBeInTheDocument();
  });
});

describe('N4 UI-01: trạng thái thu gọn sidebar lưu trên server', () => {
  it('TestN_10_SidebarCollapsed_FromServerAndPersisted', async () => {
    window.localStorage.removeItem('wk.sidebar.collapsed');
    const { calls } = setup({
      entry: '/',
      permissions: [],
      preferences: { is_sidebar_collapsed: true },
      extra: { 'PATCH /me/preferences': (c) => json({ is_sidebar_collapsed: c.body.is_sidebar_collapsed }) },
    });
    // Giá trị server thắng cache cục bộ (trống) và được ghi lại vào cache.
    const toggle = await screen.findByRole('button', { name: 'Mở rộng' });
    expect(window.localStorage.getItem('wk.sidebar.collapsed')).toBe('true');
    const user = userEvent.setup();
    await user.click(toggle);
    await waitFor(() =>
      expect(calls.find((c) => c.method === 'PATCH' && c.path === '/me/preferences')?.body).toEqual({ is_sidebar_collapsed: false }),
    );
    expect(await screen.findByRole('button', { name: 'Thu gọn' })).toBeInTheDocument();
    expect(window.localStorage.getItem('wk.sidebar.collapsed')).toBe('false');
  });
});
