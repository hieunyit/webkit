import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from './index';

// Nền web đợt 1: tên thay cho UUID, bộ lọc gọi đúng API, trang chủ theo quyền, phát hành thông báo riêng tư lần đầu.

type Call = { method: string; path: string; query: URLSearchParams; body: any };
type Handler = (c: Call) => Response;

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } });
const problem = (status: number, code: string) => json({ type: 'about:blank', title: code, status, code, request_id: 'r' }, status);
const ALICE = '11111111-1111-4111-8111-111111111111';

function start(entry: string, permissions: string[] | null, extra: Record<string, Handler> = {}) {
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const call: Call = {
      method: (init?.method ?? 'GET').toUpperCase(),
      path: url.pathname.replace(/^\/api\/v1/, ''),
      query: url.searchParams,
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
    };
    calls.push(call);
    const h = extra[`${call.method} ${call.path}`];
    if (h) return h(call);
    if (call.path.endsWith('/notifications:count')) return json({ unread_count: 3 });
    return json({ items: [] });
  };
  const { App } = createApp({
    modules: [],
    brand: { name: 'T' } as never,
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: [entry] }),
    initialAuth: permissions
      ? {
          skipInitialFetch: true,
          session: { id: 's1', status: 'active', csrf_token: 'c' },
          user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
          permissions,
        }
      : { skipInitialFetch: true },
  });
  render(<App />);
  return { calls, last: (path: string) => calls.filter((c) => c.path === path).at(-1) };
}

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe('Gán quyền', () => {
  const bindings = {
    items: [
      { id: 'b1', subject_type: 'user', subject_id: ALICE, subject_name: 'Alice Nguyen', role_id: 'r1', version: 1, created_at: '2026-01-01T00:00:00Z' },
      { id: 'b2', subject_type: 'user', subject_id: '22222222-2222-4222-8222-222222222222', role_id: 'r1', version: 1, created_at: '2026-01-01T00:00:00Z' },
    ],
  };
  it('hiện tên chủ thể (chủ thể đã mất thì hiện id) và lọc theo người chọn bằng tên', async () => {
    const { last } = start('/admin/rbac?tab=bindings', ['member:manage'], {
      'GET /role-bindings': () => json(bindings),
      'GET /users': () => json({ items: [{ id: ALICE, name: 'Alice Nguyen', email: 'alice@x.io', status: 'active' }] }),
    });
    const user = userEvent.setup();
    const table = await screen.findByRole('table');
    expect(within(table).getByText('Alice Nguyen')).toBeInTheDocument();
    expect(within(table).queryByText(ALICE)).toBeNull();
    expect(within(table).getByText(/22222222/)).toBeInTheDocument();

    await user.type(screen.getByRole('combobox', { name: /Lọc theo người/ }), 'ali');
    await user.click(await screen.findByRole('option', { name: /Alice Nguyen/ }));
    await waitFor(() => expect(last('/role-bindings')?.query.get('subject_id')).toBe(ALICE));
    expect(last('/role-bindings')?.query.get('subject_type')).toBe('user');
    const chip = await screen.findByTestId('wk-filter-chip-subject-id');
    expect(chip).toHaveTextContent('Alice Nguyen');
    await user.click(within(chip).getByRole('button'));
    await waitFor(() => expect(last('/role-bindings')?.query.get('subject_id')).toBeNull());
  });
});

describe('Audit', () => {
  it('lọc theo khoảng ngày và người thực hiện; cột đối tượng không hiện UUID trần', async () => {
    const { last } = start(`/admin/security?from=2026-12-01&to=2026-12-03&actor=${ALICE}`, ['audit:read'], {
      'GET /audit-events': () =>
        json({
          items: [
            { id: 'e1', occurred_at: '2026-12-02T00:00:00Z', actor: { type: 'user', id: ALICE, name: 'Alice Nguyen' }, action: 'auth.login', module: 'auth', result: 'success', seq: 1, target: { type: 'user', id: ALICE, name: ALICE }, changes: [] },
          ],
        }),
    });
    const table = await screen.findByRole('table');
    const q = last('/audit-events')!.query;
    expect(q.get('actor_id')).toBe(ALICE);
    expect(q.get('occurred_after')).toBe(new Date('2026-12-01T00:00').toISOString());
    expect(q.get('occurred_until')).toBe(new Date('2026-12-04T00:00').toISOString());
    expect(q.get('occurred_before')).toBeNull();
    expect(within(table).queryByText(ALICE)).toBeNull();
    expect(within(table).getByText(/Người dùng 11111111…/)).toBeInTheDocument();
    expect(screen.getByTestId('wk-filter-chip-actor')).toHaveTextContent('Alice Nguyen');
  });
});

