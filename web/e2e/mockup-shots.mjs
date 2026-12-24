// Chụp 16 màn hình mockup (8 sáng + 8 tối) vào docs/screenshots/mockup/.
// Chạy: scripts trong web/e2e/README ở docs/internal/progress/B4.md (docker playwright v1.49.1, mount /repo và /pw).
import { createRequire } from 'module';
const require = createRequire(process.env.PW_ENV || '/pw/');
const { chromium } = require('playwright-core');
const root = process.env.ROOT || '/repo';
const b = await chromium.launch();
const p = await b.newPage({ viewport: { width: 1440, height: 900 } });
await p.goto('file://' + root + '/Mockup giao diện chuẩn webkit.html');
await p.waitForTimeout(4000);
const names = ['login', 'list', 'detail', 'form', 'wizard', 'settings', 'states', 'errors'];
const boards = await p.$$('section.board');
for (let i = 0; i < boards.length; i++) {
  const fr = await boards[i].$('iframe');
  await fr.scrollIntoViewIfNeeded();
  const bb = await fr.boundingBox();
  console.log(i, bb.width, bb.height);
  await fr.screenshot({ path: `${root}/docs/screenshots/mockup/${i < 8 ? 'light' : 'dark'}-${names[i % 8]}.png` });
}
await b.close();
