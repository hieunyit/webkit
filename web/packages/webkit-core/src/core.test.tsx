import React from 'react';
import '@testing-library/jest-dom/vitest';
import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import {
  AuthProvider,
  Can,
  ERROR_CODES,
  ModuleValidationError,
  PermissionProvider,
  applyBrandTokens,
  contrastRatio,
  createApiClient,
  createWebkitI18n,
  defineModule,
  formatDateTime,
  isApiError,
  meetsWCAGAA,
  registerModuleI18n,
  validateModules,
} from './index';

function jsonResponse(body: unknown, init?: ResponseInit) {
  return new Response(JSON.stringify(body), {
    status: init?.status ?? 200,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });
}

function problemResponse(problem: Record<string, unknown>, status: number, extraHeaders?: Record<string, string>) {
  return new Response(JSON.stringify({ type: 'https://example/errors/x', title: 'Error', status, ...problem }), {
    status,
    headers: {
      'Content-Type': 'application/problem+json',
      'Request-Id': 'req-123',
      ...(extraHeaders ?? {}),
    },
  });
}

describe('webkit-core API client & UI-08 error handling', () => {
  it('sends Csrf-Token, Idempotency-Key on POST, and ETag/If-Match + merge-patch on PATCH', async () => {
    const calls: Array<{ url: string; init: RequestInit }> = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(input), init: init ?? {} });
      if (calls.length === 1) {
        return jsonResponse({ id: 'u1', csrf_token: 'csrf-abc' }, { headers: { ETag: '"v1"' } });
      }
      if (calls.length === 2) {
        return jsonResponse({ id: 'u2' }, { status: 201 });
      }
      return jsonResponse({ id: 'u1', name: 'Updated' }, { headers: { ETag: '"v2"' } });
    });

    const client = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    await client.get('/users/u1');
    expect(client.getCsrfToken()).toBe('csrf-abc');
    expect(client.getCachedEtag('/users/u1')).toBe('"v1"');

    await client.post('/users', { email: 'a@b.com' });
    const postHeaders = calls[1]!.init.headers as Record<string, string>;
    expect(postHeaders['Csrf-Token']).toBe('csrf-abc');
    expect(postHeaders['Idempotency-Key']).toBeTruthy();
    expect(postHeaders['Content-Type']).toBe('application/json');

    await client.patch('/users/u1', { name: 'Updated' });
    const patchHeaders = calls[2]!.init.headers as Record<string, string>;
    expect(patchHeaders['If-Match']).toBe('"v1"');
    expect(patchHeaders['Content-Type']).toBe('application/merge-patch+json');
    expect(client.getCachedEtag('/users/u1')).toBe('"v2"');
  });

  it('UI-08: retries after 403 reauthentication_required when hook resolves true', async () => {
    let attempt = 0;
    const fetchMock = vi.fn(async () => {
      attempt += 1;
      if (attempt === 1) {
        return problemResponse({ code: ERROR_CODES.REAUTH_REQUIRED }, 403);
      }
      return jsonResponse({ ok: true });
    });

    const onReauthRequired = vi.fn(async () => true);
    const client = createApiClient({
      fetchImpl: fetchMock as unknown as typeof fetch,
      hooks: { onReauthRequired },
    });

    const res = await client.post<{ ok: boolean }>('/users/1:resetMfa', {});
    expect(res.ok).toBe(true);
    expect(onReauthRequired).toHaveBeenCalledTimes(1);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('UI-08: invokes onUnauthenticated on 401, onRateLimited on 429, onMaintenance on a maintenance 503 only', async () => {
    const onUnauthenticated = vi.fn();
    const onRateLimited = vi.fn();
    const onMaintenance = vi.fn();

    let step = 0;
    const fetchMock = vi.fn(async () => {
      step += 1;
      if (step === 1) return problemResponse({ code: ERROR_CODES.UNAUTHENTICATED }, 401);
      if (step === 2) return problemResponse({ code: ERROR_CODES.RATE_LIMITED }, 429, { 'Retry-After': '45' });
      if (step === 3) return problemResponse({ code: ERROR_CODES.UNAVAILABLE }, 503);
      return problemResponse({ code: ERROR_CODES.UNAVAILABLE, is_maintenance: true }, 503);
    });

    const client = createApiClient({
      fetchImpl: fetchMock as unknown as typeof fetch,
      hooks: { onUnauthenticated, onRateLimited, onMaintenance },
    });

    await expect(client.get('/me')).rejects.toSatisfy((e: unknown) => isApiError(e) && e.status === 401);
    await expect(client.get('/me')).rejects.toSatisfy((e: unknown) => isApiError(e) && e.retryAfterSeconds === 45);
    await expect(client.get('/me')).rejects.toSatisfy((e: unknown) => isApiError(e) && e.status === 503);
    expect(onMaintenance).not.toHaveBeenCalled(); // busy or timed out: the caller shows its own error
    await expect(client.get('/me')).rejects.toSatisfy((e: unknown) => isApiError(e) && e.status === 503);

    expect(onUnauthenticated).toHaveBeenCalledTimes(1);
    expect(onRateLimited).toHaveBeenCalledWith(expect.anything(), 45);
    expect(onMaintenance).toHaveBeenCalledTimes(1);
  });
});

