import React from 'react';
import '@testing-library/jest-dom/vitest';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import { AuthProvider, useAuth } from '../auth/AuthContext';
import { createApiClient } from '../api/client';
import { createWebkitI18n } from '../i18n/index';
import { ThemeProvider, useTheme } from '../theme/ThemeContext';
import { PreferencesSync, usePreferenceActions } from './userPrefs';

const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  });

const serverPrefs = {
  timezone: 'Asia/Tokyo',
  date_format: 'dd/mm/yyyy',
  theme: 'dark',
  table_density: 'compact',
  landing_page: '',
  table_layouts: {},
  notifications: {},
  updated_at: '2026-01-01T00:00:00Z',
};
const me = { id: 'u1', email: 'a@x.io', name: 'A', status: 'active', locale: 'en', created_at: '2026-01-01T00:00:00Z' };

function Probe({ actionsRef }: { actionsRef: { current: ReturnType<typeof usePreferenceActions> | null } }) {
  const { theme, density } = useTheme();
  const { preferences } = useAuth();
  actionsRef.current = usePreferenceActions();
  return (
    <div>
      <span data-testid="theme">{theme}</span>
      <span data-testid="density">{density}</span>
      <span data-testid="tz">{preferences?.timezone ?? ''}</span>
    </div>
  );
}

function mount(fetchImpl: typeof fetch) {
  const api = createApiClient({ fetchImpl });
  const i18n = createWebkitI18n('vi');
  const actionsRef: { current: ReturnType<typeof usePreferenceActions> | null } = { current: null };
  render(
    <I18nextProvider i18n={i18n}>
      <ThemeProvider brand={{ name: 'T' }}>
        <AuthProvider api={api} initialSession={null}>
          <PreferencesSync />
          <Probe actionsRef={actionsRef} />
        </AuthProvider>
      </ThemeProvider>
    </I18nextProvider>,
  );
  return { i18n, actionsRef };
}

