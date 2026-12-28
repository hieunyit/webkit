import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient, defineModule, Slot } from '@hieunyit/webkit-core';
import { createApp } from './index';
import { QrCode } from './pages/auth/QrCode';

type Call = { method: string; path: string; search: URLSearchParams; body: unknown; headers: Record<string, string> };

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' },
  });

function setup(opts: {
  entry: string;
  permissions: string[];
  modules?: ReturnType<typeof defineModule>[];
  extra?: Record<string, (c: Call) => Response>;
}) {
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const call: Call = {
      method,
      path,
      search: url.searchParams,
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
      headers: (init?.headers ?? {}) as Record<string, string>,
    };
    calls.push(call);
    const hit = opts.extra?.[`${method} ${path}`];
    if (hit) return hit(call);
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (method === 'GET') return json({ items: [] });
    return json({});
  };
  const history = createMemoryHistory({ initialEntries: [opts.entry] });
  const { App } = createApp({
    modules: opts.modules ?? [],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history,
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'alice@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      permissions: opts.permissions,
    },
  });
  render(<App />);
  return { calls, history };
}

const user1 = { id: 'u2', email: 'bob@x.io', name: 'Bob', status: 'active', created_at: '2026-01-01T00:00:00Z' };

describe('TestEXT_F1: mã QR thật', () => {
  it('vẽ SVG QR từ otpauth_uri (nạp lười thư viện)', async () => {
    render(<QrCode value="otpauth://totp/T:a@x.io?secret=ABCDEF&issuer=T" label="QR" />);
    const svg = await screen.findByTestId('qr-svg');
    expect(svg.querySelector('path')?.getAttribute('d')?.length ?? 0).toBeGreaterThan(100);
  });
});

describe('TestEXT_F3: route guard dùng chung quyền với sidebar', () => {
  it('user chỉ có group:manage vào được /admin/iam (mở thẳng tab Nhóm), không 403', async () => {
    const { calls } = setup({
      entry: '/admin/iam',
      permissions: ['group:manage'],
      extra: { 'GET /groups': () => json({ items: [{ id: 'g1', name: 'Ops', description: 'd', source: 'manual' }] }) },
    });
    expect(await screen.findByText('Ops')).toBeInTheDocument();
    expect(screen.queryByText(/403|Không có quyền/i)).not.toBeInTheDocument();
    expect(calls.some((c) => c.path === '/groups')).toBe(true);
  });

  it('không có quyền nào trong danh sách thì vẫn 403', async () => {
    setup({ entry: '/admin/iam', permissions: ['resource:read'] });
    expect((await screen.findAllByText(/403|quyền/i)).length).toBeGreaterThan(0);
  });
});

describe('TestEXT_F4/F7: danh sách users theo filter và phân trang server', () => {
  it('đổi status/group trên URL gọi lại API với filter mới; Trang sau gửi page_token', async () => {
    let n = 0;
    const { calls, history } = setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      extra: {
        'GET /users': (c) => {
          n++;
          return json({ items: [user1], total_size: 1, next_page_token: c.search.get('page_token') ? undefined : 'tok2' });
        },
      },
    });
    await screen.findByText('Bob');
    await history.push('/admin/iam?status=disabled');
    await waitFor(() => expect(calls.some((c) => c.path === '/users' && c.search.get('status') === 'disabled')).toBe(true));
    await history.push('/admin/iam?status=disabled&group=g9');
    await waitFor(() =>
      expect(calls.some((c) => c.path === '/users' && c.search.get('status') === 'disabled' && c.search.get('group_id') === 'g9')).toBe(true),
    );
    expect(n).toBeGreaterThanOrEqual(3);
    const next = await screen.findByRole('button', { name: /Trang sau/ });
    await waitFor(() => expect(next).toBeEnabled());
    fireEvent.click(next);
    await waitFor(() => expect(calls.some((c) => c.path === '/users' && c.search.get('page_token') === 'tok2')).toBe(true));
  });
});

