import '@testing-library/jest-dom/vitest';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { axe } from 'vitest-axe';
import { ApiError, createWebkitI18n, defineModule } from '@hieunyit/webkit-core';
import { checkRoutePermissions, renderModule } from '@hieunyit/webkit-testkit';
import { RequireBundle } from '../../i18n/lazyBundles';
import ReportsPage from './ReportsPage';
import { errorText } from './ReportBuilder';

it('uses the core translation for API errors outside the report-specific messages', () => {
  const i18n = createWebkitI18n('vi');
  const err = new ApiError({
    status: 429,
    problem: { type: 'about:blank', status: 429, title: 'Too many requests', code: 'rate_limited' },
  });
  expect(errorText(err, i18n.getFixedT('vi', 'reports'))).toBe(i18n.t('core:errors.rate_limited'));
});

/** Edit, duplicate, hide and delete live in the dashboard's "More actions" menu. */
async function openEditFromMenu() {
  fireEvent.keyDown(await screen.findByRole('button', { name: /more actions|thao tác khác/i }), { key: 'Enter' });
  fireEvent.click(await screen.findByRole('menuitem', { name: /^(edit|sửa)$/i }));
}

const ReportPageForTest = () => <RequireBundle name="reports"><ReportsPage /></RequireBundle>;
const reports = defineModule({
  id: 'reports-test',
  routes: [{ path: '/test-reports', page: async () => ({ default: ReportPageForTest }), permission: 'reports:read' }],
});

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

