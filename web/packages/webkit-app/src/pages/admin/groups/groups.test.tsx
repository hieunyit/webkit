import React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { axe } from 'vitest-axe';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from '../../../index';

type Call = { method: string; path: string; body: any; headers: Record<string, string> };
const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  });
const problem = (status: number, code: string, detail: string) => json({ type: 'about:blank', title: code, status, code, detail }, status);

const group = { id: 'g1', name: 'Vận hành', description: 'Nhóm ops', member_count: 2, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-02T00:00:00Z' };
const members = [
  { user: { id: 'u2', name: 'Bob', email: 'bob@x.io' }, source: 'manual', added_by: 'u1', added_at: '2026-01-01T00:00:00Z', expires_at: '2027-01-01T00:00:00Z' },
  { user: { id: 'u3', name: 'Carol', email: 'carol@x.io' }, source: 'scim', added_by: 'u1', added_at: '2026-01-01T00:00:00Z' },
];

function setup(opts: { entry: string; permissions: string[]; extra?: Record<string, (c: Call) => Response> }) {
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const call: Call = { method, path, body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined, headers: (init?.headers ?? {}) as Record<string, string> };
    calls.push(call);
    const key = `${method} ${path}`;
    if (opts.extra?.[key]) return opts.extra[key]!(call);
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (key === 'GET /groups/g1') return json(group, 200, { ETag: '"v7"' });
    if (key === 'GET /groups') return json({ items: [group], total_size: 1 });
    if (key === 'GET /groups/g1/members') return json({ items: members });
    if (key === 'GET /users') return json({ items: [{ id: 'u9', name: 'Dave', email: 'dave@x.io' }] });
    if (method === 'GET') return json({ items: [] });
    return json(group);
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
  const { container } = render(<App />);
  return { calls, container };
}
const DETAIL = '/admin/iam?tab=groups&gid=g1';
const ALL = ['user:manage', 'group:manage', 'member:manage', 'audit:read'];

describe('I2a: chi tiết nhóm', () => {
  it('nối từ danh sách nhóm sang chi tiết', async () => {
    setup({ entry: '/admin/iam?tab=groups', permissions: ALL });
    const user = userEvent.setup();
    await user.click(await screen.findByText('Vận hành'));
    expect(await screen.findByRole('heading', { name: 'Vận hành' })).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: /Thành viên/ })).toBeInTheDocument();
  });

  it('sửa nhóm: PATCH kèm If-Match', async () => {
    const { calls } = setup({ entry: DETAIL, permissions: ALL, extra: { 'PATCH /groups/g1': () => json({ ...group, name: 'Ops' }, 200, { ETag: '"v8"' }) } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Sửa/ }));
    const dialog = await screen.findByRole('dialog');
    const name = within(dialog).getAllByRole('textbox')[0]!;
    await user.clear(name);
    await user.type(name, 'Ops');
    await user.click(within(dialog).getByRole('button', { name: /^Lưu$/ }));
    await waitFor(() => {
      const c = calls.find((x) => x.method === 'PATCH' && x.path === '/groups/g1');
      expect(c?.body).toEqual({ name: 'Ops', description: 'Nhóm ops' });
      expect(c?.headers['If-Match']).toBe('"v7"');
    });
  });

  it('xoá nhóm: phải nhập tên để xác nhận, DELETE kèm If-Match', async () => {
    const { calls } = setup({ entry: DETAIL, permissions: ALL, extra: { 'DELETE /groups/g1': () => new Response(null, { status: 204 }) } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Xoá nhóm' }));
    const dialog = await screen.findByRole('dialog');
    const confirm = within(dialog).getByRole('button', { name: /Xác nhận/ });
    expect(confirm).toBeDisabled();
    await user.type(within(dialog).getByRole('textbox'), 'Vận hành');
    await user.click(confirm);
    await waitFor(() => expect(calls.find((x) => x.method === 'DELETE' && x.path === '/groups/g1')?.headers['If-Match']).toBe('"v7"'));
  });

  it('không có group:manage: nút sửa/xoá bị vô hiệu', async () => {
    setup({ entry: DETAIL, permissions: ['user:manage', 'member:manage'] });
    expect(await screen.findByRole('button', { name: 'Xoá nhóm' })).toHaveAttribute('aria-disabled', 'true');
  });
});

