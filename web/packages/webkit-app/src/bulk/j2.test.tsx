import React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { axe } from 'vitest-axe';
import { batchItems, createApiClient, defineBulkAction, defineModule, type PreferencesSeed, type WebkitModule } from '@hieunyit/webkit-core';
import { createApp } from '../index';

type Call = { method: string; path: string; search: string; body: any; headers: Record<string, string> };
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } });

const mk = (id: string, name: string, status: string, version = 1) => ({
  id,
  version,
  name,
  email: `${id}@x.io`,
  status,
  created_at: '2026-01-01T00:00:00Z',
  groups: [],
  auth_methods: ['password'],
});
const USERS = [mk('u2', 'Bình', 'active'), mk('u3', 'Chi', 'active'), mk('u4', 'Dung', 'disabled'), mk('u5', 'Em', 'invited')];
const JOBS = [
  { id: 'j1', version: 4, kind: 'export', status: 'failed', created_at: '2026-01-01T00:00:00Z' },
  { id: 'j2', version: 2, kind: 'import', status: 'failed', created_at: '2026-01-01T00:00:00Z' },
  { id: 'j3', version: 9, kind: 'import', status: 'running', created_at: '2026-01-01T00:00:00Z' },
];

function setup(opts: {
  entry: string;
  permissions: string[];
  extra?: Record<string, (c: Call) => Response>;
  modules?: WebkitModule[];
  preferences?: PreferencesSeed;
  total?: number;
  resolveTotal?: number;
  users?: () => ReturnType<typeof mk>[];
}) {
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
    const key = `${method} ${path}`;
    if (opts.extra?.[key]) return opts.extra[key]!(call);
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (key === 'GET /users') {
      const st = url.searchParams.get('status');
      const items = (opts.users?.() ?? USERS).filter((u) => !st || u.status === st);
      // page_size=200 là lượt tải "tất cả" (collectPages); total giả lập chỉ áp cho trang danh sách.
      const resolving = url.searchParams.get('page_size') === '200';
      return json({ items, total_size: resolving ? (opts.resolveTotal ?? items.length) : (opts.total ?? items.length) });
    }
    if (key === 'GET /jobs') return json({ items: JOBS });
    if (key === 'GET /groups/g1')
      return new Response(JSON.stringify({ id: 'g1', version: 3, name: 'Ops', created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json', ETag: '"v3"' },
      });
    if (key === 'GET /groups/g1/members')
      return json({
        items: [
          { user: { id: 'u2', name: 'Bình', email: 'u2@x.io' }, source: 'manual', added_at: '2026-01-01T00:00:00Z' },
          { user: { id: 'u3', name: 'Chi', email: 'u3@x.io' }, source: 'scim', added_at: '2026-01-01T00:00:00Z' },
        ],
      });
    if (key === 'GET /role-bindings')
      return json({ items: [{ id: 'rb1', version: 5, subject_type: 'user', subject_id: 'u2', role_id: 'r1', created_at: '2026-01-01T00:00:00Z' }] });
    if (key === 'PATCH /me/preferences') return json({ table_layouts: call.body.table_layouts });
    if (method === 'GET') return json({ items: [] });
    return json({});
  };
  const { App } = createApp({
    modules: opts.modules ?? [],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: [opts.entry] }),
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      permissions: opts.permissions,
      preferences: opts.preferences ?? null,
    },
  });
  render(<App />);
  return { calls };
}

const header = (c: Call, name: string) => Object.entries(c.headers).find(([k]) => k.toLowerCase() === name.toLowerCase())?.[1];
const bar = () => screen.getByRole('toolbar', { name: 'Thao tác hàng loạt' });

