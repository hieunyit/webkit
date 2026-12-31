import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { axe } from 'vitest-axe';
import { I18nextProvider } from 'react-i18next';
import { createApiClient, createWebkitI18n } from '@hieunyit/webkit-core';
import { createApp } from './index';
import { RecoveryCodesList } from './pages/auth/RecoveryCodesList';

// O4 (EXTERNAL-5 phần 2 C3): chọn chủ thể có tìm kiếm, Ctrl+K bàn phím/lỗi, Inbox cập nhật chấm ngay,
// mã khôi phục copy/tải, link chính sách ở trang đăng nhập.

type Call = { method: string; path: string; search: string; body: any; headers: Record<string, string> };
type Handler = (c: Call) => Response | Promise<Response>;

const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  });
const problem = (status: number) => json({ type: 'about:blank', title: 'Boom', status, code: 'internal', request_id: 'r' }, status);

const role = { id: 'r2', name: 'Vận hành', permissions: ['user:manage'], is_system: false };
const alice = { id: '11111111-1111-4111-8111-111111111111', name: 'Alice Nguyen', email: 'alice@x.io', status: 'active', created_at: '2026-01-01T00:00:00Z' };
const bob = { id: '22222222-2222-4222-8222-222222222222', name: 'Bob Tran', email: 'bob@x.io', status: 'active', created_at: '2026-01-01T00:00:00Z' };

function setup(entry: string, extra: Record<string, Handler> = {}, opts: { permissions?: string[]; brand?: Record<string, unknown>; anonymous?: boolean } = {}) {
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const call: Call = {
      method,
      path,
      search: url.search,
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
      headers: (init?.headers ?? {}) as Record<string, string>,
    };
    calls.push(call);
    const h = extra[`${method} ${path}`];
    if (h) return h(call);
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (method === 'GET' && path === '/roles') return json({ items: [role] });
    if (method === 'GET' && path === '/users') return json({ items: [alice, bob].filter((u) => u.name.toLowerCase().includes((url.searchParams.get('q') ?? '').toLowerCase())) });
    if (method === 'GET') return json({ items: [] });
    return json({}, 201);
  };
  const { App, i18n } = createApp({
    modules: [],
    brand: { name: 'T', ...(opts.brand ?? {}) } as never,
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: [entry] }),
    initialAuth: opts.anonymous
      ? { skipInitialFetch: true }
      : {
          skipInitialFetch: true,
          session: { id: 's1', status: 'active', csrf_token: 'c' },
          user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
          permissions: opts.permissions ?? ['role:manage', 'member:manage'],
        },
  });
  const { container } = render(<App />);
  return { calls, container, i18n };
}

afterEach(() => vi.restoreAllMocks());

const AXE = { rules: { 'color-contrast': { enabled: false }, region: { enabled: false } } };
async function expectNoA11yViolations(el: Element) {
  const r = await axe(el, AXE);
  expect(r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([]);
}

describe('O4: gán vai trò chọn chủ thể bằng ô tìm kiếm', () => {
  it('gõ tên → ↓/Enter chọn → Enter gửi form với đúng UUID; không còn ô gõ UUID trần; axe sạch', async () => {
    const { calls } = setup('/admin/rbac?tab=bindings');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Gán vai trò/ }));
    const dlg = await screen.findByRole('dialog');
    // Là <form> thật: Enter gửi được.
    expect(dlg.querySelector('form')).not.toBeNull();
    const combo = within(dlg).getByRole('combobox', { name: /Mã chủ thể/ });
    await user.type(combo, 'bo');
    const option = await within(dlg).findByRole('option', { name: /Bob Tran/ });
    expect(option).toBeInTheDocument();
    expect(calls.some((c) => c.path === '/users' && c.search.includes('q=bo'))).toBe(true);
    await user.keyboard('{ArrowDown}');
    await user.keyboard('{Enter}');
    // Enter trong combobox chỉ chọn, không gửi form.
    expect(calls.some((c) => c.method === 'POST')).toBe(false);
    const picked = await within(dlg).findByTestId('wk-subject-picked');
    expect(picked).toHaveTextContent('Bob Tran');
    expect(picked).not.toHaveTextContent(bob.id); // the name, not the id
    await expectNoA11yViolations(dlg);
    await user.selectOptions(within(dlg).getByRole('combobox', { name: /Vai trò/ }), 'r2');
    await user.type(within(dlg).getByLabelText(/Hết hạn lúc/), '2030-01-01T10:00{Enter}');
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.path === '/role-bindings')).toBe(true));
    const post = calls.find((c) => c.method === 'POST' && c.path === '/role-bindings')!;
    expect(post.body).toMatchObject({ subject_type: 'user', subject_id: bob.id, role_id: 'r2' });
  });

  it('dán UUID vẫn dùng được (nhóm), không gọi API tìm', async () => {
    const gid = '33333333-3333-4333-8333-333333333333';
    const { calls } = setup('/admin/rbac?tab=bindings');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Gán vai trò/ }));
    const dlg = await screen.findByRole('dialog');
    await user.selectOptions(within(dlg).getByRole('combobox', { name: /Loại chủ thể/ }), 'group');
    await user.click(within(dlg).getByRole('combobox', { name: /Mã chủ thể/ }));
    await user.paste(gid);
    await user.click(await within(dlg).findByRole('option', { name: new RegExp(gid) }));
    expect(within(dlg).getByTestId('wk-subject-picked')).toHaveTextContent('Đã chọn theo ID');
    expect(within(dlg).getByTestId('wk-subject-picked')).not.toHaveTextContent(gid);
    expect(calls.some((c) => c.path === '/groups' && c.search.includes('q='))).toBe(false);
  });
});

