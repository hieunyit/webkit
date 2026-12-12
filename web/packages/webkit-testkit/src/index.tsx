/**
 * @hieunyit/webkit-testkit — công cụ test frontend cho module (đặc tả 9.1): app shell giả với phiên và quyền,
 * API giả theo đường dẫn, và bộ kiểm quyền sinh từ khai báo route của module.
 */
import { render, waitFor, type RenderResult } from '@testing-library/react';
import { createMemoryHistory, type RouterHistory } from '@tanstack/react-router';
import { createApiClient, type UserSeed, type WebkitModule } from '@hieunyit/webkit-core';
import { createApp } from '@hieunyit/webkit-app';

export function jsonResponse(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  });
}

export type MockHandler = unknown | ((req: { url: URL; method: string; body: unknown }) => unknown | Response);
/** Khoá: `"GET /resources"`, `"POST /users"`, hoặc chỉ `"/resources"` (mọi method). Khớp theo tiền tố đường dẫn. */
export type MockRoutes = Record<string, MockHandler>;

export interface MockApi {
  fetch: typeof fetch;
  /** Mọi request đã gửi, theo thứ tự. */
  calls: Array<{ method: string; path: string; query: string; body: unknown }>;
}

export function mockApi(routes: MockRoutes = {}): MockApi {
  const calls: MockApi['calls'] = [];
  const impl = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), 'http://testkit.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v\d+/, '');
    let body: unknown;
    if (typeof init?.body === 'string') {
      try {
        body = JSON.parse(init.body);
      } catch {
        body = init.body;
      }
    }
    calls.push({ method, path, query: url.search, body });
    const keys = Object.keys(routes).sort((a, b) => b.length - a.length);
    for (const key of keys) {
      const [m, p] = key.includes(' ') ? (key.split(' ') as [string, string]) : ['*', key];
      if ((m === '*' || m.toUpperCase() === method) && (path === p || path.startsWith(`${p}/`) || path.startsWith(`${p}:`))) {
        const h = routes[key];
        const out = typeof h === 'function' ? (h as (r: unknown) => unknown)({ url, method, body }) : h;
        return out instanceof Response ? out : jsonResponse(out);
      }
    }
    if (path.endsWith('/notifications:count')) return jsonResponse({ unread_count: 0 });
    if (method === 'GET') return jsonResponse({ items: [] });
    return jsonResponse({ type: 'about:blank', title: 'Not found', status: 404, code: 'not_found' }, 404);
  };
  return { fetch: impl as typeof fetch, calls };
}

export interface RenderModuleOptions {
  /** Đường dẫn khởi đầu (kèm search params), mặc định "/". */
  path?: string;
  permissions?: string[];
  user?: Partial<UserSeed>;
  api?: MockRoutes;
  extraModules?: WebkitModule[];
}

export interface RenderModuleResult extends RenderResult {
  history: RouterHistory;
  api: MockApi;
}

/** Render module bên trong app shell thật với phiên đã đăng nhập, quyền và API giả. */
export function renderModule(mod: WebkitModule, opts: RenderModuleOptions = {}): RenderModuleResult {
  const api = mockApi(opts.api);
  const history = createMemoryHistory({ initialEntries: [opts.path ?? '/'] });
  const { App } = createApp({
    modules: [mod, ...(opts.extraModules ?? [])],
    brand: { name: 'Testkit' },
    apiClient: createApiClient({ fetchImpl: api.fetch }),
    history,
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's_test', status: 'active', csrf_token: 'csrf_test' },
      user: {
        id: 'u_test',
        email: 'tester@example.com',
        name: 'Test User',
        status: 'active',
        ...opts.user,
      },
      permissions: opts.permissions ?? [],
    },
  });
  const result = render(<App />);
  return Object.assign(result, { history, api });
}

export interface RoutePermissionCheck {
  path: string;
  permission: string | null;
  deniedWithout: boolean;
  allowedWith: boolean;
}

/**
 * Bộ kiểm quyền sinh từ khai báo route (9.1): với mỗi route có quyền, thiếu quyền → trang 403 chuẩn
 * (`wk-page-403`), đủ quyền → không phải 403. Route `public: true` luôn không bị 403.
 */
export async function checkRoutePermissions(
  mod: WebkitModule,
  opts: { api?: MockRoutes } = {},
): Promise<RoutePermissionCheck[]> {
  const out: RoutePermissionCheck[] = [];
  for (const route of mod.routes) {
    const permission = route.permission ?? null;
    const path = route.path.replace(/\$[A-Za-z_]+/g, 'x');

    const denied = renderModule(mod, { path, permissions: [], api: opts.api });
    await new Promise((r) => setTimeout(r, 50));
    let deniedWithout = false;
    if (permission) {
      await waitFor(() => expectTestId(denied, 'wk-page-403'));
      deniedWithout = true;
    } else {
      deniedWithout = !denied.queryByTestId('wk-page-403');
    }
    denied.unmount();

    const allowed = renderModule(mod, { path, permissions: permission ? [permission] : [], api: opts.api });
    await new Promise((r) => setTimeout(r, 100));
    const allowedWith = !allowed.queryByTestId('wk-page-403');
    allowed.unmount();
    out.push({ path: route.path, permission, deniedWithout, allowedWith });
  }
  return out;
}

function expectTestId(r: RenderResult, id: string) {
  if (!r.queryByTestId(id)) throw new Error(`missing ${id}`);
}
