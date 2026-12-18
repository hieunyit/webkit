import React from 'react';
import { describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { fireEvent, render, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import {
  AuthContext,
  PluginScopeContext,
  createApiClient,
  createWebkitI18n,
  defineBulkAction,
  type AuthContextValue,
} from '@hieunyit/webkit-core';
import { ToastProvider } from '@hieunyit/webkit-ui';
import BulkRunDialog from './BulkRunDialog';
import type { PendingBulk } from './useBulkTable';

// A bulk action contributed by a plugin runs in the core page's dialog: it must get the narrowed plugin api,
// while an action declared by the page itself or by an app module keeps the full client.
function run(moduleId?: string) {
  const api = createApiClient({ fetchImpl: (async () => new Response('{}', { headers: { 'Content-Type': 'application/json' } })) as typeof fetch });
  let received: typeof api | undefined;
  const action = {
    ...defineBulkAction<{ id: string }>({
      id: 'x',
      label: 'X',
      mode: 'per_item',
      confirm: false,
      versioned: false,
      run: async (ctx) => {
        received = ctx.api;
        return {};
      },
    }),
    ...(moduleId ? { moduleId } : {}),
  };
  const pending = { action, label: 'X', rows: [{ id: 'a' }], selection: { kind: 'ids', rows: [{ id: 'a' }] }, clear: () => undefined } as unknown as PendingBulk<{ id: string }>;
  const { container } = render(
    <I18nextProvider i18n={createWebkitI18n('en')}>
      <AuthContext.Provider value={{ api } as unknown as AuthContextValue}>
        <PluginScopeContext.Provider value={{ isPlugin: (id) => id === 'erpsync', Wrapper: ({ children }) => <>{children}</> }}>
          <ToastProvider>
            <BulkRunDialog pending={pending} onClose={() => undefined} />
          </ToastProvider>
        </PluginScopeContext.Provider>
      </AuthContext.Provider>
    </I18nextProvider>,
  );
  return { api, get received() { return received; }, container };
}

async function start(h: ReturnType<typeof run>) {
  await waitFor(() => expect(h.received).toBeDefined(), { timeout: 3000 }).catch(async () => {
    const btn = document.body.querySelector('button[type="submit"]');
    if (!btn) throw new Error(document.body.innerHTML.slice(0, 1500));
    fireEvent.click(btn);
    await waitFor(() => expect(h.received).toBeDefined());
  });
}

describe('BulkRunDialog api scope', () => {
  it('gives a plugin action the narrowed api', async () => {
    const h = run('erpsync');
    await start(h);
    expect(h.received).not.toBe(h.api);
    expect(() => h.received!.setCsrfToken('x')).toThrow(/not available in plugins/);
  });

  it('gives an app module action the full api', async () => {
    const h = run('inventory');
    await start(h);
    expect(h.received).toBe(h.api);
  });
});