describe('I2c: tuỳ chọn người dùng lưu trên server', () => {
  beforeEach(() => window.localStorage.clear());
  afterEach(() => window.localStorage.clear());

  it('cache localStorage vẽ ngay; sau khi đăng nhập giá trị server ghi đè và cập nhật cache', async () => {
    window.localStorage.setItem('wk.theme', 'light');
    window.localStorage.setItem('wk.density', 'comfortable');
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input), 'http://t.local').pathname.replace('/api/v1', '');
      if (path === '/auth/sessions/current') return json({ id: 's', status: 'active', csrf_token: 'c' });
      if (path === '/me') return json(me, 200, { ETag: '"v1"' });
      if (path === '/me/preferences') return json(serverPrefs, 200, { ETag: '"v1"' });
      return json({ items: [] });
    });
    const { i18n } = mount(fetchImpl as unknown as typeof fetch);
    // Trước khi server trả lời: dùng cache.
    expect(screen.getByTestId('theme')).toHaveTextContent('light');
    await waitFor(() => expect(screen.getByTestId('theme')).toHaveTextContent('dark'));
    expect(screen.getByTestId('density')).toHaveTextContent('compact');
    expect(window.localStorage.getItem('wk.theme')).toBe('dark');
    expect(window.localStorage.getItem('wk.density')).toBe('compact');
    expect(window.localStorage.getItem('wk.timezone')).toBe('Asia/Tokyo');
    await waitFor(() => expect(i18n.language).toBe('en'));
    expect(window.localStorage.getItem('wk.locale')).toBe('en');
  });

  it('đổi theme/density/múi giờ/ngôn ngữ: PATCH lên server; localStorage chỉ là cache', async () => {
    const patches: { path: string; body: unknown; ifMatch?: string }[] = [];
    let prefsState: Record<string, unknown> = { ...serverPrefs, theme: 'system', table_density: 'comfortable' };
    let meState: Record<string, unknown> = { ...me, locale: 'vi' };
    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input), 'http://t.local').pathname.replace('/api/v1', '');
      const method = init?.method ?? 'GET';
      if (method === 'PATCH') {
        const headers = init?.headers as Record<string, string>;
        const body = JSON.parse(String(init?.body));
        patches.push({ path, body, ifMatch: headers['If-Match'] });
        if (path === '/me') meState = { ...meState, ...body };
        else prefsState = { ...prefsState, ...body };
        return json(path === '/me' ? meState : prefsState, 200, { ETag: '"v2"' });
      }
      if (path === '/auth/sessions/current') return json({ id: 's', status: 'active', csrf_token: 'c' });
      if (path === '/me') return json(meState, 200, { ETag: '"v1"' });
      if (path === '/me/preferences') return json(prefsState, 200, { ETag: '"v1"' });
      return json({ items: [] });
    });
    const { actionsRef } = mount(fetchImpl as unknown as typeof fetch);
    await waitFor(() => expect(screen.getByTestId('tz')).toHaveTextContent('Asia/Tokyo'));
    await act(async () => {
      await actionsRef.current!.setTheme('dark');
      await actionsRef.current!.setDensity('compact');
      await actionsRef.current!.setTimezone('Europe/Paris');
      await actionsRef.current!.setLocale('en');
    });
    expect(patches.map((p) => [p.path, p.body])).toEqual([
      ['/me/preferences', { theme: 'dark' }],
      ['/me/preferences', { table_density: 'compact' }],
      ['/me/preferences', { timezone: 'Europe/Paris' }],
      ['/me', { locale: 'en' }],
    ]);
    expect(patches[0]!.ifMatch).toBe('"v1"');
    expect(window.localStorage.getItem('wk.theme')).toBe('dark');
    expect(window.localStorage.getItem('wk.timezone')).toBe('Europe/Paris');
    expect(window.localStorage.getItem('wk.locale')).toBe('en');
  });

  it('server từ chối: hoàn lại giá trị trước và ném lỗi', async () => {
    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input), 'http://t.local').pathname.replace('/api/v1', '');
      if (init?.method === 'PATCH') return json({ type: 'x', title: 'Bad', status: 422, code: 'VALIDATION_FAILED' }, 422);
      if (path === '/auth/sessions/current') return json({ id: 's', status: 'active', csrf_token: 'c' });
      if (path === '/me') return json(me, 200, { ETag: '"v1"' });
      if (path === '/me/preferences') return json({ ...serverPrefs, theme: 'light' }, 200, { ETag: '"v1"' });
      return json({ items: [] });
    });
    const { actionsRef } = mount(fetchImpl as unknown as typeof fetch);
    await waitFor(() => expect(screen.getByTestId('theme')).toHaveTextContent('light'));
    await act(async () => {
      await expect(actionsRef.current!.setTheme('dark')).rejects.toBeTruthy();
    });
    expect(screen.getByTestId('theme')).toHaveTextContent('light');
  });

  it('createWebkitI18n dùng cache locale để vẽ ngay', () => {
    window.localStorage.setItem('wk.locale', 'en');
    expect(createWebkitI18n('vi').language).toBe('en');
  });

  it('xoá múi giờ cũ trong cache khi tài khoản đã chọn theo trình duyệt ở thiết bị khác', async () => {
    window.localStorage.setItem('wk.timezone', 'Asia/Tokyo');
    mount(async (input) => {
      const path = new URL(String(input), 'http://t.local').pathname.replace('/api/v1', '');
      if (path === '/auth/sessions/current') return json({ id: 's', status: 'active', csrf_token: 'c' });
      if (path === '/me') return json(me);
      if (path === '/me/preferences') return json({ ...serverPrefs, timezone: '' });
      return json({ items: [] });
    });
    await waitFor(() => expect(window.localStorage.getItem('wk.timezone')).toBeNull());
  });
});
