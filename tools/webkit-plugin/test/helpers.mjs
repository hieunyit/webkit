import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

export const quiet = { log() {}, warn() {} };

/** A minimal webkit-shaped repo in a temp dir (go.mod, web workspace, one app, cmd/server). */
export function makeRepo({ coreVersion = '1.4.0' } = {}) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'webkit-plugin-test-'));
  const w = (f, c) => {
    fs.mkdirSync(path.dirname(path.join(root, f)), { recursive: true });
    fs.writeFileSync(path.join(root, f), c);
  };
  w('go.mod', 'module example.com/app\n\ngo 1.26.0\n');
  w('web/package.json', JSON.stringify({ name: 'ws', private: true, workspaces: ['packages/*', 'apps/*'] }, null, 2) + '\n');
  w('web/packages/webkit-core/package.json', JSON.stringify({ name: '@hieunyit/webkit-core', version: coreVersion }) + '\n');
  w('web/apps/demo/src/main.tsx', "import { createApp } from '@hieunyit/webkit-app';\ncreateApp({ modules: [] }).mount('#root');\n");
  w(
    'web/apps/demo/tailwind.config.js',
    "export default {\n  content: [\n    './index.html',\n    './src/**/*.{ts,tsx}',\n  ],\n};\n",
  );
  w('cmd/server/main.go', 'package main\n\nfunc main() { registerPlugins(nil) }\n');
  return root;
}

export const read = (root, f) => fs.readFileSync(path.join(root, f), 'utf8');
export const write = (root, f, c) => {
  fs.mkdirSync(path.dirname(path.join(root, f)), { recursive: true });
  fs.writeFileSync(path.join(root, f), c);
};
export const rm = (root) => fs.rmSync(root, { recursive: true, force: true });