describe('J2: thao tác hàng loạt trên trang quản trị', () => {
  it('TestJ_J2_usersDisable: 422 batch_failed → kết quả từng dòng, thử lại các dòng chưa thành công', async () => {
    let n = 0;
    const { calls } = setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      extra: {
        'POST /users:batchDisable': (c) =>
          ++n === 1
            ? json(
                { type: 'x', title: 'Batch failed', status: 422, code: 'batch_failed', errors: [{ id: 'u3', code: 'self_action_forbidden', message: 'self' }] },
                422,
              )
            : json({ batch_id: 'b', mode: 'all_or_nothing', total: c.body.items.length, succeeded: c.body.items.length, failed: 0, results: [] }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByLabelText('Chọn dòng u2@x.io'));
    await user.click(screen.getByLabelText('Chọn dòng u3@x.io'));
    await user.click(within(bar()).getByRole('button', { name: 'Vô hiệu hoá' }));

    const confirm = await screen.findByRole('dialog');
    expect(within(confirm).getByText('Thao tác áp dụng cho 2 mục đã chọn.')).toBeInTheDocument();
    const reason = within(confirm).getByLabelText(/Lý do vô hiệu hoá/);
    await user.clear(reason);
    expect(within(confirm).getByRole('button', { name: 'Thực hiện' })).toBeDisabled();
    await user.type(reason, 'Nghỉ việc');
    await user.click(within(confirm).getByRole('button', { name: 'Thực hiện' }));

    const result = await screen.findByTestId('wk-bulk-result');
    expect(within(result).getByText('Thành công 0 · Lỗi 1 · Chưa áp dụng 1')).toBeInTheDocument();
    expect(within(result).getByText('Không thể thao tác lên chính mình')).toBeInTheDocument();
    expect(within(result).getByText('Không áp dụng vì lô bị hoàn tác')).toBeInTheDocument();
    const first = calls.find((c) => c.path === '/users:batchDisable')!;
    expect(first.body).toEqual({ items: [{ id: 'u2', version: 1 }, { id: 'u3', version: 1 }], reason: 'Nghỉ việc' });
    expect(header(first, 'Idempotency-Key')).toBeTruthy();
    expect(await axe(screen.getByRole('dialog'))).toHaveProperty('violations', []);

    await user.click(screen.getByRole('button', { name: 'Thử lại 2 mục chưa thành công' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const retries = calls.filter((c) => c.path === '/users:batchDisable');
    expect(retries).toHaveLength(2);
    expect(header(retries[1]!, 'Idempotency-Key')).not.toBe(header(first, 'Idempotency-Key'));
    // Thành công → bỏ chọn
    expect(screen.queryByRole('toolbar', { name: 'Thao tác hàng loạt' })).toBeNull();
  });

  it('TestJ_J2_filterMode: "chọn tất cả N kết quả" tải dòng (kèm version) qua GET /users rồi gửi items, không gửi filter', async () => {
    const { calls } = setup({
      entry: '/admin/iam?status=disabled',
      permissions: ['user:manage'],
      total: 340,
      extra: {
        'POST /users:batchEnable': () =>
          json({ batch_id: 'b', mode: 'all_or_nothing', total: 1, succeeded: 1, failed: 0, results: [{ id: 'u4', status: 'ok' }] }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByLabelText('Chọn tất cả các dòng trên trang'));
    await user.click(screen.getByRole('button', { name: /Chọn tất cả 340 kết quả/ }));
    expect(within(bar()).getByRole('button', { name: 'Gửi lại lời mời' })).toBeDisabled();
    await user.click(within(bar()).getByRole('button', { name: 'Bật lại' }));
    const dlg = await screen.findByRole('dialog');
    expect(within(dlg).getByText(/tất cả 340 kết quả khớp bộ lọc/)).toBeInTheDocument();
    await user.click(within(dlg).getByRole('button', { name: 'Thực hiện' }));
    await waitFor(() => expect(calls.some((c) => c.path === '/users:batchEnable')).toBe(true));
    const resolve = calls.find((c) => c.method === 'GET' && c.path === '/users' && c.search.includes('page_size=200'))!;
    expect(new URLSearchParams(resolve.search).get('status')).toBe('disabled');
    expect(calls.find((c) => c.path === '/users:batchEnable')!.body).toEqual({ items: [{ id: 'u4', version: 1 }] });
  });

  it('TestM_4_filterTooLarge: "chọn tất cả" khớp quá 1000 mục → báo thu hẹp bộ lọc, không gửi gì', async () => {
    const { calls } = setup({ entry: '/admin/iam?status=disabled', permissions: ['user:manage'], total: 1500, resolveTotal: 1500 });
    const user = userEvent.setup();
    await user.click(await screen.findByLabelText('Chọn tất cả các dòng trên trang'));
    await user.click(screen.getByRole('button', { name: /Chọn tất cả 1500 kết quả/ }));
    await user.click(within(bar()).getByRole('button', { name: 'Bật lại' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Thực hiện' }));
    const result = await screen.findByTestId('wk-bulk-result');
    expect(within(result).getByText(/Bộ lọc khớp 1500 mục, vượt giới hạn 1000/)).toBeInTheDocument();
    expect(calls.some((c) => c.path === '/users:batchEnable')).toBe(false);
  });

  it('TestM_4_staleRetry: precondition_failed → "Dữ liệu đã bị thay đổi, hãy tải lại"; thử lại tải lại dòng (version mới) trước', async () => {
    let u3Version = 1;
    let posts = 0;
    const { calls } = setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      users: () => USERS.map((u) => (u.id === 'u3' ? { ...u, version: u3Version } : u)),
      extra: {
        'POST /users:batchDisable': (c) => {
          posts++;
          const stale = c.body.items.find((i: { id: string; version: number }) => i.id === 'u3' && i.version !== u3Version);
          return stale
            ? json(
                {
                  type: 'x',
                  title: 'Batch failed',
                  status: 422,
                  code: 'batch_failed',
                  errors: [{ id: 'u3', code: 'precondition_failed', message: 'Dữ liệu đã bị thay đổi, hãy tải lại' }],
                },
                422,
              )
            : json({ batch_id: 'b', mode: 'all_or_nothing', total: 2, succeeded: 2, failed: 0, results: [] });
        },
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByLabelText('Chọn dòng u2@x.io'));
    await user.click(screen.getByLabelText('Chọn dòng u3@x.io'));
    u3Version = 2; // người khác sửa u3 sau khi danh sách đã tải
    await user.click(within(bar()).getByRole('button', { name: 'Vô hiệu hoá' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Thực hiện' }));
    const result = await screen.findByTestId('wk-bulk-result');
    expect(within(result).getByText('Dữ liệu đã bị thay đổi, hãy tải lại')).toBeInTheDocument();
    expect(within(result).getByText(/tải lại dữ liệu mới nhất trước khi gửi/)).toBeInTheDocument();
    const before = calls.length;
    await user.click(screen.getByRole('button', { name: 'Thử lại 2 mục chưa thành công' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const after = calls.slice(before);
    const reload = after.findIndex((c) => c.method === 'GET' && c.path === '/users');
    const retry = after.findIndex((c) => c.path === '/users:batchDisable');
    expect(reload).toBeGreaterThanOrEqual(0);
    expect(retry).toBeGreaterThan(reload);
    expect(after[retry]!.body.items).toEqual([{ id: 'u2', version: 1 }, { id: 'u3', version: 2 }]);
    expect(posts).toBe(2);
  });

  it('TestJ_J2_permission: thiếu user:manage → nút bị khoá kèm lý do', async () => {
    // Non-admin directory lookup requires at least 3 search characters (GET /users contract).
    setup({ entry: '/admin/iam?tab=users&q=u2x', permissions: ['group:manage', 'audit:read'] });
    const user = userEvent.setup();
    await user.click(await screen.findByLabelText('Chọn dòng u2@x.io'));
    expect(within(bar()).getByRole('button', { name: 'Vô hiệu hoá' })).toBeDisabled();
    expect(within(bar()).getAllByText('Cần quyền user:manage').length).toBeGreaterThan(0);
  });

  it('lý do thiếu quyền dùng tên quyền trong danh mục, kèm mã', async () => {
    setup({
      entry: '/admin/iam?tab=users&q=u2x',
      permissions: ['group:manage', 'audit:read'],
      extra: {
        'GET /permissions': () =>
          json({ items: [{ code: 'user:manage', module: 'core', is_global_only: false, description: { vi: 'Quản lý người dùng', en: 'Manage users' } }] }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByLabelText('Chọn dòng u2@x.io'));
    expect((await within(bar()).findAllByText('Cần quyền Quản lý người dùng (user:manage)')).length).toBeGreaterThan(0);
  });

  it('TestJ_J2_jobsPerItem: chạy lại job (per_item) — dòng không áp dụng bị bỏ, dòng lỗi hiện lý do', async () => {
    const { calls } = setup({
      entry: '/admin/system?tab=jobs',
      permissions: ['system:manage'],
      extra: {
        'POST /jobs:batchRetry': () =>
          json({
            batch_id: 'b',
            mode: 'per_item',
            total: 2,
            succeeded: 1,
            failed: 1,
            results: [
              { id: 'j1', status: 'ok' },
              { id: 'j2', status: 'error', code: 'invalid_state_transition', message: 'x' },
            ],
          }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByLabelText('Chọn tất cả các dòng trên trang'));
    await user.click(within(bar()).getByRole('button', { name: 'Chạy lại' }));
    const dlg = await screen.findByRole('dialog');
    expect(within(dlg).getByText('1 mục không phù hợp với thao tác này sẽ được bỏ qua.')).toBeInTheDocument();
    await user.click(within(dlg).getByRole('button', { name: 'Thực hiện' }));
    const result = await screen.findByTestId('wk-bulk-result');
    expect(within(result).getByText('Thành công 1 · Lỗi 1 · Chưa áp dụng 0')).toBeInTheDocument();
    expect(within(result).getByText('Trạng thái hiện tại không cho phép')).toBeInTheDocument();
    expect(calls.find((c) => c.path === '/jobs:batchRetry')!.body).toEqual({ items: [{ id: 'j1', version: 4 }, { id: 'j2', version: 2 }] });
  });

  it('TestJ_J2_moduleSlot: action module góp qua slot list.bulkActions hiện trên bảng có tableId khớp', async () => {
    const mod = defineModule({
      id: 'extra',
      slots: {
        'list.bulkActions': [
          defineBulkAction({
            id: 'tag',
            tables: ['admin.users'],
            label: 'Gắn thẻ',
            permission: 'user:manage',
            confirm: false,
            run: ({ api, ...ctx }) => api.POST('/users:batchEnable', { body: batchItems(ctx) }),
          }),
        ],
      },
    });
    const { calls } = setup({ entry: '/admin/iam', permissions: ['user:manage'], modules: [mod] });
    const user = userEvent.setup();
    await user.click(await screen.findByLabelText('Chọn dòng u2@x.io'));
    await user.click(within(bar()).getByRole('button', { name: 'Gắn thẻ' }));
    await waitFor(() => expect(calls.find((c) => c.path === '/users:batchEnable')?.body).toEqual({ items: [{ id: 'u2', version: 1 }] }));
  });

  it('TestJ_J2_tableLayout: bố cục từ server được áp; đổi cột → PATCH /me/preferences table_layouts', async () => {
    const { calls } = setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      preferences: { table_layouts: { 'admin.users': { columns: ['name', 'status'] } } },
    });
    const user = userEvent.setup();
    await screen.findByText('u2@x.io');
    expect(screen.queryByRole('columnheader', { name: 'ID' })).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Cột' }));
    await user.click(screen.getByRole('checkbox', { name: 'ID' }));
    await waitFor(
      () => expect(calls.find((c) => c.method === 'PATCH' && c.path === '/me/preferences')).toBeTruthy(),
      { timeout: 3000 },
    );
    const patch = calls.find((c) => c.method === 'PATCH' && c.path === '/me/preferences')!;
    // Payload cũ (không hidden) được đọc theo kiểu cũ; lưu lại theo dạng mới: mọi cột + hidden.
    expect(patch.body.table_layouts['admin.users']).toEqual({
      columns: ['name', 'status', 'groups', 'auth_methods', 'is_mfa_enrolled', 'last_login_at', 'id'],
      hidden: ['groups', 'auth_methods', 'is_mfa_enrolled', 'last_login_at'],
    });
  });

  it('TestJ_J2_tableLayoutNew: cột mới vắng trong columns vẫn hiện; Đặt lại gửi null', async () => {
    const { calls } = setup({
      entry: '/admin/iam',
      permissions: ['user:manage'],
      // "id" và "is_mfa_enrolled" chưa có lúc lưu → hiện mặc định
      preferences: {
        table_layouts: { 'admin.users': { columns: ['status', 'name', 'groups', 'auth_methods', 'last_login_at'], hidden: ['groups'] } },
      },
    });
    const user = userEvent.setup();
    await screen.findByText('u2@x.io');
    expect(screen.getByRole('columnheader', { name: 'ID' })).toBeInTheDocument();
    expect(screen.queryByRole('columnheader', { name: /Nhóm/ })).toBeNull();
    const heads = screen.getAllByRole('columnheader').map((h) => h.textContent ?? '');
    expect(heads.findIndex((h) => /Trạng thái/.test(h))).toBeLessThan(heads.findIndex((h) => /Người dùng/.test(h)));
    await user.click(screen.getByRole('button', { name: 'Cột' }));
    await user.click(screen.getByRole('button', { name: 'Đặt lại cột' }));
    await waitFor(() =>
      expect(calls.find((c) => c.method === 'PATCH' && c.path === '/me/preferences')?.body).toEqual({ table_layouts: { 'admin.users': null } }),
    );
  });

  it('TestJ_J2_groupMembers: gỡ nhiều thành viên (bỏ qua thành viên SCIM) và thêm nhiều người bằng :batchAdd', async () => {
    const { calls } = setup({
      entry: '/admin/iam?tab=groups&gid=g1',
      permissions: ['group:manage', 'user:manage'],
      extra: {
        'GET /users': () => json({ items: [mk('u7', 'Gia', 'active'), mk('u8', 'Hà', 'active')] }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: /Thành viên/ }));
    await user.click(await screen.findByLabelText('Chọn tất cả các dòng trên trang'));
    await user.click(within(bar()).getByRole('button', { name: 'Gỡ khỏi nhóm' }));
    const dlg = await screen.findByRole('dialog');
    expect(within(dlg).getByText('1 mục không phù hợp với thao tác này sẽ được bỏ qua.')).toBeInTheDocument();
    await user.click(within(dlg).getByRole('button', { name: 'Thực hiện' }));
    await waitFor(() => expect(calls.find((c) => c.path === '/groups/g1/members:batchRemove')?.body).toEqual({ ids: ['u2'] }));
    // Như DELETE đơn lẻ: If-Match là ETag mới nhất của nhóm (thành viên không có version riêng).
    expect(header(calls.find((c) => c.path === '/groups/g1/members:batchRemove')!, 'If-Match')).toBe('"v3"');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());

    await user.click(screen.getByRole('button', { name: 'Thêm thành viên' }));
    const add = await screen.findByRole('dialog');
    await user.type(within(add).getAllByRole('textbox')[0]!, 'gi');
    await user.click(await within(add).findByRole('button', { name: /Gia/ }));
    await user.click(await within(add).findByRole('button', { name: /Hà/ }));
    await user.click(within(add).getByRole('button', { name: 'Thêm 2 người' }));
    await waitFor(() => expect(calls.find((c) => c.path === '/groups/g1/members:batchAdd')?.body).toEqual({ ids: ['u7', 'u8'] }));
  });

  it('TestJ_J2_roleBindings: thu hồi nhiều role binding bằng :batchDelete', async () => {
    const { calls } = setup({ entry: '/admin/rbac?tab=bindings', permissions: ['member:manage', 'role:manage'] });
    const user = userEvent.setup();
    await user.click(await screen.findByLabelText('Chọn dòng user:u2'));
    await user.click(within(bar()).getByRole('button', { name: 'Thu hồi' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Thực hiện' }));
    await waitFor(() => expect(calls.find((c) => c.path === '/role-bindings:batchDelete')?.body).toEqual({ items: [{ id: 'rb1', version: 5 }] }));
  });
});
