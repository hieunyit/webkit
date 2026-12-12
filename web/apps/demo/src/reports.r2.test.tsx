import '@testing-library/jest-dom/vitest';
import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { checkRoutePermissions, renderModule } from '@hieunyit/webkit-testkit';
import reports from '@webkit-plugin/reports';

// R2: the reports plugin page. Each source of a report is rendered from GET /reports/{id}/results; a source the viewer
// may not see shows its own permission message, the others still render (bar chart with a table view).
const overview = {
  id: '01900000-0000-7000-8000-00000000a001',
  name: 'Overview: users and resources',
  description: 'Users by status next to resources by kind.',
  owner_user_id: null,
  is_shared: true,
  is_builtin: true,
  is_mine: false,
  version: 1,
  created_at: '2026-12-23T00:00:00Z',
  updated_at: '2026-12-23T00:00:00Z',
  definition: {
    chart: 'bar',
    sources: [
      { dataset_id: 'core.users_by_status', query: { group_by: ['status'] } },
      { dataset_id: 'inventory.resources', query: { group_by: ['kind'] } },
    ],
  },
};

const run = {
  report_id: overview.id,
  chart: 'bar',
  sources: [
    { dataset_id: 'core.users_by_status', error: { code: 'permission_denied', required_permission: 'user:manage' } },
    {
      dataset_id: 'inventory.resources',
      title: { vi: 'Tài nguyên', en: 'Resources' },
      columns: [
        { name: 'kind', type: 'string', role: 'dimension' },
        { name: 'count', type: 'integer', role: 'metric' },
      ],
      rows: [
        ['database', 3],
        ['server', 7],
      ],
      is_truncated: false,
    },
  ],
};

const datasets = {
  items: [
    {
      id: 'inventory.resources',
      module: 'inventory',
      title: { vi: 'Tài nguyên', en: 'Resources' },
      metrics: [{ name: 'count', label: { vi: 'Số lượng', en: 'Count' }, type: 'integer', aggregation: 'count' }],
      dimensions: [{ name: 'kind', label: { vi: 'Loại', en: 'Kind' }, type: 'string', values: ['server', 'database'] }],
      filters: [{ name: 'kind', label: { vi: 'Loại', en: 'Kind' }, type: 'string', values: ['server', 'database'] }],
      permissions: ['resource:read'],
      is_scoped: true,
      max_rows: 500,
      timeout_ms: 5000,
    },
  ],
};

describe('reports plugin (R2)', () => {
  it('the /reports route needs reports:read', async () => {
    const res = await checkRoutePermissions(reports, { api: { 'GET /reports': { items: [] } } });
    const r = res.find((x) => x.path === '/reports');
    expect(r?.permission).toBe('reports:read');
    expect(r?.deniedWithout).toBe(true);
    expect(r?.allowedWith).toBe(true);
  });

  it('renders each source for the viewer: a refused source explains why, the other is a chart with a table view', async () => {
    renderModule(reports, {
      path: '/reports',
      permissions: ['reports:read'],
      api: { [`GET /reports/${overview.id}/results`]: run, 'GET /reports': { items: [overview] } },
    });
    const region = await screen.findByTestId('report-sources');
    expect(await within(region).findByTestId('source-error')).toHaveTextContent('user:manage');
    const svg = await within(region).findByTestId('report-bar');
    expect(within(svg).getAllByRole('graphics-symbol')).toHaveLength(2);
    expect(within(svg).getByLabelText(/server: 7/)).toBeInTheDocument();
    // no edit/delete on a built-in report, no "new" without reports:write
    expect(screen.queryByRole('button', { name: /delete|xoá/i })).not.toBeInTheDocument();
    fireEvent.click(within(region).getByRole('button', { name: /table|bảng/i }));
    expect(within(region).getByTestId('report-table')).toHaveTextContent('server');
  });

  it('the builder previews an unsaved definition with only allowlisted fields', async () => {
    const r = renderModule(reports, {
      path: '/reports',
      permissions: ['reports:read', 'reports:write'],
      api: {
        'GET /reports/datasets': datasets,
        'POST /reports:preview': { chart: 'bar', sources: [run.sources[1]] },
        [`GET /reports/${overview.id}/results`]: run,
        'GET /reports': { items: [overview] },
      },
    });
    fireEvent.click(await screen.findByRole('button', { name: /new report|báo cáo mới/i }));
    const builder = await screen.findByTestId('report-builder');
    await waitFor(() => expect(within(builder).getAllByRole('option', { name: /Resources|Tài nguyên/ }).length).toBeGreaterThan(0));
    fireEvent.change(within(builder).getByLabelText(/^dataset$/i), { target: { value: 'inventory.resources' } });
    fireEvent.click(within(builder).getByRole('button', { name: /preview|xem trước/i }));
    expect(await within(builder).findByTestId('report-preview')).toBeInTheDocument();
    const call = r.api.calls.find((c) => c.path === '/reports:preview');
    expect(call?.body).toEqual({
      definition: { chart: 'bar', sources: [{ dataset_id: 'inventory.resources', query: { metrics: ['count'], group_by: ['kind'] } }] },
    });
  });
});
