import React from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import { useQuery, type QueryClient } from '@tanstack/react-query';
import { createApiClient, defineModule, useAuth, type AuthContextValue } from '@hieunyit/webkit-core';
import { createApp } from './index';

// EXTERNAL-7 mục 5.2: đăng xuất, đổi người dùng, hết phiên, lỗi tạm thời.
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } });
const problem = (status: number, code = 'internal') => json({ type: 'about:blank', title: 'x', status, code, request_id: 'r1' }, status);
const tick = (ms = 30) => act(async () => void (await new Promise((r) => setTimeout(r, ms))));

type Handler = () => Response | Promise<Response>;
interface Server {
  /** Người đang giữ cookie phiên; null = chưa đăng nhập. */
  who: 'A' | 'B' | null;
  override: Record<string, Handler>;
  calls: string[];
}

let auth: AuthContextValue;
function Secret() {
  auth = useAuth();
  const q = useQuery({ queryKey: ['secret'], queryFn: () => auth.api.get<{ owner: string }>('/secret') });
  return (
    <div data-testid="secret">
      {q.data?.owner ?? '—'}|{auth.user?.name ?? '—'}|{auth.scope ?? '—'}
    </div>
  );
}
function PluginSecret() {
  const q = useQuery({ queryKey: ['secret'], queryFn: () => auth.api.get<{ owner: string }>('/secret') });
  return <div data-testid="plugin-secret">{q.data?.owner ?? '—'}</div>;
}
const plug = defineModule({ id: 'plug', routes: [{ path: '/plug', page: async () => ({ default: PluginSecret }), public: true }] });
const mod = defineModule({
  id: 'sec',
  routes: [
    { path: '/secret', page: async () => ({ default: Secret }), public: true },
    { path: '/scoped', page: async () => ({ default: Secret }), permission: 'sec:read' },
  ],
});

function start(entry: string, over: Partial<Server> = {}) {
  const srv: Server = { who: 'A', override: {}, calls: [], ...over };
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const path = url.pathname.replace('/api/v1', '');
    const method = init?.method ?? 'GET';
    srv.calls.push(`${method} ${path}`);
    const h = srv.override[`${method} ${path}`] ?? srv.override[path + url.search] ?? srv.override[path];
    if (h) return h();
    const who = srv.who;
    const session = { id: `s${who}`, status: 'active', csrf_token: `csrf-${who}`, user: who ? { id: `u${who}`, email: `${who}@x.io`, name: `User ${who}` } : undefined };
    if (path === '/auth/sessions' && method === 'POST') {
      srv.who = 'B';
      return json({ ...session, id: 'sB', csrf_token: 'csrf-B' }, 201);
    }
    if (path === '/meta') return json({ version: '1', locales: ['vi'], default_locale: 'vi', features: {}, deploy_env: who ?? 'public', enabled_plugins: ['plug'] });
    if (path.startsWith('/auth/sso')) return json({ mode: 'optional', providers: [] });
    if (!who) return problem(401, 'unauthenticated');
    if (path === '/auth/sessions/current') {
      if (method !== 'DELETE') return json(session);
      srv.who = null;
      return new Response(null, { status: 204 });
    }
    if (path === '/me') return json({ id: `u${who}`, email: `${who}@x.io`, name: `User ${who}`, status: 'active', created_at: '2026-01-01T00:00:00Z' });
    if (path === '/me/permissions') return json({ permissions: [] });
    if (path === '/me/notifications:count') return json({ unread_count: 0 });
    if (path === '/secret') return json({ owner: `data-${who}` });
    return json({ items: [] });
  };
  const history = createMemoryHistory({ initialEntries: [entry] });
  const app = createApp({
    modules: [mod],
    plugins: [plug],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history,
  });
  render(<app.App />);
  return { ...app, srv, history };
}

const signInAsB = () => act(async () => void (await auth.login('b@x.io', 'pw')));

const cachedData = (qc: QueryClient) => qc.getQueryCache().getAll().map((q) => q.state.data).filter((d) => d !== undefined);

/** Phản hồi do test quyết định lúc trả. */
function deferred() {
  let send!: (r: Response) => void;
  const promise = new Promise<Response>((r) => (send = r));
  return { promise, send };
}

