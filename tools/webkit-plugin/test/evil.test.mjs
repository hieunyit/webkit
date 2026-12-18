// TestP_5_evil_check: `webkit-plugin check` on a copy of plugins/_evil (the anti-exploit fixture, PLATFORM-EXT-PLAN
// §1.9.7) must flag its forbidden SQL, Go imports and calls, and frontend code. The copy is a minimal repo in a temp
// dir: go.mod/go.sum, go/ and contracts/ (go/module embeds contracts/core-api) of this checkout (the analyzer
// type-checks the plugin against the real public API), the analyzer module, and the fixture renamed plugins/evil (a
// leading "_" hides it from every step, on purpose).
// The analyzer step runs in docker golang (like `make plugin-check`); set WEBKIT_PLUGIN_TEST_DOCKER=0 to skip it.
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

function evilCopy() {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'webkit-evil-'));
  const cp = (from, to = from) => fs.cpSync(path.join(REPO, from), path.join(root, to), { recursive: true, filter: (s) => !s.includes(`${path.sep}node_modules`) });
  for (const f of ['go.mod', 'go.sum', 'go', 'api', 'contracts']) cp(f);
  cp('tools/webkit-plugin/analyzer');
  cp('plugins/_evil', 'plugins/evil');
  // the copy is "plugins/evil": fix the paths the fixture names for its own location
  for (const f of ['plugins/evil/plugin.yaml', 'plugins/evil/backend/evil.go']) {
    const p = path.join(root, f);
    fs.writeFileSync(p, fs.readFileSync(p, 'utf8').replaceAll('plugins/_evil', 'plugins/evil'));
  }
  fs.mkdirSync(path.join(root, 'web', 'packages', 'webkit-core'), { recursive: true });
  fs.writeFileSync(path.join(root, 'web', 'package.json'), JSON.stringify({ name: 'ws', private: true, workspaces: [] }) + '\n');
  fs.copyFileSync(path.join(REPO, 'web', 'packages', 'webkit-core', 'package.json'), path.join(root, 'web', 'packages', 'webkit-core', 'package.json'));
  fs.symlinkSync(path.join(REPO, 'web', 'node_modules'), path.join(root, 'web', 'node_modules'));
  fs.symlinkSync('../web/node_modules', path.join(root, 'plugins', 'node_modules'));
  return root;
}

test('TestP_5_evil_check: check flags the forbidden SQL, Go and frontend code of plugins/_evil', { timeout: 600_000 }, (t) => {
  const root = evilCopy();
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const withDocker = docker();
  const skip = ['generated', 'go', 'audit', 'licenses', 'capabilities', 'sbom', ...(withDocker ? [] : ['analyzer'])];
  const r = spawnSync(process.execPath, [CLI, 'check', '--root', root, '--skip', skip.join(',')], { encoding: 'utf8', maxBuffer: 64 << 20, env: { ...process.env, CI: '', GITHUB_ACTIONS: '' } });
  const out = r.stdout + r.stderr;
  assert.notEqual(r.status, 0, out);

  // sql: core schema, role switching, grants, server files
  assert.match(out, /FAIL sql/, out);
  for (const why of ['references schema core', 'SET/RESET ROLE', 'SET SESSION AUTHORIZATION', 'GRANT/REVOKE', 'server-side file']) {
    assert.ok(out.includes(why), `sql: ${why}\n${out}`);
  }
  // eslint: raw network, storage outside the namespace, external navigation, eval, other plugins, node builtins
  assert.match(out, /FAIL eslint/, out);
  for (const rule of ['fetch', 'XMLHttpRequest', 'webkit-plugin/storage-namespace', 'webkit-plugin/no-external-navigation', 'eval', 'new Function', 'node:fs', '@webkit-plugin/inventory']) {
    assert.ok(out.includes(rule), `eslint: ${rule}\n${out}`);
  }
  if (!withDocker) return t.diagnostic('docker not available: analyzer step skipped');
  // analyzer: forbidden imports and calls of backend/static.go (errors), bare go statement (error since P7)
  assert.match(out, /FAIL analyzer/, out);
  for (const bad of ['"os/exec"', '"database/sql"', '"syscall"', '"unsafe"', 'os.Getenv', 'os.Environ', 'net.Dial', 'http.Get', 'os.WriteFile', 'bare go statement']) {
    assert.ok(out.includes(bad), `analyzer: ${bad}\n${out}`);
  }
});
