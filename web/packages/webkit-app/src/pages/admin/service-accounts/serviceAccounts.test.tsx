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

const sa = { id: 'sa1', name: 'ci-bot', description: 'CI', owner_user_id: 'u1', status: 'active', created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-02T00:00:00Z' };
const tokens = [{ id: 't1', name: 'deploy', prefix: 'wk_abcd', permissions: ['inventory:read'], expires_at: '2027-01-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z' }];

function setup(opts: { entry: string; permissions: string[]; extra?: Record<string, (c: Call) => Response>; disabled?: boolean }) {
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
    if (key === 'GET /service-accounts/sa1') return json(opts.disabled ? { ...sa, status: 'disabled' } : sa, 200, { ETag: '"v4"' });
    if (key === 'GET /service-accounts') return json({ items: [sa], total_size: 1, hidden_count: 0 });
    if (key === 'GET /service-accounts/sa1/tokens') return json({ items: tokens });
    if (key === 'GET /permissions')
      return json({
        items: ['inventory:read', 'inventory:write'].map((code) => ({ code, module: 'inventory', description: { vi: code, en: code }, is_global_only: false })),
      });
    if (method === 'GET') return json({ items: [] });
    return json(sa);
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
const DETAIL = '/admin/iam?tab=service-accounts&sa=sa1';
const ALL = ['user:manage', 'member:manage'];
const open = async (user: ReturnType<typeof userEvent.setup>) => user.click(await screen.findByRole('tab', { name: 'Token' }));

describe('I2a: chi tiết service account', () => {
  it('nối từ danh sách sang chi tiết', async () => {
    setup({ entry: '/admin/iam?tab=service-accounts', permissions: ALL });
    const user = userEvent.setup();
    await user.click(await screen.findByText('ci-bot'));
    expect(await screen.findByRole('heading', { name: 'ci-bot' })).toBeInTheDocument();
  });

  it('sửa: PATCH kèm If-Match', async () => {
    const { calls } = setup({ entry: DETAIL, permissions: ALL, extra: { 'PATCH /service-accounts/sa1': () => json({ ...sa, name: 'ci-bot-2' }) } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Sửa/ }));
    const dialog = await screen.findByRole('dialog');
    const name = within(dialog).getAllByRole('textbox')[0]!;
    await user.clear(name);
    await user.type(name, 'ci-bot-2');
    await user.click(within(dialog).getByRole('button', { name: /^Lưu$/ }));
    await waitFor(() => {
      const c = calls.find((x) => x.method === 'PATCH' && x.path === '/service-accounts/sa1');
      expect(c?.body).toEqual({ name: 'ci-bot-2', description: 'CI' });
      expect(c?.headers['If-Match']).toBe('"v4"');
    });
  });

  it('vô hiệu hoá: bắt buộc lý do, POST :disable kèm If-Match', async () => {
    const { calls } = setup({ entry: DETAIL, permissions: ALL, extra: { 'POST /service-accounts/sa1:disable': () => json({ ...sa, status: 'disabled' }) } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Vô hiệu hoá' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByRole('textbox'), 'Rò rỉ khoá');
    await user.click(within(dialog).getByRole('button', { name: 'Vô hiệu hoá' }));
    await waitFor(() => {
      const c = calls.find((x) => x.method === 'POST' && x.path === '/service-accounts/sa1:disable');
      expect(c?.body).toEqual({ reason: 'Rò rỉ khoá' });
      expect(c?.headers['If-Match']).toBe('"v4"');
    });
  });

  it('kích hoạt lại khi đang bị vô hiệu hoá: POST :enable', async () => {
    const { calls } = setup({ entry: DETAIL, permissions: ALL, disabled: true, extra: { 'POST /service-accounts/sa1:enable': () => json(sa) } });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Kích hoạt lại' }));
    await waitFor(() => expect(calls.find((x) => x.method === 'POST' && x.path === '/service-accounts/sa1:enable')?.headers['If-Match']).toBe('"v4"'));
  });

  it('thiếu member:manage: nút bị vô hiệu', async () => {
    setup({ entry: DETAIL, permissions: ['user:manage'] });
    expect(await screen.findByRole('button', { name: 'Vô hiệu hoá' })).toHaveAttribute('aria-disabled', 'true');
  });
});

describe('I2a: tab Token của service account', () => {
  it('liệt kê token (chỉ metadata)', async () => {
    setup({ entry: DETAIL, permissions: ALL });
    await open(userEvent.setup());
    expect(await screen.findByText('deploy')).toBeInTheDocument();
    expect(screen.getByText('wk_abcd')).toBeInTheDocument();
  });

  it('tạo token: hiện MỘT lần kèm cảnh báo và nút sao chép, đóng rồi không còn', async () => {
    const { calls } = setup({
      entry: DETAIL,
      permissions: ALL,
      extra: { 'POST /service-accounts/sa1/tokens': () => json({ ...tokens[0], token: 'wk_secret_value_123' }, 201) },
    });
    const user = userEvent.setup();
    await open(user);
    await user.click(await screen.findByRole('button', { name: 'Tạo token' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getAllByRole('textbox')[0]!, 'deploy2');
    // O4: quyền chọn bằng PermissionPicker (không gõ tay).
    await user.click(await within(dialog).findByRole('checkbox', { name: 'inventory:read' }));
    await user.click(within(dialog).getByRole('checkbox', { name: 'inventory:write' }));
    await user.click(within(dialog).getByRole('button', { name: /^(Lưu|Tạo)/ }));
    await waitFor(() => {
      const c = calls.find((x) => x.method === 'POST' && x.path === '/service-accounts/sa1/tokens');
      expect(c?.body.name).toBe('deploy2');
      expect(c?.body.permissions).toEqual(['inventory:read', 'inventory:write']);
      expect(c?.body.expires_at).toMatch(/T/);
    });
    const shown = await screen.findByRole('dialog');
    expect(await within(shown).findByText('wk_secret_value_123')).toBeInTheDocument();
    expect(within(shown).getByTestId('wk-token-once')).toHaveTextContent(/MỘT lần/);
    expect(within(shown).getByRole('button', { name: /Sao chép/ })).toBeInTheDocument();
    await user.click(within(shown).getByRole('button', { name: 'Tôi đã lưu token' }));
    await waitFor(() => expect(screen.queryByText('wk_secret_value_123')).not.toBeInTheDocument());
  });

  it('thu hồi token có xác nhận: DELETE', async () => {
    const { calls } = setup({ entry: DETAIL, permissions: ALL, extra: { 'DELETE /service-accounts/sa1/tokens/t1': () => new Response(null, { status: 204 }) } });
    const user = userEvent.setup();
    await open(user);
    await user.click(await screen.findByRole('button', { name: 'Thu hồi' }));
    const dialog = await screen.findByRole('dialog');
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false);
    await user.click(within(dialog).getByRole('button', { name: /Xác nhận/ }));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.path === '/service-accounts/sa1/tokens/t1')).toBe(true));
  });

  it('SA bị vô hiệu: không cho tạo token; danh sách rỗng hiện trạng thái rỗng', async () => {
    setup({ entry: DETAIL, permissions: ALL, disabled: true, extra: { 'GET /service-accounts/sa1/tokens': () => json({ items: [] }) } });
    await open(userEvent.setup());
    expect(await screen.findByRole('button', { name: 'Tạo token' })).toHaveAttribute('aria-disabled', 'true');
  });
});

describe('I2a: tab Lịch sử của service account', () => {
  it('GET /service-accounts/sa1/history', async () => {
    const { calls } = setup({
      entry: DETAIL,
      permissions: ALL,
      extra: { 'GET /service-accounts/sa1/history': () => json({ items: [{ id: 'e1', occurred_at: '2026-01-02T00:00:00Z', actor: { type: 'user', name: 'Alice' }, action: 'service_account.disabled', module: 'core', result: 'success', request_id: 'r1', ip: '10.0.*.*', user_agent: 'x' }] }) },
    });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('tab', { name: /Lịch sử/ }));
    expect(await screen.findByText('service_account.disabled')).toBeInTheDocument();
    expect(calls.some((c) => c.path === '/service-accounts/sa1/history')).toBe(true);
  });
});

describe('I2a: axe', () => {
  it('chi tiết + tab Token không có vi phạm a11y', async () => {
    HTMLCanvasElement.prototype.getContext = (() => null) as never;
    const { container } = setup({ entry: DETAIL, permissions: ALL });
    await userEvent.setup().click(await screen.findByRole('tab', { name: /Token/ }));
    await screen.findByText('deploy');
    const r = await axe(container, { rules: { 'color-contrast': { enabled: false }, region: { enabled: false } } });
    expect(r.violations.map((v) => v.id)).toEqual([]);
  });
});
