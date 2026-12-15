import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { axe } from 'vitest-axe';
import { ApiError, createApiClient, defineModule } from '@hieunyit/webkit-core';
import { createApp } from './index';
import { catalogFromSpec } from './pages/admin/plugins/ApiCatalogSection';
import { diffCapabilities } from './pages/admin/plugins/capabilities';
import { groupPermissionTree } from './pages/admin/rbac/permissions';
import viPlugins from './i18n/plugins.vi.json';
import enPlugins from './i18n/plugins.en.json';

// P4 (PLATFORM-EXT-PLAN §1.5, §1.9.5, §9; plugin-contract v1.3): lọc theo plugin đang bật, ErrorBoundary riêng cho
// plugin, trang quản trị Plugin / chi tiết / Danh mục API, cây quyền và "Menu thấy được" trong trình sửa vai trò.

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
  slots: {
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
  const { App, i18n } = createApp({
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
  return { calls, container: r.container, i18n };
}

const helloLinks = () => screen.queryAllByRole('button', { name: 'Hello' });

afterEach(() => {
  vi.restoreAllMocks();
  helloShouldThrow = 0;
  widgetShouldThrow = false;
});

describe('P4.1: lọc route/nav/slot theo /meta.enabled_plugins', () => {
  it('TestP_4_1_EnabledPluginShowsNavRouteAndSlot', async () => {
    setup('/');
    expect(await screen.findByTestId('hello-widget')).toBeInTheDocument();
    expect(helloLinks().length).toBeGreaterThan(0);
  });

  it('TestP_4_1_DisabledPluginHidesNavAndSlot_RouteShowsFeatureOff', async () => {
    setup('/hello', { enabled: [] });
    const page = await screen.findByTestId('wk-plugin-disabled');
    expect(page).toHaveTextContent('Tính năng đang tắt');
    expect(page).toHaveTextContent('hello');
    expect(screen.queryByTestId('hello-page')).toBeNull();
    expect(helloLinks()).toHaveLength(0);
    await expectNoA11yViolations(page);
  });

  it('TestP_4_1_OldServerWithoutFieldTreatsAllEnabled', async () => {
    setup('/hello', { enabled: null });
    expect(await screen.findByTestId('hello-page')).toBeInTheDocument();
  });
});

describe('P4.2: ErrorBoundary riêng cho plugin (route, slot)', () => {
  it('TestP_4_2_RouteCrashShowsPluginErrorWithRequestIdAndRetry', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    helloShouldThrow = 1;
    const { calls } = setup('/hello');
    const crash = await screen.findByTestId('wk-plugin-crash');
    expect(crash).toHaveTextContent('Plugin hello gặp lỗi');
    expect(crash).toHaveTextContent('req-hello-42');
    // App vẫn chạy: sidebar còn đó, không trắng trang.
    expect(screen.getAllByRole('navigation').length).toBeGreaterThan(0);
    await waitFor(() => expect(calls.some((c) => c.path === '/client-errors')).toBe(true));
    helloShouldThrow = 0;
    await userEvent.setup().click(within(crash).getByRole('button', { name: 'Thử lại' }));
    expect(await screen.findByTestId('hello-page')).toBeInTheDocument();
  });

  it('TestP_4_2_WidgetCrashIsolated', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    widgetShouldThrow = true;
    setup('/');
    const notice = await screen.findByTestId('wk-plugin-crash');
    expect(notice).toHaveTextContent('Plugin hello gặp lỗi');
    expect(helloLinks().length).toBeGreaterThan(0);
    await expectNoA11yViolations(notice);
    widgetShouldThrow = false;
    await userEvent.setup().click(within(notice).getByRole('button', { name: 'Thử lại' }));
    expect(await screen.findByTestId('hello-widget')).toBeInTheDocument();
  });
});