let observer: MutationObserver | undefined;
afterEach(() => observer?.disconnect());
function watchFor(testId: string) {
  const seen = { count: 0 };
  observer = new MutationObserver(() => {
    if (document.querySelector(`[data-testid="${testId}"]`)) seen.count += 1;
  });
  observer.observe(document.body, { childList: true, subtree: true });
  return seen;
}

describe('TestT_3 đăng xuất và đổi người dùng', () => {
  it('đăng xuất xoá cache truy vấn, scope, meta, ETag và CSRF', async () => {
    const { queryClient, api, history } = start('/secret');
    expect(await screen.findByText(/data-A\|User A/)).toBeInTheDocument();
    act(() => auth.setScope('scope-A'));
    api.setCachedEtag('/x', '"1"');
    await act(async () => auth.logout());
    await waitFor(() => expect(history.location.pathname).toBe('/login')); // không phải /session-expired
    // Trang đăng nhập tự tải lại cấu hình công khai (không cần phiên); ngoài nó ra cache phải trống.
    queryClient.removeQueries({ queryKey: ['auth', 'sign-in-config'], exact: true });
    expect(cachedData(queryClient)).toEqual([]);
    expect(api.getCsrfToken()).toBeNull();
    expect(api.getCachedEtag('/x')).toBeUndefined();

    await signInAsB();
    act(() => void history.push('/secret'));
    expect(await screen.findByText('data-B|User B|—')).toBeInTheDocument();
  });

  it('câu trả lời về muộn của người cũ không đổ lại cache, hồ sơ hay CSRF', async () => {
    const { queryClient, srv, api, history } = start('/secret');
    await screen.findByText(/data-A\|User A/);
    const late = { secret: deferred(), me: deferred(), session: deferred() };
    srv.override = {
      '/secret': () => late.secret.promise,
      '/me': () => late.me.promise,
      'GET /auth/sessions/current': () => late.session.promise,
    };
    void act(() => void queryClient.invalidateQueries({ queryKey: ['secret'] }));
    act(() => void auth.refreshSession());
    await tick();
    await act(async () => auth.logout());
    srv.override = { '/secret': () => new Promise(() => undefined) };
    await signInAsB();
    act(() => void history.push('/secret'));
    await screen.findByText('—|User B|—');
    await act(async () => {
      late.secret.send(json({ owner: 'data-A' }));
      late.me.send(json({ id: 'uA', email: 'a@x.io', name: 'User A', status: 'active' }));
      late.session.send(json({ id: 'sA', status: 'active', csrf_token: 'csrf-A' }));
    });
    await tick();
    expect(screen.getByTestId('secret')).toHaveTextContent('—|User B|—');
    expect(JSON.stringify(cachedData(queryClient))).not.toContain('data-A');
    expect(api.getCsrfToken()).toBe('csrf-B');
  });

  it('cache riêng của plugin cũng bị xoá khi đăng xuất', async () => {
    const { srv, history } = start('/secret');
    await screen.findByText(/data-A\|User A/);
    act(() => void history.push('/plug'));
    await waitFor(() => expect(screen.getByTestId('plugin-secret')).toHaveTextContent('data-A'));
    await act(async () => auth.logout());
    await signInAsB();
    srv.override = { '/secret': () => new Promise(() => undefined) }; // chưa có trả lời: chỉ cache cũ mới hiện được chữ
    act(() => void history.push('/plug'));
    expect(await screen.findByTestId('plugin-secret')).toHaveTextContent('—');
  });

  it('tab khác đăng nhập bằng người khác: lần làm mới phiên kế tiếp dọn dữ liệu người cũ', async () => {
    const { srv, queryClient } = start('/secret');
    await screen.findByText(/data-A\|User A/);
    act(() => auth.setScope('scope-A'));
    queryClient.setQueryData(['other'], 'data-A');
    const perms = srv.calls.filter((c) => c === 'GET /me/permissions').length;
    srv.who = 'B';
    await act(async () => auth.refreshSession());
    expect(await screen.findByText('data-B|User B|—')).toBeInTheDocument();
    expect(queryClient.getQueryData(['other'])).toBeUndefined();
    expect(srv.calls.filter((c) => c === 'GET /me/permissions').length).toBeGreaterThan(perms);
    expect(auth.api.getCsrfToken()).toBe('csrf-B');
  });
});

