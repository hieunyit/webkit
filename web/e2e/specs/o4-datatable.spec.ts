import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { mockApi } from '../lib/mockApi';

// O4 (EXTERNAL-5 phần 2 C1/C2): dòng DataTable mở được bằng bàn phím, menu cột đóng bằng Esc/click ngoài,
// cỡ trang gửi page_size; hộp thoại form đang nhập dở hỏi trước khi đóng.

test('DataTable: Enter trên dòng mở chi tiết; cỡ trang gửi page_size; menu cột đóng bằng Esc', async ({ page, context }) => {
  const st = await mockApi(context, { preAuthed: true });
  await page.goto('/admin/iam');
  const row = page.locator('tr', { hasText: 'ha.le@fci.vn' }).first();
  await expect(row).toBeVisible();
  await row.focus();
  await expect(row).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]user=usr_3/);
  await page.goBack();

  await page.getByRole('combobox', { name: 'mỗi trang' }).selectOption('100');
  await expect(page).toHaveURL(/[?&]page_size=100/);
  expect(st.userQueries.some((q) => q.includes('page_size=100'))).toBe(true);

  const colBtn = page.getByRole('button', { name: 'Cột', exact: true });
  await colBtn.click();
  await expect(page.getByTestId('wk-column-menu')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('wk-column-menu')).toHaveCount(0);
  await colBtn.click();
  await page.mouse.click(5, 300);
  await expect(page.getByTestId('wk-column-menu')).toHaveCount(0);

  const axe = await new AxeBuilder({ page }).include('table').analyze();
  expect(axe.violations).toEqual([]);
});

test('FormDialog: Esc khi đã nhập hỏi "Bỏ thay đổi chưa lưu?"; Tiếp tục sửa giữ nguyên nội dung', async ({ page, context }) => {
  await mockApi(context, { preAuthed: true });
  await page.goto('/admin/iam');
  await page.getByRole('button', { name: /Mời người dùng/ }).first().click();
  const dialog = page.getByRole('dialog').first();
  await dialog.getByRole('textbox').first().fill('moi@fci.vn');
  await page.keyboard.press('Escape');
  const ask = page.getByRole('dialog', { name: 'Bỏ thay đổi chưa lưu?' });
  await expect(ask).toBeVisible();
  await ask.getByRole('button', { name: 'Tiếp tục sửa' }).click();
  await expect(ask).toHaveCount(0);
  await expect(dialog.getByRole('textbox').first()).toHaveValue('moi@fci.vn');
});