describe('O4: Ctrl+K', () => {
  const results = [
    { id: 'a', module: 'core', title: 'Alice Nguyen', subtitle: 'alice@x.io', link_path: '/admin/iam?tab=users' },
    { id: 'b', module: 'core', title: 'Bob Tran', subtitle: 'bob@x.io', link_path: '/inbox' },
  ];

  it('↑/↓ đổi mục đang chọn (aria-activedescendant), Enter điều hướng; danh sách có giới hạn chiều cao', async () => {
    setup('/', { 'GET /search': () => json({ items: results }) });
    const user = userEvent.setup();
    await screen.findByRole('button', { name: /Hộp thư|thông báo/i });
    await user.keyboard('{Control>}k{/Control}');
    const dlg = await screen.findByRole('dialog');
    const input = within(dlg).getByRole('combobox');
    await user.type(input, 'al');
    const list = await within(dlg).findByRole('listbox');
    expect(list.className).toMatch(/max-h-/);
    expect(list.className).toMatch(/overflow-y-auto/);
    const opts = within(list).getAllByRole('option');
    expect(opts[0]).toHaveAttribute('aria-selected', 'true');
    await user.keyboard('{ArrowDown}');
    expect(opts[1]).toHaveAttribute('aria-selected', 'true');
    expect(input).toHaveAttribute('aria-activedescendant', opts[1]!.id);
    await user.keyboard('{ArrowUp}{ArrowUp}');
    expect(opts[1]).toHaveAttribute('aria-selected', 'true');
    await expectNoA11yViolations(dlg);
    await user.keyboard('{Enter}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(await screen.findByRole('heading', { level: 1, name: 'Hộp thông báo' })).toBeInTheDocument();
  });

  it('API lỗi: hiện trạng thái lỗi + Thử lại thay vì "không có kết quả"', async () => {
    let fail = true;
    setup('/', { 'GET /search': () => (fail ? problem(500) : json({ items: results })) });
    const user = userEvent.setup();
    await screen.findByRole('button', { name: /Hộp thư|thông báo/i });
    await user.keyboard('{Control>}k{/Control}');
    const dlg = await screen.findByRole('dialog');
    await user.type(within(dlg).getByRole('combobox'), 'al');
    expect(await within(dlg).findByTestId('wk-global-search-error')).toBeInTheDocument();
    expect(within(dlg).queryByText('Không có kết quả phù hợp')).toBeNull();
    fail = false;
    await user.click(within(dlg).getByRole('button', { name: 'Thử lại' }));
    expect(await within(dlg).findByRole('option', { name: /Alice Nguyen/ })).toBeInTheDocument();
  });
});

describe('O4: Inbox cập nhật chấm chưa đọc ngay', () => {
  it('tải lại nội dung thông báo khi đổi ngôn ngữ', async () => {
    const { i18n } = setup('/inbox', {
      'GET /me/notifications': ({ headers }) => {
        const english = headers['Accept-Language'] === 'en';
        return json({ items: [{
          id: 'n1', type: 'security.password_changed', is_read: false, created_at: '2026-01-01T00:00:00Z',
          title: english ? 'Password changed' : 'Đã đổi mật khẩu',
          body: english ? 'Your password changed.' : 'Mật khẩu của bạn vừa thay đổi.',
        }] });
      },
    });
    expect(await screen.findByText('Đã đổi mật khẩu', { exact: true })).toBeInTheDocument();

    await act(async () => { await i18n.changeLanguage('en'); });

    expect(await screen.findByText('Your password changed.')).toBeInTheDocument();
    expect(screen.queryByText('Mật khẩu của bạn vừa thay đổi.')).toBeNull();
  });

  it('hiển thị tên dễ hiểu cho tác vụ gửi email trong thông báo cũ', async () => {
    setup('/inbox', {
      'GET /me/notifications': () => json({ items: [{
        id: 'n1', type: 'core.job_finished', is_read: true,
        title: 'Tác vụ hoàn tất: notify.send_email', created_at: '2026-01-01T00:00:00Z',
      }] }),
    });
    expect(await screen.findByText('Tác vụ hoàn tất: Gửi email')).toBeVisible();
    expect(screen.queryByText('Tác vụ hoàn tất: notify.send_email')).not.toBeInTheDocument();
  });

  it('đánh dấu đã đọc → refetch số chưa đọc ngay, chấm tắt (không chờ poll 60s)', async () => {
    let unread = 1;
    const note = { id: 'n1', type: 'system', title: 'Hello', is_read: false, created_at: '2026-01-01T00:00:00Z' };
    const { calls } = setup('/inbox', {
      'GET /me/notifications:count': () => json({ unread_count: unread }),
      'GET /me/notifications': () => json({ items: [{ ...note, is_read: unread === 0 }] }),
      'POST /me/notifications:markRead': () => {
        unread = 0;
        return new Response(null, { status: 204 });
      },
    });
    const user = userEvent.setup();
    expect(await screen.findByTestId('wk-unread-badge')).toBeInTheDocument();
    const before = calls.filter((c) => c.path === '/me/notifications:count').length;
    await user.click(await screen.findByRole('button', { name: /Đánh dấu đã đọc/ }));
    await waitFor(() => expect(screen.queryByTestId('wk-unread-badge')).toBeNull());
    expect(calls.filter((c) => c.path === '/me/notifications:count').length).toBeGreaterThan(before);
  });
});

describe('O4: mã khôi phục', () => {
  const codes = ['aaaa-1111', 'bbbb-2222', 'cccc-3333', 'dddd-4444'];
  const renderList = async () => {
    const i18n = createWebkitI18n('vi');
    return render(
      <I18nextProvider i18n={i18n}>
        <RecoveryCodesList codes={codes} />
      </I18nextProvider>,
    );
  };

  it('Sao chép tất cả ghi đủ mã vào clipboard; axe sạch', async () => {
    const user = userEvent.setup();
    const writeText = vi.fn().mockResolvedValue(undefined);
    const { container } = await renderList();
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    await user.click(screen.getByRole('button', { name: 'Sao chép tất cả' }));
    expect(writeText).toHaveBeenCalledWith(codes.join('\n'));
    expect(await screen.findByText('Đã sao chép mã khôi phục')).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });

  it('Tải .txt tạo file recovery-codes.txt chứa các mã', async () => {
    const user = userEvent.setup();
    let blob: Blob | null = null;
    const create = vi.fn((b: Blob) => {
      blob = b;
      return 'blob:x';
    });
    Object.assign(URL, { createObjectURL: create, revokeObjectURL: vi.fn() });
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      expect(this.download).toBe('recovery-codes.txt');
    });
    await renderList();
    await user.click(screen.getByRole('button', { name: 'Tải .txt' }));
    expect(click).toHaveBeenCalled();
    const text = await new Promise<string>((resolve) => {
      const r = new FileReader();
      r.onload = () => resolve(String(r.result));
      r.readAsText(blob as unknown as Blob);
    });
    for (const c of codes) expect(text).toContain(c);
  });
});

