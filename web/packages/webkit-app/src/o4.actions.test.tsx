import React from 'react';
import { describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { screen, waitFor, within, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { axe } from 'vitest-axe';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from './index';

// O4 (EXTERNAL-5 phần 2 C1–C3): xác nhận + báo lỗi cho thao tác phá huỷ ở Cài đặt cá nhân, thư thử,
// banner "Đã lưu thay đổi", hộp re-auth MFA là <form>, cỡ trang của danh sách.

type Call = { method: string; path: string; search: URLSearchParams; headers: Headers; body: any };
type Handler = (c: Call) => Response | Promise<Response>;

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' },
  });
const problem = (status: number, code: string) => json({ type: 'about:blank', title: 'Err', status, code, request_id: 'req-1' }, status);

function setup(entry: string, extra: Record<string, Handler> = {}, permissions: string[] = []) {
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const call: Call = { method, path, search: url.searchParams, headers: new Headers(init?.headers), body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined };
    calls.push(call);
    const hit = extra[`${method} ${path}`];
    if (hit) return hit(call);
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (method === 'GET') return json({ items: [] });
    return json({});
  };
  const { App } = createApp({
    modules: [],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: [entry] }),
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'alice@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      permissions,
    },
  });
  render(<App />);
  return { calls };
}

const count = (calls: Call[], method: string, path: string) => calls.filter((c) => c.method === method && c.path === path).length;

