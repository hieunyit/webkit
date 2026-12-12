import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { mockApi, USERS } from '../lib/mockApi';

// J2 + M3: luồng thao tác hàng loạt (API giả): Shift+click chọn dải, Esc bỏ chọn, xác nhận, gửi items [{id, version}],
// 422 all-or-nothing với một dòng precondition_failed (đã bị sửa) → kết quả từng dòng; thử lại tải lại dòng trước.
test('bulk: chọn dải bằng Shift+click, vô hiệu hoá, dòng đã bị sửa rồi thử lại (tải lại trước)', async ({ page, context }) => {
  await mockApi(context, { preAuthed: true });
  const bodies: Array<{ items: Array<{ id: string; version: number }>; reason: string }> = [];
  const order: string[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.pathname === '/api/v1/users' && r.method() === 'GET') order.push('list');
  });
  await context.route('**/api/v1/users:batchDisable', async (route) => {
    const body = route.request().postDataJSON() as { items: Array<{ id: string; version: number }>; reason: string };
    bodies.push(body);
    order.push('batch');
    expect(route.request().headers()['idempotency-key']).toBeTruthy();
    if (bodies.length === 1) {
      return route.fulfill({
        status: 422,
        contentType: 'application/problem+json',
        body: JSON.stringify({
          type: 'about:blank',
          title: 'Batch failed',
          status: 422,
          code: 'batch_failed',
          errors: [{ id: USERS[1]!.id, code: 'precondition_failed', message: 'Dữ liệu đã bị thay đổi, hãy tải lại' }],
        }),
      });
    }
    return route.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({ batch_id: 'b1', mode: 'all_or_nothing', total: body.items.length, succeeded: body.items.length, failed: 0, results: [] }),
    });
  });

  await page.goto('/admin/iam');
  const box = (i: number) => page.getByLabel(`Chọn dòng ${USERS[i]!.email}`);
  await box(0).click();
  await box(1).click({ modifiers: ['Shift'] }); // dải 0..1
  await box(4).click();
  const bar = page.getByRole('toolbar', { name: 'Thao tác hàng loạt' });
  await expect(bar).toBeVisible();

  // Esc bỏ chọn, rồi chọn lại bằng Shift+click dải 0..2 (USERS[3] bị khoá vẫn chọn được)
  await page.keyboard.press('Escape');
  await expect(bar).toHaveCount(0);
  await box(0).click();
  await box(2).click({ modifiers: ['Shift'] });
  await expect(box(1)).toBeChecked();

  await bar.getByRole('button', { name: 'Vô hiệu hoá' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('Thao tác áp dụng cho 3 mục đã chọn.')).toBeVisible();
  await dialog.getByRole('button', { name: 'Thực hiện' }).click();

  const result = page.getByTestId('wk-bulk-result');
  await expect(result.getByText('Thành công 0 · Lỗi 1 · Chưa áp dụng 2')).toBeVisible();
  await expect(result.getByText('Dữ liệu đã bị thay đổi, hãy tải lại')).toBeVisible();
  const axe = await new AxeBuilder({ page }).include('[role=dialog]').analyze();
  expect(axe.violations.map((v) => v.id)).toEqual([]);

  const listsBefore = order.length;
  await page.getByRole('button', { name: 'Thử lại 3 mục chưa thành công' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(bodies).toHaveLength(2);
  expect(bodies[0]!.items).toEqual(USERS.slice(0, 3).map((u) => ({ id: u.id, version: 1 })));
  // Thử lại: tải lại danh sách (version mới) rồi mới gửi lô.
  expect(order.slice(listsBefore)).toEqual(expect.arrayContaining(['list', 'batch']));
  expect(order.slice(listsBefore).indexOf('list')).toBeLessThan(order.slice(listsBefore).indexOf('batch'));
  await expect(bar).toHaveCount(0);
});
