// P6 (EXTERNAL-6 item 8): a create-webkit-app project (single web app at web/, no web/packages) works with
// `webkit-plugin new/sync/check`, and coreVersion finds the webkit version outside the webkit checkout.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { read, write, rm, quiet } from './helpers.mjs';
import { scaffoldApp, parseArgs } from '../../create-webkit-app/index.mjs';
import { newPlugin } from '../lib/new.mjs';
import { sync } from '../lib/sync.mjs';
import { webApps } from '../lib/gen.mjs';
import { checkGenerated } from '../lib/check.mjs';
import { coreVersion } from '../lib/util.mjs';

const tmp = () => fs.mkdtempSync(path.join(os.tmpdir(), 'webkit-plugin-p6-'));

/** A create-webkit-app project; `webkitPath` is a fake checkout holding only web/packages/webkit-core. */
function generated({ webkitVersion = 'v1.3.2', checkoutVersion = '' } = {}) {
  const base = tmp();
  let webkitPath = '';
  if (checkoutVersion) {
    webkitPath = path.join(base, 'webkit');
    write(webkitPath, 'web/packages/webkit-core/package.json', JSON.stringify({ name: '@hieunyit/webkit-core', version: checkoutVersion }));
  }
  const root = path.join(base, 'app');
  const args = ['gen-app', '--module', 'orders', '--dir', root, '--webkit-version', webkitVersion];
  if (webkitPath) args.push('--webkit-path', webkitPath);
  scaffoldApp(parseArgs(args));
  return { base, root };
}

function withoutEnv(fn) {
  const saved = process.env.WEBKIT_CORE_VERSION;
  delete process.env.WEBKIT_CORE_VERSION;
  try {
    return fn();
  } finally {
    if (saved !== undefined) process.env.WEBKIT_CORE_VERSION = saved;
  }
}

test('TestP_6_coreVersion: replace checkout, then web/node_modules, then the go.mod require', () =>
  withoutEnv(() => {
    const a = generated({ webkitVersion: 'v1.3.2', checkoutVersion: '1.7.0' });
    const b = generated({ webkitVersion: 'v1.3.2' });
    try {
      assert.equal(coreVersion(a.root), '1.7.0', 'go.mod replace => checkout web/packages/webkit-core');
      assert.equal(coreVersion(b.root), '1.3.2', 'go.mod require (before npm install)');
      write(b.root, 'web/node_modules/@hieunyit/webkit-core/package.json', JSON.stringify({ version: '1.4.1' }));
      assert.equal(coreVersion(b.root), '1.4.1', 'installed npm package wins over the require line');
      process.env.WEBKIT_CORE_VERSION = '9.9.9';
      assert.equal(coreVersion(b.root), '9.9.9', 'env override');
      delete process.env.WEBKIT_CORE_VERSION;
      write(b.root, 'go.mod', 'module example.com/x\n\ngo 1.26.0\n');
      fs.rmSync(path.join(b.root, 'web', 'node_modules'), { recursive: true });
      assert.throws(() => coreVersion(b.root), /cannot determine the webkit core version/);
    } finally {
      rm(a.base);
      rm(b.base);
    }
  }));

test('TestP_6_generated_layout: web/src/main.tsx is an app; a fresh project is already in sync', () =>
  withoutEnv(() => {
    const { base, root } = generated();
    try {
      assert.deepEqual(webApps(root), ['web']);
      const before = fs.readFileSync(path.join(root, 'cmd/server/plugins_gen.go'), 'utf8');
      const r = sync(root, { genApi: false, log: quiet });
      assert.deepEqual(r.changed, [], 'template output == sync output with no plugin');
      assert.equal(read(root, 'cmd/server/plugins_gen.go'), before);
      assert.match(read(root, 'cmd/server/main.go'), /registerPlugins\(app\)/);
      assert.match(read(root, 'web/src/main.tsx'), /from '\.\/plugins_gen'/);
    } finally {
      rm(base);
    }
  }));

test('TestP_6_generated_plugin: new + sync wire a plugin into a generated project; compat passes; check generated is clean', () =>
  withoutEnv(() => {
    const { base, root } = generated({ webkitVersion: 'v1.3.2' });
    try {
      newPlugin(root, 'tickets');
      assert.match(read(root, 'plugins/tickets/plugin.yaml'), /webkit_compat: ">=1\.3\.0 <2\.0\.0"/);
      const warns = [];
      sync(root, { genApi: false, log: { log() {}, warn: (w) => warns.push(w) } });
      assert.deepEqual(warns.filter((w) => /main\.(tsx|go)/.test(w)), [], `no wiring warnings: ${warns.join('; ')}`);
      assert.match(read(root, 'cmd/server/plugins_gen.go'), /app\.UsePlugin\(ticketsbackend\.New\(\)\)/);
      assert.match(read(root, 'web/src/plugins_gen.ts'), /import\('@webkit-plugin\/tickets'\)/);
      assert.deepEqual(JSON.parse(read(root, 'web/package.json')).workspaces, ['../plugins/tickets/frontend']);
      assert.match(read(root, 'web/tailwind.config.js'), /'\.\.\/plugins\/tickets\/frontend\/\*\*\/\*\.\{ts,tsx\}'/);
      assert.equal(fs.readlinkSync(path.join(root, 'plugins', 'node_modules')), '../web/node_modules');
      assert.ok(fs.existsSync(path.join(root, 'plugins.lock')));
      assert.deepEqual(checkGenerated(root, { log: quiet, apiCheck: false }).map((p) => p.id), ['tickets']);
      // A core that is too old for the plugin is still refused (compat is checked, not skipped).
      write(root, 'go.mod', read(root, 'go.mod').replace('v1.3.2', 'v2.0.0'));
      assert.throws(() => sync(root, { genApi: false, log: quiet }), /does not accept the core version 2\.0\.0/);
    } finally {
      rm(base);
    }
  }));

test('TestP_6_monorepo_layout_unchanged: web/apps/<app> are still found, next to web/src when both exist', () => {
  const root = tmp();
  try {
    write(root, 'web/apps/demo/src/main.tsx', '');
    write(root, 'web/apps/admin/src/main.tsx', '');
    write(root, 'web/apps/lib/src/index.ts', '');
    assert.deepEqual(webApps(root), ['web/apps/admin', 'web/apps/demo']);
    write(root, 'web/src/main.tsx', '');
    assert.deepEqual(webApps(root), ['web/apps/admin', 'web/apps/demo', 'web']);
  } finally {
    rm(root);
  }
});