describe('Audit: drill-down từ dashboard', () => {
  it('from/to dạng timestamp UTC được gửi nguyên văn, không đổi sang ngày địa phương', async () => {
    const { last } = start('/admin/security?from=2026-12-17T00:00:00.000Z&to=2026-12-18T00:00:00.000Z&module=auth', ['audit:read'], {
      'GET /audit-events': () => json({ items: [] }),
    });
    await waitFor(() => expect(last('/audit-events')).toBeTruthy());
    const q = last('/audit-events')!.query;
    expect(q.get('occurred_after')).toBe('2026-12-17T00:00:00.000Z');
    expect(q.get('occurred_until')).toBe('2026-12-18T00:00:00.000Z');
    expect(q.get('module')).toBe('auth');
  });

  it('old drill-down links (inclusive to=...999999Z) keep their meaning', async () => {
    const { last } = start('/admin/security?from=2026-12-17T00:00:00.000Z&to=2026-12-17T23:59:59.999999Z', ['audit:read'], {
      'GET /audit-events': () => json({ items: [] }),
    });
    await waitFor(() => expect(last('/audit-events')).toBeTruthy());
    expect(last('/audit-events')!.query.get('occurred_until')).toBe('2026-12-18T00:00:00.000Z');
  });
});

describe('Audit: khoảng ngày quá dài', () => {
  it('quá 92 ngày: báo rõ và không gửi yêu cầu chắc chắn lỗi; đủ ngắn thì gửi', async () => {
    const { calls } = start('/admin/security?from=2020-01-01', ['audit:read']);
    expect(await screen.findByText(/tối đa 92 ngày/)).toBeInTheDocument();
    expect(calls.some((c) => c.path === '/audit-events')).toBe(false);
    expect(document.querySelector('input[type="date"]')).toBeNull();
    const toDateButton = document.getElementById('audit-to-date')!;
    fireEvent.click(toDateButton);
    const calendar = document.getElementById('audit-to-date-calendar');
    expect(calendar).toBeInTheDocument();
    fireEvent.click(calendar!.querySelector('[aria-label="Tháng sau"], [aria-label="Next month"]')!);
    fireEvent.click(calendar!.querySelector('[aria-label="2 thg 2, 2020"], [aria-label="Feb 2, 2020"]')!);
    await waitFor(() => expect(calls.some((c) => c.path === '/audit-events')).toBe(true));
    expect(toDateButton).toHaveFocus();
    expect(screen.queryByText(/tối đa 92 ngày/)).toBeNull();
  });
});

describe('Audit: drill-down từ dashboard vượt 92 ngày', () => {
  it('a UTC window longer than 92 days asks for a smaller range and sends no request', async () => {
    const { calls } = start(
      '/admin/security?from=2026-09-01T00:00:00.000Z&to=2026-12-18T00:00:00.000Z&module=auth',
      ['audit:read'],
      { 'GET /audit-events': () => json({ items: [] }) },
    );
    expect(await screen.findByText(/tối đa 92 ngày/)).toBeInTheDocument();
    expect(calls.some((c) => c.path === '/audit-events')).toBe(false);
  });
});

describe('Hệ thống', () => {
  it('hàng đợi: trạng thái và loại tác vụ đi vào truy vấn', async () => {
    const { last } = start('/admin/system?tab=jobs&jstatus=failed', ['system:manage'], {
      'POST /datasets/core.jobs:query': () => json({ dataset_id: 'core.jobs', columns: [], rows: [['users.export', 2]], is_truncated: false }),
    });
    await waitFor(() => expect(last('/jobs')?.query.get('status')).toBe('failed'));
    fireEvent.change(await screen.findByTestId('wk-add-filter-kind'), { target: { value: 'users.export' } });
    await waitFor(() => expect(last('/jobs')?.query.get('kind')).toBe('users.export'));
    expect(last('/jobs')?.query.get('status')).toBe('failed');
  });

  it('chưa có thông báo quyền riêng tư (404): mở form và phát hành được bản đầu tiên', async () => {
    const { calls } = start('/admin/system?tab=privacy', ['system:manage'], {
      'GET /privacy-notice': () => problem(404, 'not_found'),
      'PUT /privacy-notice': () => json({ version: 1, content: 'Nội dung', published_at: '2026-12-14T00:00:00Z' }),
    });
    const user = userEvent.setup();
    expect(await screen.findByText(/Chưa phát hành thông báo nào/)).toBeInTheDocument();
    await user.type(screen.getByRole('textbox'), 'Nội dung');
    await user.click(screen.getByRole('button', { name: /Phát hành/ }));
    await user.click(within(await screen.findByRole('dialog')).getAllByRole('button').at(-1)!);
    await waitFor(() => expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ content: 'Nội dung' }));
  });

  it('lỗi khác 404 vẫn là lỗi, không mở form trống', async () => {
    start('/admin/system?tab=privacy', ['system:manage'], { 'GET /privacy-notice': () => problem(500, 'internal') });
    expect(await screen.findByRole('button', { name: /Thử lại/ }, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.queryByText(/Chưa phát hành thông báo nào/)).toBeNull();
  });
});

