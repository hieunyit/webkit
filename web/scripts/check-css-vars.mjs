#!/usr/bin/env node
// Kiểm biến CSS --wk-* được dùng trong mã nguồn (var(--wk-x)) đều được định nghĩa ở tokens.css hoặc trong mã
// (setProperty('--wk-x') / style {'--wk-x': ...}). Bắt lỗi gõ sai tên như --wk-fg-muted (đúng: --wk-muted-fg).
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('..', import.meta.url));
const scanDirs = ['packages/webkit-ui/src', 'packages/webkit-app/src', 'packages/webkit-core/src', 'apps/demo/src'];
const pluginsRoot = join(root, '..', 'plugins');
if (existsSync(pluginsRoot)) {
  for (const name of readdirSync(pluginsRoot)) {
    const fe = join(pluginsRoot, name, 'frontend');
    if (existsSync(fe) && statSync(fe).isDirectory()) {
      scanDirs.push(relative(root, fe));
    }
  }
}
const tokenFiles = ['packages/webkit-ui/src/styles/tokens.css'];

function walk(dir, out = []) {
  for (const name of readdirSync(dir)) {
    if (name === 'node_modules' || name === 'dist') continue;
    const p = join(dir, name);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (/\.(tsx?|css|mjs|js)$/.test(name)) out.push(p);
  }
  return out;
}

const defined = new Set();
const defRe = /(--wk-[a-z0-9-]+)\s*:/g;
const setRe = /['"`](--wk-[a-z0-9-]+)['"`]/g;
for (const f of tokenFiles) for (const m of readFileSync(join(root, f), 'utf8').matchAll(defRe)) defined.add(m[1]);
const files = scanDirs.flatMap((d) => walk(join(root, d)));
for (const f of files) {
  const src = readFileSync(f, 'utf8');
  if (f.endsWith('.css')) for (const m of src.matchAll(defRe)) defined.add(m[1]);
  for (const m of src.matchAll(setRe)) defined.add(m[1]);
}

const problems = [];
const useRe = /var\((--wk-[a-z0-9-]+)/g;
for (const f of files) {
  const lines = readFileSync(f, 'utf8').split('\n');
  lines.forEach((line, i) => {
    for (const m of line.matchAll(useRe)) {
      if (!defined.has(m[1])) problems.push(`${relative(root, f)}:${i + 1}: ${m[1]} chưa được định nghĩa`);
    }
  });
}
if (problems.length) {
  console.error(problems.join('\n'));
  console.error(`check-css-vars: ${problems.length} biến CSS không tồn tại`);
  process.exit(1);
}
console.log(`check-css-vars: OK (${defined.size} biến định nghĩa, ${files.length} file)`);
