import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';

// Single source of truth for the initial-JS budget (gzip of each raw file).
// Spec 9.2 allows 200 KB; 152 KB is the stricter internal threshold. Raising it needs a short
// entry in docs/DECISIONS.md (PRF-Q8), not a CI tweak.
const BUDGET_KB = 152;

let budgetKb = BUDGET_KB;
if (process.env.BUNDLE_BUDGET_KB) {
  if (process.env.CI) {
    console.error('BUNDLE_BUDGET_KB is for local experiments only and is ignored in CI.');
  } else {
    budgetKb = Number(process.env.BUNDLE_BUDGET_KB);
    if (!Number.isFinite(budgetKb) || budgetKb <= 0) {
      console.error(`Invalid BUNDLE_BUDGET_KB: ${process.env.BUNDLE_BUDGET_KB}`);
      process.exit(1);
    }
    console.log(`Local override: budget ${budgetKb} KB (default ${BUDGET_KB} KB)`);
  }
}

const distDir = path.resolve('apps/demo/dist');
const indexHtml = path.join(distDir, 'index.html');
if (!fs.existsSync(indexHtml)) {
  console.error('Demo dist/index.html not found. Run npm run build first.');
  process.exit(1);
}

const html = fs.readFileSync(indexHtml, 'utf8');
const matches = [...html.matchAll(/(?:src|href)="([^"]+\.js)"/g)].map((m) => m[1]);
const uniqueFiles = [...new Set(matches)];

const kb = (bytes) => (bytes / 1024).toFixed(2);
const chunks = [];
let totalGzip = 0;
for (const rel of uniqueFiles) {
  const full = path.join(distDir, rel.replace(/^\//, ''));
  if (!fs.existsSync(full)) continue;
  const gz = zlib.gzipSync(fs.readFileSync(full)).length;
  totalGzip += gz;
  chunks.push({ rel, gz });
  console.log(`  ${rel}: ${kb(gz)} KB gzip`);
}

const limitBytes = budgetKb * 1024;
const headroom = limitBytes - totalGzip;
const headroomPct = ((headroom / limitBytes) * 100).toFixed(1);
console.log(`Total initial JS: ${kb(totalGzip)} KB gzip (budget: ${budgetKb} KB, headroom: ${kb(headroom)} KB, ${headroomPct}%)`);

if (process.env.GITHUB_STEP_SUMMARY) {
  const rows = chunks
    .slice()
    .sort((a, b) => b.gz - a.gz)
    .map((c) => `| \`${c.rel}\` | ${kb(c.gz)} |`);
  const md = [
    '### Initial JS bundle (gzip)',
    '',
    '| Chunk | KB |',
    '|---|---:|',
    ...rows,
    `| **Total** | **${kb(totalGzip)}** |`,
    '',
    `Budget ${budgetKb} KB, headroom ${kb(headroom)} KB (${headroomPct}%).`,
    '',
  ].join('\n');
  fs.appendFileSync(process.env.GITHUB_STEP_SUMMARY, md);
}

if (totalGzip > limitBytes) {
  console.error(`FAILED: Initial shell JS exceeds ${budgetKb} KB gzip budget!`);
  process.exit(1);
}
console.log('Performance budget check passed.');
