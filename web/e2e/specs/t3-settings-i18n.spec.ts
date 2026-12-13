// Chuỗi của /settings nằm trong bundle nạp lười: mở thẳng từng mục phải có chuỗi đã dịch, không lộ key thô.
import { expect, test, type Page } from '@playwright/test';
import { mockApi, USERS } from '../lib/mockApi';
import vi from '../../packages/webkit-app/src/i18n/settings.vi.json' with { type: 'json' };
import en from '../../packages/webkit-app/src/i18n/settings.en.json' with { type: 'json' };

const SECTIONS = ['profile', 'security', 'appearance', 'notifications', 'filters', 'tokens'];

/** Key thô (vd. "settings.mfaDevices") trong chữ và các thuộc tính người dùng đọc được. */
const rawKeys = (page: Page) =>
  page.evaluate(() => {
    const texts = [document.body.innerText];
    for (const el of document.querySelectorAll('[aria-label],[placeholder],[title]')) {
      for (const a of ['aria-label', 'placeholder', 'title']) texts.push(el.getAttribute(a) ?? '');
    }
    return texts.join('\n').match(/\b(?:settings|app|nav|auth|admin|errors|enums|banners|validation)\.[a-z]\w*(?:\.\w+)*/g) ?? [];
  });

for (const [locale, bundle] of [['vi', vi], ['en', en]] as const) {
  test(`TestT_3: /settings (${locale}) hiện chuỗi đã dịch ở mọi mục`, async ({ page, context }) => {
    await mockApi(context, { preAuthed: true });
    // Ngôn ngữ theo hồ sơ người dùng (GET /me).
    await context.route('**/api/v1/me', (r) => r.fulfill({ json: { ...USERS[0], locale } }));
    await context.addInitScript((l) => localStorage.setItem('wk.locale', l), locale);
    for (const section of SECTIONS) {
      await page.goto(`/settings/${section}`);
      await expect(page.getByRole('heading', { name: bundle.settings.title, exact: true })).toBeVisible();
      await page.waitForLoadState('networkidle');
      expect(await rawKeys(page), section).toEqual([]);
    }
  });
}
