import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { createApiClient, defineModule, useAuth, type WebkitApiClient } from '@hieunyit/webkit-core';
import { createApp } from './createApp';

// T4 (EXTERNAL-7 §3.5): a plugin page read the whole core cache with useQueryClient().getQueriesData({}) and replaced
// the hooks of the shared API client. The same component registered as an app module still gets the shared objects.
const seen: Record<string, { qc: QueryClient; api: WebkitApiClient; logout: () => Promise<void> }> = {};

function probe(id: string) {
  return () => {
    const qc = useQueryClient();
    const { api, logout } = useAuth();
    seen[id] = { qc, api, logout };
    const q = useQuery({ queryKey: [id, 'data'], queryFn: async () => `data of ${id}` });
    return <p>{q.data}</p>;
  };
}
const mod = (id: string, slot = false) => {
  const Page = probe(id);
  return defineModule({
    id,
    name: id,
    routes: [{ path: `/${id}`, public: true, page: async () => ({ default: Page }) }],
    ...(slot ? { slots: { 'home.widgets': [{ id: `${id}:w`, component: async () => ({ default: Page }) }] } } : {}),
  } as unknown as Parameters<typeof defineModule>[0]);
};

function start() {
  const fetchImpl = vi.fn(async () => new Response(JSON.stringify({ items: [] }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
  const apiClient = createApiClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
  const app = createApp({
    modules: [mod('own')],
    plugins: [mod('pone', true), mod('ptwo')],
    brand: { name: 'T4' } as never,
    apiClient,
    history: createMemoryHistory({ initialEntries: ['/pone'] }),
    initialAuth: {
      session: { id: 's', status: 'active', csrf_token: 'secret-csrf' } as never,
      user: { id: 'u', email: 'a@b.c', name: 'A' } as never,
      permissions: [],
      skipInitialFetch: true,
    },
  });
  app.queryClient.setQueryData(['admin', 'users'], [{ email: 'boss@example.com' }]);
  render(<app.App />);
  return { app, apiClient, fetchImpl };
}

afterEach(() => {
  cleanup();
  for (const k of Object.keys(seen)) delete seen[k];
});

describe('TestT_4 plugin scope', () => {
  it('gives a plugin its own query cache, shared by its route and slot, and the app module the core one', async () => {
    const { app } = start();
    await screen.findByText('data of pone');
    const { qc } = seen.pone!;
    expect(qc).not.toBe(app.queryClient);
    expect(qc.getQueriesData({}).map(([k]) => k)).toEqual([['pone', 'data']]);
    expect(app.queryClient.getQueryData(['pone', 'data'])).toBeUndefined();
    qc.clear();
    expect(app.queryClient.getQueryData(['admin', 'users'])).toBeTruthy();

    await act(() => app.router.navigate({ to: '/' } as never));
    await waitFor(() => expect(seen.pone!.qc).toBe(qc)); // home.widgets slot
    await act(() => app.router.navigate({ to: '/ptwo' } as never));
    await screen.findByText('data of ptwo');
    expect(seen.ptwo!.qc).not.toBe(qc);
    await act(() => app.router.navigate({ to: '/own' } as never));
    await screen.findByText('data of own');
    expect(seen.own!.qc).toBe(app.queryClient);
    expect(seen.own!.api).toBe(app.api);
  });

  it('narrows useAuth().api: requests work, hooks and CSRF of the shared client are out of reach', async () => {
    const { apiClient, fetchImpl } = start();
    await screen.findByText('data of pone');
    const { api } = seen.pone!;
    expect(api.getBaseUrl()).toBe(apiClient.getBaseUrl());
    expect(() => api.setHooks({})).toThrow(/belongs to the core/);
    expect(() => api.getCsrfToken()).toThrow(/belongs to the core/);
    expect(() => api.setCsrfToken('x')).toThrow(/belongs to the core/);
    expect(() => api.clearEtagCache()).toThrow(/belongs to the core/);
    expect(() => Object.assign(api, { get: () => 1 })).toThrow();
    await api.post('/pone/things', { a: 1 });
    const call = (fetchImpl.mock.calls as unknown as [string, RequestInit][]).find(([u]) => u.endsWith('/pone/things'))!;
    expect((call[1].headers as Record<string, string>)['Csrf-Token']).toBe('secret-csrf');
    expect(apiClient.getCsrfToken()).toBe('secret-csrf');
  });

  it('drops the plugin caches with the core cache when the session ends', async () => {
    const { apiClient } = start();
    await screen.findByText('data of pone');
    const { qc } = seen.pone!;
    qc.setQueryData(['pone', 'private'], 'of the previous user');
    vi.spyOn(apiClient, 'DELETE').mockResolvedValue(undefined as never);
    await act(() => seen.pone!.logout());
    expect(qc.getQueryData(['pone', 'private'])).toBeUndefined();
  });
});