describe('defineModule & validateModules (spec 4.2)', () => {
  const dummyPage = () => Promise.resolve({ default: () => null });

  it('rejects reserved route prefixes', () => {
    expect(() =>
      defineModule({
        id: 'bad',
        routes: [{ path: '/admin/custom', page: dummyPage, public: true }],
      }),
    ).toThrow(ModuleValidationError);
  });

  it('rejects duplicate routes across modules', () => {
    const m1 = defineModule({ id: 'mod_a', routes: [{ path: '/items', page: dummyPage, public: true }] });
    const m2 = defineModule({ id: 'mod_b', routes: [{ path: '/items', page: dummyPage, public: true }] });
    expect(() => validateModules([m1, m2])).toThrow(/Duplicate route path/);
  });

  it('4.2: permission is mandatory on routes and nav (permission or public: true)', () => {
    // @ts-expect-error thiếu quyền -> lỗi biên dịch TS
    expect(() => defineModule({ id: 'p1', routes: [{ path: '/x', page: dummyPage }] })).toThrow(/thiếu quyền/);
    expect(() =>
      defineModule({
        id: 'p2',
        routes: [{ path: '/x', page: dummyPage, permission: 'x:read' }],
        // @ts-expect-error nav thiếu quyền
        nav: [{ section: 'main', label: 'x', to: '/x' }],
      }),
    ).toThrow(/nav "\/x": thiếu quyền/);
    expect(() =>
      defineModule({ id: 'p3', routes: [{ path: '/x', page: dummyPage, permission: 'a:b', public: true } as never] }),
    ).toThrow(/chỉ chọn một/);
    expect(() =>
      validateModules([{ id: 'raw', routes: [{ path: '/x', page: dummyPage }], nav: [], slots: {}, __webkitModule: true } as never]),
    ).toThrow(/thiếu quyền/);
    expect(() =>
      defineModule({
        id: 'ok',
        routes: [{ path: '/x', page: dummyPage, permission: 'x:read' }],
        nav: [{ section: 'main', label: 'x', to: '/x', permission: 'x:read' }],
      }),
    ).not.toThrow();
  });

  it('rejects multiple topbar.context providers', () => {
    const m1 = defineModule({ id: 'mod_a', contextSwitcher: dummyPage });
    const m2 = defineModule({ id: 'mod_b', contextSwitcher: dummyPage });
    expect(() => validateModules([m1, m2])).toThrow(/topbar\.context/);
  });
});

describe('UI-05 WCAG AA brand contrast & UI-09 i18n', () => {
  it('verifies WCAG 2.1 AA contrast ratio for brand colors', () => {
    expect(contrastRatio('#ffffff', '#1d4ed8')).toBeGreaterThan(4.5);
    expect(meetsWCAGAA('#ffffff', '#1d4ed8')).toBe(true);
    expect(meetsWCAGAA('#ffffff', '#e5e7eb')).toBe(false);
    expect(() =>
      applyBrandTokens({ name: 'Low Contrast', primaryColor: '#e5e7eb', primaryForegroundColor: '#ffffff' }),
    ).toThrow(/WCAG 2\.1 AA/);
  });

  it('TestT_3: brand colour is set through the CSSOM for light only; dark and a removed colour fall back to the token', () => {
    const root = document.createElement('div');
    const brand = { name: 'X', primaryColor: '#1d4ed8' };
    applyBrandTokens(brand, root, 'light');
    expect(root.style.getPropertyValue('--wk-primary')).toBe('#1d4ed8');
    expect(root.style.getPropertyValue('--wk-primary-fg')).toBe('#ffffff');
    applyBrandTokens(brand, root, 'dark');
    expect(root.style.getPropertyValue('--wk-primary')).toBe('');
    applyBrandTokens(brand, root, 'light');
    applyBrandTokens({ name: 'X' }, root, 'light');
    expect(root.style.getPropertyValue('--wk-primary-fg')).toBe('');
    expect(document.querySelector('style#wk-brand-tokens')).toBeNull();
  });

  it('defaults to vi, switches to en, and loads module i18n in isolated namespace', async () => {
    const i18n = createWebkitI18n('vi');
    expect(i18n.language).toBe('vi');
    expect(i18n.t('nav.home')).toBe('Tổng quan');

    const mod = defineModule({
      id: 'demo_mod',
      i18n: {
        vi: async () => ({ default: { title: 'Tiêu đề' } }),
        en: async () => ({ default: { title: 'Title' } }),
      },
    });
    await registerModuleI18n(i18n, [mod]);
    expect(i18n.t('demo_mod:title')).toBe('Tiêu đề');

    await i18n.changeLanguage('en');
    expect(i18n.t('nav.home')).toBe('Home');
    expect(i18n.t('demo_mod:title')).toBe('Title');
    expect(formatDateTime('2026-12-10T02:15:00Z', { locale: 'en', timeZone: 'UTC' })).toContain('2026');
  });

  it('PermissionProvider + Can evaluates global and scoped permissions', () => {
    const api = createApiClient();
    render(
      <AuthProvider api={api} skipInitialFetch initialSession={{ id: 's1', status: 'active', csrf_token: 't' }}>
        <PermissionProvider
          skipInitialFetch
          initialPermissions={['user:manage']}
          initialScopedPermissions={{ 'inv:acme': ['resource:write'] }}
        >
          <Can permission="user:manage">
            <span>allowed-global</span>
          </Can>
          <Can permission="resource:write" scope="inv:acme">
            <span>allowed-scoped</span>
          </Can>
          <Can permission="system:manage" fallback={<span>denied-sys</span>}>
            <span>should-not-render</span>
          </Can>
        </PermissionProvider>
      </AuthProvider>,
    );

    expect(screen.getByText('allowed-global')).toBeInTheDocument();
    expect(screen.getByText('allowed-scoped')).toBeInTheDocument();
    expect(screen.getByText('denied-sys')).toBeInTheDocument();
    expect(screen.queryByText('should-not-render')).not.toBeInTheDocument();
  });
});
