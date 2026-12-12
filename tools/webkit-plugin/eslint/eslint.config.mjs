// ESLint flat config for plugins/*/frontend (PLATFORM-EXT-PLAN 1.9.5). `webkit-plugin check` runs
//   web/node_modules/.bin/eslint -c tools/webkit-plugin/eslint/eslint.config.mjs plugins/<id>/frontend
// from the repository root. The TypeScript parser is taken from web/node_modules (no extra install).
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { pluginRules } from './index.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const requireWeb = createRequire(path.join(root, 'web', 'package.json'));
const tsParser = requireWeb('@typescript-eslint/parser');

export default [
  { ignores: ['**/node_modules/**', '**/dist/**', '**/api/schema.d.ts', '**/api/schema.zod.ts'] },
  ...pluginRules({ files: ['plugins/*/frontend/**/*.{ts,tsx,js,jsx,mjs}'], parser: tsParser }),
];