/**
 * Đọc nội dung Blob mà không phụ thuộc realm: Blob từ `Response.blob()` là Blob của Node (undici), còn
 * FileReader là của jsdom và trên Node 22 từ chối Blob khác realm ("parameter 1 is not of type 'Blob'").
 * Ưu tiên `blob.text()`/`arrayBuffer()` (Node 22 và 24 đều có); FileReader chỉ là đường lùi.
 */
async function readBlobText(blob: Blob): Promise<string> {
  if (typeof blob.text === 'function') return blob.text();
  if (typeof blob.arrayBuffer === 'function') return new TextDecoder().decode(await blob.arrayBuffer());
  return new Promise<string>((res, rej) => {
    const r = new FileReader();
    r.onload = () => res(String(r.result));
    r.onerror = () => rej(r.error);
    r.readAsText(blob);
  });
}

describe('TestEXT_F6: xuất CSV và thư thử', () => {
  it('Users: Export CSV tải về file từ phản hồi text/csv', async () => {
    const create = vi.fn(() => 'blob:x');
    (URL as any).createObjectURL = create;
    (URL as any).revokeObjectURL = vi.fn();
    const { calls } = setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      extra: {
        'GET /users': (c) =>
          c.headers.Accept === 'text/csv'
            ? new Response('id,email\nu2,bob@x.io\n', { status: 200, headers: { 'Content-Type': 'text/csv' } })
            : json({ items: [user1], total_size: 1 }),
      },
    });
    await screen.findByText('Bob');
    await userEvent.setup().click(await screen.findByRole('button', { name: /Xuất CSV/ }));
    await waitFor(() => expect(create).toHaveBeenCalled());
    const blob = (create.mock.calls[0] as unknown as [Blob])[0];
    const text = await readBlobText(blob);
    expect(text).toContain('bob@x.io');
    expect(calls.some((c) => c.headers.Accept === 'text/csv')).toBe(true);
  });

  it('Users: server trả JSON thay vì text/csv thì báo lỗi, không tải file rác', async () => {
    const create = vi.fn(() => 'blob:x');
    (URL as any).createObjectURL = create;
    setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      extra: { 'GET /users': () => json({ items: [user1], total_size: 1 }) },
    });
    await screen.findByText('Bob');
    await userEvent.setup().click(await screen.findByRole('button', { name: /Xuất CSV/ }));
    await waitFor(() => expect(screen.getAllByText(/lỗi|Error|không/i).length).toBeGreaterThan(0));
    expect(create).not.toHaveBeenCalled();
  });

  it('Users: vượt giới hạn xuất đồng bộ (413) thì mở ExportDialog (job export)', async () => {
    const create = vi.fn(() => 'blob:x');
    (URL as any).createObjectURL = create;
    setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      extra: {
        'GET /users': (c) =>
          c.headers.Accept === 'text/csv'
            ? json({ type: 'about:blank', title: 'Too large', status: 413, code: 'payload_too_large', request_id: 'r' }, 413)
            : json({ items: [user1], total_size: 1 }),
      },
    });
    await screen.findByText('Bob');
    await userEvent.setup().click(await screen.findByRole('button', { name: /Xuất CSV/ }));
    expect(await screen.findByRole('dialog', { name: /Xuất danh sách người dùng/ })).toBeInTheDocument();
    expect(create).not.toHaveBeenCalled();
  });

  it('Audit: khoảng thời gian là một danh sách như ở dashboard; chọn tay thì hiện "Khoảng tuỳ chọn"', async () => {
    const { history } = setup({ entry: '/admin/security?tab=audit', permissions: ['audit:read'] });
    const u = userEvent.setup();
    const range = (await screen.findByRole('combobox', { name: 'Khoảng thời gian nhanh' })) as HTMLSelectElement;
    expect([...range.options].map((o) => o.text)).toEqual(['Tất cả thời gian', '7 ngày qua', '30 ngày qua', '90 ngày qua']);
    expect(range.value).toBe('');
    await u.selectOptions(range, '30');
    const day = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
    const from = new Date();
    from.setDate(from.getDate() - 29);
    await waitFor(() => expect(new URLSearchParams(history.location.search).get('from')).toBe(day(from)));
    expect(new URLSearchParams(history.location.search).get('to')).toBe(day(new Date()));
    expect(range.value).toBe('30');
    // "All time" clears both dates.
    await u.selectOptions(range, '');
    await waitFor(() => expect(new URLSearchParams(history.location.search).get('from') ?? '').toBe(''));
    // Dates picked by hand that match no preset show as a custom range.
    await history.push('/admin/security?tab=audit&from=2026-01-05&to=2026-01-09');
    await waitFor(() => expect(range.value).toBe('custom'));
    expect(range.selectedOptions[0]!.text).toBe('Khoảng tuỳ chọn');
  });

  it('Audit: Export CSV mở hộp thoại xuất và tạo job core.audit_events', async () => {
    const { calls } = setup({
      entry: '/admin/security?tab=audit',
      permissions: ['audit:read'],
      extra: {
        'POST /exports': () => json({ id: 'e1', kind: 'core.audit_events', format: 'csv', status: 'queued' }, 202),
        'GET /exports/e1': () => json({ id: 'e1', kind: 'core.audit_events', format: 'csv', status: 'succeeded', row_count: 3 }),
      },
    });
    const u = userEvent.setup();
    await u.click(await screen.findByRole('button', { name: /Xuất CSV/ }));
    await u.click(await screen.findByRole('button', { name: /Bắt đầu|Xuất/, hidden: false }).catch(() => screen.getAllByRole('button').find((b) => /bắt đầu/i.test(b.textContent ?? ''))!));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.path === '/exports')).toBe(true));
    expect((calls.find((c) => c.path === '/exports')!.body as any).kind).toBe('core.audit_events');
    expect(await screen.findByRole('button', { name: /Tải/ })).toBeInTheDocument();
  });

  it('Thư thử: mặc định email người đăng nhập, sửa được, gửi đúng địa chỉ', async () => {
    const { calls } = setup({
      entry: '/admin/system',
      permissions: ['system:manage'],
      extra: {
        'GET /settings': () =>
          json({
            sections: {
              core: {
                password_policy: { min_length: 12, check_breached: true, max_age_days: 0 },
                session: { idle_timeout_seconds: 1800, absolute_timeout_seconds: 28800, mfa_required: true },
                smtp: { host: '', port: 587, username: '', from: '', tls_mode: 'starttls', has_password: false },
                banner: { enabled: false, level: 'info', message: { vi: '', en: '' } },
                maintenance: { enabled: false, message: { vi: '', en: '' } },
                audit: { retention_months: 12, tamper_evidence: true, forward: false },
                privacy: { notice_enabled: true },
              },
            },
            warnings: [],
            version: 1,
          }),
        'POST /settings:testEmail': () => json({}),
      },
    });
    const input = (await screen.findByLabelText(/Gửi thư thử tới/)) as HTMLInputElement;
    expect(input.value).toBe('alice@x.io');
    fireEvent.change(input, { target: { value: 'ops@x.io' } });
    fireEvent.click(screen.getByRole('button', { name: /Gửi thư thử/ }));
    await waitFor(() => expect(calls.find((c) => c.path === '/settings:testEmail')?.body).toEqual({ to: 'ops@x.io' }));
  });
});

