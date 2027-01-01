import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from './index';
import { parseInviteList } from './pages/admin/users/BatchInviteDialog';
import { renderTemplatePreview } from './pages/admin/system/EmailTemplatesSection';

type Call = { method: string; path: string; body: unknown; headers: Record<string, string> };

const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  });

const baseUser = { id: 'u2', email: 'bob@x.io', name: 'Bob', status: 'disabled', locale: 'vi', created_at: '2026-01-01T00:00:00Z' };

function setup(opts: { baseUrl?: string; entry: string; permissions: string[]; user?: Record<string, unknown>; extra?: Record<string, (c: Call) => Response> }) {
  const calls: Call[] = [];
  const user = { ...baseUser, ...(opts.user ?? {}) };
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
    if (method === 'GET' && path === '/users/u2') return json(user, 200, { ETag: '"v3"' });
    if (method === 'GET' && path === '/users') return json({ items: [user], total_size: 1 });
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (method === 'GET') return json({ items: [] });
    return json(user);
  };
  const { App } = createApp({
    modules: [],
    brand: { name: 'T' },
    apiClient: createApiClient({ baseUrl: opts.baseUrl, fetchImpl: fetchImpl as typeof fetch }),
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

const find = (calls: Call[], method: string, path: string) => calls.find((c) => c.method === method && c.path === path);
const ifMatch = (c?: Call) => c?.headers['If-Match'];

describe('I2c: người dùng', () => {
  it('bật lại user bị vô hiệu hoá: POST :enable kèm If-Match từ ETag', async () => {
    const { calls } = setup({ entry: '/admin/iam?user=u2', permissions: ['user:manage'] });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Thêm thao tác' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Bật lại tài khoản' }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: 'Bật lại tài khoản' }));
    await waitFor(() => expect(find(calls, 'POST', '/users/u2:enable')).toBeTruthy());
    expect(ifMatch(find(calls, 'POST', '/users/u2:enable'))).toBe('"v3"');
  });

  it('gửi link đặt lại mật khẩu cho user đang hoạt động', async () => {
    const { calls } = setup({ entry: '/admin/iam?user=u2', permissions: ['user:manage'], user: { status: 'active' } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Thêm thao tác' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Gửi link đặt lại mật khẩu' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Gửi link đặt lại mật khẩu' }));
    await waitFor(() => expect(find(calls, 'POST', '/users/u2:sendPasswordReset')).toBeTruthy());
  });

  it('gửi lại và huỷ lời mời cho user invited', async () => {
    const { calls } = setup({ entry: '/admin/iam?user=u2', permissions: ['user:manage'], user: { status: 'invited' } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Thêm thao tác' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Gửi lại lời mời' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Gửi lại lời mời' }));
    await waitFor(() => expect(ifMatch(find(calls, 'POST', '/users/u2:resendInvitation'))).toBe('"v3"'));
    await user.click(await screen.findByRole('button', { name: 'Thêm thao tác' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Huỷ lời mời' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Huỷ lời mời' }));
    await waitFor(() => expect(find(calls, 'POST', '/users/u2:revokeInvitation')).toBeTruthy());
  });

  it('ẩn danh hoá cần 2 bước, gõ đúng email, gửi If-Match', async () => {
    const { calls } = setup({ entry: '/admin/iam?user=u2', permissions: ['user:manage'] });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Thêm thao tác' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Ẩn danh hoá' }));
    const dialog = await screen.findByRole('dialog');
    const next = within(dialog).getByRole('button', { name: 'Tiếp tục' });
    expect(next).toBeDisabled();
    await user.type(within(dialog).getByRole('textbox'), 'Yêu cầu xoá dữ liệu');
    await user.click(next);
    const confirm = within(dialog).getByRole('button', { name: 'Ẩn danh hoá' });
    expect(confirm).toBeDisabled();
    await user.type(within(dialog).getByRole('textbox'), 'sai@x.io');
    expect(confirm).toBeDisabled();
    await user.clear(within(dialog).getByRole('textbox'));
    await user.type(within(dialog).getByRole('textbox'), 'BOB@x.io');
    await user.click(confirm);
    await waitFor(() => expect(find(calls, 'POST', '/users/u2:anonymize')).toBeTruthy());
    const c = find(calls, 'POST', '/users/u2:anonymize');
    expect(c?.body).toEqual({ reason: 'Yêu cầu xoá dữ liệu' });
    expect(ifMatch(c)).toBe('"v3"');
  });

  it('ẩn danh hoá không hiện khi user chưa bị vô hiệu hoá hoặc thiếu quyền', async () => {
    setup({ entry: '/admin/iam?user=u2', permissions: ['user:manage'], user: { status: 'active' } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Thêm thao tác' }));
    await screen.findByRole('menuitem', { name: 'Đặt lại MFA' });
    expect(screen.queryByRole('menuitem', { name: 'Ẩn danh hoá' })).toBeNull();
  });

  it('tab Liên kết SSO: gỡ liên kết gửi DELETE kèm If-Match theo version', async () => {
    const { calls } = setup({
      entry: '/admin/iam?user=u2',
      permissions: ['user:manage'],
      extra: {
        'GET /users/u2/identities': () =>
          json({ items: [{ id: 'i1', version: 4, provider_id: 'corp-okta', issuer: 'https://idp', subject: 'sub-1', email_at_link: 'bob@x.io', linked_at: '2026-01-01T00:00:00Z' }] }),
        'DELETE /users/u2/identities/i1': () => new Response(null, { status: 204 }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: 'Liên kết SSO' }));
    expect(await screen.findByText('corp-okta')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Gỡ liên kết' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /Xác nhận/ }));
    await waitFor(() => expect(find(calls, 'DELETE', '/users/u2/identities/i1')).toBeTruthy());
    expect(ifMatch(find(calls, 'DELETE', '/users/u2/identities/i1'))).toBe('"v4"');
  });

  it('parseInviteList: email, tên, trùng và email sai', () => {
    const rows = parseInviteList('an@x.io, Nguyễn An\nbinh@x.io\nAN@x.io\nhỏng\n\n');
    expect(rows.map((r) => [r.email, r.name, r.error])).toEqual([
      ['an@x.io', 'Nguyễn An', undefined],
      ['binh@x.io', 'binh', undefined],
      ['AN@x.io', 'AN', 'duplicate'],
      ['hỏng', 'hỏng', 'invalidEmail'],
    ]);
  });

  it('mời hàng loạt: xem trước, gửi, hiện kết quả từng dòng', async () => {
    const { calls } = setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      extra: { 'POST /users:batchInvite': () => json({ items: [] }, 201) },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Mời hàng loạt' }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('textbox'));
    await user.paste('an@x.io, An\nhỏng');
    await user.click(within(dialog).getByRole('button', { name: 'Xem trước' }));
    expect(within(dialog).getByText('Email không hợp lệ')).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: /Mời 2 người/ })).toBeDisabled();
    await user.click(within(dialog).getByRole('button', { name: 'Quay lại' }));
    await user.clear(within(dialog).getByRole('textbox'));
    await user.click(within(dialog).getByRole('textbox'));
    await user.paste('an@x.io, An\nbinh@x.io');
    await user.click(within(dialog).getByRole('button', { name: 'Xem trước' }));
    await user.click(within(dialog).getByRole('button', { name: 'Mời 2 người' }));
    expect(await within(dialog).findByText('Đã mời 2 người.')).toBeInTheDocument();
    expect(within(dialog).getAllByText('Đã mời')).toHaveLength(2);
    const c = find(calls, 'POST', '/users:batchInvite');
    expect(c?.body).toEqual({ items: [{ email: 'an@x.io', name: 'An' }, { email: 'binh@x.io', name: 'binh' }] });
    expect(c?.headers['Idempotency-Key']).toBeTruthy();
  });

  it('mời hàng loạt: 422 theo dòng hiện lỗi từng dòng', async () => {
    setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      extra: {
        'POST /users:batchInvite': () =>
          json({ type: 'x', title: 'Invalid', status: 422, code: 'VALIDATION_FAILED', errors: [{ pointer: '/items/1/email', code: 'duplicate', message: 'email already exists' }] }, 422),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Mời hàng loạt' }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('textbox'));
    await user.paste('an@x.io\nbinh@x.io');
    await user.click(within(dialog).getByRole('button', { name: 'Xem trước' }));
    await user.click(within(dialog).getByRole('button', { name: 'Mời 2 người' }));
    expect(await within(dialog).findByText('Giá trị bị trùng.')).toBeInTheDocument(); // O2: dịch theo errors[].code
    expect(within(dialog).getByText(/Không ai được mời/)).toBeInTheDocument();
  });
});

describe('I2c: hồ sơ cá nhân', () => {
  it('trang xác nhận đổi email gọi POST /auth/email-change-confirmations khi bấm xác nhận (một lần)', async () => {
    const { calls } = setup({
      entry: '/email/tok-0123456789abcdef',
      permissions: [],
      extra: { 'POST /auth/email-change-confirmations': () => new Response(null, { status: 204 }) },
    });
    const btn = await screen.findByRole('button', { name: /Xác nhận đổi email/ });
    // R2-S6: mở link không được tự POST; phải bấm xác nhận.
    expect(calls.filter((c) => c.path === '/auth/email-change-confirmations')).toHaveLength(0);
    fireEvent.click(btn);
    await waitFor(() => expect(find(calls, 'POST', '/auth/email-change-confirmations')).toBeTruthy());
    expect(calls.filter((c) => c.path === '/auth/email-change-confirmations')).toHaveLength(1);
    expect(find(calls, 'POST', '/auth/email-change-confirmations')?.body).toEqual({ token: 'tok-0123456789abcdef' });
    expect(find(calls, 'POST', '/auth/email-change-confirmations')?.headers['Idempotency-Key']).toBeUndefined();
  });

  it('tải dữ liệu cá nhân theo đường dẫn API của ứng dụng', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    try {
      setup({ entry: '/settings/profile', permissions: [], baseUrl: '/company/api/v1/' });
      await userEvent.setup().click(await screen.findByRole('button', { name: 'Tải dữ liệu cá nhân' }));
      expect(open).toHaveBeenCalledWith('/company/api/v1/me/personal-data', '_blank', 'noopener,noreferrer');
    } finally {
      open.mockRestore();
    }
  });

  it('đổi email: POST /me/email-changes', async () => {
    const { calls } = setup({
      entry: '/settings/profile',
      permissions: [],
      extra: { 'POST /me/email-changes': () => new Response(null, { status: 202 }) },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Đổi email' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText(/Email mới/), 'moi@x.io');
    await user.click(within(dialog).getByRole('button', { name: 'Gửi liên kết xác nhận' }));
    expect(await within(dialog).findByText(/Đã gửi liên kết xác nhận tới moi@x.io/)).toBeInTheDocument();
    expect(find(calls, 'POST', '/me/email-changes')?.body).toEqual({ new_email: 'moi@x.io' });
  });

  it('đổi email từ chối admin@localhost ngay trên UI trước khi gọi API', async () => {
    const { calls } = setup({
      entry: '/settings/profile',
      permissions: [],
      extra: { 'POST /me/email-changes': () => new Response(null, { status: 202 }) },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Đổi email' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText(/Email mới/), 'admin@localhost');
    await user.click(within(dialog).getByRole('button', { name: 'Gửi liên kết xác nhận' }));
    expect(await within(dialog).findByText('Email không hợp lệ')).toBeInTheDocument();
    expect(find(calls, 'POST', '/me/email-changes')).toBeUndefined();
  });

  it('lịch sử đăng nhập hiện ở tab Bảo mật', async () => {
    setup({
      entry: '/settings/security',
      permissions: [],
      extra: {
        'GET /me/login-history': () => json({ items: [{ occurred_at: '2026-12-01T00:00:00Z', ip: '10.1.2.3', user_agent: 'Firefox/130', method: 'password' }] }),
      },
    });
    expect(await screen.findByText('10.1.2.3')).toBeInTheDocument();
    expect(screen.getByText('Firefox 130')).toBeInTheDocument();
  });

  it('tuỳ chọn thông báo theo loại: PATCH chỉ loại đã đổi; loại bắt buộc bị khoá', async () => {
    const { calls } = setup({
      entry: '/settings/notifications',
      permissions: [],
      extra: {
        'GET /me/notification-preferences': () =>
          json({
            items: [
              { type: 'core.job_finished', label: { vi: 'Tác vụ nền hoàn tất' }, is_in_app_enabled: true, is_email_enabled: false, is_digest_enabled: false },
              { type: 'security.password_changed', label: { vi: 'Đổi mật khẩu' }, is_in_app_enabled: true, is_email_enabled: true, is_digest_enabled: false, is_mandatory: true },
            ],
          }),
        'PATCH /me/notification-preferences': () => json({ items: [] }),
      },
    });
    const user = userEvent.setup();
    const sw = await screen.findByRole('switch', { name: 'core.job_finished Email' });
    expect(screen.getByRole('switch', { name: 'security.password_changed Email' })).toBeDisabled();
    await user.click(sw);
    await waitFor(() => expect(find(calls, 'PATCH', '/me/notification-preferences')).toBeTruthy());
    expect(find(calls, 'PATCH', '/me/notification-preferences')?.body).toEqual({ preferences: [{ type: 'core.job_finished', is_email_enabled: true }] });
  });

  it('đổi tên bộ lọc đã lưu: PATCH kèm If-Match', async () => {
    const { calls } = setup({
      entry: '/settings/filters',
      permissions: [],
      extra: {
        'GET /me/saved-filters': () => json({ items: [{ id: 'sf1', name: 'Cũ', target: 'admin.users', query: 'status=active', is_shared: false, owner_user_id: 'u1', version: 2 }] }),
        'PATCH /me/saved-filters/sf1': () => json({ id: 'sf1', name: 'Mới' }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Đổi tên' }));
    const dialog = await screen.findByRole('dialog');
    const input = within(dialog).getByRole('textbox');
    await user.clear(input);
    await user.type(input, 'Mới');
    await user.click(within(dialog).getByRole('button', { name: /^Lưu$/ }));
    await waitFor(() => expect(find(calls, 'PATCH', '/me/saved-filters/sf1')).toBeTruthy());
    const c = find(calls, 'PATCH', '/me/saved-filters/sf1');
    expect(c?.body).toEqual({ name: 'Mới' });
    expect(ifMatch(c)).toBe('"v2"');
  });
});

describe('I2c: hệ thống', () => {
  it('renderTemplatePreview thay biến bằng dữ liệu mẫu', () => {
    expect(renderTemplatePreview('Chào {{ name }}, {{unknown}}')).toBe('Chào Nguyễn Văn A, [unknown]');
  });

  it('mẫu email: liệt kê, sửa theo locale (PUT kèm If-Match), có xem trước', async () => {
    const { calls } = setup({
      entry: '/admin/system?tab=email-templates',
      permissions: ['system:manage'],
      extra: {
        'GET /email-templates': () => json({ items: [{ code: 'core.invitation', locale: 'vi', subject: 'Mời {{name}}', body_text: 'Xin chào {{name}}', body_html: '', version: 5, updated_at: '2026-12-01T00:00:00Z' }] }),
        'PUT /email-templates/core.invitation/vi': () => json({ code: 'core.invitation', locale: 'vi', subject: 'Mời', body_text: 'x' }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Sửa' }));
    await user.click(await screen.findByRole('button', { name: 'Xem trước' }));
    const preview = await screen.findByTestId('template-preview');
    expect(within(preview).getByText('Mời Nguyễn Văn A')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /^Lưu$/ }));
    await waitFor(() => expect(find(calls, 'PUT', '/email-templates/core.invitation/vi')).toBeTruthy());
    expect(ifMatch(find(calls, 'PUT', '/email-templates/core.invitation/vi'))).toBe('"v5"');
  });

  it('thông báo quyền riêng tư: phát hành bản mới sau xác nhận', async () => {
    const { calls } = setup({
      entry: '/admin/system?tab=privacy',
      permissions: ['system:manage'],
      extra: {
        'GET /privacy-notice': () => json({ version: 2, content: 'Nội dung cũ', published_at: '2026-12-01T00:00:00Z' }),
        'PUT /privacy-notice': () => json({ version: 3, content: 'Nội dung mới', published_at: '2026-12-11T00:00:00Z' }),
      },
    });
    const user = userEvent.setup();
    const box = await screen.findByLabelText(/Nội dung/);
    await waitFor(() => expect(box).toHaveValue('Nội dung cũ'));
    expect(screen.getByRole('button', { name: 'Phát hành phiên bản mới' })).toBeDisabled();
    await user.clear(box);
    await user.type(box, 'Nội dung mới');
    await user.click(screen.getByRole('button', { name: 'Phát hành phiên bản mới' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /Xác nhận/ }));
    await waitFor(() => expect(find(calls, 'PUT', '/privacy-notice')?.body).toEqual({ content: 'Nội dung mới' }));
  });

  it('dùng phiên bản trong danh sách khi chạy lại hoặc huỷ job, chỉ cho huỷ job hỗ trợ', async () => {
    const common = { module: 'core', progress: { total: 100, processed: 0 }, created_at: '2026-12-01T00:00:00Z' };
    const jobs = [
      { ...common, id: 'j1', kind: 'export.run', status: 'failed', version: 5, is_cancellable: false },
      { ...common, id: 'j2', kind: 'import.run', status: 'queued', version: 9, is_cancellable: true },
      { ...common, id: 'j3', kind: 'notify.send_email', status: 'running', version: 2, is_cancellable: false },
    ];
    const { calls } = setup({
      entry: '/admin/system?tab=jobs',
      permissions: ['system:manage'],
      extra: {
        'GET /jobs': () => json({ items: jobs }),
        'POST /datasets/core.jobs:query': () => json({ rows: [] }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Chạy lại' }));
    const running = screen.getByRole('row', { name: /notify\.send_email/ });
    expect(within(running).queryByRole('button', { name: 'Huỷ tác vụ' })).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Huỷ tác vụ' }));
    await waitFor(() => expect(ifMatch(find(calls, 'POST', '/jobs/j2:cancel'))).toBe('"v9"'));
    expect(ifMatch(find(calls, 'POST', '/jobs/j1:retry'))).toBe('"v5"');
    expect(calls.some((c) => c.method === 'GET' && c.path.startsWith('/jobs/'))).toBe(false);
  });

  it('mô tả riêng hai lịch sử nhập và xuất khi chưa có dữ liệu', async () => {
    setup({ entry: '/admin/system?tab=data-history', permissions: ['system:manage'] });
    expect(await screen.findByText(/Chưa có lượt nhập CSV/)).toBeVisible();
    expect(await screen.findByText(/Chưa có lượt xuất chạy nền/)).toBeVisible();
  });

  it('chi tiết job: GET /jobs/{id}', async () => {
    const { calls } = setup({
      entry: '/admin/system?tab=jobs',
      permissions: ['system:manage'],
      extra: {
        'GET /jobs': () => json({ items: [{ id: 'j1', kind: 'export', module: 'core', status: 'failed', progress: { total: 10, processed: 4 }, created_at: '2026-12-01T00:00:00Z' }] }),
        'GET /jobs/j1': () => json({ id: 'j1', kind: 'export', module: 'core', status: 'failed', progress: { total: 10, processed: 4 }, created_at: '2026-12-01T00:00:00Z', error: { type: 'x', title: 'Internal server error', status: 500, code: 'internal', detail: 'out of memory' } }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Chi tiết' }));
    expect(await screen.findByText('Có lỗi phía máy chủ. Hãy thử lại sau.')).toBeInTheDocument(); // O2: dịch theo code
    expect(screen.getByText('out of memory')).toHaveAttribute('lang', 'en');
    expect(screen.getByText(/4\/10 \(40%\)/)).toBeInTheDocument();
    expect(find(calls, 'GET', '/jobs/j1')).toBeTruthy();
  });

  it('lịch sử nhập/xuất: huỷ phiên nhập và có nút tải file xuất', async () => {
    const { calls } = setup({
      entry: '/admin/system?tab=data-history',
      permissions: ['system:manage'],
      extra: {
        'GET /imports': () => json({ items: [{ id: 'im1', kind: 'users', mode: 'upsert', status: 'ready', summary: { to_create: 2, to_update: 1, unchanged: 0, errors: 0 }, created_by: 'u1', created_at: '2026-12-01T00:00:00Z', expires_at: '2026-12-02T00:00:00Z' }] }),
        'GET /imports/im1': () => json({ id: 'im1', status: 'ready' }, 200, { ETag: '"v1"' }),
        'POST /imports/im1:cancel': () => json({ id: 'im1', status: 'cancelled' }),
        'GET /exports': () => json({ items: [{ id: 'ex1', kind: 'users', format: 'csv', status: 'succeeded', row_count: 7, created_by: 'u1', created_at: '2026-12-01T00:00:00Z', expires_at: '2026-12-02T00:00:00Z' }] }),
      },
    });
    const user = userEvent.setup();
    expect(await screen.findByRole('button', { name: 'Tải xuống' })).toBeInTheDocument();
    await user.click(await screen.findByRole('button', { name: 'Huỷ nhập' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /Xác nhận/ }));
    await waitFor(() => expect(find(calls, 'POST', '/imports/im1:cancel')).toBeTruthy());
    expect(ifMatch(find(calls, 'POST', '/imports/im1:cancel'))).toBe('"v1"');
  });
});
