import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient, defineModule, useAuth } from '@hieunyit/webkit-core';
import { createApp } from './index';
import { useUrlPagination, useUrlState } from './lib/urlState';

const jsonRes = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

const baseAuth = {
  skipInitialFetch: true,
  session: { id: 's1', status: 'active' as const, csrf_token: 'csrf1' },
  user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active' as const, created_at: '2026-01-01T00:00:00Z' },
  permissions: ['resource:read'],
};

function ListPage() {
  const { scope, setScope, user, refreshSession } = useAuth();
  const [url, setUrl] = useUrlState({ q: { default: '' }, page_token: { default: '' } });
  const pg = useUrlPagination(url.page_token, setUrl as never, 'tok-next');
  return (
    <div>
      <p data-testid="scope">{scope ?? 'none'}</p>
      <p data-testid="user">{user?.id ?? 'none'}</p>
      <button onClick={() => void refreshSession()}>refresh-session</button>
      <p data-testid="token">{url.page_token || 'first'}</p>
      <button onClick={() => setScope('c2')}>scope-c2</button>
      <button onClick={pg.onNextPage}>next</button>
      <button onClick={pg.onPrevPage}>prev</button>
      <button onClick={() => setUrl({ q: 'abc' })}>filter</button>
    </div>
  );
}
function Boom(): React.ReactElement {
  throw new Error('kaboom-render');
}

const mod = (page: () => Promise<{ default: React.ComponentType }>) =>
  defineModule({ id: 'inv', routes: [{ path: '/res', permission: 'resource:read', page }], nav: [], slots: {} });

function setup(opts: { entry: string; page: () => Promise<{ default: React.ComponentType }>; fetchImpl?: typeof fetch }) {
  const fetchMock = vi.fn(opts.fetchImpl ?? (async () => jsonRes({ items: [], unread_count: 0 })));
  const api = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
  const history = createMemoryHistory({ initialEntries: [opts.entry] });
  const app = createApp({
    modules: [mod(opts.page)],
    brand: { name: 'T' },
    apiClient: api,
    history,
    appVersion: '9.9.9',
    initialAuth: baseAuth,
  });
  return { ...app, history, fetchMock };
}

afterEach(() => vi.restoreAllMocks());

describe('UI-06: scope và page_token trên URL', () => {
  it('đọc scope/page_token từ URL khi tải trang (reload/chia sẻ link)', async () => {
    const { App } = setup({ entry: '/res?scope=c1&page_token=abc', page: async () => ({ default: ListPage }) });
    render(<App />);
    await waitFor(() => expect(screen.getByTestId('scope')).toHaveTextContent('c1'));
    expect(screen.getByTestId('token')).toHaveTextContent('abc');
  });

  it('đổi scope ghi lên URL và xoá page_token', async () => {
    const { App, history } = setup({ entry: '/res?page_token=abc', page: async () => ({ default: ListPage }) });
    render(<App />);
    fireEvent.click(await screen.findByText('scope-c2'));
    await waitFor(() => expect(history.location.search).toContain('scope=c2'));
    expect(history.location.search).not.toContain('page_token');
    expect(screen.getByTestId('scope')).toHaveTextContent('c2');
  });

  it('next/prev ghi page_token; đổi bộ lọc quay về trang đầu', async () => {
    const { App, history } = setup({ entry: '/res', page: async () => ({ default: ListPage }) });
    render(<App />);
    fireEvent.click(await screen.findByText('next'));
    await waitFor(() => expect(history.location.search).toContain('page_token=tok-next'));
    fireEvent.click(screen.getByText('prev'));
    await waitFor(() => expect(history.location.search).not.toContain('page_token'));
    fireEvent.click(screen.getByText('next'));
    await waitFor(() => expect(history.location.search).toContain('page_token=tok-next'));
    fireEvent.click(screen.getByText('filter'));
    await waitFor(() => expect(history.location.search).toContain('q=abc'));
    expect(history.location.search).not.toContain('page_token');
  });
});