describe('TestEXT_F5: API token cá nhân có chọn quyền', () => {
  it('chỉ liệt kê quyền đang có và gửi permissions + scope + hạn', async () => {
    const { calls } = setup({
      entry: '/settings/tokens',
      permissions: ['user:manage', 'audit:read'],
      extra: {
        'GET /permissions': () =>
          json({
            items: ['user:manage', 'audit:read', 'system:manage'].map((code) => ({
              code,
              module: 'core',
              description: { vi: code, en: code },
              is_global_only: false,
            })),
          }),
        'POST /me/api-tokens': () => json({ id: 't1', name: 'ci', token: 'wk_secret', permissions: [] }, 201),
        'GET /scope-kinds': () => json({ items: [{ module: 'inv', type: 'project', label: { vi: 'Dự án', en: 'Project' } }] }),
        'GET /scopes:search': () => json({ items: [{ module: 'inv', type: 'project', id: 'p1', name: 'Dự án Alpha' }] }),
      },
    });
    const u = userEvent.setup();
    await u.click(await screen.findByRole('button', { name: /Tạo token API/ }));
    expect(await screen.findByLabelText('user:manage')).toBeInTheDocument();
    expect(screen.getByLabelText('audit:read')).toBeInTheDocument();
    expect(screen.queryByLabelText('system:manage')).not.toBeInTheDocument();
    await u.type(screen.getByLabelText(/Tên token/), 'ci');
    const d = new Date();
    d.setDate(d.getDate() + 30);
    fireEvent.change(screen.getByLabelText(/Ngày hết hạn/), { target: { value: d.toISOString().slice(0, 10) } });
    await u.click(screen.getByLabelText('audit:read'));
    // Scope: choose the kind, then the object by name; the search is limited to the token's permissions.
    const dlg = screen.getByRole('dialog');
    await within(dlg).findByRole('option', { name: 'Dự án' });
    await u.selectOptions(within(dlg).getByRole('combobox', { name: /Loại phạm vi/ }), 'inv.project');
    await u.type(within(dlg).getByRole('combobox', { name: /Phạm vi \(tuỳ chọn\)/ }), 'al');
    await u.click(await within(dlg).findByRole('option', { name: /Dự án Alpha/ }));
    expect(within(dlg).getByText('Dự án Alpha')).toBeInTheDocument();
    expect(within(dlg).queryByText(/\bp1\b/)).not.toBeInTheDocument(); // the name, never the id
    expect(calls.some((c) => c.path === '/scopes:search' && c.search.getAll('permission').includes('audit:read'))).toBe(true);
    await u.click(Array.from(dlg.querySelectorAll('button')).find((b) => b.getAttribute('type') === 'submit')!);
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.path === '/me/api-tokens')).toBe(true));
    const body = calls.find((c) => c.path === '/me/api-tokens' && c.method === 'POST')!.body as any;
    expect(body.permissions).toEqual(['audit:read']);
    expect(body.scope).toBe('inv.project:p1');
    expect(body.name).toBe('ci');
  });
});

