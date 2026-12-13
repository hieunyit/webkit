// R1 (plugin-contract §R): isolation levels, tiers, approval_mode git snapshot, CODEOWNERS for trusted, plugin_read,
// analyzer severities, SQL REFERENCES core.users(id).
import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { makeRepo, read, write, rm, quiet } from './helpers.mjs';
import { newPlugin } from '../lib/new.mjs';
import { sync } from '../lib/sync.mjs';
import { loadValid } from '../lib/manifest.mjs';
import { checkGenerated, checkSql, parseAnalyzerJSON, analyzerIsolationFlag, scanSql, codeownersCovers } from '../lib/check.mjs';
import { capabilitiesJson, pluginsGenGo } from '../lib/gen.mjs';
import { validate, loadSchema } from '../lib/schema.mjs';
import { yaml as yamlLib } from '../lib/util.mjs';

const BIN = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'bin', 'webkit-plugin.mjs');
const run = (root, ...args) => spawnSync(process.execPath, [BIN, '--root', root, ...args], { encoding: 'utf8' });

test('TestR_1_new_each_isolation: `new --isolation` writes the level and tier; trusted adds a CODEOWNERS rule', () => {
  const root = makeRepo();
  try {
    write(root, '.github/CODEOWNERS', '/go/module/ @core-team\n');
    for (const [id, iso, tier] of [['iso_one', 'isolated', 'light'], ['tru_one', 'trusted', 'heavy'], ['def_one', '', '']]) {
      const args = ['new', id, '--no-gen-api', ...(iso ? ['--isolation', iso] : []), ...(tier ? ['--tier', tier] : [])];
      const r = run(root, ...args);
      assert.equal(r.status, 0, `${args.join(' ')}\n${r.stdout}${r.stderr}`);
      const doc = yamlLib().parse(read(root, `plugins/${id}/plugin.yaml`));
      assert.equal(doc.isolation, iso || 'isolated');
      assert.equal(doc.tier, tier || 'standard');
      assert.deepEqual(validate(loadSchema(), doc), []);
    }
    assert.match(read(root, '.github/CODEOWNERS'), /^\/plugins\/tru_one\/ @core-team$/m);
    assert.doesNotMatch(read(root, '.github/CODEOWNERS'), /iso_one/);
    assert.ok(codeownersCovers(root, 'plugins/tru_one/plugin.yaml'));
    // sync generated the git-approval snapshot into plugins_gen.go
    assert.match(read(root, 'cmd/server/plugins_gen.go'), /app\.PluginGitApprovals\(pluginCapabilities\)/);
    checkGenerated(root, { log: quiet, apiCheck: false });
    const bad = run(root, 'new', 'x_bad', '--isolation', 'remote', '--no-gen-api');
    assert.notEqual(bad.status, 0);
    assert.match(bad.stderr, /--isolation must be isolated or trusted/);
    assert.notEqual(run(root, 'new', 'y_bad', '--tier', 'huge', '--no-gen-api').status, 0);
  } finally {
    rm(root);
  }
});

test('TestR_1_trusted_needs_codeowners_and_git: check refuses a trusted plugin without CODEOWNERS or with approval_mode ui', () => {
  const root = makeRepo();
  try {
    write(root, '.github/CODEOWNERS', '/go/module/ @core-team\n');
    newPlugin(root, 'tru', { isolation: 'trusted' });
    sync(root, { genApi: false, log: quiet });
    checkGenerated(root, { log: quiet, apiCheck: false });
    write(root, '.github/CODEOWNERS', '/go/module/ @core-team\n/plugins/tru/\n'); // last match, no owner
    assert.throws(() => checkGenerated(root, { log: quiet, apiCheck: false }), /isolation: trusted needs a CODEOWNERS rule/);
    write(root, '.github/CODEOWNERS', '/plugins/ @core-team\n');
    checkGenerated(root, { log: quiet, apiCheck: false });
    write(root, 'plugins/tru/plugin.yaml', read(root, 'plugins/tru/plugin.yaml').replace('isolation: trusted', 'isolation: trusted\napproval_mode: ui'));
    assert.throws(() => loadValid(root), /trusted requires approval_mode: git/);
  } finally {
    rm(root);
  }
});