describe('P4.3: System › Plugin', () => {
  it('TestP_4_3_ListColumnsBadgesAnd409RequiredBy', async () => {
    const user = userEvent.setup();
    const { calls } = setup('/admin/system?tab=plugins', {
      handlers: {
        'GET /plugins': () => json({ items: [plugin(), plugin({ id: 'billing', name: { vi: 'Thanh toán', en: 'Billing' }, state: 'tripped', state_reason: 'breaker_tripped', requires: ['hello'], required_by: [] })] }),
        'POST /plugins/hello:disable': () =>
          json({ type: 'about:blank', title: 'Conflict', status: 409, code: 'plugin_required_by', request_id: 'r9', required_by: ['billing'] }, 409),
      },
    });
    expect(await screen.findByText('Xin chào')).toBeInTheDocument();
    const badges = [...document.querySelectorAll('[data-plugin-state]')].map((b) => [b.getAttribute('data-plugin-state'), b.textContent]);
    expect(badges).toEqual([
      ['enabled', 'Đang bật'],
      ['tripped', 'Ngắt tự động'],
    ]);
    expect(document.querySelector('[data-plugin-state=tripped]')).toHaveAttribute('title', expect.stringContaining('ngắt tự động'));
    await user.click(screen.getByRole('switch', { name: 'Tắt Xin chào' }));
    const dlg = await screen.findByRole('dialog');
    expect(dlg).toHaveTextContent('Dữ liệu và phân quyền được giữ nguyên');
    await user.click(within(dlg).getByTestId('wk-confirm-submit'));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST')).toBe(true));
    await waitFor(() => expect(dlg).toHaveTextContent(/đang được dùng bởi billing/));
    const post = calls.find((c) => c.path === '/plugins/hello:disable')!;
    expect(post.headers['If-Match']).toBe('"v3"');
    await expectNoA11yViolations(document.body);
  });

  it('TestP_4_3_ToggleInvalidatesMetaSoNavUpdatesWithoutReload', async () => {
    const user = userEvent.setup();
    const { calls } = setup('/admin/system?tab=plugins', {
      metaAfter: [],
      handlers: {
        'GET /plugins': () => json({ items: [plugin({ required_by: [] })] }),
        'POST /plugins/hello:disable': () => json(plugin({ state: 'disabled', is_enabled: false, version: 4 })),
      },
    });
    await screen.findByText('Xin chào');
    expect(helloLinks().length).toBeGreaterThan(0);
    await user.click(screen.getByRole('switch', { name: 'Tắt Xin chào' }));
    await user.click(within(await screen.findByRole('dialog')).getByTestId('wk-confirm-submit'));
    await waitFor(() => expect(helloLinks()).toHaveLength(0));
    expect(calls.some((c) => c.method === 'GET' && c.path === '/meta')).toBe(true);
  });

  it('TestP_4_3_DetailPendingApprovalDiffApprove_SettingsSchemaForm', async () => {
    const user = userEvent.setup();
    const pending = plugin({
      state: 'pending_approval',
      capabilities: { routes: ['/hello'], permissions: ['hello:*'], egress: [{ host: 'api.example.com', ports: [443] }] },
      capabilities_hash: 'sha256:b',
      settings_schema: {
        type: 'object',
        properties: {
          greeting: { type: 'string', maxLength: 50, 'x-label': { vi: 'Lời chào', en: 'Greeting' } },
          limit: { type: 'integer', minimum: 1, maximum: 10, 'x-label': { vi: 'Giới hạn', en: 'Limit' } },
          api_key: { type: 'string', 'x-secret': true, 'x-env': 'WEBKIT_PLUGIN_HELLO_API_KEY', 'x-label': { vi: 'Khoá API', en: 'API key' } },
        },
      },
    });
    const { calls } = setup('/admin/system?tab=plugins&plugin=hello&ptab=capabilities', {
      handlers: {
        'GET /plugins/hello': () => json(pending),
        'POST /plugins/hello:approveCapabilities': () => json(plugin()),
        'GET /plugins/hello/settings': () => json({ values: { greeting: 'Hi', limit: 3 }, version: 7 }),
        'PATCH /plugins/hello/settings': (c) => json({ values: { greeting: 'Hi', ...c.body }, version: 8 }),
      },
    });
    const diff = await screen.findByTestId('wk-capability-diff');
    expect(diff).toHaveTextContent('api.example.com:443');
    expect(diff).toHaveTextContent('Nhạy cảm');
    await user.click(screen.getAllByRole('button', { name: 'Duyệt năng lực' })[0]!);
    await user.click(within(await screen.findByRole('dialog')).getByTestId('wk-confirm-submit'));
    await waitFor(() => expect(calls.find((c) => c.path === '/plugins/hello:approveCapabilities')?.body).toEqual({ capabilities_hash: 'sha256:b' }));

    await user.click(screen.getByRole('tab', { name: 'Cài đặt' }));
    const limit = await screen.findByLabelText('Giới hạn');
    expect(screen.getByLabelText('Khoá API')).toHaveAttribute('placeholder', 'Đặt qua biến môi trường');
    expect(screen.getByText(/WEBKIT_PLUGIN_HELLO_API_KEY/)).toBeInTheDocument();
    await user.clear(limit);
    await user.type(limit, '99');
    await user.click(screen.getByRole('button', { name: 'Lưu' }));
    expect(await screen.findByText(/10/, { selector: '[role=alert] *' })).toBeInTheDocument();
    expect(calls.some((c) => c.method === 'PATCH')).toBe(false);
    await user.clear(limit);
    await user.type(limit, '5');
    await user.click(screen.getByRole('button', { name: 'Lưu' }));
    await waitFor(() => expect(calls.find((c) => c.method === 'PATCH')).toBeTruthy());
    const patch = calls.find((c) => c.method === 'PATCH')!;
    expect(patch.body).toEqual({ limit: 5 });
    expect(patch.headers['If-Match']).toBe('"v7"');
    expect(patch.headers['Content-Type']).toBe('application/merge-patch+json');
    await expectNoA11yViolations(document.body);
  });
});

