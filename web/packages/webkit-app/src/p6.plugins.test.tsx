import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { axe } from 'vitest-axe';
import { ApiError, createApiClient, defineModule } from '@hieunyit/webkit-core';
import { createApp } from './index';

// P6 (EXTERNAL-6 P1 mục 7 + việc còn mở của P5): duyệt năng lực làm mới /meta, renderer kết quả tìm kiếm của plugin
// nằm trong PluginErrorBoundary, 409 sau hộp xác thực lại vẫn hiện trong hộp xác nhận bật/tắt.

type Call = { method: string; path: string; body: any; headers: Record<string, string> };
type Handler = (c: Call) => Response | Promise<Response>;

const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  });

const AXE = { rules: { 'color-contrast': { enabled: false }, region: { enabled: false } } };
async function expectNoA11yViolations(el: Element) {
  const r = await axe(el, AXE);
  expect(r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([]);
}

const META = { version: '1', commit: 'c', built_at: '2026-01-01T00:00:00Z', deploy_env: 'prod', modules: [], features: {}, locales: ['vi', 'en'], import_kinds: [], export_kinds: [] };

let helloShouldThrow = 0;
let widgetShouldThrow = false;
let searchShouldThrow = false;

const hello = defineModule({
  id: 'hello',
  routes: [
    {
      path: '/hello',
      public: true,
      page: async () => ({
        default: function HelloPage() {
          if (helloShouldThrow > 0) {
            throw new ApiError({
              status: 500,
              problem: { type: 'about:blank', title: 'x', status: 500, code: 'internal', request_id: 'req-hello-42' } as never,
            });
          }
          return <div data-testid="hello-page">Hello page</div>;
        },
      }),
    },
  ],
  nav: [{ section: 'main', label: 'Hello', to: '/hello', public: true }],
  search: {
    renderResult: function HelloResult({ item, onSelect }: { item: { title: string }; onSelect: () => void }) {
      if (searchShouldThrow) throw new Error('search renderer boom');
      return (
        <div data-testid="hello-search-result" onClick={onSelect}>
          {item.title}
        </div>
      );
    },
  },
  i18n: { vi: async () => ({ default: { preferences: 'Tùy chọn Hello' } }) },
  slots: {
    'settings.personal.tabs': [
      { id: 'hello-tab', title: 'preferences', component: async () => ({ default: () => <div>Hello preferences</div> }) },
    ],
    'home.widgets': [
      {
        id: 'hello-widget',
        component: async () => ({
          default: function HelloWidget() {
            if (widgetShouldThrow) throw new Error('widget boom');
            return <div data-testid="hello-widget">Hello widget</div>;
          },
        }),
      },
    ],
  },
});

function plugin(over: Record<string, unknown> = {}) {
  return {
    id: 'hello',
    name: { vi: 'Xin chào', en: 'Hello' },
    description: { vi: 'Plugin mẫu', en: 'Sample plugin' },
    plugin_version: '1.2.0',
    version_installed: '1.2.0',
    state: 'enabled',
    state_reason: undefined,
    is_enabled: true,
    is_disableable: true,
    is_critical: false,
    is_security_relevant: false,
    is_default_enabled: true,
    requires: [],
    required_by: ['billing'],
    capabilities: { routes: ['/hello'], permissions: ['hello:*'], public_routes: [], egress: [], secrets: [], personal_data: false, search: false },
    capabilities_hash: 'sha256:a',
    approved_capabilities: { routes: ['/hello'], permissions: ['hello:*'] },
    approved_capabilities_hash: 'sha256:a',
    limits: { concurrency: 32, timeout_ms: 30000, db_pool: 4, job_workers: 2, rate_limit: 50, burst: 100 },
    permissions: [{ code: 'hello:read', description: { vi: 'Đọc', en: 'Read' }, is_plugin_disabled: false }],
    routes: [{ method: 'GET', path: '/hello/items', permissions: ['hello:read'], is_public: false, is_authenticated: true }],
    jobs: [{ kind: 'hello.sync', schedule: '@hourly' }],
    subscriptions: [],
    settings_schema: null,
    updated_at: '2026-12-01T00:00:00Z',
    version: 3,
    ...over,
  };
}

function setup(
  entry: string,
  opts: { enabled?: string[] | null; permissions?: string[]; handlers?: Record<string, Handler>; metaAfter?: string[] } = {},
) {
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const call: Call = {
      method,
      path,
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
      headers: (init?.headers ?? {}) as Record<string, string>,
    };
    calls.push(call);
    const h = opts.handlers?.[`${method} ${path}`];
    if (h) return h(call);
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (path === '/meta') return json({ ...META, enabled_plugins: opts.metaAfter ?? [] });
    if (method === 'GET') return json({ items: [] });
    return json({}, 201);
  };
  const meta = opts.enabled === null ? META : { ...META, enabled_plugins: opts.enabled ?? ['hello'] };
  const { App, router } = createApp({
    modules: [],
    plugins: [hello],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: [entry] }),
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      meta: meta as never,
      permissions: opts.permissions ?? ['system:manage', 'role:manage'],
    },
  });
  const r = render(<App />);
  return { calls, router, container: r.container };
}