describe('O4 C3: thao tác phá huỷ ở Cài đặt cá nhân', () => {
  it('TestO_C3_deleteToken: hỏi xác nhận; lỗi hiện trong hộp (không nuốt); thành công thì toast', async () => {
    let fail = true;
    const { calls } = setup('/settings/tokens', {
      'GET /me/api-tokens': () => json({ items: [{ id: 't1', name: 'ci-token', expires_at: '2030-01-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z' }] }),
      'DELETE /me/api-tokens/t1': () => (fail ? problem(500, 'internal') : new Response(null, { status: 204 })),
    });
    const u = userEvent.setup();
    await screen.findByText('ci-token');
    await u.click(screen.getByRole('button', { name: 'Xoá' }));
    const dialog = await screen.findByRole('dialog', { name: /Xoá token "ci-token"/ });
    expect(count(calls, 'DELETE', '/me/api-tokens/t1')).toBe(0);
    expect((await axe(dialog)).violations).toEqual([]);

    await u.click(within(dialog).getByRole('button', { name: 'Xoá' }));
    expect(await within(dialog).findByRole('alert')).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: /Xoá token/ })).toBeInTheDocument();

    fail = false;
    await u.click(within(dialog).getByRole('button', { name: 'Xoá' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /Xoá token/ })).toBeNull());
    expect(await screen.findByText('Đã xoá token')).toBeInTheDocument();
    expect(count(calls, 'DELETE', '/me/api-tokens/t1')).toBe(2);
  });

  it('TestO_C3_deleteFilter: xoá bộ lọc đã lưu phải xác nhận', async () => {
    const { calls } = setup('/settings/filters', {
      'GET /me/saved-filters': () => json({ items: [
        { id: 'f1', owner_user_id: 'u1', is_mine: true, version: 7, name: 'Bị khoá', target: 'users', query: 'status=locked' },
        { id: 'f2', owner_user_id: 'u2', is_mine: false, is_shared: true, version: 5, name: 'Chia sẻ', target: 'users', query: '' },
      ] }),
      'DELETE /me/saved-filters/f1': ({ headers }) => headers.get('If-Match') === '"v7"'
        ? new Response(null, { status: 204 })
        : problem(428, 'if_match_required'),
    });
    const u = userEvent.setup();
    await screen.findByText('Bị khoá');
    expect(within(screen.getByText('Chia sẻ').closest('li')!).queryAllByRole('button')).toHaveLength(0);
    await u.click(screen.getByRole('button', { name: 'Xoá' }));
    const dialog = await screen.findByRole('dialog', { name: /Xoá bộ lọc "Bị khoá"/ });
    expect(count(calls, 'DELETE', '/me/saved-filters/f1')).toBe(0);
    await u.click(within(dialog).getByRole('button', { name: 'Xoá' }));
    await waitFor(() => expect(count(calls, 'DELETE', '/me/saved-filters/f1')).toBe(1));
    expect(await screen.findByText('Đã xoá bộ lọc')).toBeInTheDocument();
  });

  it('TestO_C3_revokeSession: thu hồi phiên phải xác nhận; huỷ thì không gọi API', async () => {
    const { calls } = setup('/settings/security', {
      'GET /me/sessions': () =>
        json({
          items: [
            { id: 's1', user_agent: 'Chrome', is_current: true, created_at: '2026-01-01T00:00:00Z' },
            { id: 's2', user_agent: 'Firefox trên Linux', is_current: false, created_at: '2026-01-01T00:00:00Z' },
          ],
        }),
      'DELETE /me/sessions/s2': () => new Response(null, { status: 204 }),
    });
    const u = userEvent.setup();
    await screen.findByText('Firefox trên Linux');
    const row = screen.getByText('Firefox trên Linux').closest('tr')!;
    await u.click(within(row).getByRole('button'));
    let dialog = await screen.findByRole('dialog', { name: 'Đăng xuất phiên này?' });
    expect(dialog).toHaveTextContent('Firefox trên Linux');
    await u.click(within(dialog).getByRole('button', { name: 'Huỷ' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(count(calls, 'DELETE', '/me/sessions/s2')).toBe(0);

    await u.click(within(row).getByRole('button'));
    dialog = await screen.findByRole('dialog', { name: 'Đăng xuất phiên này?' });
    await u.click(within(dialog).getByTestId('wk-confirm-submit'));
    await waitFor(() => expect(count(calls, 'DELETE', '/me/sessions/s2')).toBe(1));
  });

  it('TestO_C3_savedBanner: lưu hồ sơ hiện "Đã lưu thay đổi" (không phải "Lưu")', async () => {
    setup('/settings/profile', {
      'PATCH /me': () => json({ id: 'u1', email: 'alice@x.io', name: 'Alice B', status: 'active', created_at: '2026-01-01T00:00:00Z' }),
      'GET /auth/sessions/current': () => json({ id: 's1', status: 'active', csrf_token: 'c' }),
      'GET /me': () => json({ id: 'u1', email: 'alice@x.io', name: 'Alice B', status: 'active', created_at: '2026-01-01T00:00:00Z' }),
    });
    const u = userEvent.setup();
    const name = await screen.findByLabelText(/Họ và tên|Họ tên/);
    await u.clear(name);
    await u.type(name, 'Alice B');
    await u.click(screen.getByRole('button', { name: 'Lưu' }));
    expect(await screen.findByText('Đã lưu thay đổi')).toBeInTheDocument();
  });
});

describe('O4 C3: thư thử trên trang Hệ thống', () => {
  const settings = {
    sections: {
      core: {
        password_policy: { min_length: 12 },
        session: { idle_timeout_seconds: 1800 },
        smtp: { host: 'smtp', port: 25, from: 'no-reply@x.io' },
        banner: { enabled: false, message: { vi: '', en: '' } },
        maintenance: { enabled: false, message: { vi: '', en: '' } },
      },
    },
    warnings: [],
    version: 1,
  };

  it('TestO_C3_testEmail: đang gửi khoá nút; thành công thì toast; lỗi thì báo tại chỗ', async () => {
    let release: (r: Response) => void = () => undefined;
    let mode: 'hold' | 'fail' = 'hold';
    setup(
      '/admin/system',
      {
        'GET /settings': () => json(settings),
        'POST /settings:testEmail': () =>
          mode === 'fail' ? problem(502, 'smtp_failed') : new Promise<Response>((r) => (release = r)),
      },
      ['system:manage'],
    );
    const u = userEvent.setup();
    await screen.findByLabelText(/Gửi thư thử tới/);
    await u.click(screen.getByRole('button', { name: 'Gửi thư thử' }));
    const busy = await screen.findByRole('button', { name: 'Đang gửi…' });
    expect(busy).toBeDisabled();
    release(json({}));
    expect(await screen.findByText('Đã gửi thư thử tới alice@x.io')).toBeInTheDocument();

    mode = 'fail';
    await u.click(await screen.findByRole('button', { name: 'Gửi thư thử' }));
    expect(await screen.findByTestId('wk-test-email-error')).toHaveTextContent('Gửi thư thử thất bại');
  });
});

describe('O4 C2: hộp re-auth MFA', () => {
  it('TestO_C2_reauthForm: là <form>; nút khoá khi trống; Enter gửi mã; hiện trạng thái đang xác nhận', async () => {
    let elevated = false;
    let releaseReauth: (r: Response) => void = () => undefined;
    const { calls } = setup('/settings/security', {
      'GET /me/mfa-factors': () =>
        json({
          items: [
            { id: 'f1', type: 'totp', label: 'App', created_at: '2026-01-01T00:00:00Z' },
            { id: 'f2', type: 'totp', label: 'App 2', created_at: '2026-01-01T00:00:00Z' },
          ],
        }),
      'DELETE /me/mfa-factors/f2': () => (elevated ? new Response(null, { status: 204 }) : problem(403, 'reauthentication_required')),
      'POST /auth/sessions/current:reauthenticate': () => new Promise<Response>((r) => (releaseReauth = r)),
    });
    const u = userEvent.setup();
    await screen.findByText('App 2');
    const row = screen.getByText('App 2').closest('li')!;
    await u.click(within(row).getByRole('button'));
    const confirm = await screen.findByRole('dialog');
    await u.click(within(confirm).getByTestId('wk-confirm-submit'));

    const reauth = await screen.findByRole('dialog', { name: 'Xác nhận lại danh tính' });
    const input = within(reauth).getByRole('textbox');
    expect(input.closest('form')).not.toBeNull();
    const submit = within(reauth).getByRole('button', { name: 'Xác nhận' });
    expect(submit).toBeDisabled();
    await u.type(input, '123456{Enter}');
    expect(await within(reauth).findByRole('button', { name: 'Đang xác nhận…' })).toBeDisabled();
    expect(count(calls, 'POST', '/auth/sessions/current:reauthenticate')).toBe(1);
    elevated = true;
    releaseReauth(json({ elevated_until: '2030-01-01T00:00:00Z' }));
    await waitFor(() => expect(count(calls, 'DELETE', '/me/mfa-factors/f2')).toBe(2));
  });
});

describe('O4 C1: cỡ trang của danh sách', () => {
  it('TestO_C1_pageSize: đổi "mỗi trang" gửi page_size lên API và lưu trên URL', async () => {
    const { calls } = setup(
      '/admin/iam',
      {
        'GET /users': () => json({ items: [{ id: 'u2', email: 'bob@x.io', name: 'Bob', status: 'active', created_at: '2026-01-01T00:00:00Z' }], total_size: 1 }),
      },
      ['user:manage'],
    );
    const u = userEvent.setup();
    await screen.findByText('Bob');
    expect(calls.filter((c) => c.path === '/users' && !c.search.has('include_total')).at(-1)!.search.get('page_size')).toBe('50');
    await u.selectOptions(screen.getByRole('combobox', { name: 'mỗi trang' }), '100');
    await waitFor(() => expect(calls.filter((c) => c.path === '/users' && !c.search.has('include_total')).at(-1)!.search.get('page_size')).toBe('100'));
  });
});

// Dưới lg bảng đổi sang dạng khối/lưới: nhãn cạnh giá trị phải tới được trình đọc màn hình (lg:hidden đã bỏ nó ở desktop).
describe('nhãn giá trị của bảng ở Cài đặt cá nhân', () => {
  const expectLabelled = (row: HTMLElement, label: string, value: string) => {
    const cell = within(row).getByRole('cell', { name: new RegExp(`^${label}.*${value}`) });
    const visibleLabel = within(cell).getByText(label);
    expect(visibleLabel).not.toHaveAttribute('aria-hidden');
    expect(visibleLabel).toHaveClass('lg:hidden');
  };

  it('bảng phiên đăng nhập: IP và hoạt động', async () => {
    setup('/settings/security', {
      'GET /me/sessions': () =>
        json({ items: [{ id: 's1', user_agent: 'Chrome', ip: '203.0.113.7', is_current: true, created_at: '2026-01-01T00:00:00Z' }] }),
    });
    const row = (await screen.findByText('Chrome')).closest('tr')!;
    expectLabelled(row, 'IP', '203\\.0\\.113\\.7');
    expectLabelled(row, 'Hoạt động', 'Đang dùng');
  });

  it('bảng token API: quyền và ngày hết hạn', async () => {
    setup('/settings/tokens', {
      'GET /me/api-tokens': () =>
        json({ items: [{ id: 't1', name: 'ci-token', permissions: ['user:read'], expires_at: '2030-01-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z' }] }),
    });
    const row = (await screen.findByText('ci-token')).closest('tr')!;
    expectLabelled(row, 'Quyền của token', 'user:read');
    expectLabelled(row, 'Ngày hết hạn', 'năm');
  });
});
