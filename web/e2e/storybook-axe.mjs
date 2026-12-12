// Axe cho Storybook: mở từng story trong storybook-static (sáng + tối) và chạy axe (WCAG 2 A/AA, gồm tương phản).
// Chạy (cần `npm run storybook:build` trước):
//   docker run --rm --ipc=host -v $PWD:/repo -w /repo mcr.microsoft.com/playwright:v1.65.1-noble npm run test:storybook-a11y
// Mã thoát 1 nếu có vi phạm. Biến: STORYBOOK_DIR (mặc định packages/webkit-ui/storybook-static).
import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import { chromium } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';

const dir = path.resolve(process.env.STORYBOOK_DIR ?? 'packages/webkit-ui/storybook-static');
const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.json': 'application/json', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' };
const server = http.createServer((req, res) => {
  const p = path.join(dir, decodeURIComponent(new URL(req.url, 'http://x').pathname));
  if (!p.startsWith(dir) || !fs.existsSync(p) || fs.statSync(p).isDirectory()) { res.writeHead(404); res.end(); return; }
  res.writeHead(200, { 'Content-Type': types[path.extname(p)] ?? 'application/octet-stream' });
  fs.createReadStream(p).pipe(res);
});
await new Promise((r) => server.listen(0, '127.0.0.1', r));
const base = `http://127.0.0.1:${server.address().port}`;

const index = JSON.parse(fs.readFileSync(path.join(dir, 'index.json'), 'utf8'));
const stories = Object.values(index.entries).filter((e) => e.type === 'story');
const browser = await chromium.launch();
const ctx = await browser.newContext({ locale: 'vi-VN' });
const page = await ctx.newPage();
let bad = 0;
for (const theme of ['light', 'dark']) {
  for (const s of stories) {
    await page.goto(`${base}/iframe.html?id=${s.id}&viewMode=story&globals=theme:${theme};a11y.manual:!true`);
    await page.waitForSelector('#storybook-root > *', { timeout: 15000 });
    const { violations } = await new AxeBuilder({ page }).include('#storybook-root').withTags(['wcag2a', 'wcag2aa']).analyze();
    if (violations.length) {
      bad += violations.length;
      for (const v of violations) console.error(`FAIL [${theme}] ${s.id}: ${v.id} - ${v.help} (${v.nodes.length} node)`);
    }
  }
}
await browser.close();
server.close();
console.log(`${stories.length} story x 2 theme, ${bad} vi pham axe`);
process.exit(bad ? 1 : 0);