test('TestR_1_plugin_read_rules: requires + exports are checked; plugin_read is isolated-only', () => {
  const root = makeRepo();
  try {
    newPlugin(root, 'src_a');
    newPlugin(root, 'dst_b');
    const yb = read(root, 'plugins/dst_b/plugin.yaml');
    write(root, 'plugins/dst_b/plugin.yaml', yb.replace('requires: []', 'requires: [src_a]').replace('capabilities:\n', 'capabilities:\n  plugin_read: [src_a.summary]\n  core_references: [users]\n'));
    assert.throws(() => loadValid(root), /plugin src_a does not list "summary" in capabilities.exports/);
    write(root, 'plugins/src_a/plugin.yaml', read(root, 'plugins/src_a/plugin.yaml').replace('capabilities:\n', 'capabilities:\n  exports: [summary]\n'));
    loadValid(root);
    write(root, 'plugins/dst_b/plugin.yaml', read(root, 'plugins/dst_b/plugin.yaml').replace('requires: [src_a]', 'requires: []'));
    assert.throws(() => loadValid(root), /needs "src_a" in requires/);
    write(root, 'plugins/dst_b/plugin.yaml', yb.replace('isolation: isolated', 'isolation: trusted').replace('capabilities:\n', 'capabilities:\n  core_references: [users]\n'));
    assert.throws(() => loadValid(root), /isolated only/);
    assert.match(validate(loadSchema(), { ...yamlLib().parse(yb), capabilities: { core_references: ['roles'] } }).join(), /core_references/);
  } finally {
    rm(root);
  }
});