describe('P4.3: Danh mục API', () => {
  const spec = {
    servers: [{ url: '/api/v1' }],
    paths: {
      '/users': { get: { summary: 'List users', 'x-permission': 'user:manage' } },
      '/hello/items': {
        get: { 'x-permission': 'hello:read', 'x-plugin': 'hello' },
        delete: { 'x-permission': 'hello:write', 'x-plugin': 'hello', deprecated: true, 'x-sunset': '2027-07-01' },
      },
    },
  };

  it('TestP_4_3_CatalogFromMergedSpec', () => {
    const rows = catalogFromSpec(spec);
    expect(rows.map((r) => r.id)).toEqual(['DELETE /hello/items', 'GET /hello/items', 'GET /users']);
    expect(rows[0]).toMatchObject({ path: '/api/v1/hello/items', plugin: 'hello', deprecated: true, permission: 'hello:write' });
    expect(rows[2]).toMatchObject({ plugin: '', permission: 'user:manage' });
  });

  it('TestP_4_3_CatalogPageUsesEnglishSummariesWhenLocaleIsEn', async () => {
    const bilingualSpec = {
      servers: [{ url: '/api/v1' }],
      paths: {
        '/users': { get: { summary: 'Danh sách người dùng', 'x-summary-en': 'List users', 'x-permission': 'user:manage' } },
      },
    };
    const { i18n } = setup('/admin/system?tab=api-catalog', {
      enabled: [],
      handlers: { 'GET /api/openapi.json': () => json(bilingualSpec) },
    });
    expect(await screen.findByText('Danh sách người dùng')).toBeInTheDocument();
    await i18n.changeLanguage('en');
    expect(await screen.findByText('List users')).toBeInTheDocument();
    expect(screen.queryByText('Danh sách người dùng')).toBeNull();
  });

  it('TestP_4_3_CatalogPageFilters', async () => {
    const user = userEvent.setup();
    setup('/admin/system?tab=api-catalog', {
      enabled: [],
      handlers: { 'GET /api/openapi.json': () => json(spec) },
    });
    expect(await screen.findByText('/api/v1/users')).toBeInTheDocument();
    expect(screen.getAllByText('plugin đang tắt').length).toBe(2);
    await user.selectOptions(screen.getByTestId('wk-add-filter-deprecated'), '1');
    await waitFor(() => expect(screen.queryByText('/api/v1/users')).toBeNull());
    expect(screen.getByText('/api/v1/hello/items')).toBeInTheDocument();
  });
});

