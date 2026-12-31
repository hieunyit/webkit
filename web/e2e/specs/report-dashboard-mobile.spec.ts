import { expect, test } from '@playwright/test';
import { mockApi } from '../lib/mockApi';

test('dashboard layout uses the inspector controls on a phone', async ({ page, context }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await mockApi(context, { preAuthed: true });
  const id = '01900000-0000-7000-8000-00000000a001';
  const source = {
    title: 'Tổng tài nguyên',
    dataset_id: 'inventory.resources',
    query: { metrics: ['count'] },
    layout: { col: 1, row: 1, w: 4, h: 1 },
  };

  await context.route(/\/api\/v1\/reports(?:\?|$)/, (route) =>
    route.fulfill({
      json: {
        items: [{ id, name: 'Tài nguyên', is_mine: true, version: 1, definition: { chart: 'kpi', sources: [source] } }],
      },
    }),
  );
  await context.route(`**/api/v1/reports/${id}/results*`, (route) =>
    route.fulfill({
      json: {
        chart: 'kpi',
        sources: [{ dataset_id: source.dataset_id, columns: [{ name: 'count', type: 'integer', role: 'metric' }], rows: [[7]] }],
      },
    }),
  );

  await page.goto('/reports');
  await page.getByRole('button', { name: 'Sắp xếp bố cục' }).click();
  const widget = page.getByTestId('dashboard-widget-0');
  const title = widget.getByText(source.title, { exact: true });
  await title.click();

  const inspector = page.getByTestId('widget-inspector-bar');
  await expect(inspector.getByText('col 1 · row 1 · 4×1')).toBeVisible();
  const resizeHandle = widget.getByTitle(`Thay đổi kích thước ${source.title}`);
  await expect(resizeHandle).toHaveCount(1);
  await expect(resizeHandle).toBeHidden();

  await title.dispatchEvent('pointerdown', { button: 0, clientX: 80, clientY: 400 });
  await title.dispatchEvent('pointermove', { clientX: 220, clientY: 680 });
  await title.dispatchEvent('pointerup', { button: 0, clientX: 220, clientY: 680 });
  await expect(inspector.getByText('col 1 · row 1 · 4×1')).toBeVisible();

  await inspector.getByRole('button', { name: 'Sang phải' }).click();
  await expect(inspector.getByText('col 2 · row 1 · 4×1')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Hoàn tác' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
});

test('dashboard keeps widget order and handles loading and refresh across screen sizes', async ({ page, context }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await mockApi(context, { preAuthed: true });
  const id = '01900000-0000-7000-8000-00000000a002';
  const dashboard = 'Vận hành tài nguyên';
  const titles = [
    'Tổng số tài nguyên đang được theo dõi trên toàn hệ thống',
    'Tài nguyên theo loại',
    'Máy chủ',
    'Cơ sở dữ liệu',
  ];
  const sources = titles.map((title, i) => ({
    title,
    dataset_id: 'inventory.resources',
    chart: i === 1 ? 'bar' : 'kpi',
    query: i === 1 ? { metrics: ['count'], group_by: ['kind'] } : {
      metrics: ['count'],
      ...(i > 1 ? { filters: [{ field: 'kind', op: 'eq', values: [i === 2 ? 'server' : 'database'] }] } : {}),
    },
    layout: { col: i === 3 ? 7 : 1, row: i < 2 ? i + 1 : 4, w: i === 1 ? 12 : 6, h: i === 1 ? 2 : 1 },
  }));
  const scalar = (value: number) => ({
    dataset_id: 'inventory.resources',
    columns: [{ name: 'count', type: 'integer', role: 'metric' }],
    rows: [[value]],
  });
  let mode: 'load' | 'failed' | 'recovered' | 'forbidden' = 'load';
  let releaseLoad!: () => void;
  const holdLoad = new Promise<void>((resolve) => { releaseLoad = resolve; });
  await context.route(/\/api\/v1\/reports(?:\?|$)/, (route) => route.fulfill({
    json: { items: [{ id, name: dashboard, is_mine: true, version: 1, definition: { chart: 'bar', sources } }] },
  }));
  await context.route(`**/api/v1/reports/${id}/results*`, async (route) => {
    if (mode === 'load') await holdLoad;
    if (mode === 'failed' || mode === 'forbidden') {
      const status = mode === 'failed' ? 503 : 403;
      await route.fulfill({
        status,
        contentType: 'application/problem+json',
        json: { status, title: 'Request failed', code: mode === 'failed' ? 'unavailable' : 'permission_denied' },
      });
      return;
    }
    const total = mode === 'recovered' ? 42 : 40;
    await route.fulfill({
      json: {
        chart: 'bar',
        sources: [
          scalar(total),
          {
            ...scalar(total),
            columns: [{ name: 'kind', type: 'string', role: 'dimension' }, ...scalar(total).columns],
            rows: [['server', total - 12], ['database', 12]],
          },
          scalar(total - 12),
          scalar(12),
        ],
      },
    });
  });

  await page.goto('/reports');
  const region = page.getByRole('region', { name: dashboard });
  const grid = region.getByTestId('report-sources');
  const cards = titles.map((_, i) => grid.getByTestId(`dashboard-widget-${i}`));
  try {
    await expect(region.getByRole('status')).toHaveText('Đang tải các thẻ…');
    for (const card of cards) await expect(card).toHaveAttribute('aria-busy', 'true');
  } finally {
    releaseLoad();
  }
  await expect(cards[0]!.getByTestId('report-kpi')).toHaveText(/40/);
  await expect(cards[1]!.getByTestId('report-bar')).toBeVisible();
  await expect(grid.getByRole('heading')).toHaveText(titles);

  for (const width of [390, 768, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    // WebKit may deliver the resize before applying the new media-query layout.
    await expect.poll(() => grid.evaluate((element) => {
      const [first, chart, left, right] = [...element.children].map((card) => card.getBoundingClientRect());
      return {
        ordered: first!.y < chart!.y && chart!.y < left!.y,
        finalPairSideBySide: Math.abs(left!.y - right!.y) < 1 && right!.x > left!.x,
        finalPairStacked: left!.y < right!.y && Math.abs(right!.x - left!.x) < 1,
        fullWidthFirstCard: Math.abs(first!.width - chart!.width) < 1,
        pageWidth: document.documentElement.scrollWidth,
      };
    }), { message: `dashboard layout at ${width}px` }).toEqual({
      ordered: true,
      finalPairSideBySide: width !== 390,
      finalPairStacked: width === 390,
      fullWidthFirstCard: width !== 1440,
      pageWidth: width,
    });
  }

  mode = 'failed';
  await region.getByRole('button', { name: 'Làm mới dữ liệu' }).click();
  const warning = region.getByRole('alert');
  await expect(warning).toHaveText(/lần tải thành công gần nhất/);
  await expect(cards[0]!.getByTestId('report-kpi')).toHaveText(/40/);
  mode = 'recovered';
  await warning.getByRole('button', { name: 'Thử lại' }).click();
  await expect(cards[0]!.getByTestId('report-kpi')).toHaveText(/42/);
  await expect(warning).toHaveCount(0);

  mode = 'forbidden';
  await region.getByRole('button', { name: 'Làm mới dữ liệu' }).click();
  await expect(grid).toHaveCount(0);
});