describe('core reports (R2)', () => {
	it('the reports surface needs reports:read', async () => {
    const res = await checkRoutePermissions(reports, { api: { 'GET /reports': { items: [] } } });
		const r = res.find((x) => x.path === '/test-reports');
    expect(r?.permission).toBe('reports:read');
    expect(r?.deniedWithout).toBe(true);
    expect(r?.allowedWith).toBe(true);
  });

  it('offers one creation action to writers and explains an empty list to readers', async () => {
    const reader = renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read'],
      api: { 'GET /reports': { items: [] }, 'GET /reports/datasets': datasets },
    });
    expect(await screen.findByTestId('wk-empty-state')).toHaveTextContent(/shared with you|chia sẻ với bạn/i);
    expect(screen.queryByRole('button', { name: /new dashboard|dashboard mới/i })).toBeNull();
    reader.unmount();
    renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read', 'reports:write'],
      api: { 'GET /reports': { items: [] }, 'GET /reports/datasets': datasets },
    });
    const empty = await screen.findByTestId('wk-empty-state');
    expect(screen.getByRole('button', { name: /new dashboard|dashboard mới/i })).toBe(within(empty).getByRole('button'));
  });

  it('the compact dashboard picker selects the same report as the wide navigation', async () => {
    const next = { ...overview, id: '01900000-0000-7000-8000-00000000a010', name: 'Operations' };
    renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read'],
      api: {
        'GET /reports': { items: [overview, next] },
        'GET /reports/datasets': datasets,
        [`GET /reports/${overview.id}/results`]: run,
        [`GET /reports/${next.id}/results`]: { ...run, report_id: next.id },
      },
    });
    const picker = await screen.findByRole('combobox', { name: /dashboards|danh sách dashboard/i });
    expect(picker).toHaveValue(overview.id);
    fireEvent.change(picker, { target: { value: next.id } });
    expect(screen.getByRole('button', { name: 'Operations' })).toHaveAttribute('aria-current', 'true');
    expect(await screen.findByRole('region', { name: 'Operations' })).toBeInTheDocument();
  });

  it('renders each source for the viewer: a refused source explains why, the other is a chart with a table view', async () => {
    renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read'],
      api: { [`GET /reports/${overview.id}/results`]: run, 'GET /reports': { items: [overview] } },
    });
    const region = await screen.findByTestId('report-sources');
    expect(await within(region).findByTestId('source-error')).toHaveTextContent('user:manage');
    expect(screen.getByRole('alert')).toHaveTextContent(/1 of 2 sources|1\/2 nguồn dữ liệu/i);
    const svg = await within(region).findByTestId('report-bar');
    expect(within(svg).getAllByRole('graphics-symbol')).toHaveLength(2);
    expect(within(svg).getByLabelText(/server: 7/)).toBeInTheDocument();
    // no edit/delete on a built-in report, no "new" without reports:write
    expect(screen.queryByRole('button', { name: /delete|xoá/i })).not.toBeInTheDocument();
    fireEvent.click(within(region).getByRole('button', { name: /table|bảng/i }));
    expect(within(region).getByTestId('report-table')).toHaveTextContent('server');
    expect(within(region).queryByRole('button', { name: /export csv|xuất csv/i })).not.toBeInTheDocument();
  });

  it('marks missing or mismatched responses unavailable after loading completes', async () => {
    renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read'],
      api: { [`GET /reports/${overview.id}/results`]: { ...run, sources: [run.sources[1]] }, 'GET /reports': { items: [overview] } },
    });
    expect(await screen.findByRole('alert')).toHaveTextContent(/2 of 2 sources|2\/2 nguồn dữ liệu/i);
    const grid = screen.getByTestId('report-sources');
    expect(within(grid).getAllByText(/source did not return data|nguồn này chưa trả về dữ liệu/i)).toHaveLength(2);
    expect(grid.querySelector('[aria-busy="true"]')).toBeNull();
    expect(within(grid).queryByTestId('report-bar')).toBeNull();
  });

  it('a bar opens the records behind it (dataset drill-down), keeping the row value', async () => {
    const drillable = {
      items: [
        {
          ...datasets.items[0],
          drill_down: { path: '/inventory', query: { tab: 'list' }, params: [{ param: 'kind', dimension: 'kind' }] },
        },
      ],
    };
    const r = renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read'],
      api: {
        'GET /reports/datasets': drillable,
        [`GET /reports/${overview.id}/results`]: run,
        'GET /reports': { items: [overview] },
      },
    });
    const svg = await within(await screen.findByTestId('report-sources')).findByTestId('report-bar');
    const bar = await within(svg).findByRole('link', { name: /server: 7/ });
    fireEvent.click(bar);
    await waitFor(() => expect(r.history.location.pathname).toBe('/inventory'));
    expect(new URLSearchParams(r.history.location.search).get('kind')).toBe('server');
    expect(new URLSearchParams(r.history.location.search).get('tab')).toBe('list');
  });

  it('the builder previews an unsaved definition live, with only allowlisted fields', async () => {
    const r = renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read', 'reports:write'],
      api: {
        'GET /reports/datasets': datasets,
        'POST /reports:preview': { chart: 'bar', sources: [run.sources[1]] },
        [`GET /reports/${overview.id}/results`]: run,
        'GET /reports': { items: [overview] },
      },
    });
    fireEvent.click(await screen.findByRole('button', { name: /new (report|dashboard)|báo cáo mới|dashboard mới/i }));
    const builder = await screen.findByTestId('report-builder');
    await waitFor(() => expect(within(builder).getAllByRole('option', { name: /Resources|Tài nguyên/ }).length).toBeGreaterThan(0));
    fireEvent.change(within(builder).getByLabelText(/^dataset$/i), { target: { value: 'inventory.resources' } });
    // No click: the preview runs by itself shortly after the edit.
    expect(await within(builder).findByTestId('report-preview', {}, { timeout: 3000 })).toBeInTheDocument();
    const call = r.api.calls.find((c) => c.path === '/reports:preview');
    expect(call?.body).toEqual({
      definition: { chart: 'bar', sources: [{ dataset_id: 'inventory.resources', query: { metrics: ['count'], group_by: ['kind'] } }] },
    });
  });

  // External review #7, 5.4: PATCH replaces the whole definition, so editing must not drop what the builder does not show.
  const charts = { next: 'bar' };
  const own = (definition: unknown) => ({ ...overview, name: 'Mine', is_builtin: false, is_mine: true, definition });
  const openEditor = async (definition: unknown, catalog = datasets) => {
    const report = own(definition);
    const r = renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read', 'reports:write'],
      api: {
        'GET /reports/datasets': catalog,
        'POST /reports:preview': () => ({ chart: charts.next, sources: [run.sources[1]] }),
        [`PATCH /reports/${overview.id}`]: report,
        [`GET /reports/${overview.id}/results`]: run,
        'GET /reports': { items: [report] },
      },
    });
    await openEditFromMenu();
    const builder = await screen.findByTestId('report-builder');
    await within(builder).findAllByRole('group', { name: /metrics|chỉ số/i });
    return { builder, calls: r.api.calls };
  };
  const query = {
    metrics: ['count'],
    group_by: ['kind'],
    filters: [
      { field: 'kind', op: 'in', values: ['server', 'database'] },
      { field: 'kind', op: 'ne', values: ['database'] },
      { field: 'env', op: 'eq', values: [''] },
    ],
    start_at: '2026-12-01T00:00:00Z',
    end_at: '2026-12-08T00:00:00Z',
    limit: 5,
    order_by: [{ field: 'count', is_desc: true }],
  };
  const definition = { chart: 'bar', sources: [{ dataset_id: 'inventory.resources', query }] };

  it('editing a report keeps filters 2..N, every filter value, the time range, limit and order', async () => {
    const { builder, calls } = await openEditor(definition);
    fireEvent.change(within(builder).getByLabelText(/^(name|tên)$/i), { target: { value: 'Renamed' } });
    fireEvent.click(within(builder).getByRole('button', { name: /^(save|lưu)$/i }));
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true));
    expect(calls.find((c) => c.method === 'PATCH')?.body).toMatchObject({ name: 'Renamed', definition });
  });

  it('preserves surviving source and filter controls after removing earlier rows', async () => {
    const { builder } = await openEditor({ ...definition, sources: [...definition.sources, ...definition.sources] });
    const second = within(builder).getByTestId('source-1');
    const filter = (n: number) => within(second).getByLabelText(new RegExp(`^(filter|bộ lọc) ${n}$`, 'i'), { selector: 'select' });
    const surviving = filter(2);
    fireEvent.change(filter(1), { target: { value: '' } });
    expect(filter(1)).toBe(surviving);
    fireEvent.click(within(builder).getByRole('button', { name: /remove source 1|bỏ nguồn 1/i }));
    expect(within(builder).getByTestId('source-0')).toBe(second);
  });

  it('filters are edited, added and removed one by one', async () => {
    const catalog = {
      items: datasets.items.map((ds) => ({
        ...ds,
        dimensions: ds.dimensions.map((dim) => ({ ...dim, value_labels: { server: { vi: 'Máy chủ', en: 'Server node' } } })),
      })),
    };
    const { builder, calls } = await openEditor(definition, catalog);
    const value = (n: number) => within(builder).getAllByLabelText(new RegExp(`(value of filter|giá trị của bộ lọc) ${n}`, 'i'));
    expect(value(1)).toHaveLength(2);
    expect(within(value(1)[0]!).getByRole('option', { name: /máy chủ|server node/i })).toHaveValue('server');
    expect(within(value(1)[0]!).getByRole('option', { name: 'database' })).toHaveValue('database');
    fireEvent.change(value(2)[0] as HTMLElement, { target: { value: 'server' } });
    fireEvent.change(within(builder).getByLabelText(/^(filter|bộ lọc) 3$/i, { selector: 'select' }), { target: { value: '' } }); // remove
    fireEvent.click(within(builder).getByRole('button', { name: /add filter|thêm bộ lọc/i })); // left without a value: not sent
    fireEvent.click(within(builder).getByRole('button', { name: /refresh preview|làm mới xem trước/i }));
    await within(builder).findByTestId('report-preview');
    const body = calls.filter((c) => c.path === '/reports:preview').at(-1)?.body as { definition: typeof definition };
    expect(body.definition.sources[0]?.query.filters).toEqual([query.filters[0], { field: 'kind', op: 'ne', values: ['server'] }]);
  });

  it('the table view does not stick when the chart type changes', async () => {
    const { builder } = await openEditor({ ...definition, chart: 'table' });
    const preview = async (chart: string) => {
      fireEvent.change(within(builder).getByLabelText(/^(chart|biểu đồ)$/i), { target: { value: chart } });
      fireEvent.click(within(builder).getByRole('button', { name: /^(refresh preview|làm mới xem trước)$/i }));
      return within(builder).findByTestId('report-preview');
    };
    charts.next = 'table';
    expect(await within(await preview('table')).findByTestId('report-table')).toBeInTheDocument();
    charts.next = 'bar';
    await preview('bar');
    expect(await within(builder).findByTestId('report-bar')).toBeInTheDocument();
  });

  it.each(['bar', 'line'])('a %s chart draws negative values below the zero line and is accessible', async (chart) => {
    const source = { ...run.sources[1], rows: [['loss', -5], ['gain', 10], ['none', 0]] };
    renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read'],
      api: { [`GET /reports/${overview.id}/results`]: { ...run, chart, sources: [run.sources[0], source] }, 'GET /reports': { items: [overview] } },
    });
    const svg = await screen.findByTestId(`report-${chart}`);
    const zeroLabel = within(svg).getAllByText('0').find((el) => el.getAttribute('x') === '42');
    const zero = Number(zeroLabel?.getAttribute('y'));
    const end = (name: RegExp) => {
      const mark = within(svg).getByLabelText(name);
      const c = mark.querySelector('circle');
      return c ? Number(c.getAttribute('cy')) : Number(/Q[^,]+,([\d.]+)/.exec(mark.querySelector('path')?.getAttribute('d') ?? '')?.[1]);
    };
    expect(end(/loss: [-−]5/)).toBeGreaterThan(zero);
    expect(end(/gain: 10/)).toBeLessThan(zero);
    // marks are focusable, so the svg must use role="graphics-document" (not role="img")
    expect(svg).toHaveAttribute('role', 'graphics-document');
    expect(svg).toHaveAccessibleName('Tài nguyên · count');
    expect((await axe(svg.parentElement as HTMLElement)).violations).toEqual([]);
  });

  it('prevents duplicate group_by dimensions and handles NaN / large compact Y-axis values safely', async () => {
    const twoDims = {
      items: [
        {
          ...datasets.items[0]!,
          dimensions: [
            { name: 'kind', label: { vi: 'Loại', en: 'Kind' }, type: 'string', values: ['server', 'database'] },
            { name: 'env', label: { vi: 'Môi trường', en: 'Env' }, type: 'string', values: ['prod', 'dev'] },
          ],
        },
      ],
    };
    const report = own({ chart: 'bar', sources: [{ dataset_id: 'inventory.resources', query: { metrics: ['count'], group_by: ['kind'] } }] });
    const r = renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read', 'reports:write'],
      api: {
        'GET /reports/datasets': twoDims,
        'POST /reports:preview': () => ({
          chart: 'bar',
          sources: [{ ...run.sources[1], rows: [['bad', 'not-a-number'], ['big', 2500000]] }],
        }),
        [`GET /reports/${overview.id}/results`]: run,
        'GET /reports': { items: [report] },
      },
    });
    await openEditFromMenu();
    const builder = await screen.findByTestId('report-builder');
    await within(builder).findAllByRole('group', { name: /metrics|chỉ số/i });
    // Slot 2 disables 'kind' (already chosen in slot 1) and ignores programmatic duplicate
    const gb2 = within(builder).getByLabelText(/(group by|nhóm theo) 2/i) as HTMLSelectElement;
    const kindOpt = Array.from(gb2.options).find((o) => o.value === 'kind');
    expect(kindOpt?.disabled).toBe(true);
    fireEvent.change(gb2, { target: { value: 'kind' } });
    fireEvent.click(within(builder).getByRole('button', { name: /refresh preview|làm mới xem trước/i }));
    const previewEl = await within(builder).findByTestId('report-preview');
    const previewCall = r.api.calls.filter((c) => c.path === '/reports:preview').at(-1);
    expect((previewCall?.body as { definition: { sources: Array<{ query: { group_by: string[] } }> } }).definition.sources[0]?.query.group_by).toEqual(['kind']);
    // No NaN in SVG paths/coordinates and compact axis formatting renders without overflow
    const svg = within(previewEl).getByTestId('report-bar');
    expect(svg.innerHTML).not.toContain('NaN');
  });

  it('axis labels of small values stay distinct', async () => {
    const source = { ...run.sources[1], rows: [['a', 0.15]] };
    renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read'],
      api: { [`GET /reports/${overview.id}/results`]: { ...run, sources: [run.sources[0], source] }, 'GET /reports': { items: [overview] } },
    });
    const svg = await screen.findByTestId('report-bar');
    const ticks = [...svg.querySelectorAll('text[text-anchor="end"]')].map((x) => x.textContent?.replace(',', '.'));
    expect(ticks).toEqual(['0', '0.05', '0.1', '0.15']);
  });

  it('renders interactive kpi, area, and donut widgets and supports global range_days switching', async () => {
    const dashboard = {
      ...overview,
      id: '01900000-0000-7000-8000-00000000a002',
      name: 'Executive Dashboard',
      definition: {
        chart: 'bar',
        sources: [
          { dataset_id: 'inventory.resources', title: 'KPI Total', chart: 'kpi', layout: { col: 1, row: 1, w: 4, h: 1 }, query: { metrics: ['count'], group_by: ['kind'] } },
          { dataset_id: 'inventory.resources', title: 'Trend Area', chart: 'area', layout: { col: 5, row: 1, w: 4, h: 2 }, query: { metrics: ['count'], group_by: ['kind'] } },
          { dataset_id: 'inventory.resources', title: 'Share Donut', chart: 'donut', layout: { col: 9, row: 1, w: 4, h: 2 }, query: { metrics: ['count'], group_by: ['kind'] } },
        ],
      },
    };
    const r = renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read'],
      api: {
        'GET /reports/datasets': { items: [{ ...datasets.items[0], time_dimension: 'created_at' }] },
        [`GET /reports/${dashboard.id}/results`]: {
          ...run,
          report_id: dashboard.id,
          sources: [run.sources[1], run.sources[1], run.sources[1]],
        },
        'GET /reports': { items: [dashboard] },
      },
    });
    expect(await screen.findByTestId('report-kpi')).toHaveTextContent('10');
    expect(await screen.findByTestId('report-area')).toBeInTheDocument();
    expect(await screen.findByTestId('report-donut')).toBeInTheDocument();

    const rangeSelect = screen.getByLabelText(/data time range|khoảng thời gian dữ liệu/i);
    fireEvent.change(rangeSelect, { target: { value: '7' } });
    await waitFor(() =>
      expect(r.api.calls.some((c) => c.path.includes(`/reports/${dashboard.id}/results`) && c.query === '?range_days=7')).toBe(true),
    );
  });

  it('allows selecting, resizing, changing chart type, and saving dashboard layout', async () => {
    const mine = own({
      chart: 'bar',
      sources: [
        { dataset_id: 'inventory.resources', title: 'Widget A', chart: 'bar', layout: { col: 1, row: 1, w: 6, h: 2 }, query: { metrics: ['count'], group_by: ['kind'] } },
        { dataset_id: 'inventory.resources', title: 'Widget B', chart: 'table', layout: { col: 7, row: 1, w: 6, h: 2 }, query: { metrics: ['count'], group_by: ['kind'] } },
      ],
    });
    const r = renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read', 'reports:write'],
      api: {
        'GET /reports/datasets': datasets,
        [`GET /reports/${overview.id}/results`]: { ...run, sources: [run.sources[1], run.sources[1]] },
        [`PATCH /reports/${overview.id}`]: mine,
        'GET /reports': { items: [mine] },
      },
    });
    fireEvent.click(await screen.findByRole('button', { name: /customize layout|sắp xếp bố cục/i }));
    const inspector = await screen.findByTestId('widget-inspector-bar');
    expect(inspector).toBeInTheDocument();

    fireEvent.click(within(inspector).getByRole('button', { name: '1/3' }));
    fireEvent.change(within(inspector).getByLabelText(/^(chart|biểu đồ)$/i), { target: { value: 'donut' } });

    expect(screen.getByText(/unsaved changes|chưa lưu thay đổi/i)).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: /dashboards|danh sách dashboard/i })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: /save layout|lưu bố cục/i }));
    await waitFor(() => expect(r.api.calls.some((c) => c.method === 'PATCH')).toBe(true));
    const patchBody = r.api.calls.find((c) => c.method === 'PATCH')?.body as {
      definition: { sources: Array<{ chart?: string; layout?: { w: number } }> };
    };
    expect(patchBody.definition.sources[0]?.layout?.w).toBe(4);
    expect(patchBody.definition.sources[0]?.chart).toBe('donut');
  });

  it('allows adding a panel from another plugin on a built-in dashboard and saving as a copy', async () => {
    const crossDatasets = {
      items: [
        ...datasets.items,
        {
          id: 'billing.invoices',
          module: 'billing',
          title: { vi: 'Hoá đơn', en: 'Invoices' },
          metrics: [{ name: 'amount', label: { vi: 'Tổng tiền', en: 'Amount' }, type: 'integer', aggregation: 'sum' }],
          dimensions: [{ name: 'status', label: { vi: 'Trạng thái', en: 'Status' }, type: 'string', values: ['paid', 'open'] }],
          filters: [],
          permissions: ['billing:read'],
          is_scoped: false,
          max_rows: 500,
          timeout_ms: 5000,
        },
      ],
    };
    const copiedReport = {
      ...overview,
      id: '01900000-0000-7000-8000-00000000a099',
      name: `${overview.name} (Bản sao)`,
      is_builtin: false,
      is_shared: false,
      is_mine: true,
    };
    const r = renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read', 'reports:write'],
      api: {
        'GET /reports': { items: [overview] },
        'GET /reports/datasets': crossDatasets,
        [`GET /reports/${overview.id}/results`]: run,
        'POST /reports:preview': {
          chart: 'bar',
          sources: [
            ...run.sources,
            {
              dataset_id: 'billing.invoices',
              title: { vi: 'Hoá đơn', en: 'Invoices' },
              columns: [
                { name: 'status', type: 'string', role: 'dimension' },
                { name: 'amount', type: 'integer', role: 'metric' },
              ],
              rows: [['paid', 1200]],
              is_truncated: false,
            },
          ],
        },
        'POST /reports': copiedReport,
        [`GET /reports/${copiedReport.id}/results`]: run,
      },
    });

    fireEvent.click(await screen.findByRole('button', { name: /customize layout|sắp xếp bố cục/i }));
    fireEvent.click(await screen.findByRole('button', { name: /add panel|thêm panel/i }));
    const dialog = await screen.findByTestId('widget-editor-dialog');
    // Filter dataset list to another plugin ('billing')
    fireEvent.click(within(dialog).getByRole('button', { name: 'billing' }));
    const dsSelect = within(dialog).getByLabelText(/dataset/i) as HTMLSelectElement;
    expect(Array.from(dsSelect.options).some((o) => o.value === 'billing.invoices')).toBe(true);
    fireEvent.change(dsSelect, { target: { value: 'billing.invoices' } });
    fireEvent.change(within(dialog).getByLabelText(/widget title|tiêu đề thẻ/i), {
      target: { value: 'Monthly Invoices' },
    });
    fireEvent.click(screen.getByRole('button', { name: /add to dashboard|thêm vào dashboard/i }));

    await waitFor(() => expect(screen.getByText('Monthly Invoices')).toBeInTheDocument());
    await waitFor(() => expect(r.api.calls.some((c) => c.path === '/reports:preview')).toBe(true));

    // Built-in dashboard triggers saving a personal customized copy via POST /reports
    fireEvent.click(screen.getByRole('button', { name: /save customized copy|lưu bản sao tùy biến/i }));
    await waitFor(() => expect(r.api.calls.some((c) => c.method === 'POST' && c.path === '/reports')).toBe(true));
    const postCall = r.api.calls.find((c) => c.method === 'POST' && c.path === '/reports');
    const postBody = postCall?.body as { definition: { sources: Array<{ dataset_id: string; title?: string }> } };
    expect(postBody.definition.sources).toHaveLength(3);
    expect(postBody.definition.sources[2]?.dataset_id).toBe('billing.invoices');
    expect(postBody.definition.sources[2]?.title).toBe('Monthly Invoices');
  });

  it('allows configuring a panel inline and duplicating widgets on owned dashboards', async () => {
    const mine = own({
      chart: 'bar',
      sources: [
        { dataset_id: 'inventory.resources', title: 'Widget A', chart: 'bar', layout: { col: 1, row: 1, w: 6, h: 2 }, query: { metrics: ['count'], group_by: ['kind'] } },
      ],
    });
    const r = renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read', 'reports:write'],
      api: {
        'GET /reports': { items: [mine] },
        'GET /reports/datasets': datasets,
        [`GET /reports/${overview.id}/results`]: { ...run, sources: [run.sources[1]] },
        'POST /reports:preview': { chart: 'bar', sources: [run.sources[1], run.sources[1]] },
        [`PATCH /reports/${overview.id}`]: mine,
      },
    });

    fireEvent.click(await screen.findByRole('button', { name: /customize layout|sắp xếp bố cục/i }));
    const inspector = await screen.findByTestId('widget-inspector-bar');
    fireEvent.click(within(inspector).getByRole('button', { name: /duplicate widget|nhân bản thẻ/i }));
    await waitFor(() => expect(screen.getAllByText(/Widget A/i).length).toBeGreaterThanOrEqual(2));

    fireEvent.click(within(inspector).getByRole('button', { name: /configure query|cấu hình nguồn/i }));
    const dialog = await screen.findByTestId('widget-editor-dialog');
    fireEvent.change(within(dialog).getByLabelText(/widget title|tiêu đề thẻ/i), {
      target: { value: 'Updated Panel Title' },
    });
    fireEvent.click(screen.getByRole('button', { name: /update panel|cập nhật panel/i }));
    expect(await screen.findByText('Updated Panel Title')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /save layout|lưu bố cục/i }));
    await waitFor(() => expect(r.api.calls.some((c) => c.method === 'PATCH')).toBe(true));
    const patchBody = r.api.calls.find((c) => c.method === 'PATCH')?.body as {
      definition: { sources: Array<{ title?: string }> };
    };
    expect(patchBody.definition.sources).toHaveLength(2);
    expect(patchBody.definition.sources[1]?.title).toBe('Updated Panel Title');
  });
  it('never pairs the saved run results with draft widgets by index while the preview loads', async () => {
    const mine = own({
      chart: 'bar',
      sources: [
        { dataset_id: 'inventory.resources', title: 'Widget A', chart: 'table', layout: { col: 1, row: 1, w: 6, h: 2 }, query: { metrics: ['count'], group_by: ['kind'] } },
        { dataset_id: 'inventory.resources', title: 'Widget B', chart: 'table', layout: { col: 7, row: 1, w: 6, h: 2 }, query: { metrics: ['count'], group_by: ['zone'] } },
      ],
    });
    const resultA = { ...run.sources[1], rows: [['alpha-row', 1]] };
    const resultB = { ...run.sources[1], rows: [['beta-row', 2]] };
    renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read', 'reports:write'],
      api: {
        'GET /reports': { items: [mine] },
        'GET /reports/datasets': datasets,
        [`GET /reports/${overview.id}/results`]: { ...run, sources: [resultA, resultB] },
        'POST /reports:preview': () => new Promise<Response>(() => {}),
      },
    });
    fireEvent.click(await screen.findByRole('button', { name: /customize layout|sắp xếp bố cục/i }));
    fireEvent.click(await screen.findByTestId('dashboard-widget-0'));
    const inspector = await screen.findByTestId('widget-inspector-bar');
    fireEvent.click(within(inspector).getByRole('button', { name: /duplicate widget|nhân bản thẻ/i }));
    await waitFor(() => expect(screen.getAllByText(/Widget A/i).length).toBeGreaterThanOrEqual(2));
    // The duplicate of A shows A's figures (same source), B's figures stay on B only; no widget borrows by position.
    expect(screen.getAllByText('beta-row')).toHaveLength(1);
    expect(screen.getAllByText('alpha-row').length).toBeGreaterThanOrEqual(2);
  });

  it('shows the draft preview failure instead of the saved dashboard figures', async () => {
    const mine = own({
      chart: 'bar',
      sources: [
        { dataset_id: 'inventory.resources', title: 'Widget A', chart: 'bar', layout: { col: 1, row: 1, w: 6, h: 2 }, query: { metrics: ['count'], group_by: ['kind'] } },
      ],
    });
    renderModule(reports, {
      path: '/test-reports',
      permissions: ['reports:read', 'reports:write'],
      api: {
        'GET /reports': { items: [mine] },
        'GET /reports/datasets': datasets,
        [`GET /reports/${overview.id}/results`]: { ...run, sources: [run.sources[1]] },
        'POST /reports:preview': () =>
          new Response(JSON.stringify({ type: 'about:blank', title: 'Preview exploded', status: 500, code: 'internal' }), {
            status: 500,
            headers: { 'Content-Type': 'application/problem+json' },
          }),
      },
    });
    fireEvent.click(await screen.findByRole('button', { name: /customize layout|sắp xếp bố cục/i }));
    const inspector = await screen.findByTestId('widget-inspector-bar');
    fireEvent.click(within(inspector).getByRole('button', { name: /duplicate widget|nhân bản thẻ/i }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByTestId('report-sources')).not.toBeInTheDocument();
  });

  describe('previous period and dashboard filters', () => {
    const audit = {
      id: 'core.audit_daily',
      module: 'core',
      title: { vi: 'Sự kiện audit theo ngày', en: 'Audit events per day' },
      metrics: [{ name: 'count', label: { vi: 'Số lượng', en: 'Count' }, type: 'integer', aggregation: 'count' }],
      dimensions: [{ name: 'module', label: { vi: 'Module', en: 'Module' }, type: 'string' }],
      filters: [{ name: 'module', label: { vi: 'Module', en: 'Module' }, type: 'string' }],
      permissions: ['audit:read'],
      is_scoped: true,
      max_rows: 500,
      timeout_ms: 5000,
      time_dimension: 'day',
    };
    const report = {
      ...overview,
      id: '01900000-0000-7000-8000-00000000b001',
      is_builtin: false,
      is_mine: true,
      owner_user_id: '01900000-0000-7000-8000-000000000001',
      definition: {
        chart: 'bar',
        sources: [
          { dataset_id: 'core.audit_daily', chart: 'kpi', has_previous_period: true, query: { metrics: ['count'] } },
          { dataset_id: 'inventory.resources', query: { group_by: ['kind'] } },
        ],
      },
    };
    const results = (filtered: boolean) => ({
      report_id: report.id,
      chart: 'bar',
      sources: [
        {
          dataset_id: 'core.audit_daily',
          columns: [{ name: 'count', type: 'integer', role: 'metric' }],
          rows: [[filtered ? 6 : 15]],
          is_truncated: false,
          start_at: '2026-11-17T00:00:00Z',
          end_at: '2026-12-17T00:00:00Z',
          previous: {
            start_at: '2026-10-18T00:00:00Z',
            end_at: '2026-11-17T00:00:00Z',
            columns: [{ name: 'count', type: 'integer', role: 'metric' }],
            rows: [[10]],
            is_truncated: false,
          },
          ...(filtered ? { ignored_filters: ['kind'] } : {}),
        },
        { ...run.sources[1], ...(filtered ? { rows: [['database', 3]] } : {}) },
      ],
    });

    it('a KPI compared with the previous period shows the change; a dashboard filter reruns with it and flags widgets it skips', async () => {
      const r = renderModule(reports, {
        path: '/test-reports',
        permissions: ['reports:read'],
        api: {
          'GET /reports': { items: [report] },
          'GET /reports/datasets': { items: [...datasets.items, audit] },
          [`GET /reports/${report.id}/results`]: (req: { url: URL }) => results(req.url.searchParams.has('filter')),
        },
      });
      const widget = await screen.findByTestId('dashboard-widget-0');
      expect(await within(widget).findByTestId('report-delta')).toHaveTextContent(/\+50\s?% (so với kỳ trước|vs previous period) \(10\)/);

      const bar = await screen.findByTestId('dashboard-filters');
      fireEvent.change(within(bar).getByLabelText(/^(add filter|thêm bộ lọc)$/i), { target: { value: 'kind' } });
      fireEvent.change(within(bar).getByLabelText(/(choose|chọn) (kind|loại)/i), { target: { value: 'database' } });
      await waitFor(() => expect(r.api.calls.some((c) => c.path === `/reports/${report.id}/results` && c.query.includes('filter=kind%3Adatabase'))).toBe(true));
      expect(within(bar).getByText('database')).toBeInTheDocument();
      expect(await within(widget).findByTestId('filter-ignored')).toHaveAccessibleName(/(loại|kind)/i);
      expect(within(screen.getByTestId('dashboard-widget-1')).queryByTestId('filter-ignored')).not.toBeInTheDocument();
      // drop it: back to the unfiltered run
      fireEvent.click(within(bar).getByRole('button', { name: /(remove filter|bỏ bộ lọc) (kind|loại)/i }));
      await waitFor(() => expect(within(widget).queryByTestId('filter-ignored')).not.toBeInTheDocument());
    });
  });

  describe('watching a dashboard', () => {
    afterEach(() => {
      vi.useRealTimers();
      window.localStorage.clear();
      Object.defineProperty(document, 'fullscreenEnabled', { configurable: true, value: undefined });
    });
    const runCalls = (calls: Array<{ path: string }>) => calls.filter((c) => c.path === `/reports/${overview.id}/results`).length;

    it('auto-refresh reruns the dashboard on its interval and is remembered in this browser', async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true });
      const r = renderModule(reports, {
        path: '/test-reports',
        permissions: ['reports:read'],
        api: { [`GET /reports/${overview.id}/results`]: run, 'GET /reports': { items: [overview] } },
      });
      await screen.findByTestId('report-sources');
      const before = runCalls(r.api.calls);
      await vi.advanceTimersByTimeAsync(65_000);
      expect(runCalls(r.api.calls)).toBe(before); // off by default
      fireEvent.change(screen.getByLabelText(/^(auto-refresh|tự làm mới)$/i), { target: { value: '60' } });
      expect(window.localStorage.getItem('wk.reports.autoRefresh')).toBe('60');
      await vi.advanceTimersByTimeAsync(61_000);
      await waitFor(() => expect(runCalls(r.api.calls)).toBe(before + 1));
      fireEvent.change(screen.getByLabelText(/^(auto-refresh|tự làm mới)$/i), { target: { value: '0' } });
      expect(window.localStorage.getItem('wk.reports.autoRefresh')).toBeNull();
    });

    it('wallboard puts the dashboard section in full screen and hides the editing actions', async () => {
      Object.defineProperty(document, 'fullscreenEnabled', { configurable: true, value: true });
      let fullscreen: Element | null = null;
      const setFullscreen = (el: Element | null) => {
        fullscreen = el;
        document.dispatchEvent(new Event('fullscreenchange'));
        return Promise.resolve();
      };
      Object.defineProperty(document, 'fullscreenElement', { configurable: true, get: () => fullscreen });
      const requestFullscreen = vi.fn(function (this: Element) {
        return setFullscreen(this);
      });
      Element.prototype.requestFullscreen = requestFullscreen;
      document.exitFullscreen = vi.fn(() => setFullscreen(null));
      renderModule(reports, {
        path: '/test-reports',
        permissions: ['reports:read', 'reports:write'],
        api: { [`GET /reports/${overview.id}/results`]: run, 'GET /reports': { items: [overview] } },
      });
      await screen.findByTestId('report-sources');
      expect(screen.getByRole('button', { name: /sắp xếp bố cục|edit layout/i })).toBeInTheDocument();
      fireEvent.click(screen.getByRole('button', { name: /^(wallboard|màn hình lớn)/i }));
      await waitFor(() => expect(requestFullscreen).toHaveBeenCalledTimes(1));
      const section = requestFullscreen.mock.contexts[0] as HTMLElement;
      expect(section.tagName).toBe('SECTION');
      expect(within(section).getByTestId('report-sources')).toBeInTheDocument();
      expect(section).toHaveAttribute('data-wallboard');
      expect(screen.queryByRole('button', { name: /sắp xếp bố cục|edit layout/i })).not.toBeInTheDocument();
      fireEvent.click(screen.getByRole('button', { name: /exit full screen|thoát toàn màn hình/i }));
      await waitFor(() => expect(section).not.toHaveAttribute('data-wallboard'));
      expect(screen.getByRole('button', { name: /sắp xếp bố cục|edit layout/i })).toBeInTheDocument();
    });
  });
});
