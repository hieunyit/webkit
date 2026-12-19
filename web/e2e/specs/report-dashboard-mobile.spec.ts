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
