import { expect, test } from '@playwright/test';
import { mockApi } from '../lib/mockApi';

// O4 (EXTERNAL-5 phần 2 C3): Ctrl+K điều hướng bằng bàn phím + trạng thái lỗi; topbar 375px không tràn.

test('Ctrl+K: ↓/Enter mở kết quả; API lỗi hiện thông báo lỗi chứ không phải "không có kết quả"', async ({ page, context }) => {
  await mockApi(context, { preAuthed: true });
  await page.goto('/');
  // Chờ shell sẵn sàng (phím tắt gắn sau khi AppShell mount).
  await expect(page.getByRole('button', { name: /Tìm người, nhóm, trang/ })).toBeVisible();
  await page.keyboard.press('Control+k');
  const box = page.getByRole('combobox', { name: /Tìm kiếm/ });
  await box.fill('fci');
  const list = page.getByRole('listbox');
  await expect(list.getByRole('option').first()).toHaveAttribute('aria-selected', 'true');
  await page.keyboard.press('ArrowDown');
  await expect(list.getByRole('option').nth(1)).toHaveAttribute('aria-selected', 'true');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]user=usr_2/);

  await page.keyboard.press('Control+k');
  await page.getByRole('combobox', { name: /Tìm kiếm/ }).fill('loi');
  await expect(page.getByTestId('wk-global-search-error')).toBeVisible();
  await expect(page.getByText('Không có kết quả phù hợp')).toHaveCount(0);
});

test('375px: topbar (có CustomerSwitcher) không làm trang cuộn ngang', async ({ page, context }) => {
  await page.setViewportSize({ width: 375, height: 800 });
  await mockApi(context, { preAuthed: true });
  await page.goto('/admin/iam');
  await expect(page.getByTestId('inventory-context-switcher')).toBeVisible();
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow).toBeLessThanOrEqual(0);
  const header = await page.locator('header').first().boundingBox();
  expect(header!.width).toBeLessThanOrEqual(375);
});