test('TestR_1_snapshot: plugins.capabilities.json carries the approval fields; plugins_gen.go embeds it', () => {
  const p = {
    id: 'demo',
    manifest: {
      id: 'demo', version: '1.0.0', requires: ['b', 'a'], isolation: 'trusted', tier: 'heavy', critical: true,
      limits: { timeout: '30s', rate_limit: 900 }, dependencies: ['z.dev/x', 'a.dev/y'], backend: { package: 'example.com/app/plugins/demo/backend', constructor: 'New', csv_lists: ['/b', '/a'] },
      capabilities: { routes: ['/demo'], audit_actions: ['demo.b', 'demo.a'] },
    },
  };
  const snap = JSON.parse(capabilitiesJson([p])).plugins.demo;
  assert.deepEqual(snap.requires, ['a', 'b']);
  assert.equal(snap.isolation, 'trusted');
  assert.equal(snap.tier, 'heavy');
  assert.equal(snap.critical, true);
  assert.deepEqual(snap.limits, { rate_limit: 900, timeout: '30s' });
  assert.deepEqual(snap.dependencies, ['a.dev/y', 'z.dev/x']);
  assert.deepEqual(snap.backend, { csv_lists: ['/a', '/b'] });
  assert.equal(snap.approval_mode, undefined, 'unset fields stay unset (same approval hash as before R1)');
  const go = pluginsGenGo([p]);
  assert.match(go, /const pluginCapabilities = `\{/);
  assert.ok(go.includes(capabilitiesJson([p])));
});

test('TestR_1_analyzer_severity: warnings do not fail, isolation flag per plugin', () => {
  const out = JSON.stringify({
    'example.com/app/plugins/a/backend': {
      webkitplugin: [
        { posn: '/src/plugins/a/backend/x.go:3:2', message: 'import "unsafe" is forbidden in plugins: unsafe breaks memory isolation', category: 'error' },
        { posn: '/src/plugins/a/backend/x.go:9:2', message: '[warning] bare go statement is forbidden in plugins', category: 'warning' },
      ],
    },
  });
  const { errors, warnings } = parseAnalyzerJSON(out);
  assert.equal(errors.length, 1);
  assert.equal(warnings.length, 1);
  assert.equal(analyzerIsolationFlag([{ id: 'a', manifest: { isolation: 'trusted' } }, { id: 'b', manifest: {} }]), 'a=trusted;b=isolated');
});

test('TestR_1_sql_references_core: only REFERENCES core.users|groups(id) with ON DELETE CASCADE|SET NULL; trusted SQL only warns', () => {
  for (const ok of [
    'CREATE TABLE x.t (owner uuid REFERENCES core.users(id) ON DELETE SET NULL);',
    'ALTER TABLE x.t ADD CONSTRAINT f FOREIGN KEY (g) REFERENCES "core".groups ( id ) ON DELETE CASCADE;',
    'CREATE VIEW x_api.summary AS SELECT count(*) AS n FROM x.t;',
  ]) assert.deepEqual(scanSql(ok), [], ok);
  for (const bad of [
    'CREATE TABLE x.t (owner uuid REFERENCES core.users(id));',
    'CREATE TABLE x.t (owner uuid REFERENCES core.users(id) ON DELETE RESTRICT);',
    'CREATE TABLE x.t (owner text REFERENCES core.users(email) ON DELETE CASCADE);',
    'CREATE TABLE x.t (r uuid REFERENCES core.roles(id) ON DELETE CASCADE);',
    'CREATE TABLE x.t (owner uuid REFERENCES core.users(id) ON DELETE CASCADE); SELECT * FROM core.users;',
  ]) assert.ok(scanSql(bad).some((g) => /schema core/.test(g.why)), bad);
  const root = makeRepo();
  try {
    write(root, '.github/CODEOWNERS', '/plugins/ @core-team\n');
    newPlugin(root, 'tru', { isolation: 'trusted' });
    newPlugin(root, 'iso');
    write(root, 'plugins/tru/backend/migrations/00002_x.sql', '-- +goose Up\nSELECT * FROM core.users;\n');
    const warned = [];
    checkSql(root, loadValid(root), { log: { ...quiet, warn: (m) => warned.push(m) } });
    assert.ok(warned.some((w) => /tru\/backend\/migrations\/00002_x.sql:2: references schema core/.test(w)), warned.join('\n'));
    write(root, 'plugins/iso/backend/migrations/00002_x.sql', '-- +goose Up\nSELECT * FROM core.users;\n');
    assert.throws(() => checkSql(root, loadValid(root), { log: quiet }), /iso\/backend\/migrations\/00002_x.sql:2/);
  } finally {
    rm(root);
  }
});

test('TestR_1_trusted_codeowners_whole_tree: every file of a trusted plugin needs an owner, not only plugin.yaml', () => {
  const root = makeRepo();
  try {
    write(root, '.github/CODEOWNERS', '/go/module/ @core-team\n');
    newPlugin(root, 'tru', { isolation: 'trusted' });
    sync(root, { genApi: false, log: quiet });
    const refused = (rules, want) => {
      write(root, '.github/CODEOWNERS', rules);
      assert.throws(() => checkGenerated(root, { log: quiet, apiCheck: false }), want, rules);
    };
    refused('/plugins/*/plugin.yaml @core-team\n', /covering every file of plugins\/tru\/; not covered: .*backend\//);
    refused('/plugins/tru/ @core-team\n/plugins/tru/backend/migrations/\n', /not covered: plugins\/tru\/backend\/migrations\//);
    refused('/plugins/tru/plugin.yaml @core-team\n/plugins/tru/backend/ @core-team\n/plugins/tru/frontend/ @core-team\n', /any-new-file/);
    write(root, '.github/CODEOWNERS', '/plugins/*/plugin.yaml @core-team\n/plugins/tru/ @core-team\n');
    checkGenerated(root, { log: quiet, apiCheck: false });
  } finally {
    rm(root);
  }
});

test('TestR_1_repo_codeowners: the files that decide the isolation level have an owner in this repository', () => {
  const repo = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', '..', '..');
  for (const f of ['cmd/server/plugins_gen.go', 'plugins.capabilities.json', 'plugins/inventory/plugin.yaml', 'plugins/new_one/plugin.yaml']) {
    assert.ok(codeownersCovers(repo, f), f);
  }
});

test('TestR_1_sql_set_null_not_null: a SET NULL key on a column that refuses NULL would block a core delete (R-H2)', () => {
  for (const bad of [
    'CREATE TABLE x.t (g uuid NOT NULL REFERENCES core.groups(id) ON DELETE SET NULL);',
    'CREATE TABLE x.t (id int, g uuid REFERENCES core.groups(id) ON DELETE SET NULL CHECK (g IS NOT NULL), n int);',
    'CREATE TABLE x.t (g uuid PRIMARY KEY REFERENCES "core".users(id) ON DELETE SET NULL);',
    'ALTER TABLE x.t ADD COLUMN g uuid NOT NULL REFERENCES core.users(id) ON DELETE SET NULL;',
  ]) assert.ok(scanSql(bad).some((g) => /would block a delete in the core/.test(g.why)), bad);
  for (const ok of [
    'CREATE TABLE x.t (id int NOT NULL CHECK (id > 0), g uuid REFERENCES core.groups(id) ON DELETE SET NULL, n int NOT NULL);',
    'CREATE TABLE x.t (g uuid NOT NULL REFERENCES core.groups(id) ON DELETE CASCADE);',
  ]) assert.deepEqual(scanSql(ok), [], ok);
});
