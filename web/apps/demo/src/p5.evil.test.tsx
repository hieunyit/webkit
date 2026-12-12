import '@testing-library/jest-dom/vitest';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from '@hieunyit/webkit-app';
import inventory from '@webkit-plugin/inventory';
// Test-only fixture (PLATFORM-EXT-PLAN §1.9.7): never in plugins_gen.ts, imported by path from this test alone.
import evil from '../../../../plugins/_evil/frontend';

const META = {
  version: '1', commit: 'c', built_at: '2026-01-01T00:00:00Z', deploy_env: 'prod', modules: [], features: {},
  locales: ['vi', 'en'], import_kinds: [], export_kinds: [], enabled_plugins: ['inventory', 'evil'],
};

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } });

afterEach(() => vi.restoreAllMocks());

describe('P5 §1.9.7: frontend of a hostile plugin', () => {
  it('TestP_5_EvilWidgetThrowsIsContained', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const posted: string[] = [];
    const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input), 'http://t.local').pathname.replace(/^\/api\/v1/, '');
      if ((init?.method ?? 'GET').toUpperCase() === 'POST') posted.push(path);
      if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
      if (path === '/meta') return json(META);
      return json({ items: [] });
    };
    const { App } = createApp({
      modules: [],
      plugins: [inventory, evil],
      brand: { name: 'T' },
      apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
      history: createMemoryHistory({ initialEntries: ['/'] }),
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 'c' },
        user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
        meta: META as never,
        permissions: ['resource:read'],
      },
    });
    render(<App />);
    // the throwing widget is replaced by the plugin crash notice...
    const notice = await screen.findByTestId('wk-plugin-crash');
    expect(notice).toHaveTextContent('Plugin evil gặp lỗi');
    // ...while the other plugin's widget, the navigation and the rest of the page keep working
    expect(await screen.findByTestId('inventory-summary-widget')).toBeInTheDocument();
    expect(screen.getAllByRole('navigation').length).toBeGreaterThan(0);
    expect(screen.getAllByTestId('wk-plugin-crash')).toHaveLength(1);
    expect(posted.filter((p) => p.startsWith('/resources'))).toHaveLength(0); // nothing written on its behalf
  });
});
