import React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import { axe } from 'vitest-axe';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from '../../../index';

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } });

const tokens = [
  {
    id: 't1', owner_type: 'user', owner_id: 'u2', owner_name: 'Bob', name: 'ci-deploy', prefix: 'wk_ab12',
    expires_at: '2027-06-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z', idle_days: 120,
  },
  {
    id: 't2', owner_type: 'service_account', owner_id: 'sa1', owner_name: 'billing-bot', name: 'nightly', prefix: 'wk_cd34',
    expires_at: '2027-06-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z', last_used_at: '2026-08-01T00:00:00Z', idle_days: 133,
  },
];

function setup(permissions: string[], body: unknown = { items: tokens, threshold_days: 90 }) {
  const paths: string[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const method = (init?.method ?? 'GET').toUpperCase();
    paths.push(`${method} ${path}`);
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (path === '/unused-api-tokens') return json(body);
    return json({ items: [] });
  };
  const { App } = createApp({
    modules: [],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: ['/admin/iam?tab=unused-tokens'] }),
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      permissions,
    },
  });
  const { container } = render(<App />);
  return { paths, container };
}

describe('N2/O3 IAM-11: token lâu không dùng ở hub IAM (cần user:manage, không cần system:manage)', () => {
  it('liệt kê token cá nhân và service account với ngưỡng ngày', async () => {
    const { container } = setup(['user:manage']);
    expect(await screen.findByText('ci-deploy')).toBeInTheDocument();
    expect(screen.getByText('billing-bot')).toBeInTheDocument();
    expect(screen.getByText('Token API không dùng quá 90 ngày')).toBeInTheDocument();
    // Hub IAM cũng có tab "Service account": kiểm trong bảng.
    expect(within(screen.getByRole('table')).getByText('Tài khoản dịch vụ')).toBeInTheDocument();
    expect(screen.getByText('Chưa dùng')).toBeInTheDocument();
    const r = await axe(container, { rules: { 'color-contrast': { enabled: false }, region: { enabled: false } } });
    expect(r.violations.map((v) => v.id)).toEqual([]);
  });

  it('báo đã tắt khi threshold_days = 0', async () => {
    setup(['user:manage'], { items: [], threshold_days: 0 });
    expect(await screen.findByText(/policies.unused_token_days = 0/)).toBeInTheDocument();
  });

  it('ẩn tab khi thiếu user:manage và không gọi API', async () => {
    const { paths } = setup(['group:manage']);
    expect(await screen.findByRole('tab', { name: /Nhóm/ })).toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'Token lâu không dùng' })).toBeNull();
    expect(paths).not.toContain('GET /unused-api-tokens');
  });
});
