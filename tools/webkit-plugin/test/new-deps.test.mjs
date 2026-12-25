import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const tools = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');

// A checkout where neither the CLI nor web/ has its dependencies installed.
test('new without the yaml package writes nothing', (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'wk-nodeps-'));
  t.after(() => fs.rmSync(tmp, { recursive: true, force: true }));
  const noModules = (src) => path.basename(src) !== 'node_modules';
  for (const dir of ['webkit-plugin', 'create-webkit-app']) {
    fs.cpSync(path.join(tools, dir), path.join(tmp, 'tools', dir), { recursive: true, filter: noModules });
  }
  fs.cpSync(path.join(tools, '../web/scripts'), path.join(tmp, 'web/scripts'), { recursive: true });
  const root = path.join(tmp, 'app');
  fs.mkdirSync(path.join(root, 'web'), { recursive: true });
  fs.writeFileSync(path.join(root, 'go.mod'), 'module example.com/app\n');
  fs.writeFileSync(path.join(root, 'web/package.json'), '{"name":"app","private":true}\n');
  const r = spawnSync(process.execPath, [path.join(tmp, 'tools/webkit-plugin/bin/webkit-plugin.mjs'), '--root', root, 'new', 'tickets'], {
    encoding: 'utf8',
    env: { ...process.env, NODE_PATH: '', WEBKIT_CORE_VERSION: '1.0.0' },
  });
  assert.equal(r.status, 1, r.stdout + r.stderr);
  assert.match(r.stderr, /"yaml" package is missing: run `npm ci --prefix /);
  assert.equal(fs.existsSync(path.join(root, 'plugins')), false);
});
