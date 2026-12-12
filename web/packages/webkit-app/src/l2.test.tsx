import React from 'react';
import { describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { act, render, screen } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import {
  createApiClient,
  createModuleI18nResource,
  createWebkitI18n,
  defineModule,
  routeConflictKey,
  validateModules,
} from '@hieunyit/webkit-core';
import { createApp } from './index';

const json = (body: unknown) => new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } });

function renderApp(entry: string, modules: ReturnType<typeof defineModule>[]) {
  const fetchImpl = async (input: RequestInfo | URL) => {
    const path = new URL(String(input), 'http://t.local').pathname;
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    return json({ items: [] });
  };
  const { App } = createApp({
    modules,
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: [entry] }),
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'a@x.io', name: 'A', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      permissions: ['thing:read'],
    },
  });
  render(<App />);
}

function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
}

describe('TestL_X7: module i18n qua Suspense', () => {
  it('shell chờ bundle i18n của module, không bao giờ hiện key thô', async () => {
    const vi = deferred<{ default: Record<string, unknown> }>();
    const mod = defineModule({
      id: 'things',
      routes: [
        {
          path: '/things/$thingId',
          permission: 'thing:read',
          title: 'title.detail',
          page: async () => ({ default: () => <p>thing page</p> }),
        },
      ],
      nav: [{ section: 'main', label: 'nav.things', to: '/things/1', permission: 'thing:read' }],
      i18n: { vi: () => vi.promise, en: async () => ({ default: { nav: { things: 'Things' } } }) },
    });
    renderApp('/things/42', [mod]);
    await act(async () => {
      await new Promise((r) => setTimeout(r, 50));
    });
    expect(screen.queryByText('nav.things')).not.toBeInTheDocument();
    expect(screen.queryByText('thing page')).not.toBeInTheDocument();
    await act(async () => {
      vi.resolve({ default: { nav: { things: 'Đồ vật' }, title: { detail: 'Chi tiết đồ vật' } } });
    });
    expect(await screen.findByText('thing page')).toBeInTheDocument();
    expect(screen.getAllByText('Đồ vật').length).toBeGreaterThan(0);
    expect(screen.queryByText('nav.things')).not.toBeInTheDocument();
    // D4: routeDef.title (đã dịch) là nhãn breadcrumb kể cả với route có tham số.
    expect(screen.getByRole('navigation', { name: /Đường dẫn|Breadcrumb/i })).toHaveTextContent('Chi tiết đồ vật');
  });

  it('createModuleI18nResource: read() ném promise tới khi nạp xong; lỗi nạp không chặn', async () => {
    const i18n = createWebkitI18n('vi');
    const ok = defineModule({ id: 'ok', i18n: { vi: async () => ({ default: { a: 'A' } }) } });
    const res = createModuleI18nResource(i18n, [ok]);
    expect(() => res.read()).toThrow();
    await res.promise;
    expect(() => res.read()).not.toThrow();
    expect(i18n.t('ok:a')).toBe('A');

    const err = console.error;
    console.error = () => undefined;
    try {
      const bad = defineModule({ id: 'bad', i18n: { vi: () => Promise.reject(new Error('x')) } });
      const r2 = createModuleI18nResource(i18n, [bad]);
      await r2.promise;
      expect(() => r2.read()).not.toThrow();
    } finally {
      console.error = err;
    }
    expect(() => createModuleI18nResource(i18n, []).read()).not.toThrow();
  });
});

describe('TestL_X7: route trùng phát hiện lúc khởi động', () => {
  const page = async () => ({ default: () => null });
  it('tham số khác tên vẫn trùng; route lõi bị chặn; thông báo nêu rõ module', () => {
    expect(routeConflictKey('/a/$id/')).toBe(routeConflictKey('/a/{other}'));
    const a = defineModule({ id: 'a', routes: [{ path: '/items/$id', page, public: true }] });
    const b = defineModule({ id: 'b', routes: [{ path: '/items/$itemId', page, public: true }] });
    expect(() => validateModules([a, b])).toThrow(/Duplicate route path "\/items\/\$itemId" declared by modules "a"/);
    expect(() => createApp({ modules: [a, b], brand: { name: 'T' } })).toThrow(/Duplicate route path/);
    expect(() => defineModule({ id: 'c', routes: [{ path: '/reset/x', page, public: true }] })).toThrow(/reserved/);
    expect(() => validateModules([defineModule({ id: 'd', routes: [{ path: '/', page, public: true }] })])).toThrow(/home page/);
  });
});