describe('O4: trang đăng nhập', () => {
  it('link chính sách là <a> thật khi cấu hình brand.privacyPolicyUrl', async () => {
    setup('/login', {}, { anonymous: true, brand: { privacyPolicyUrl: 'https://example.com/privacy' } });
    const link = await screen.findByRole('link', { name: 'thông báo xử lý dữ liệu cá nhân' });
    expect(link).toHaveAttribute('href', 'https://example.com/privacy');
    expect(link).toHaveAttribute('rel', expect.stringContaining('noopener'));
  });

  it('không cấu hình hoặc URL không an toàn: không hiện link giả', async () => {
    setup('/login', {}, { anonymous: true, brand: { privacyPolicyUrl: 'javascript:alert(1)' } });
    await screen.findByRole('button', { name: 'Đăng nhập' });
    expect(screen.queryByTestId('wk-privacy-link')).toBeNull();
  });
});

describe('O4: EnrollMfa', () => {
  it('không còn nút passkey trỏ nhầm /login/mfa; sau khi xác nhận có danh sách mã kèm copy/tải và lối thêm passkey', async () => {
    setup(
      '/login/enroll',
      {
        'POST /auth/sessions/current:enrollMfa': () => json({ secret: 'JBSWY3DPEHPK3PXP', otpauth_uri: 'otpauth://totp/T:a?secret=JBSWY3DPEHPK3PXP' }),
        'POST /auth/sessions/current:confirmMfa': () =>
          json({ id: 's1', status: 'mfa_enrollment_required', csrf_token: 'c', recovery_codes: ['aaaa-1111', 'bbbb-2222'] }),
      },
      { anonymous: true },
    );
    const user = userEvent.setup();
    expect(await screen.findByTestId('enroll-passkey-hint')).toHaveTextContent(/Cài đặt › Bảo mật/);
    expect(screen.queryByRole('button', { name: /passkey/i })).toBeNull();
    await screen.findByTestId('enroll-secret');
    await user.click(screen.getAllByRole('textbox')[0]!);
    await user.keyboard('123456');
    await user.click(screen.getByRole('button', { name: /Xác nhận/ }));
    const list = await screen.findByTestId('wk-recovery-codes');
    expect(list).toHaveTextContent('aaaa-1111');
    expect(screen.getByRole('button', { name: 'Sao chép tất cả' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Tải .txt' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Thêm passkey ngay' })).toBeInTheDocument();
  });
});
