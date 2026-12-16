import '@testing-library/jest-dom/vitest';
import { describe, expect, it } from 'vitest';
import { screen, waitFor, act } from '@testing-library/react';
import { checkRoutePermissions, renderModule } from '@hieunyit/webkit-testkit';
import inventory from '@webkit-plugin/inventory';
import showcase from './modules/showcase';

const item = { id: 'r1', name: 'pg-main-01', kind: 'database', status: 'active', labels: { env: 'prod' } };

describe('inventory module with @hieunyit/webkit-testkit', () => {
  it('4.2: every declared route is 403 without its permission and not 403 with it', async () => {
    const res = await checkRoutePermissions(inventory, { api: { '/resources': { items: [item] } } });
    expect(res.length).toBeGreaterThan(0);
    for (const r of res) {
      expect(r.deniedWithout, r.path).toBe(true);
      expect(r.allowedWith, r.path).toBe(true);
    }
    // the demo-only /showcase page moved to the demo app's own module (inventory is a plugin now)
    const demo = await checkRoutePermissions(showcase, { api: {} });
    expect(demo.find((r) => r.path === '/showcase')?.permission).toBeNull();
  });

  it('5.1: filter/sort state is restored from the URL and follows back/forward', async () => {
    const r = renderModule(inventory, {
      path: '/resources?env=prod&q=pg&order=-name',
      permissions: ['resource:read'],
      api: { '/resources': { items: [item] } },
    });
    expect(await screen.findByText('pg-main-01')).toBeInTheDocument();
    await waitFor(() => {
      const last = r.api.calls.filter((c) => c.path === '/resources').at(-1);
      expect(last?.query).toMatch(/label=env(%3A|:)prod/);
      expect(last?.query).toContain('q=pg');
      expect(last?.query).toContain('order_by=-name');
    });
    // Giá trị không hợp lệ trên URL bị validate về mặc định
    await act(async () => {
      r.history.push('/resources?env=evil');
    });
    await waitFor(() => {
      const last = r.api.calls.filter((c) => c.path === '/resources').at(-1);
      expect(last?.query).not.toContain('evil');
    });
    await act(async () => {
      r.history.back();
    });
    await waitFor(() => {
      expect(r.history.location.search).toContain('env=prod');
      expect(screen.getByTestId('wk-filter-chip-env')).toHaveTextContent(/prod/i);
      expect(screen.getByDisplayValue('pg')).toBeInTheDocument();
    });
  });
});
