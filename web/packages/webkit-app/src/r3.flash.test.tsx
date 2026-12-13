import React from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { act, render, screen } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient, defineModule } from '@hieunyit/webkit-core';
import { createApp } from './index';

const json = (body: unknown) => new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } });
const tick = (ms = 30) => act(async () => void (await new Promise((r) => setTimeout(r, ms))));

function gate() {
  let open!: () => void;
  const wait = new Promise<void>((r) => (open = r));
  return { open, wait };
}

/** App tải phiên thật qua fetch giả; mỗi path có thể bị giữ lại bằng một gate. */
function start(entry: string, perms: string[], gates: Record<string, ReturnType<typeof gate>> = {}, plugins: ReturnType<typeof defineModule>[] = []) {
  const bodies: Record<string, unknown> = {
    '/auth/sessions/current': { id: 's1', status: 'active', csrf_token: 'c', is_current: true },
    '/me': { id: 'u1', email: 'a@x.io', name: 'A', status: 'active', created_at: '2026-01-01T00:00:00Z' },
    '/me/permissions': { permissions: perms },
    '/me/preferences': { locale: 'vi' },
    '/me/notifications:count': { unread_count: 0 },
    '/meta': { version: '1', locales: ['vi'], default_locale: 'vi', features: {}, enabled_plugins: plugins.map((p) => p.id) },
  };
  const fetchImpl = async (input: RequestInfo | URL) => {
    const path = new URL(String(input), 'http://t.local').pathname.replace('/api/v1', '');
    await gates[path]?.wait;
    return json(bodies[path] ?? { items: [] });
  };
  const { App } = createApp({
    modules: [defineModule({ id: 'base' })],
    plugins,
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: [entry] }),
  });
  render(<App />);
}

let observer: MutationObserver | undefined;
afterEach(() => observer?.disconnect());

describe('R3: shell và trang 403 không nháy khi tải trang', () => {
  it('chưa có câu trả lời /me/permissions thì không bao giờ hiện 403', async () => {
    let seen = 0;
    observer = new MutationObserver(() => {
      if (document.querySelector('[data-testid="wk-page-403"]')) seen += 1;
    });
    observer.observe(document.body, { childList: true, subtree: true });
    const perms = gate();
    start('/admin/iam', [], { '/me/permissions': perms });
    await tick(80);
    expect(seen).toBe(0);
    await act(async () => perms.open());
    expect(await screen.findByTestId('wk-page-403')).toBeInTheDocument();
  });

  it('/meta bật plugin sau khi shell đã hiện: shell vẫn thấy được, plugin hiện khi i18n đã nạp', async () => {
    const meta = gate();
    const strings = gate();
    const plugin = defineModule({
      id: 'late',
      nav: [{ section: 'main', label: 'nav.late', to: '/late', public: true }],
      i18n: {
        vi: async () => {
          await strings.wait;
          return { default: { nav: { late: 'Đến muộn' } } };
        },
        en: async () => ({ default: { nav: { late: 'Late' } } }),
      },
    });
    start('/admin/iam', [], { '/meta': meta }, [plugin]);
    const page = await screen.findByTestId('wk-page-403');
    expect(page).toBeVisible();
    await act(async () => meta.open());
    await tick(80);
    expect(page).toBeVisible(); // trước đây cả shell bị Suspense ẩn đi (display: none) tới khi i18n plugin về
    expect(screen.queryByText(/nav\.late|Đến muộn/)).not.toBeInTheDocument();
    await act(async () => strings.open());
    await tick();
    expect(screen.getAllByText('Đến muộn').length).toBeGreaterThan(0);
  });
});