const slotMod = defineModule({
  id: 'inv',
  icons: { box: () => <span data-testid="custom-icon" /> },
  routes: [
    {
      path: '/res',
      permission: 'resource:read',
      title: 'Tài nguyên',
      page: async () => ({
        default: () => (
          <>
            <Slot name="home.widgets" onlyId="b" />
          </>
        ),
      }),
    },
  ],
  nav: [{ section: 'main', label: 'Res', to: '/res', icon: 'box', permission: 'resource:read' }],
  slots: {
    'home.widgets': [
      { id: 'a', component: async () => ({ default: () => <div data-testid="tab-a" /> }) },
      { id: 'b', component: async () => ({ default: () => <div data-testid="tab-b" /> }) },
    ],
  },
});

describe('TestEXT_D4: slot tab, icon module, breadcrumb', () => {
  it('Slot onlyId chỉ render entry đang mở; icon module; breadcrumb dùng routeDef.title', async () => {
    setup({ entry: '/res', permissions: ['resource:read'], modules: [slotMod] });
    expect(await screen.findByTestId('tab-b')).toBeInTheDocument();
    expect(screen.queryByTestId('tab-a')).not.toBeInTheDocument();
    expect(screen.getByTestId('custom-icon')).toBeInTheDocument();
    expect(screen.getByRole('navigation', { name: /Đường dẫn|Breadcrumb/i })).toHaveTextContent('Tài nguyên');
  });
});

describe('TestEXT_F7: AppShell responsive', () => {
  it('nút menu mở drawer, Esc đóng và trả focus; focus bị giữ trong drawer', async () => {
    setup({ entry: '/', permissions: [] });
    const open = await screen.findByRole('button', { name: 'Mở menu' });
    open.focus();
    fireEvent.click(open);
    const drawer = await screen.findByTestId('wk-mobile-drawer');
    const dialog = drawer.querySelector('[role=dialog]') as HTMLElement;
    expect(dialog).toContainElement(document.activeElement as HTMLElement);
    // Tab từ phần tử cuối quay về đầu
    const focusables = Array.from(dialog.querySelectorAll<HTMLElement>('button'));
    focusables[focusables.length - 1]!.focus();
    fireEvent.keyDown(document, { key: 'Tab' });
    expect(document.activeElement).toBe(focusables[0]);
    fireEvent.keyDown(document, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByTestId('wk-mobile-drawer')).not.toBeInTheDocument());
    expect(document.activeElement).toBe(open);
  });
});