describe('TestT_3 hết phiên và lỗi tạm thời', () => {
  it('401 giữa chừng: status hết active, bấm Back không gọi lại API mà quay về trang phiên hết hạn', async () => {
    const { srv, history, api, queryClient } = start('/secret');
    await screen.findByText(/data-A\|User A/);
    srv.who = null;
    await act(async () => void (await api.get('/secret').catch(() => undefined)));
    await screen.findByTestId('wk-page-session-expired');
    expect(history.location.search).toContain(encodeURIComponent('/secret'));
    expect(cachedData(queryClient)).toEqual([]);
    const before = srv.calls.length;
    act(() => history.back());
    await tick(80);
    expect(await screen.findByTestId('wk-page-session-expired')).toBeInTheDocument();
    expect(srv.calls.slice(before)).toEqual([]);
  });

  it.each([
    ['500', () => problem(500), 'wk-page-500'],
    ['503', () => problem(503, 'unavailable'), 'wk-page-503'],
    ['mạng', () => Promise.reject(new TypeError('Failed to fetch')), 'wk-page-offline'],
  ] as [string, Handler, string][])('mở app khi GET phiên lỗi %s: trang lỗi có nút thử lại, không về /login', async (_n, handler, testId) => {
    const { srv, history } = start('/secret', { override: { '/auth/sessions/current': handler } });
    const page = await screen.findByTestId(testId);
    expect(history.location.pathname).toBe('/secret');
    srv.override = {};
    fireEvent.click(within(page).getByRole('button', { name: /Thử/ }));
    expect(await screen.findByText(/data-A\|User A/)).toBeInTheDocument();
  });

  it('làm mới phiên lỗi 503 khi đang dùng: vẫn ở trang, giữ dữ liệu', async () => {
    const { srv, history } = start('/secret');
    await screen.findByText(/data-A\|User A/);
    srv.override = { '/auth/sessions/current': () => problem(503) };
    await act(async () => auth.refreshSession());
    expect(history.location.pathname).toBe('/secret');
    expect(screen.getByTestId('secret')).toHaveTextContent('data-A|User A');
    expect(auth.status).toBe('active');
  });
});

describe('TestT_3 quyền', () => {
  it('tải quyền lỗi 500: trang lỗi có thử lại, không phải 403', async () => {
    const { srv } = start('/scoped', { override: { '/me/permissions': () => problem(500) } });
    const page = await screen.findByTestId('wk-page-500');
    expect(screen.queryByTestId('wk-page-403')).not.toBeInTheDocument();
    srv.override = { '/me/permissions': () => json({ permissions: ['sec:read'] }) };
    fireEvent.click(within(page).getByRole('button', { name: /Thử/ }));
    expect(await screen.findByTestId('secret')).toBeInTheDocument();
  });

  it('đổi scope: không nháy 403 trong lúc quyền của scope mới đang tải', async () => {
    const scoped = deferred();
    const { history } = start('/scoped?scope=s1', {
      override: {
        '/me/permissions?scope=s1': () => json({ permissions: ['sec:read'] }),
        '/me/permissions?scope=s2': () => scoped.promise,
      },
    });
    expect(await screen.findByTestId('secret')).toBeInTheDocument();
    const seen = watchFor('wk-page-403');
    act(() => void history.push('/scoped?scope=s2'));
    await tick(80);
    expect(seen.count).toBe(0);
    await act(async () => scoped.send(json({ permissions: [] })));
    expect(await screen.findByTestId('wk-page-403')).toBeInTheDocument(); // có câu trả lời rồi mới kết luận 403
  });

  it('route public: true là "mọi người đã đăng nhập": chưa có phiên thì về /login và không tải trang', async () => {
    const { srv, history } = start('/secret', { who: null });
    await waitFor(() => expect(history.location.pathname).toBe('/login'));
    expect(srv.calls).not.toContain('GET /secret');
  });
});
