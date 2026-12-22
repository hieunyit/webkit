// ESLint flat config for plugins/*/frontend (PLATFORM-EXT-PLAN 1.9.5). `webkit-plugin check` runs
//   web/node_modules/.bin/eslint -c tools/webkit-plugin/eslint/eslint.config.mjs plugins/<id>/frontend
// from the repository root. The TypeScript parser is taken from web/node_modules (no extra install).
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { pluginRules } from './index.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const requireWeb = createRequire(path.join(root, 'web', 'package.json'));
const tsParser = requireWeb('@typescript-eslint/parser');
const reactHooks = requireWeb('eslint-plugin-react-hooks');

/** Plugin ids whose plugin.yaml says `isolation: trusted` (R1): their rules only warn. */
export function trustedPlugins(dir = path.join(root, 'plugins')) {
  if (!fs.existsSync(dir)) return [];
  return fs
    .readdirSync(dir, { withFileTypes: true })
    .filter((d) => d.isDirectory() && fs.existsSync(path.join(dir, d.name, 'plugin.yaml')))
    .filter((d) => /^isolation:\s*["']?trusted["']?\s*(#.*)?$/m.test(fs.readFileSync(path.join(dir, d.name, 'plugin.yaml'), 'utf8')))
    .map((d) => d.name)
    .sort();
}

const EXT = '{ts,tsx,js,jsx,mjs,mts,cts,cjs}';
const trusted = trustedPlugins();

// Only rules-of-hooks: it has no legitimate exception, which matters because inline disables are off for plugins.
const hooks = (files, severity) => ({ files, plugins: { 'react-hooks': reactHooks }, rules: { 'react-hooks/rules-of-hooks': severity } });

export default [
  // T4: nothing of a plugin is ignored, generated schema files included (a hand-edited one would be a way around).
  { ignores: ['**/node_modules/**'] },
  ...pluginRules({ files: [`plugins/*/frontend/**/*.${EXT}`], parser: tsParser }),
  hooks([`plugins/*/frontend/**/*.${EXT}`], 'error'),
  // Later blocks win: a trusted plugin's frontend gets the same rules as warnings.
  ...(trusted.length ? pluginRules({ files: trusted.map((id) => `plugins/${id}/frontend/**/*.${EXT}`), parser: tsParser, severity: 'warn' }) : []),
  ...(trusted.length ? [hooks(trusted.map((id) => `plugins/${id}/frontend/**/*.${EXT}`), 'warn')] : []),
];
