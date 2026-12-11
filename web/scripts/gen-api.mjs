// Sinh type TS từ api/core.openapi.yaml. `--check`: sinh vào file tạm và so với bản đã commit.
import { execFileSync } from 'node:child_process';
import { readFileSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const spec = join(root, '..', 'api', 'core.openapi.yaml');
const target = join(root, 'packages/webkit-core/src/api/schema.d.ts');
const bin = join(root, 'node_modules/.bin/openapi-typescript');
const check = process.argv.includes('--check');
const out = check ? join(mkdtempSync(join(tmpdir(), 'wk-api-')), 'schema.d.ts') : target;
execFileSync(bin, [spec, '-o', out], { stdio: 'inherit' });
if (check) {
  const same = readFileSync(out, 'utf8') === readFileSync(target, 'utf8');
  rmSync(dirname(out), { recursive: true, force: true });
  if (!same) {
    console.error('schema.d.ts lệch api/core.openapi.yaml. Chạy `npm run gen:api` rồi commit.');
    process.exit(1);
  }
  console.log('check:api OK');
}