describe('Cài đặt hệ thống', () => {
  it('thời gian chờ phiên nhập bằng phút, gửi lên bằng giây', async () => {
    const { calls } = start('/admin/system', ['system:manage'], {
      'GET /settings': () =>
        json({
          sections: {
            core: {
              password_policy: { min_length: 12 },
              session: { idle_timeout_seconds: 5400 },
              smtp: { host: 'mail.x.io', port: 587, from: 'a@x.io' },
              banner: { enabled: false, message: { vi: '', en: '' } },
              maintenance: { enabled: false, message: { vi: '', en: '' } },
            },
          },
          warnings: [],
        }),
      'PATCH /settings': () => json({ sections: {}, warnings: [] }),
    });
    const input = (await screen.findByLabelText(/Tự đăng xuất khi không hoạt động/)) as HTMLInputElement;
    await waitFor(() => expect(input.value).toBe('90'));
    fireEvent.change(input, { target: { value: '45' } });
    fireEvent.click(screen.getByRole('button', { name: 'Lưu' }));
    await waitFor(() => expect(calls.find((c) => c.method === 'PATCH')?.body.core.session).toEqual({ idle_timeout_seconds: 2700 }));
  });
});

describe('Trang chủ', () => {
  it('có reports:read: trang chủ là bảng báo cáo của lõi', async () => {
    const { calls } = start('/', ['reports:read'], { 'GET /reports': () => json({ items: [] }) });
    expect(await screen.findByRole('heading', { level: 1 }, { timeout: 5000 })).toBeInTheDocument();
    await waitFor(() => expect(calls.some((c) => c.method === 'GET' && c.path === '/reports')).toBe(true));
  });

  it('không có reports:read: lời chào và hướng dẫn, không gọi API báo cáo', async () => {
    const { calls } = start('/', []);
    expect(await screen.findByRole('heading', { level: 1, name: /Xin chào/ })).toBeInTheDocument();
    expect(screen.getByText(/chưa có quyền xem bảng báo cáo/)).toBeInTheDocument();
    expect(calls.filter((c) => c.path.startsWith('/reports'))).toEqual([]);
  });

  it('không có reports:read: lối tắt chỉ tới trang người dùng được mở', async () => {
    start('/', ['role:manage']);
    const nav = await screen.findByRole('navigation', { name: 'Lối tắt' }, { timeout: 5000 });
    expect(within(nav).getByRole('link', { name: 'Cài đặt cá nhân' })).toHaveAttribute('href', '/settings/profile');
    expect(within(nav).getByRole('link', { name: /Vai trò|Phân quyền/ })).toHaveAttribute('href', '/admin/rbac');
    expect(within(nav).queryByRole('link', { name: 'Người dùng và nhóm' })).toBeNull();
  });
});

describe('Đăng nhập', () => {
  it('đưa focus tới lỗi đăng nhập và giữ đường dẫn đặt lại mật khẩu', async () => {
    start('/login', null, {
      'GET /auth/sso/providers': () => json({ mode: 'off', providers: [] }),
      'POST /auth/sessions': () => problem(401, 'invalid_credentials'),
    });
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText('Email'), 'a@example.org');
    await user.type(screen.getByLabelText('Mật khẩu'), 'bad-password');
    await user.click(screen.getByRole('button', { name: 'Đăng nhập' }));
    const summary = await screen.findByTestId('wk-form-error-summary');
    expect(summary.parentElement).toHaveFocus();
    expect(screen.getByRole('button', { name: /Quên mật khẩu/ })).toBeEnabled();
  });

  it('đăng nhập bị chặn (429): hiện thời gian còn phải chờ và khoá nút', async () => {
    start('/login', null, {
      'GET /auth/sso/providers': () => json({ mode: 'off', providers: [] }),
      'POST /auth/sessions': () =>
        new Response(JSON.stringify({ type: 'about:blank', title: 'rate_limited', status: 429, code: 'rate_limited', request_id: 'r' }), {
          status: 429,
          headers: { 'Content-Type': 'application/problem+json', 'Retry-After': '90' },
        }),
    });
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText('Email'), 'a@example.org');
    await user.type(screen.getByLabelText('Mật khẩu'), 'bad-password');
    await user.click(screen.getByRole('button', { name: 'Đăng nhập' }));
    expect(await screen.findByText(/Hãy thử lại sau 1:(30|29)\./)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Đăng nhập' })).toBeDisabled();
  });

  it('nhãn môi trường lấy từ API công khai, không gọi /meta khi chưa đăng nhập', async () => {
    const { calls } = start('/login', null, {
      'GET /auth/sso/providers': () => json({ mode: 'off', providers: [], deploy_env: 'staging' }),
    });
    expect(await screen.findByText(/staging/i)).toBeInTheDocument();
    expect(calls.some((c) => c.path === '/meta')).toBe(false);
    expect(calls.filter((c) => c.path === '/auth/sso/providers')).toHaveLength(1);
  });
});