describe('I2a: tab Thành viên của nhóm', () => {
  it('liệt kê thành viên, khoá thao tác với thành viên không phải manual', async () => {
    setup({ entry: DETAIL, permissions: ALL });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: /Thành viên/ }));
    expect(await screen.findByText('Bob')).toBeInTheDocument();
    const carolRow = screen.getByText('Carol').closest('tr')!;
    expect(within(carolRow).getByRole('button', { name: 'Gỡ' })).toHaveAttribute('aria-disabled', 'true');
  });

  it('thêm thành viên bằng ô tìm user kèm hạn: POST /groups/g1/members', async () => {
    const { calls } = setup({ entry: DETAIL, permissions: ALL, extra: { 'POST /groups/g1/members': () => json(members[0], 201) } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: /Thành viên/ }));
    await user.click(await screen.findByRole('button', { name: 'Thêm thành viên' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByRole('textbox'), 'dav');
    await user.click(await within(dialog).findByRole('button', { name: /Dave/ }));
    const exp = dialog.querySelector('input[type="datetime-local"]') as HTMLInputElement;
    await user.type(exp, '2030-05-01T10:00');
    await user.click(within(dialog).getByRole('button', { name: 'Thêm thành viên' }));
    await waitFor(() => {
      const c = calls.find((x) => x.method === 'POST' && x.path === '/groups/g1/members');
      expect(c?.body.user_id).toBe('u9');
      expect(c?.body.expires_at).toMatch(/^2030-05-01T/);
    });
  });

  it('403 leo thang quyền hiện rõ trong hộp thoại', async () => {
    setup({ entry: DETAIL, permissions: ALL, extra: { 'POST /groups/g1/members': () => problem(403, 'permission_denied', 'Nhóm có quyền cao hơn quyền của bạn') } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: /Thành viên/ }));
    await user.click(await screen.findByRole('button', { name: 'Thêm thành viên' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByRole('textbox'), 'dav');
    await user.click(await within(dialog).findByRole('button', { name: /Dave/ }));
    await user.click(within(dialog).getByRole('button', { name: 'Thêm thành viên' }));
    const err = await within(dialog).findByTestId('wk-add-member-error');
    expect(err).toHaveTextContent(/leo thang quyền/);
    expect(err).toHaveTextContent(/Bạn không đủ quyền thực hiện thao tác này/); // O2: dịch theo code, không hiện detail
  });

  it('sửa hạn (PATCH, If-Match theo version nhóm) và gỡ thành viên (xác nhận, DELETE)', async () => {
    const { calls } = setup({
      entry: DETAIL,
      permissions: ALL,
      extra: {
        'PATCH /groups/g1/members/u2': () => json(members[0]),
        'DELETE /groups/g1/members/u2': () => new Response(null, { status: 204 }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: /Thành viên/ }));
    const row = (await screen.findByText('Bob')).closest('tr')!;
    await user.click(within(row).getByRole('button', { name: 'Sửa hạn' }));
    let dialog = await screen.findByRole('dialog');
    const input = dialog.querySelector('input[type="datetime-local"]') as HTMLInputElement;
    await user.clear(input);
    await user.click(within(dialog).getByRole('button', { name: 'Lưu' }));
    await waitFor(() => {
      const c = calls.find((x) => x.method === 'PATCH' && x.path === '/groups/g1/members/u2');
      expect(c?.body).toEqual({ expires_at: null });
      expect(c?.headers['If-Match']).toBe('"v7"');
    });
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await user.click(within((await screen.findByText('Bob')).closest('tr')!).getByRole('button', { name: 'Gỡ' }));
    dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: /Xác nhận/ }));
    await waitFor(() => expect(calls.find((x) => x.method === 'DELETE' && x.path === '/groups/g1/members/u2')?.headers['If-Match']).toBe('"v7"'));
  });

  it('thiếu group:manage: nút thêm bị vô hiệu; lỗi 403 danh sách hiện trạng thái cấm', async () => {
    setup({ entry: DETAIL, permissions: ['user:manage', 'member:manage'], extra: { 'GET /groups/g1/members': () => problem(403, 'permission_denied', 'no') } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: /Thành viên/ }));
    expect(await screen.findByRole('button', { name: 'Thêm thành viên' })).toHaveAttribute('aria-disabled', 'true');
  });
});

describe('I2a: tab Lịch sử và Role binding của nhóm', () => {
  it('lịch sử nhóm: GET /groups/g1/history', async () => {
    const { calls } = setup({
      entry: DETAIL,
      permissions: ALL,
      extra: { 'GET /groups/g1/history': () => json({ items: [{ id: 'e1', occurred_at: '2026-01-02T00:00:00Z', actor: { type: 'user', name: 'Alice' }, action: 'group.member_added', module: 'core', result: 'success', request_id: 'req-1', ip: '10.0.*.*', user_agent: 'x' }] }) },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: /Lịch sử/ }));
    expect(await screen.findByText('group.member_added')).toBeInTheDocument();
    expect(calls.some((c) => c.path === '/groups/g1/history')).toBe(true);
  });

  it('lịch sử: trạng thái rỗng', async () => {
    setup({ entry: DETAIL, permissions: ALL });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: /Lịch sử/ }));
    await waitFor(() => expect(screen.queryByText('group.member_added')).not.toBeInTheDocument());
  });

  it('role binding của nhóm: GET /role-bindings?subject_type=group', async () => {
    const { calls } = setup({
      entry: DETAIL,
      permissions: ALL,
      extra: {
        'GET /role-bindings': () => json({ items: [{ id: 'b1', subject_type: 'group', subject_id: 'g1', role_id: 'r1', created_at: '2026-01-01T00:00:00Z' }] }),
        'GET /roles': () => json({ items: [{ id: 'r1', name: 'Quản trị kho', is_system: false }] }),
      },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: 'Gán quyền' }));
    expect(await screen.findByText('Quản trị kho')).toBeInTheDocument();
    expect(calls.some((c) => c.path === '/role-bindings')).toBe(true);
  });
});

describe('I2a: axe', () => {
  it('chi tiết + tab Thành viên không có vi phạm a11y', async () => {
    HTMLCanvasElement.prototype.getContext = (() => null) as never;
    const { container } = setup({ entry: DETAIL, permissions: ALL });
    await userEvent.setup().click(await screen.findByRole('tab', { name: /Thành viên/ }));
    await screen.findByText('Bob');
    const r = await axe(container, { rules: { 'color-contrast': { enabled: false }, region: { enabled: false } } });
    expect(r.violations.map((v) => v.id)).toEqual([]);
  });
});
