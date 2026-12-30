import '@testing-library/jest-dom/vitest';
import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from '@hieunyit/webkit-app';
import inventory from '@webkit-plugin/inventory';

function jsonRes(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

describe('demo app with inventory module', () => {
  it('mounts inventory module routes, slots, and renders ResourceList with EnvBadge', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes('/resources')) {
        return jsonRes({
          items: [
            { id: 'r1', name: 'pg-main-01', kind: 'database', status: 'active', labels: { env: 'prod' } },
          ],
        });
      }
      if (url.includes('/notifications:count')) {
        return jsonRes({ unread_count: 0 });
      }
      if (url.includes('/me/permissions')) {
        const scope = { module: 'inventory', type: 'customer', id: '01900000-0000-7000-8000-0000000c0001', name: 'ACME Corp' };
        return jsonRes({ permissions: ['resource:read'], sources: [{ permissions: ['resource:read'], scope }] });
      }
      return jsonRes({ items: [] });
    });

    const api = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    const history = createMemoryHistory({ initialEntries: ['/resources'] });

    const { App } = createApp({
      modules: [inventory],
      brand: { name: 'Webkit', primaryColor: '#2563eb', primaryForegroundColor: '#ffffff' },
      apiClient: api,
      history,
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 't1' },
        user: { id: 'u1', email: 'ops@fci.vn', name: 'Ops User', status: 'active', created_at: '2026-01-01T00:00:00Z' },
        permissions: ['resource:read', 'resource:write'],
      },
    });

    render(<App />);

    expect(await screen.findByText('pg-main-01')).toBeInTheDocument();
    expect(screen.getAllByText('Cơ sở dữ liệu').length).toBeGreaterThan(0); // the cell and its phone line
    expect(document.querySelector('[data-env-tier="prod"]')).toHaveTextContent('PROD');
    // The switcher lists the customers the user holds a role on (real scope ids the API accepts).
    const switcher = await screen.findByTestId('inventory-context-switcher');
    expect(switcher).toHaveTextContent('ACME Corp');
    expect(switcher.querySelector('option[value="inventory.customer:01900000-0000-7000-8000-0000000c0001"]')).not.toBeNull();
  });

  it('hides the customer switcher when the user has no customer-scoped role', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes('/me/permissions')) return jsonRes({ permissions: ['resource:read'], sources: [{ permissions: ['resource:read'] }] });
      if (url.includes('/notifications:count')) return jsonRes({ unread_count: 0 });
      return jsonRes({ items: [] });
    });
    const { App } = createApp({
      modules: [inventory],
      brand: { name: 'Webkit' },
      apiClient: createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch }),
      history: createMemoryHistory({ initialEntries: ['/resources'] }),
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 't1' },
        user: { id: 'u1', email: 'ops@fci.vn', name: 'Ops User', status: 'active', created_at: '2026-01-01T00:00:00Z' },
        permissions: ['resource:read'],
      },
    });
    render(<App />);
    await waitFor(() => expect(fetchMock.mock.calls.some(([u]) => String(u).includes('/me/permissions'))).toBe(true));
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByTestId('inventory-context-switcher')).toBeNull();
  });
});

describe('TestM_7: inventory hidden_count', () => {
  it('ResourceList gửi include_hidden_count=true và hiện ghi chú dưới bảng', async () => {
    const urls: string[] = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      urls.push(url);
      if (url.includes('/resources?') || url.endsWith('/resources')) {
        return jsonRes({ items: [{ id: 'r1', name: 'pg-main-01', kind: 'database', status: 'active', labels: { env: 'prod' } }], hidden_count: 7 });
      }
      if (url.includes('/notifications:count')) return jsonRes({ unread_count: 0 });
      return jsonRes({ items: [] });
    });
    const { App } = createApp({
      modules: [inventory],
      brand: { name: 'Webkit' },
      apiClient: createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch }),
      history: createMemoryHistory({ initialEntries: ['/resources'] }),
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 't1' },
        user: { id: 'u1', email: 'ops@fci.vn', name: 'Ops User', status: 'active', created_at: '2026-01-01T00:00:00Z' },
        permissions: ['resource:read'],
      },
    });
    render(<App />);
    expect(await screen.findByText('pg-main-01')).toBeInTheDocument();
    expect(urls.some((u) => u.includes('/resources?') && u.includes('include_hidden_count=true'))).toBe(true);
    expect(await screen.findByText('7 mục bị ẩn do giới hạn phạm vi quyền')).toBeInTheDocument();
  });
});