describe('P4.3: trình sửa vai trò — cây quyền, Menu thấy được', () => {
  const perms = [
    { code: 'user:manage', module: 'iam', description: { vi: 'Quản lý người dùng', en: '' }, is_global_only: false },
    { code: 'role:manage', module: 'rbac', description: { vi: 'Quản lý vai trò', en: '' }, is_global_only: false },
    { code: 'hello:read', module: 'hello', plugin: 'hello', is_plugin_disabled: true, description: { vi: 'Đọc hello', en: '' }, is_global_only: false },
    { code: 'hello:write', module: 'hello', plugin: 'hello', is_plugin_disabled: true, description: { vi: 'Ghi hello', en: '' }, is_global_only: false },
  ];

  it('TestP_4_3_GroupPermissionTreeCoreFirst', () => {
    const g = groupPermissionTree(perms as never);
    expect(g.map((x) => x.key)).toEqual(['module:iam', 'module:rbac', 'plugin:hello']);
    expect(g[2]!.pluginDisabled).toBe(true);
  });

  it('TestP_4_3_TriStateTreeMarksDisabledPluginAndMenuPreview', async () => {
    const user = userEvent.setup();
    const role = { id: 'r1', name: 'Vận hành', permissions: ['user:manage', 'hello:read'], is_system: false, version: 2 };
    setup('/admin/rbac?role=r1', {
      enabled: [],
      handlers: {
        'GET /roles/r1': () => json(role),
        'GET /permissions': () => json({ items: perms }),
      },
    });
    expect((await screen.findAllByTestId('wk-perm-plugin-off')).length).toBeGreaterThan(0);
    await user.click(screen.getByRole('tab', { name: 'Menu thấy được' }));
    const items = await screen.findAllByTestId('wk-menu-preview-item');
    const iam = items.find((i) => i.textContent?.includes('/admin/iam'));
    expect(iam).toBeTruthy();
    expect(items.some((i) => i.textContent?.includes('/admin/rbac'))).toBe(false);
    const helloItem = items.find((i) => i.textContent?.includes('/hello'))!;
    expect(helloItem).toHaveAttribute('data-hidden', 'plugin-off');

    await user.click(screen.getByRole('tab', { name: /Quyền/ }));
    await user.click(screen.getByRole('button', { name: 'Sửa vai trò' }));
    const dlg = await screen.findByRole('dialog');
    const group = await within(dlg).findByRole('checkbox', { name: /hello$/ });
    expect(group).toHaveAttribute('aria-checked', 'mixed');
    expect((group as HTMLInputElement).indeterminate).toBe(true);
    await user.click(group);
    expect(within(dlg).getByRole('checkbox', { name: 'hello:write' })).toBeChecked();
    expect(group).toBeChecked();
    await expectNoA11yViolations(dlg);
  });
});

describe('P4.4: i18n', () => {
  it('TestP_4_4_PluginErrorCodesHaveViAndEn', () => {
    const codes = ['dependency_disabled', 'plugin_required_by', 'plugin_cannot_disable', 'plugin_failed', 'capability_not_approved', 'capability_hash_mismatch'];
    for (const b of [viPlugins, enPlugins] as Array<{ errors: Record<string, string>; validation: Record<string, string> }>) {
      for (const c of codes) expect(typeof b.errors[c], c).toBe('string');
      expect(typeof b.validation.secret_env_only).toBe('string');
    }
  });

  it('TestP_4_4_CapabilityDiff', () => {
    const d = diffCapabilities({ routes: ['/a'], search: false } as never, { routes: ['/a', '/b'], search: true } as never);
    expect(d).toEqual([
      { kind: 'routes', added: ['/b'], removed: [] },
      { kind: 'search', added: ['✓'], removed: [] },
    ]);
  });
});
