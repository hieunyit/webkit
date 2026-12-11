import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';

const distDir = path.resolve('apps/demo/dist');
const indexHtml = path.join(distDir, 'index.html');
if (!fs.existsSync(indexHtml)) {
  console.error('Demo dist/index.html not found. Run npm run build first.');
  process.exit(1);
}

const html = fs.readFileSync(indexHtml, 'utf8');
const matches = [...html.matchAll(/(?:src|href)="([^"]+\.js)"/g)].map((m) => m[1]);
const uniqueFiles = [...new Set(matches)];

let totalGzip = 0;
for (const rel of uniqueFiles) {
  const full = path.join(distDir, rel.replace(/^\//, ''));
  if (!fs.existsSync(full)) continue;
  const raw = fs.readFileSync(full);
  const gz = zlib.gzipSync(raw).length;
  totalGzip += gz;
  console.log(`  ${rel}: ${(gz / 1024).toFixed(2)} KB gzip`);
}

const limitBytes = 170 * 1024;
console.log(`Total initial JS: ${(totalGzip / 1024).toFixed(2)} KB gzip (budget: 170 KB)`);
if (totalGzip > limitBytes) {
  console.error('FAILED: Initial shell JS exceeds 170 KB gzip budget!');
  process.exit(1);
}
console.log('Performance budget check passed.');
