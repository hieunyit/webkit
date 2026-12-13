import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import type { BrowserContext, Page } from '@playwright/test';

/** CSP production (go/internal/platform/middleware DefaultStrictCSP); TestT_3_CSPCopyMatchesE2E giữ csp.txt khớp Go. */
export const PRODUCTION_CSP = readFileSync(fileURLToPath(new URL('./csp.txt', import.meta.url)), 'utf8').trim();

/** Trả trang SPA kèm đúng header CSP production (vite preview không gửi header này). Gọi trước page.goto. */
export async function serveWithProductionCSP(ctx: BrowserContext): Promise<void> {
  await ctx.route(
    (url) => !url.pathname.startsWith('/api/'),
    async (route) => {
      if (route.request().resourceType() !== 'document') return route.fallback();
      const response = await route.fetch();
      return route.fulfill({ response, headers: { ...response.headers(), 'content-security-policy': PRODUCTION_CSP } });
    },
  );
}

/** Thu mọi vi phạm CSP trình duyệt báo trên trang (kể cả trong iframe srcdoc, qua console). */
export function collectCSPViolations(page: Page): string[] {
  const out: string[] = [];
  page.on('console', (m) => {
    if (/Content Security Policy/i.test(m.text())) out.push(`${m.text()} @ ${page.url()}`);
  });
  return out;
}
