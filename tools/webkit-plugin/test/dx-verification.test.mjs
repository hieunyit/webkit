// PR-16C: the DX verification fixture plugins/_dxfix (made with `webkit-plugin new dxfix --crud --profile internal@2`,
// extended by hand) must pass the same gate a new author runs: sync, doctor and check on a copy of it as plugins/dxfix
// in a temp repo (a leading "_" hides the original from every step, on purpose, so it is never shipped or enabled).
// The analyzer step runs in docker golang; set WEBKIT_PLUGIN_TEST_DOCKER=0 to skip it.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const TOOL = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const REPO = path.resolve(TOOL, '..', '..');
const CLI = path.join(TOOL, 'bin', 'webkit-plugin.mjs');
const docker = () => process.env.WEBKIT_PLUGIN_TEST_DOCKER !== '0' && spawnSync('docker', ['version'], { encoding: 'utf8' }).status === 0;

function fixtureRepo() {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'webkit-dxfix-'));
  const cp = (from, to = from) => fs.cpSync(path.join(REPO, from), path.join(root, to), { recursive: true, filter: (s) => !s.includes(`${path.sep}node_modules`) });
  for (const f of ['go.mod', 'go.sum', 'go', 'api', 'contracts']) cp(f);
  cp('tools/webkit-plugin/analyzer');
  cp('plugins/_dxfix', 'plugins/dxfix');
  for (const f of ['plugins/dxfix/plugin.yaml', 'plugins/dxfix/manifest.go', 'plugins/dxfix/backend/plugin.go', 'plugins/dxfix/backend/crud_test.go']) {
    const p = path.join(root, f);
    fs.writeFileSync(p, fs.readFileSync(p, 'utf8').replaceAll('plugins/_dxfix', 'plugins/dxfix'));
  }
  fs.mkdirSync(path.join(root, 'cmd', 'server'), { recursive: true });
  fs.writeFileSync(path.join(root, 'cmd', 'server', 'main.go'), 'package main\n\nfunc main() { registerPlugins(nil) }\n');
  fs.mkdirSync(path.join(root, 'web', 'apps', 'demo', 'src'), { recursive: true });
  fs.writeFileSync(path.join(root, 'web', 'package.json'), JSON.stringify({ name: 'ws', private: true, workspaces: ['packages/*', 'apps/*'] }) + '\n');
  fs.writeFileSync(path.join(root, 'web', 'apps', 'demo', 'src', 'main.tsx'), "import { createApp } from '@hieunyit/webkit-app';\ncreateApp({ modules: [] }).mount('#root');\n");
  fs.writeFileSync(path.join(root, 'web', 'apps', 'demo', 'tailwind.config.js'), "export default {\n  content: [\n    './index.html',\n    './src/**/*.{ts,tsx}',\n  ],\n};\n");
  fs.mkdirSync(path.join(root, 'web', 'packages', 'webkit-core'), { recursive: true });
  fs.copyFileSync(path.join(REPO, 'web', 'packages', 'webkit-core', 'package.json'), path.join(root, 'web', 'packages', 'webkit-core', 'package.json'));
  fs.symlinkSync(path.join(REPO, 'web', 'node_modules'), path.join(root, 'web', 'node_modules'));
  fs.symlinkSync('../web/node_modules', path.join(root, 'plugins', 'node_modules'));
  return root;
}

const run = (root, ...args) => {
  const r = spawnSync(process.execPath, [CLI, ...args, '--root', root], { encoding: 'utf8', maxBuffer: 64 << 20, env: { ...process.env, CI: '', GITHUB_ACTIONS: '', WEBKIT_GO_IMAGE: process.env.WEBKIT_GO_IMAGE || 'golang:1.26' } });
  return { status: r.status, out: r.stdout + r.stderr };
};

test('TestPR16C_dxfixture_gate: sync, explain, doctor and check are clean on the DX fixture', { timeout: 900_000 }, (t) => {
  const root = fixtureRepo();
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));

  const sync = run(root, 'sync', '--no-gen-api');
  assert.equal(sync.status, 0, sync.out);

  // the profile bundles and the integration expand into the effective capabilities a reviewer sees
  const explain = run(root, 'explain', 'dxfix');
  assert.equal(explain.status, 0, explain.out);
  for (const want of [/users_directory\s+L1/, /users_public\s+L1/, /datasets_read\s+core\.users_by_status/, /integrations\s+dx_echo/]) {
    assert.match(explain.out, want, explain.out);
  }

  const doctor = run(root, 'doctor', 'dxfix');
  assert.ok(!/FAIL/.test(doctor.out.replace(/WEBKIT-GEN-001[^\n]*\n[^\n]*\n[^\n]*\n/, '')), doctor.out); // no web/package-lock.json in the copy
  assert.match(doctor.out, /every core_api \/ SDK use is covered by a declared capability/, doctor.out);

  if (!docker()) return t.diagnostic('docker not available: analyzer step skipped');
  const check = run(root, 'check', '--skip', 'generated,go,audit,licenses,capabilities,sbom');
  assert.equal(check.status, 0, check.out);
  assert.doesNotMatch(check.out, /FAIL/, check.out);
  assert.match(check.out, /ok\s+analyzer/, check.out);
});
