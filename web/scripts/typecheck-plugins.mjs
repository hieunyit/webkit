// Check the complete frontend of registered plugins, including files the demo
// never imports. Use the same workspace selection as lint and Vitest.
import { fileURLToPath } from 'node:url';
import ts from 'typescript';
import { pluginDirs } from './plugin-workspaces.mjs';

if (pluginDirs.length > 0) {
  const directory = fileURLToPath(new URL('../', import.meta.url));
  const config = ts.parseJsonConfigFileContent({
    extends: './tsconfig.base.json',
    compilerOptions: { types: ['vite/client', 'vitest/globals'] },
    include: pluginDirs.flatMap((dir) => [`${dir}/**/*.ts`, `${dir}/**/*.tsx`]),
    exclude: pluginDirs.flatMap((dir) => [`${dir}/node_modules`, `${dir}/dist`]),
  }, ts.sys, directory);

  const diagnostics = [...config.errors];
  if (diagnostics.length === 0) {
    const program = ts.createProgram(config.fileNames, config.options);
    diagnostics.push(...ts.getPreEmitDiagnostics(program));
  }
  if (diagnostics.length > 0) {
    console.error(ts.formatDiagnosticsWithColorAndContext(diagnostics, {
      getCurrentDirectory: () => directory,
      getCanonicalFileName: (name) => name,
      getNewLine: () => ts.sys.newLine,
    }));
    process.exitCode = 1;
  } else {
    console.log(`Checked plugin frontends in ${pluginDirs.length} workspace(s).`);
  }
}
