// Use the CLI's isolation rules with the repository as cwd, just like webkit-plugin check.
import { ESLint } from 'eslint';
import { fileURLToPath } from 'node:url';
import { pluginDirs } from './plugin-workspaces.mjs';

const root = fileURLToPath(new URL('../../', import.meta.url));
if (pluginDirs.length) {
  const lint = new ESLint({ cwd: root, overrideConfigFile: 'tools/webkit-plugin/eslint/eslint.config.mjs' });
  const results = await lint.lintFiles(pluginDirs.map((dir) => dir.slice(3)));
  const summary = await lint.loadFormatter('stylish');
  const output = await summary.format(results);
  if (output) console.log(output);
  if (results.some((r) => r.errorCount)) process.exitCode = 1;
}
