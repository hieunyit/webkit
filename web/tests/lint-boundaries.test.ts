// @vitest-environment node
// 5/4.2: chứng minh eslint-plugin-boundaries + no-restricted-imports bắt import sâu gói khung và import chéo module.
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { ESLint } from 'eslint';
import fs from 'node:fs';
import path from 'node:path';

const root = path.resolve(__dirname, '..');
const modulesDir = path.join(root, 'apps/demo/src/modules');
const fx = ['zz_fixture_a', 'zz_fixture_b'].map((n) => path.join(modulesDir, n));

async function lint(code: string, file: string) {
  const eslint = new ESLint({ cwd: root });
  const [res] = await eslint.lintText(code, { filePath: path.join(fx[0]!, file) });
  return res!.messages.map((m) => `${m.ruleId}: ${m.message}`);
}

beforeAll(() => {
  for (const d of fx) {
    fs.mkdirSync(d, { recursive: true });
    fs.writeFileSync(path.join(d, 'index.ts'), 'export const x = 1;\n');
    fs.writeFileSync(path.join(d, 'util.ts'), 'export const y = 1;\n');
  }
});
afterAll(() => {
  for (const d of fx) fs.rmSync(d, { recursive: true, force: true });
});

describe('lint boundaries (spec 4.2 / 9.1)', () => {
  it('flags deep imports into framework packages', async () => {
    const m = await lint("import x from '@hieunyit/webkit-core/src/api/client';\nconsole.log(x);\n", 'a.ts');
    expect(m.join('\n')).toMatch(/no-restricted-imports/);
    const m2 = await lint("import x from '../../../../../../packages/webkit-ui/src/index';\nconsole.log(x);\n", 'b.ts');
    expect(m2.join('\n')).toMatch(/no-restricted-imports/);
  });
  it('flags cross-module imports, with and without extension', async () => {
    const withExt = await lint("import { x } from '../zz_fixture_b/index.ts';\nconsole.log(x);\n", 'c.ts');
    expect(withExt.join('\n')).toMatch(/boundaries\/element-types/);
    const bare = await lint("import { y } from '../zz_fixture_b/util';\nconsole.log(y);\n", 'd.ts');
    expect(bare.join('\n')).toMatch(/boundaries\/element-types/);
  });
  it('allows imports within the same module and from the package roots', async () => {
    const m = await lint(
      "import { y } from './util';\nimport { defineModule } from '@hieunyit/webkit-core';\nconsole.log(y, defineModule);\n",
      'e.ts',
    );
    expect(m).toEqual([]);
  });
});