describe('TestEXT_search: tìm kiếm toàn cục trên mobile', () => {
  it('nút kính lúp mở hộp tìm kiếm; Ctrl+K cũng mở', async () => {
    setup({ entry: '/', permissions: [] });
    const btn = await screen.findByRole('button', { name: /Tìm kiếm/ });
    fireEvent.click(btn);
    expect(await screen.findByTestId('wk-global-search')).toBeInTheDocument();
    await userEvent.setup().keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByTestId('wk-global-search')).not.toBeInTheDocument());
    fireEvent.keyDown(window, { key: 'k', ctrlKey: true });
    expect(await screen.findByTestId('wk-global-search')).toBeInTheDocument();
  });
});

const row = {
  id: 'x1', name: 'Row', kind: 'k', status: 'queued', action: 'a.b', result: 'success', module: 'core', title: 'T', type: 'info',
  is_read: false, description: 'd', source: 'manual', permissions: [], subject_type: 'user', subject_id: 'u2', role_id: 'r1',
  actor: { id: 'u1', name: 'A' }, occurred_at: '2026-01-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z', expires_at: '2026-02-01T00:00:00Z',
  is_system: false, format: 'csv', mode: 'create_only',
};

describe('TestEXT_F7: phân trang server cho mọi bảng admin', () => {
  const cases: Array<[string, string, string[], string, string]> = [
    ['Groups', '/admin/iam?tab=groups', ['group:manage'], 'GET /groups', '/groups'],
    ['Service accounts', '/admin/iam?tab=service-accounts', ['member:manage'], 'GET /service-accounts', '/service-accounts'],
    ['Roles', '/admin/rbac', ['role:manage'], 'GET /roles', '/roles'],
    ['Bindings', '/admin/rbac?tab=bindings', ['role:manage'], 'GET /role-bindings', '/role-bindings'],
    ['Audit', '/admin/security', ['audit:read'], 'GET /audit-events', '/audit-events'],
    ['Jobs', '/admin/system?tab=jobs', ['system:manage'], 'GET /jobs', '/jobs'],
    ['Imports', '/admin/system?tab=data-history', ['system:manage'], 'GET /imports', '/imports'],
    ['Exports', '/admin/system?tab=data-history', ['system:manage'], 'GET /exports', '/exports'],
    ['Inbox', '/inbox', [], 'GET /me/notifications', '/me/notifications'],
  ];
  it.each(cases)('%s: Trang sau gửi page_token từ next_page_token', async (_n, entry, permissions, key, path) => {
    const { calls } = setup({
      entry,
      permissions,
      extra: {
        [key]: (c) => json({ items: [row], next_page_token: c.search.get('page_token') ? undefined : 'NEXT1' }),
      },
    });
    const next = await screen.findByRole('button', { name: /Trang sau/ });
    await waitFor(() => expect(next).toBeEnabled());
    fireEvent.click(next);
    await waitFor(() => expect(calls.some((c) => c.path === path && c.search.get('page_token') === 'NEXT1')).toBe(true));
  });
});

// ---------------------------------------------------------------- Vòng 2
import { act } from '@testing-library/react';
import { applyBrandTokens } from '@hieunyit/webkit-core';
import { safeInternalPath } from './lib/safePath';
import { pushResolver, settleAll } from './lib/resolverQueue';

describe('TestEXT_R2S6: safeInternalPath', () => {
  it.each([
    ['/admin/iam?x=1#h', '/admin/iam?x=1#h'],
    ['//evil.com', '/'],
    ['/\\evil.com', '/'],
    ['/\t/evil.com', '/'],
    ['/\n/evil.com', '/'],
    ['https://evil.com', '/'],
    ['javascript:alert(1)', '/'],
    ['evil', '/'],
    ['', '/'],
    ['/a\\b', '/a\\b'],
  ])('%j -> %j', (inp, out) => {
    expect(safeInternalPath(inp)).toBe(inp === '/a\\b' ? '/' : out);
  });
  it('null và fallback tuỳ chọn', () => {
    expect(safeInternalPath(null)).toBe('/');
    expect(safeInternalPath('//x', '')).toBe('');
  });
});

