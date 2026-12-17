// Ô "Từ ngày"/"Đến ngày" của nhật ký kiểm toán hiện đủ nhãn và ngày, không bị cắt ("2026-12..."), ở desktop và mobile.
import { expect, test } from '@playwright/test';
import { mockApi } from '../lib/mockApi';

for (const width of [1440, 375]) {
  test(`audit: ô ngày hiện đủ chữ (${width}px)`, async ({ page, context }) => {
    await page.setViewportSize({ width, height: 900 });
    await mockApi(context, { preAuthed: true });
    await page.goto('/admin/security?tab=audit&from=2026-11-18&to=2026-12-17');
    for (const id of ['audit-from-date', 'audit-to-date']) {
      const value = page.locator(`#${id}-value`);
      await expect(value).toHaveText(id === 'audit-from-date' ? '2026-11-18' : '2026-12-17');
      const clipped = await value.evaluate((el) => el.scrollWidth > el.clientWidth);
      expect(clipped, `${id} is cut off`).toBe(false);
    }
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow).toBeLessThanOrEqual(0);
    await page.locator('#audit-to-date').screenshot({ path: `test-results/audit-to-${width}.png` });
  });
}
