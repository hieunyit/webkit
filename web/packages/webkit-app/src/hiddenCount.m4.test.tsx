import React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nextProvider } from 'react-i18next';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient, createWebkitI18n } from '@hieunyit/webkit-core';
import { HiddenCountNote } from '@hieunyit/webkit-ui';
import { createApp } from './index';

// M4 (gap #7, RBAC-06/SEC-09): danh sách bị giới hạn phạm vi chỉ nhận hidden_count; giao diện hiện ghi chú nhỏ dưới bảng.
type Call = { method: string; path: string; search: string };
const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
const binding = { id: 'b1', subject_type: 'user', subject_id: 'u9', role_id: 'r2', created_at: '2026-01-01T00:00:00Z' };
const user2 = { id: 'u2', email: 'b@x.io', name: 'Bob', status: 'active', created_at: '2026-01-01T00:00:00Z' };

function setup(entry: string, routes: Record<string, () => Response>, permissions: string[]) {
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    calls.push({ method, path, search: url.search });
    const h = routes[`${method} ${path}`];
    if (h) return h();
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    return json({ items: [] });
  };
  const { App } = createApp({
    modules: [],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: [entry] }),
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      permissions,
    },
  });
  render(<App />);
  return { calls };
}

describe('TestM_7: hidden_count', () => {
  it('HiddenCountNote: chỉ hiện khi > 0, có bản vi và en', async () => {
    const vi = createWebkitI18n('vi');
    const { rerender } = render(
      <I18nextProvider i18n={vi}>
        <HiddenCountNote count={0} />
      </I18nextProvider>,
    );
    expect(screen.queryByTestId('hidden-count-note')).toBeNull();
    rerender(
      <I18nextProvider i18n={vi}>
        <HiddenCountNote count={3} />
      </I18nextProvider>,
    );
    expect(screen.getByTestId('hidden-count-note')).toHaveTextContent('3 mục bị ẩn do giới hạn phạm vi quyền');
    const en = createWebkitI18n('en');
    await en.changeLanguage('en');
    rerender(
      <I18nextProvider i18n={en}>
        <HiddenCountNote count={2} />
      </I18nextProvider>,
    );
    expect(screen.getByTestId('hidden-count-note')).toHaveTextContent('2 item(s) hidden by your permission scope');
  });

  it('role bindings: gửi include_hidden_count=true và hiện ghi chú dưới bảng', async () => {
    const { calls } = setup('/admin/rbac?tab=bindings', { 'GET /role-bindings': () => json({ items: [binding], hidden_count: 4 }) }, ['role:manage', 'member:manage']);
    await screen.findByText('u9');
    expect(calls.find((c) => c.path === '/role-bindings')!.search).toContain('include_hidden_count=true');
    expect(await screen.findByText('4 mục bị ẩn do giới hạn phạm vi quyền')).toBeInTheDocument();
  });

  it('role bindings: hidden_count 0 (super admin) thì không có ghi chú', async () => {
    setup('/admin/rbac?tab=bindings', { 'GET /role-bindings': () => json({ items: [binding], hidden_count: 0 }) }, ['role:manage', 'member:manage']);
    await screen.findByText('u9');
    expect(screen.queryByTestId('hidden-count-note')).toBeNull();
  });

  it('quyền hiệu lực của người dùng: hiện số nguồn quyền bị ẩn', async () => {
    setup(
      '/admin/iam?user=u2',
      {
        'GET /users/u2': () => json(user2),
        'GET /users/u2/effective-permissions': () =>
          json({ items: [{ role: { id: 'r1', name: 'Quản trị viên', is_system: true }, permissions: [], via: { type: 'direct', binding_id: 'b1' } }], hidden_count: 2 }),
      },
      ['user:manage'],
    );
    const u = userEvent.setup();
    await u.click(await screen.findByRole('tab', { name: 'Quyền hiệu lực' }));
    expect(await screen.findByText('Quản trị viên')).toBeInTheDocument();
    expect(await screen.findByText('2 mục bị ẩn do giới hạn phạm vi quyền')).toBeInTheDocument();
  });

  it('service account: hiện hidden_count của danh sách', async () => {
    setup(
      '/admin/iam?tab=service-accounts',
      {
        'GET /service-accounts': () =>
          json({ items: [{ id: 'sa1', name: 'ci-bot', owner_user_id: 'u1', status: 'active', created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }], hidden_count: 5 }),
      },
      ['user:manage', 'member:manage'],
    );
    await screen.findByText('ci-bot');
    await waitFor(() => expect(screen.getByText('5 mục bị ẩn do giới hạn phạm vi quyền')).toBeInTheDocument());
  });
});
