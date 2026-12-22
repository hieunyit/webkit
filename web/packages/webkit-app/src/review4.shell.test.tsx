import React from 'react';
import { describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from './index';

function setup() {
  const history = createMemoryHistory({ initialEntries: ['/'] });
  const fetchImpl = async () => new Response(JSON.stringify({ items: [] }), { headers: { 'Content-Type': 'application/json' } });
  const { App } = createApp({
    modules: [],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history,
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'a@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      permissions: [],
    },
  });
  render(<App />);
  return history;
}

describe('review4 shell a11y', () => {
  it('skip link moves focus to <main> without changing the URL', async () => {
    const history = setup();
    const link = await screen.findByRole('link', { name: /Bỏ qua tới nội dung chính|Skip to main content/ });
    const main = screen.getByRole('main');
    expect(link).toHaveAttribute('href', `#${main.id}`);
    expect(main).toHaveAttribute('tabindex', '-1');
    const user = userEvent.setup();
    await user.click(link);
    expect(main).toHaveFocus();
    expect(history.location.href).toBe('/');
  });

  it('mobile drawer locks body scroll only while open', async () => {
    setup();
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /Mở menu|Open menu/ }));
    expect(document.body).toHaveAttribute('data-wk-drawer-locked');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(document.body).not.toHaveAttribute('data-wk-drawer-locked'));
  });

  it('topbar drops the sidebar-width brand column when the sidebar is collapsed', async () => {
    setup();
    const user = userEvent.setup();
    const brandColumn = () => document.querySelector('header button:not([aria-label])')!.parentElement!;
    const collapse = await screen.findByRole('button', { name: /Thu gọn|Collapse/ });
    expect(brandColumn().className).toContain('md:w-[var(--wk-sidebar-width)]');
    await user.click(collapse);
    expect(brandColumn().className).not.toContain('md:w-[var(--wk-sidebar-width)]');
  });
});
