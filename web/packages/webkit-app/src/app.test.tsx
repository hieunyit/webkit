import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient, defineModule } from '@hieunyit/webkit-core';
import { createApp } from './index';

function jsonRes(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

describe('webkit-app shell, routes, auth 2-step + MFA, permissions, slots, shortcuts', () => {
  const sampleModule = defineModule({
    id: 'inventory',
    routes: [
      {
        path: '/resources',
        permission: 'resource:read',
        page: async () => ({
          default: function MockResourcePage() {
            return <div data-testid="inventory-page">Inventory Page</div>;
          },
        }),
      },
    ],
    nav: [
      {
        section: 'main',
        label: 'Resources',
        to: '/resources',
        permission: 'resource:read',
        order: 20,
      },
    ],
    slots: {
      'home.widgets': [
        {
          id: 'summary',
          component: async () => ({
            default: () => <div data-testid="home-widget-slot">Summary Widget</div>,
          }),
        },
      ],
    },
    contextSwitcher: async () => ({
      default: () => <div data-testid="topbar-context-slot">Context Switcher</div>,
    }),
  });

  it('UI-01 & UI-10: renders AppShell, deploy env badge, slots, hides unauthorized nav, and opens Ctrl+K search', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes('/notifications:count')) return jsonRes({ unread_count: 3 });
      if (url.includes('/search')) {
        return jsonRes({
          items: [{ id: 'r1', type: 'resource', module: 'inventory', title: 'db-prod-01', link_path: '/resources' }],
        });
      }
      return jsonRes({ items: [] });
    });

    const api = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    const history = createMemoryHistory({ initialEntries: ['/'] });

    const { App } = createApp({
      modules: [sampleModule],
      brand: { name: 'Webkit' },
      apiClient: api,
      history,
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 'csrf1' },
        user: { id: 'u1', email: 'alice@example.com', name: 'Alice Nguyen', status: 'active', created_at: '2026-01-01T00:00:00Z' },
        meta: {
          version: '1.0.0',
          deploy_env: 'staging',
          locales: ['vi', 'en'],
          features: {},
        },
        permissions: ['resource:read'],
      },
    });

    render(<App />);

    expect(await screen.findByTestId('home-widget-slot')).toBeInTheDocument();
    expect(await screen.findByTestId('topbar-context-slot')).toBeInTheDocument();
    expect(screen.getByText('STAGING')).toBeInTheDocument();
    expect(screen.getByText('Resources')).toBeInTheDocument();
    expect(screen.getByText('AN')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Thu gọn' })).toBeInTheDocument();
    // No admin permissions -> admin nav hidden
    expect(screen.queryByText('Người dùng và nhóm')).not.toBeInTheDocument();
    expect(await screen.findByTestId('wk-unread-badge')).toHaveTextContent('3');

    // UI-10: Ctrl+K opens global search
    fireEvent.keyDown(window, { key: 'k', ctrlKey: true });
    expect(await screen.findByTestId('wk-global-search')).toBeInTheDocument();
    const searchInput = screen.getByPlaceholderText('Tìm người, nhóm, trang…');
    fireEvent.change(searchInput, { target: { value: 'db-prod' } });
    expect(await screen.findByText('db-prod-01')).toBeInTheDocument();

    // Close modal & press ? for shortcuts help
    fireEvent.keyDown(window, { key: 'Escape' });
    fireEvent.keyDown(window, { key: '?' });
    expect(await screen.findByText('Phím tắt bàn phím')).toBeInTheDocument();
  });

  it('UI-02: renders 403 page when navigating to route without required permission', async () => {
    const fetchMock = vi.fn(async () => jsonRes({ unread_count: 0 }));
    const api = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    const history = createMemoryHistory({ initialEntries: ['/resources'] });

    const { App } = createApp({
      modules: [sampleModule],
      brand: { name: 'Webkit' },
      apiClient: api,
      history,
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 'csrf1' },
        user: { id: 'u1', email: 'bob@example.com', name: 'Bob', status: 'active', created_at: '2026-01-01T00:00:00Z' },
        permissions: [],
      },
    });

    render(<App />);
    expect(await screen.findByTestId('wk-page-403')).toBeInTheDocument();
    expect(screen.getByText('Bạn không có quyền vào trang này')).toBeInTheDocument();
    expect(screen.getByText(/resource:read/)).toBeInTheDocument();
  });

  it('UI-02: completes 2-step login + MFA verification flow', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.includes('/auth/sso/providers')) {
        return jsonRes({ mode: 'optional', providers: [{ id: 'okta', name: 'Okta SSO' }] });
      }
      if (url.endsWith('/auth/sessions') && init?.method === 'POST') {
        return jsonRes({ id: 's1', status: 'pending_mfa', csrf_token: 'csrf-step1' }, 201);
      }
      if (url.includes(':verifyMfa')) {
        return jsonRes({ id: 's2', status: 'active', csrf_token: 'csrf-step2' }, 200);
      }
      if (url.endsWith('/me')) {
        return jsonRes({ id: 'u1', email: 'alice@example.com', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' });
      }
      if (url.endsWith('/meta')) {
        return jsonRes({ version: '1.0.0', deploy_env: 'production', locales: ['vi', 'en'], default_locale: 'vi', features: {} });
      }
      if (url.endsWith('/me/permissions')) {
        return jsonRes({ permissions: ['resource:read'] });
      }
      return jsonRes({ unread_count: 0 });
    });

    const api = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    const history = createMemoryHistory({ initialEntries: ['/login'] });

    const { App } = createApp({
      modules: [sampleModule],
      brand: { name: 'Webkit' },
      apiClient: api,
      history,
      initialAuth: { skipInitialFetch: true },
    });

    render(<App />);

    expect(await screen.findByText('Đăng nhập bằng Okta SSO')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(/Email/), { target: { value: 'alice@example.com' } });
    fireEvent.change(screen.getByLabelText(/Mật khẩu/), { target: { value: 'SecretPass123!' } });
    fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));

    // Step 2: MFA page
    expect(await screen.findByText('Xác thực hai bước')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Dùng passkey' })).toBeInTheDocument();
    fireEvent.paste(screen.getByRole('group', { name: /Mã từ ứng dụng xác thực/ }).querySelector('input')!, { clipboardData: { getData: () => '123456' } });
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận' }));

    // Navigates to Home with module widget
    await waitFor(() => {
      expect(screen.getByTestId('home-widget-slot')).toBeInTheDocument();
    });
  });

  it('UI-02: renders 404 NotFoundPage for unknown route', async () => {
    const fetchMock = vi.fn(async () => jsonRes({ unread_count: 0 }));
    const api = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    const history = createMemoryHistory({ initialEntries: ['/does-not-exist'] });

    const { App } = createApp({
      modules: [sampleModule],
      brand: { name: 'Webkit' },
      apiClient: api,
      history,
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 'csrf1' },
        permissions: [],
      },
    });

    render(<App />);
    expect(await screen.findByTestId('wk-page-404')).toBeInTheDocument();
    expect(screen.getByText('Không tìm thấy trang')).toBeInTheDocument();
    // Inside the shell: the main navigation stays, so the user can go elsewhere without the back button.
    expect(screen.getAllByRole('navigation').length).toBeGreaterThan(0);
  });

  it('ghi đè brand.name, brand.logo, brand.primary và document.title từ /meta và /auth/sso/providers', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes('/auth/sso/providers')) {
        return jsonRes({
          mode: 'off',
          providers: [],
          brand: { name: 'Acme Portal', logo: '/brand/acme.svg', primary: '#1d4ed8' },
        });
      }
      return jsonRes({ items: [] });
    });

    const loginApp = createApp({
      modules: [sampleModule],
      brand: { name: 'Fallback Brand' },
      apiClient: createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch }),
      history: createMemoryHistory({ initialEntries: ['/login'] }),
      initialAuth: { skipInitialFetch: true },
    });
    const { unmount } = render(<loginApp.App />);
    expect(await screen.findByText('Acme Portal')).toBeInTheDocument();
    expect(document.querySelector('img[src="/brand/acme.svg"]')).toBeInTheDocument();
    expect(document.documentElement.style.getPropertyValue('--wk-primary')).toBe('#1d4ed8');
    expect(document.title).toBe('Acme Portal');
    unmount();

    const metaApp = createApp({
      modules: [sampleModule],
      brand: { name: 'Fallback Brand' },
      apiClient: createApiClient({ fetchImpl: vi.fn(async () => jsonRes({ unread_count: 0 })) as unknown as typeof fetch }),
      history: createMemoryHistory({ initialEntries: ['/'] }),
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 'csrf1' },
        user: { id: 'u1', email: 'alice@example.com', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
        meta: {
          version: '1.0.0',
          deploy_env: 'production',
          locales: ['vi', 'en'],
          features: {},
          brand: { name: 'Runtime Name', logo: '/brand/logo.svg', primary: '#2563eb' },
        },
        permissions: ['resource:read'],
      },
    });
    const metaRender = render(<metaApp.App />);
    expect(await screen.findAllByText('Runtime Name')).not.toHaveLength(0);
    expect(document.querySelector('img[src="/brand/logo.svg"]')).toBeInTheDocument();
    expect(document.documentElement.style.getPropertyValue('--wk-primary')).toBe('#2563eb');
    expect(document.title).toBe('Runtime Name');
    metaRender.unmount();

    const clearedApp = createApp({
      modules: [sampleModule],
      brand: { name: 'Fallback Brand', logo: '/brand/logo.svg', primaryColor: '#1d4ed8' },
      apiClient: createApiClient({ fetchImpl: vi.fn(async () => jsonRes({ unread_count: 0 })) as unknown as typeof fetch }),
      history: createMemoryHistory({ initialEntries: ['/'] }),
      initialAuth: {
        skipInitialFetch: true,
        session: { id: 's1', status: 'active', csrf_token: 'csrf1' },
        user: { id: 'u1', email: 'alice@example.com', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
        meta: {
          version: '1.0.0',
          deploy_env: 'production',
          locales: ['vi', 'en'],
          features: {},
          brand: { name: 'Plain Brand', logo: '', primary: '' },
        },
        permissions: ['resource:read'],
      },
    });
    render(<clearedApp.App />);
    expect(await screen.findAllByText('Plain Brand')).not.toHaveLength(0);
    expect(document.querySelector('img[src="/brand/logo.svg"]')).not.toBeInTheDocument();
    expect(document.documentElement.style.getPropertyValue('--wk-primary')).toBe('');
  });
});