describe('UI-06: đổi tài khoản (tab khác đăng nhập người khác)', () => {
  const bob = { ...baseAuth.user, id: 'u2', email: 'b@x.io', name: 'Bob' };
  const asBob = (async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url.endsWith('/auth/sessions/current')) return jsonRes({ id: 's2', status: 'active', csrf_token: 'csrf2', user: bob });
    if (url.endsWith('/me')) return jsonRes(bob);
    if (url.includes('permissions')) return jsonRes({ permissions: ['resource:read'] });
    return jsonRes({ items: [], unread_count: 0 });
  }) as typeof fetch;

  it.each([
    ['chưa chọn scope nào', '/res'],
    ['đang có scope của người cũ', '/res?scope=c1'],
  ])('lần chọn scope đầu tiên của người mới được giữ (%s)', async (_name, entry) => {
    const { App, history } = setup({ entry, page: async () => ({ default: ListPage }), fetchImpl: asBob });
    render(<App />);
    fireEvent.click(await screen.findByText('refresh-session'));
    await waitFor(() => expect(screen.getByTestId('user')).toHaveTextContent('u2'));
    await waitFor(() => expect(history.location.search).not.toContain('scope='));
    expect(screen.getByTestId('scope')).toHaveTextContent('none');

    fireEvent.click(await screen.findByText('scope-c2'));
    await waitFor(() => expect(history.location.search).toContain('scope=c2'));
    expect(screen.getByTestId('scope')).toHaveTextContent('c2');
  });
});

describe('UI-02: kích hoạt lại tài khoản', () => {
  it('POST /auth/password-resets với token reactivate rồi sang đăng ký MFA', async () => {
    const posts: { url: string; body: unknown }[] = [];
    const { App, history } = setup({
      entry: '/reactivate/tok-1234567890abcdef',
      page: async () => ({ default: ListPage }),
      fetchImpl: (async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        if (init?.method === 'POST') {
          posts.push({ url, body: JSON.parse(String(init.body)) });
          return jsonRes({ id: 's2', status: 'mfa_enrollment_required', csrf_token: 'c2' }, 201);
        }
        if (url.endsWith('/auth/sessions/current')) return jsonRes({ id: 's2', status: 'mfa_enrollment_required', csrf_token: 'c2' });
        return jsonRes({});
      }) as never,
    });
    render(<App />);
    const pw = await screen.findAllByLabelText(/mật khẩu/i);
    fireEvent.change(pw[0]!, { target: { value: 'Correct-horse-battery-1' } });
    fireEvent.change(pw[1]!, { target: { value: 'different-password-xx' } });
    fireEvent.click(screen.getByRole('button', { name: 'Kích hoạt tài khoản' }));
    expect(await screen.findByText('Mật khẩu nhập lại không khớp')).toBeInTheDocument();
    expect(posts).toHaveLength(0);
    fireEvent.change(pw[1]!, { target: { value: 'Correct-horse-battery-1' } });
    fireEvent.click(screen.getByRole('button', { name: 'Kích hoạt tài khoản' }));
    await waitFor(() => expect(history.location.pathname).toBe('/login/enroll'));
    expect(posts[0]).toEqual({
      url: '/api/v1/auth/password-resets',
      body: { token: 'tok-1234567890abcdef', new_password: 'Correct-horse-battery-1' },
    });
  });
});

describe('UI-08: trang 500, offline, reportClientError', () => {
  it('lỗi render hiện trang 500 và gửi POST /client-errors', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const { App, fetchMock } = setup({ entry: '/res', page: async () => ({ default: Boom }) });
    render(<App />);
    // P4 (1.9.5): trang module lỗi hiện "Plugin X gặp lỗi" (ErrorBoundary riêng), vẫn báo POST /client-errors.
    expect(await screen.findByTestId('wk-plugin-crash')).toBeInTheDocument();
    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([u]) => String(u).endsWith('/client-errors'));
      expect(call).toBeTruthy();
      const body = JSON.parse(String((call![1] as RequestInit).body));
      expect(body).toMatchObject({ message: 'kaboom-render', url_path: '/res', app_version: '9.9.9' });
      expect(body.stack).toBeTruthy();
    });
  });

  it('unhandledrejection được báo lên server (không kèm query string)', async () => {
    const { App, fetchMock } = setup({ entry: '/res?q=secret', page: async () => ({ default: ListPage }) });
    render(<App />);
    await screen.findByTestId('scope');
    const ev = new Event('unhandledrejection') as Event & { reason?: unknown };
    ev.reason = new Error('async-fail');
    act(() => {
      window.dispatchEvent(ev);
    });
    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([u]) => String(u).endsWith('/client-errors'));
      expect(call).toBeTruthy();
      const body = JSON.parse(String((call![1] as RequestInit).body));
      expect(body.message).toBe('async-fail');
      expect(body.url_path).not.toContain('secret');
    });
  });

  it('mất mạng hiện trang offline, có mạng lại thì quay về nội dung', async () => {
    const { App } = setup({ entry: '/res', page: async () => ({ default: ListPage }) });
    render(<App />);
    await screen.findByTestId('scope');
    act(() => {
      window.dispatchEvent(new Event('offline'));
    });
    expect(await screen.findByTestId('wk-page-offline')).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new Event('online'));
    });
    expect(await screen.findByTestId('scope')).toBeInTheDocument();
  });
});
