// @vitest-environment node
import { afterEach, describe, expect, it } from 'vitest';
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const script = path.resolve(__dirname, '../scripts/check-i18n.mjs');
let tmp = '';
afterEach(() => fs.rmSync(tmp, { recursive: true, force: true }));

/** Chạy script trên một repo giả: đủ các cặp bundle core (rỗng) cộng các file được thêm. */
function run(files: Record<string, string>) {
  tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'wk-i18n-'));
  const core: Record<string, string> = {};
  for (const ns of ['admin', 'settings', 'bulk', 'plugins', 'reports']) {
    for (const lng of ['vi', 'en']) core[`web/packages/webkit-app/src/i18n/${ns}.${lng}.json`] = '{}';
  }
  for (const lng of ['vi', 'en']) core[`web/packages/webkit-core/src/i18n/${lng}.json`] = '{}';
  for (const [name, content] of Object.entries({ ...core, ...files })) {
    const file = path.join(tmp, name);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, content);
  }
  return spawnSync(process.execPath, [script], { cwd: path.join(tmp, 'web'), encoding: 'utf8' });
}

describe('check-i18n', () => {
  it.each(['vi', 'en'])('fails when a plugin only ships the %s bundle', (lng) => {
    const res = run({ [`plugins/demo/frontend/i18n/${lng}.json`]: '{}' });
    expect(res.status).toBe(1);
    expect(res.stderr).toMatch(/i18n bundle missing/);
  });

  it('accepts a plugin frontend without any bundle', () => {
    expect(run({ 'plugins/demo/frontend/index.ts': '' }).status).toBe(0);
  });

  it.each(["'demo'", '"demo"'])('resolves the namespace of useTranslation(%s)', (ns) => {
    const res = run({
      'plugins/demo/frontend/i18n/vi.json': '{}',
      'plugins/demo/frontend/i18n/en.json': '{}',
      'plugins/demo/frontend/Page.tsx': `const { t } = useTranslation(${ns});\nt('page.title');\n`,
    });
    expect(res.status).toBe(1);
    expect(res.stderr).toMatch(/demo:page\.title/);
  });
});