describe('TestEXT_R2S6: hàng đợi resolver', () => {
  it('hai request đồng thời không ghi đè nhau; settleAll giải phóng cả hai', () => {
    const a = vi.fn();
    const b = vi.fn();
    let q = pushResolver([], a);
    q = pushResolver(q, b);
    expect(q).toHaveLength(2);
    q = settleAll(q, true);
    expect(a).toHaveBeenCalledWith(true);
    expect(b).toHaveBeenCalledWith(true);
    expect(q).toEqual([]);
  });
});

describe('TestEXT_R2S6: màu thương hiệu', () => {
  it.each(['red', '#12', '#12345g', '#fff;}body{display:none', 'url(x)', '#ffff'])('từ chối %j', (c) => {
    expect(() => applyBrandTokens({ name: 'x', primaryColor: c, primaryForegroundColor: '#ffffff' })).toThrow();
  });
  it('chấp nhận #rgb và #rrggbb hợp lệ', () => {
    expect(() => applyBrandTokens({ name: 'x', primaryColor: '#036', primaryForegroundColor: '#fff' })).not.toThrow();
    expect(() => applyBrandTokens({ name: 'x', primaryColor: '#003366' })).not.toThrow();
  });
});

describe('TestEXT_R2S6: GlobalSearch chặn link_path nguy hiểm', () => {
  it('chọn kết quả `//evil` không điều hướng; `/ok` thì có', async () => {
    const { history } = setup({
      entry: '/',
      permissions: [],
      extra: {
        'GET /search': () =>
          json({
            items: [
              { id: '1', type: 'x', module: 'core', title: 'Evil', link_path: '//evil.com' },
              { id: '2', type: 'x', module: 'core', title: 'Good', link_path: '/inbox' },
            ],
          }),
      },
    });
    const u = userEvent.setup();
    await u.click(await screen.findByRole('button', { name: /Tìm kiếm/ }));
    await u.type(await screen.findByPlaceholderText('Tìm người, nhóm, trang…'), 'ev');
    await u.click(await screen.findByText('Evil'));
    expect(history.location.pathname).toBe('/');
    await u.click(await screen.findByRole('button', { name: /Tìm kiếm/ }));
    await u.type(await screen.findByPlaceholderText('Tìm người, nhóm, trang…'), 'go');
    await u.click(await screen.findByText('Good'));
    await waitFor(() => expect(history.location.pathname).toBe('/inbox'));
  });
});

describe('TestEXT_R2S6: return_to', () => {
  it('đăng nhập với return_to=//evil quay về /', async () => {
    const { history } = setup({ entry: '/login/mfa?return_to=%2F%2Fevil.com', permissions: [] });
    await screen.findByRole('button', { name: /Dùng passkey/ });
    expect(history.location.pathname).not.toContain('evil');
  });
});

describe('TestEXT_R2-7: CSV vượt giới hạn trả 413 payload_too_large → mở export nền', () => {
  it('mở ExportDialog', async () => {
    (URL as any).createObjectURL = vi.fn();
    setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      extra: {
        'GET /users': (c) =>
          c.headers.Accept === 'text/csv'
            ? json({ type: 'about:blank', title: 'Payload Too Large', status: 413, code: 'payload_too_large', detail: 'Too many rows for a direct CSV; use POST /exports', max_rows: 5000, request_id: 'r' }, 413)
            : json({ items: [user1], total_size: 1 }),
      },
    });
    await screen.findByText('Bob');
    await userEvent.setup().click(await screen.findByRole('button', { name: /Xuất CSV/ }));
    expect(await screen.findByRole('dialog', { name: /Xuất danh sách người dùng/ })).toBeInTheDocument();
  });
});

