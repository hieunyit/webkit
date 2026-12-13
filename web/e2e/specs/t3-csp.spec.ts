// T3 (EXTERNAL-7 mục 5.1): chạy với ĐÚNG header CSP production, không phải jsdom.
import { expect, test, type Page } from '@playwright/test';
import { mockApi } from '../lib/mockApi';
import { collectCSPViolations, serveWithProductionCSP } from '../lib/csp';

const token = (page: Page, name: string) =>
  page.evaluate((n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim(), name);

test('TestT_3: màu thương hiệu có hiệu lực dưới CSP production ở nền sáng; nền tối giữ token tương phản', async ({ page, context }) => {
  await mockApi(context); // chưa đăng nhập: tuỳ chọn server không ghi đè theme
  await serveWithProductionCSP(context);
  const violations = collectCSPViolations(page);
  await page.goto('/login');
  await expect(page.getByRole('button', { name: /Đăng nhập/ })).toBeVisible();
  expect(await token(page, '--wk-primary')).toBe('#1d4ed8'); // brand của apps/demo, khác mặc định #1d5fd1
  await expect(page.getByRole('button', { name: /Đăng nhập/ })).toHaveCSS('background-color', 'rgb(29, 78, 216)');
  expect(await page.locator('#wk-brand-tokens').count()).toBe(0);

  await page.evaluate(() => localStorage.setItem('wk.theme', 'dark'));
  await page.reload();
  await expect(page.getByRole('button', { name: /Đăng nhập/ })).toBeVisible();
  expect(await token(page, '--wk-primary')).toBe('#5b97ff');
  expect(await token(page, '--wk-primary-fg')).toBe('#0d1015');
  expect(violations).toEqual([]);
});

test('TestT_3: CSP thật đang được áp (script và style nội tuyến bị chặn)', async ({ page, context }) => {
  await mockApi(context);
  await serveWithProductionCSP(context);
  await page.goto('/login');
  const blocked = await page.evaluate(() => {
    const s = document.createElement('style');
    s.textContent = ':root{--t3-probe:1}';
    document.head.appendChild(s);
    return getComputedStyle(document.documentElement).getPropertyValue('--t3-probe') === '';
  });
  expect(blocked).toBe(true);
});

test('TestT_3: xem trước mẫu e-mail giữ định dạng dưới CSP production và không chạy script', async ({ page, context }) => {
  await mockApi(context, { preAuthed: true });
  await serveWithProductionCSP(context);
  const violations = collectCSPViolations(page);
  await page.goto('/admin/system?tab=email-templates');
  await page.getByRole('button', { name: 'Thêm mẫu' }).first().click();
  await page.getByLabel('Nội dung văn bản').fill('dòng 1\n  dòng 2');
  await page.getByRole('button', { name: 'Xem trước' }).click();
  const frame = page.getByTestId('template-preview').frameLocator('iframe');
  // Chỉ có bản văn bản: <pre> dự phòng của chính trang phải giữ xuống dòng.
  await expect(frame.locator('pre')).toHaveCSS('white-space', 'pre-wrap');

  await page.getByLabel('Nội dung HTML').fill(
    '<style>.box{border-top:3px solid rgb(1, 2, 3)}</style><p style="color:rgb(200, 0, 0)" class="box">Chào {{ name }}</p>' +
      '<script>parent.document.title="pwned"</script><img src="/x.png" onerror="parent.document.title=\'pwned\'">',
  );
  const p = frame.locator('p');
  await expect(p).toHaveText('Chào Nguyễn Văn A');
  await expect(p).toHaveCSS('color', 'rgb(200, 0, 0)');
  await expect(p).toHaveCSS('border-top-width', '3px');
  await expect(frame.locator('script')).toHaveCount(0);
  await page.waitForTimeout(300);
  expect(await page.title()).not.toBe('pwned');
  expect(violations.filter((v) => /style/i.test(v))).toEqual([]);
});

test('TestT_3: hộp thoại khoá cuộn nền dưới CSP production', async ({ page, context }) => {
  await mockApi(context, { preAuthed: true });
  await serveWithProductionCSP(context);
  await page.goto('/admin/security?tab=sso');
  await page.getByRole('button', { name: /Thêm ánh xạ/ }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.locator('body')).toHaveCSS('overflow', 'hidden');
  await page.keyboard.press('Escape');
  await expect(page.locator('body')).not.toHaveCSS('overflow', 'hidden');
});