const helloLinks = () => screen.queryAllByRole('button', { name: 'Hello' });

afterEach(() => {
  vi.restoreAllMocks();
  helloShouldThrow = 0;
  widgetShouldThrow = false;
  searchShouldThrow = false;
});

const problem = (status: number, code: string, extra: Record<string, unknown> = {}) =>
  json({ type: 'about:blank', title: code, status, code, request_id: `r-${code}`, ...extra }, status);

describe('P6: refreshMeta sau khi duyệt năng lực', () => {
  it('TestP_6_ApproveCapabilitiesRefreshesMeta', async () => {
    const user = userEvent.setup();
    const { calls } = setup('/admin/system?tab=plugins&plugin=hello&ptab=capabilities', {
      enabled: [],
      metaAfter: ['hello'],
      handlers: {
        'GET /plugins/hello': () =>
          json(
            plugin({
              state: 'pending_approval',
              capabilities: { routes: ['/hello'], permissions: ['hello:*'], egress: [{ host: 'api.example.com', ports: [443] }] },
              capabilities_hash: 'sha256:b',
            }),
          ),
        'POST /plugins/hello:approveCapabilities': () => json(plugin({ capabilities_hash: 'sha256:b', approved_capabilities_hash: 'sha256:b' })),
      },
    });
    await screen.findByTestId('wk-capability-diff');
    // Đang chờ duyệt: /meta chưa có hello → menu không có Hello.
    expect(helloLinks()).toHaveLength(0);
    await user.click(screen.getAllByRole('button', { name: 'Duyệt năng lực' })[0]!);
    await user.click(within(await screen.findByRole('dialog')).getByTestId('wk-confirm-submit'));
    await waitFor(() => expect(calls.some((c) => c.method === 'GET' && c.path === '/meta')).toBe(true));
    const approveAt = calls.findIndex((c) => c.path === '/plugins/hello:approveCapabilities');
    const metaAt = calls.findIndex((c, i) => i > approveAt && c.method === 'GET' && c.path === '/meta');
    expect(approveAt).toBeGreaterThanOrEqual(0);
    expect(metaAt).toBeGreaterThan(approveAt);
    // Menu của plugin hiện ngay, không cần F5.
    await waitFor(() => expect(helloLinks().length).toBeGreaterThan(0));
  });
});

it('restores translated plugin settings tabs from the URL and browser history', async () => {
  const user = userEvent.setup();
  const { router } = setup('/settings/profile?tab=hello-tab');
  await screen.findByText('Hello preferences');
  const tab = await screen.findByRole('tab', { name: 'Tùy chọn Hello' });
  expect(tab).toHaveAttribute('aria-selected', 'true');
  await user.click(screen.getAllByRole('tab')[0]!);
  await waitFor(() => expect(router.state.location.href).toBe('/settings/profile'));
  await user.click(screen.getByRole('tab', { name: 'Tùy chọn Hello' }));
  await waitFor(() => expect(router.state.location.href).toBe('/settings/profile?tab=hello-tab'));
  router.history.back();
  await waitFor(() => expect(screen.queryByText('Hello preferences')).toBeNull());
});

describe('P6: kết quả tìm kiếm của plugin nằm trong PluginErrorBoundary', () => {
  const searchHandlers = {
    'GET /search': () => json({ items: [{ module: 'hello', id: 'h1', title: 'Hello item', subtitle: 'sub', link_path: '/hello' }] }),
  };

  it('TestP_6_GlobalSearchPluginRendererRenders', async () => {
    const user = userEvent.setup();
    setup('/', { handlers: searchHandlers });
    await screen.findByTestId('hello-widget');
    await user.keyboard('{Control>}k{/Control}');
    await user.type(await screen.findByRole('combobox'), 'he');
    expect(await screen.findByTestId('hello-search-result')).toHaveTextContent('Hello item');
    await expectNoA11yViolations(screen.getByRole('listbox'));
    await user.keyboard('{Enter}');
    expect(await screen.findByTestId('hello-page')).toBeInTheDocument();
  });

  it('TestP_6_GlobalSearchPluginRendererCrashIsContained', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    searchShouldThrow = true;
    const user = userEvent.setup();
    const { calls } = setup('/', { handlers: searchHandlers });
    await screen.findByTestId('hello-widget');
    await user.keyboard('{Control>}k{/Control}');
    await user.type(await screen.findByRole('combobox'), 'he');
    // Renderer ném lỗi: dòng mặc định thay thế, hộp tìm kiếm và shell vẫn chạy, lỗi được báo về /client-errors.
    const option = await screen.findByRole('option');
    expect(option).toHaveTextContent('Hello item');
    expect(screen.queryByTestId('hello-search-result')).toBeNull();
    expect(screen.getByRole('combobox')).toBeInTheDocument();
    expect(screen.getAllByRole('navigation', { hidden: true }).length).toBeGreaterThan(0);
    await waitFor(() => expect(calls.some((c) => c.path === '/client-errors')).toBe(true));
    await expectNoA11yViolations(screen.getByRole('listbox'));
  });
});