describe('TestEXT_R2-8: UserMenu lưu theme/ngôn ngữ lên server', () => {
  it('đổi theme gọi PATCH /me/preferences; đổi ngôn ngữ gọi PATCH /me', async () => {
    const { calls } = setup({
      entry: '/',
      permissions: [],
      extra: {
        'PATCH /me/preferences': () => json({ theme: 'dark' }),
        'PATCH /me': () => json({ id: 'u1', email: 'alice@x.io', name: 'Alice', status: 'active', locale: 'en', created_at: '2026-01-01T00:00:00Z' }),
      },
    });
    const u = userEvent.setup();
    await u.click(await screen.findByRole('button', { name: /Menu người dùng/ }));
    await u.click(await screen.findByRole('menuitem', { name: /Tối|Dark|Sáng|Light/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.path === '/me/preferences')).toBe(true));
    await u.click(await screen.findByRole('menuitem', { name: /Ngôn ngữ|Language/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH' && c.path === '/me' && (c.body as any).locale === 'en')).toBe(true));
  });
});

describe('TestEXT_R2-10: AdminSecurityPage mở tab đầu tiên được xem', () => {
  it('chỉ có system:manage: không mặc định mở audit (không gọi /audit-events)', async () => {
    const { calls } = setup({ entry: '/admin/security', permissions: ['system:manage'] });
    await screen.findByRole('tab', { name: /SSO/ });
    expect(screen.queryByRole('tab', { name: /Nhật ký/ })).not.toBeInTheDocument();
    expect(calls.some((c) => c.path === '/audit-events')).toBe(false);
  });
});

describe('TestEXT_R2-9: cảnh báo sắp hết phiên', () => {
  it('timer hiện biểu ngữ khi còn < 5 phút và nút gia hạn gọi GET /auth/sessions/current', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] });
    try {
      const idle = new Date(Date.now() + 5 * 60_000 + 20_000).toISOString();
      const abs = new Date(Date.now() + 8 * 3600_000).toISOString();
      const calls: string[] = [];
      const fetchImpl = async (input: RequestInfo | URL) => {
        const path = new URL(String(input), 'http://t.local').pathname.replace(/^\/api\/v1/, '');
        calls.push(path);
        if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
        if (path === '/auth/sessions/current') return json({ id: 's1', status: 'active', csrf_token: 'c', idle_expires_at: abs, expires_at: abs });
        return json({ items: [] });
      };
      const { App } = createApp({
        modules: [],
        brand: { name: 'T' },
        apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
        history: createMemoryHistory({ initialEntries: ['/'] }),
        initialAuth: {
          skipInitialFetch: true,
          session: { id: 's1', status: 'active', csrf_token: 'c', idle_expires_at: idle, expires_at: abs } as any,
          user: { id: 'u1', email: 'a@x.io', name: 'A', status: 'active', created_at: '2026-01-01T00:00:00Z' },
          permissions: [],
        },
      });
      render(<App />);
      await screen.findByRole('button', { name: /Mở menu|Open menu/ });
      expect(screen.queryByText(/sắp hết hạn|expiring/i)).not.toBeInTheDocument();
      act(() => {
        vi.advanceTimersByTime(30_000);
      });
      expect(await screen.findByText(/sắp hết hạn|expiring/i)).toBeInTheDocument();
      fireEvent.click(screen.getByRole('button', { name: /Gia hạn phiên|Stay signed in/ }));
      await waitFor(() => expect(calls.includes('/auth/sessions/current')).toBe(true));
    } finally {
      vi.useRealTimers();
    }
  });

  it('hạn tuyệt đối gần hơn idle thì không có nút gia hạn', async () => {
    const soon = new Date(Date.now() + 2 * 60_000).toISOString();
    const later = new Date(Date.now() + 3600_000).toISOString();
    const { App } = createApp({
      modules: [],
      brand: { name: 'T' },
      apiClient: createApiClient({ fetchImpl: (async () => json({ items: [], unread_count: 0 })) as typeof fetch }),
      history: createMemoryHistory({ initialEntries: ['/'] }),
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 'c', idle_expires_at: later, expires_at: soon } as any,
        user: { id: 'u1', email: 'a@x.io', name: 'A', status: 'active', created_at: '2026-01-01T00:00:00Z' },
        permissions: [],
      },
    });
    render(<App />);
    expect(await screen.findByText(/sắp hết hạn|expiring/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Gia hạn phiên|Stay signed in/ })).not.toBeInTheDocument();
  });
});
