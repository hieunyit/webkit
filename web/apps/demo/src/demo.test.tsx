import '@testing-library/jest-dom/vitest';
import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from '@hieunyit/webkit-app';
import inventory from './modules/inventory';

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
      return jsonRes({ items: [] });
    });

    const api = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    const history = createMemoryHistory({ initialEntries: ['/resources'] });

    const { App } = createApp({
      modules: [inventory],
      brand: { name: 'FCI Inventory', primaryColor: '#1d4ed8', primaryForegroundColor: '#ffffff' },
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
    expect(screen.getByText('database')).toBeInTheDocument();
    expect(document.querySelector('[data-env-tier="prod"]')).toHaveTextContent('PROD');
    expect(await screen.findByTestId('inventory-context-switcher')).toBeInTheDocument();
  });
});