describe('P6: 409 sau khi xác thực lại vẫn hiện trong hộp xác nhận bật/tắt', () => {
  async function toggleThroughReauth(path: string, conflict: Response) {
    const user = userEvent.setup();
    let posts = 0;
    const { calls } = setup('/admin/system?tab=plugins', {
      handlers: {
        'GET /plugins': () => json({ items: [plugin(), plugin({ id: 'billing', name: { vi: 'Thanh toán', en: 'Billing' }, state: 'disabled', is_enabled: false, requires: ['hello'], required_by: [] })] }),
        [`POST ${path}`]: () => (++posts === 1 ? problem(403, 'reauthentication_required') : conflict.clone()),
        'POST /auth/sessions/current:reauthenticate': () => json({ elevated_until: '2099-01-01T00:00:00Z' }),
      },
    });
    await screen.findByText('Xin chào');
    return { user, calls, posts: () => posts };
  }

  it('TestP_6_DisableReauthThen409StaysInDialog', async () => {
    const { user, calls, posts } = await toggleThroughReauth(
      '/plugins/hello:disable',
      problem(409, 'plugin_required_by', { required_by: ['billing'] }),
    );
    await user.click(screen.getByRole('switch', { name: 'Tắt Xin chào' }));
    const confirm = await screen.findByRole('dialog');
    await user.click(within(confirm).getByTestId('wk-confirm-submit'));
    // Server đòi phiên elevated → hộp "Xác nhận lại danh tính" mở chồng lên.
    const reauthTitle = await screen.findByText('Xác nhận lại danh tính');
    const reauth = reauthTitle.closest('[role=dialog]') as HTMLElement;
    await user.type(within(reauth).getByLabelText(/Mã từ ứng dụng xác thực/), '123456');
    await user.click(within(reauth).getByRole('button', { name: 'Xác nhận' }));
    await waitFor(() => expect(posts()).toBe(2));
    expect(calls.some((c) => c.path === '/auth/sessions/current:reauthenticate')).toBe(true);
    // Hộp xác thực lại đóng; hộp xác nhận vẫn mở và hiện 409 (ai đang dùng plugin).
    await waitFor(() => expect(screen.queryByText('Xác nhận lại danh tính')).toBeNull());
    const dialogs = await screen.findAllByRole('dialog');
    expect(dialogs).toHaveLength(1);
    await waitFor(() => expect(dialogs[0]).toHaveTextContent(/đang được dùng bởi billing/));
    expect(within(dialogs[0]!).getByRole('alert')).toBeInTheDocument();
  });

  it('TestP_6_EnableReauthThen409MissingDepsStaysInDialog', async () => {
    const { user, posts } = await toggleThroughReauth(
      '/plugins/billing:enable',
      problem(409, 'dependency_disabled', { missing: ['hello'] }),
    );
    await user.click(screen.getByRole('switch', { name: 'Bật Thanh toán' }));
    await user.click(within(await screen.findByRole('dialog')).getByTestId('wk-confirm-submit'));
    const reauth = (await screen.findByText('Xác nhận lại danh tính')).closest('[role=dialog]') as HTMLElement;
    await user.type(within(reauth).getByLabelText(/Mã từ ứng dụng xác thực/), '123456');
    await user.keyboard('{Enter}');
    await waitFor(() => expect(posts()).toBe(2));
    await waitFor(() => expect(screen.queryByText('Xác nhận lại danh tính')).toBeNull());
    const dialogs = await screen.findAllByRole('dialog');
    expect(dialogs).toHaveLength(1);
    await waitFor(() => expect(dialogs[0]).toHaveTextContent(/hello/));
    expect(within(dialogs[0]!).getByRole('alert')).toBeInTheDocument();
  });

  it('TestP_6_ReauthCancelledShowsErrorInDialog', async () => {
    const { user, posts } = await toggleThroughReauth('/plugins/hello:disable', problem(409, 'plugin_required_by', { required_by: ['billing'] }));
    await user.click(screen.getByRole('switch', { name: 'Tắt Xin chào' }));
    await user.click(within(await screen.findByRole('dialog')).getByTestId('wk-confirm-submit'));
    const reauth = (await screen.findByText('Xác nhận lại danh tính')).closest('[role=dialog]') as HTMLElement;
    await user.click(within(reauth).getByRole('button', { name: 'Huỷ' }));
    await waitFor(() => expect(screen.queryByText('Xác nhận lại danh tính')).toBeNull());
    expect(posts()).toBe(1);
    const dialogs = await screen.findAllByRole('dialog');
    expect(dialogs).toHaveLength(1);
    expect(within(dialogs[0]!).getByRole('alert')).toBeInTheDocument();
  });
});
