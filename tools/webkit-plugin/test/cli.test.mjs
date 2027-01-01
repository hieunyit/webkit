import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { makeRepo, read, write, rm, quiet } from './helpers.mjs';
import { newPlugin, pluginFiles } from '../lib/new.mjs';
import { sync } from '../lib/sync.mjs';
import { add, parseSource } from '../lib/add.mjs';
import { checkGenerated, checkSql, diffCapabilities, licenseAllowed, parseAnalyzerJSON, npmInventory, sbom, classifyLicenseText, check } from '../lib/check.mjs';
import { loadValid } from '../lib/manifest.mjs';
import { validate, loadSchema } from '../lib/schema.mjs';
import { satisfies, parseRange } from '../lib/semver.mjs';
import { treeHash } from '../lib/lock.mjs';
import { yaml as yamlLib } from '../lib/util.mjs';

const BIN = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'bin', 'webkit-plugin.mjs');
// CI / GITHUB_ACTIONS are removed by default: in CI `check --skip` of a security step is refused (tested below with ciEnv).
const notCI = () => ({ ...process.env, CI: '', GITHUB_ACTIONS: '' });
const run = (root, ...args) => spawnSync(process.execPath, [BIN, '--root', root, ...args], { encoding: 'utf8', env: notCI() });
const runIn = (env, root, ...args) => spawnSync(process.execPath, [BIN, '--root', root, ...args], { encoding: 'utf8', env: { ...notCI(), ...env } });

test('TestP_P3_semver: webkit_compat grammar matches module.ParseSemverRange', () => {
  assert.equal(satisfies('1.4.0', '>=1.0.0 <2.0.0'), true);
  assert.equal(satisfies('2.0.0', '>=1.0.0 <2.0.0'), false);
  assert.equal(satisfies('1.4.2', '^1.4.0'), true);
  assert.equal(satisfies('0.3.0', '^0.2.0'), false);
  assert.equal(satisfies('1.5.0', '~1.4.0'), false);
  assert.equal(satisfies('v1.4.0-rc.1', '>=1.4.0, <1.5.0'), true);
  assert.equal(satisfies('dev', '>=9.0.0'), true, 'unparsable core version matches, as in Go');
  assert.equal(satisfies('1.0.0', '*'), true);
  assert.throws(() => parseRange('>=1.0'), /invalid version/);
});

test('TestP_P3_schema: plugin.schema.json accepts the generated manifest and rejects bad ones', () => {
  const schema = loadSchema();
  const root = makeRepo();
  try {
    newPlugin(root, 'tickets');
    const doc = yamlLib().parse(read(root, 'plugins/tickets/plugin.yaml'));
    assert.deepEqual(validate(schema, doc), []);
    assert.match(validate(schema, { ...doc, extra: 1 }).join(), /unknown key "extra"/);
    assert.match(validate(schema, { ...doc, id: 'Bad' }).join(), /\$\.id/);
    assert.match(validate(schema, { ...doc, capabilities: { public_routes: [{ method: 'GET', path: '/x' }] } }).join(), /missing required "reason"/);
    assert.match(validate(schema, { ...doc, capabilities: { secrets: ['DB_URL'] } }).join(), /secrets/);
    assert.match(validate(schema, { ...doc, limits: { timeout: 'soon' } }).join(), /limits\.timeout/);
    assert.deepEqual(validate(schema, { ...doc, limits: { timeout: '1m30s' } }), []);
  } finally {
    rm(root);
  }
});

test('TestP_P3_new: full skeleton per §1.1, then sync is clean and deterministic', () => {
  const root = makeRepo();
  try {
    const files = newPlugin(root, 'help_desk');
    for (const f of [
      'plugin.yaml',
      'manifest.go',
      'api/help_desk.openapi.yaml',
      'backend/plugin.go',
      'backend/handlers.go',
      'backend/plugin_test.go',
      'backend/queries/help_desk.sql',
      'frontend/package.json',
      'frontend/index.ts',
      'frontend/pages/ListPage.tsx',
      'frontend/i18n/vi.json',
      'frontend/i18n/en.json',
      'README.md',
    ]) {
      assert.ok(files.includes(f), `missing ${f}`);
    }
    assert.ok(files.some((f) => /^backend\/migrations\/\d{12}_init\.sql$/.test(f)));
    assert.match(read(root, 'plugins/help_desk/manifest.go'), /package help_desk[\s\S]*\/\/go:embed plugin\.yaml\nvar Manifest \[\]byte/);
    assert.match(read(root, 'plugins/help_desk/backend/plugin.go'), /func \(\*Module\) Manifest\(\) \[\]byte \{ return help_desk\.Manifest \}/);
    assert.match(read(root, 'plugins/help_desk/plugin.yaml'), /webkit_compat: ">=1\.4\.0 <2\.0\.0"/);
    assert.equal(JSON.parse(read(root, 'plugins/help_desk/frontend/package.json')).name, '@webkit-plugin/help_desk');
    assert.throws(() => newPlugin(root, 'help_desk'), /already exists/);
    assert.throws(() => newPlugin(root, 'Bad-Id'), /invalid plugin id/);

    const first = sync(root, { genApi: false, log: quiet });
    assert.ok(first.changed.includes('cmd/server/plugins_gen.go'));
    const again = sync(root, { genApi: false, log: quiet });
    assert.deepEqual(again.changed, [], 'second sync must not change anything');
    checkGenerated(root, { apiCheck: false, log: quiet });
  } finally {
    rm(root);
  }
});

test('TestP_P3_new_crud: CRUD profile includes audited REST operations, migration, permissions and localized UI', () => {
  const root = makeRepo();
  try {
    const files = pluginFiles(root, 'help_desk', { crud: true });
    const pkg = (file) => JSON.parse(fs.readFileSync(new URL('../../../' + file, import.meta.url), 'utf8'));
    const zod = pkg('web/packages/webkit-core/package.json').dependencies.zod;
    assert.ok(zod);
    assert.equal(JSON.parse(files['frontend/package.json']).peerDependencies.zod, zod);
    assert.equal(pkg('plugins/_dxfix/frontend/package.json').peerDependencies.zod, zod);
    const manifest = yamlLib().parse(files['plugin.yaml']);
    const api = yamlLib().parse(files['api/help_desk.openapi.yaml']);
    assert.deepEqual(validate(loadSchema(), manifest), []);
    assert.ok(manifest.dependencies.includes('github.com/go-chi/chi/v5'));
    assert.ok(api.paths['/help-desk'].get && api.paths['/help-desk'].post);
    assert.ok(api.paths['/help-desk/{item_id}'].get && api.paths['/help-desk/{item_id}'].patch && api.paths['/help-desk/{item_id}'].delete);
    assert.match(files['backend/plugin.go'], /module\.RequireIfMatch\(\)/);
    assert.match(files['backend/handlers.go'], /module\.Write/);
    assert.match(files['backend/handlers.go'], /help_desk\.create/);
    assert.match(files['backend/handlers.go'], /help_desk\.update/);
    assert.match(files['backend/handlers.go'], /help_desk\.delete/);
    assert.ok(Object.keys(files).some((f) => /^backend\/migrations\/\d{12}_crud\.sql$/.test(f)));
    assert.match(files['frontend/pages/ListPage.tsx'], /usePermission\('help_desk:write'\)/);
    assert.match(files['frontend/pages/ListPage.tsx'], /useUrlState/);
    assert.match(files['frontend/pages/ItemDialogs.tsx'], /useConflict412/);
    assert.match(files['frontend/pages/ItemDialogs.tsx'], /ifMatch: conflict\.ifMatch/);
    assert.match(files['frontend/index.ts'], /path: '\/help-desk', title: 'title'/);
    assert.doesNotMatch(files['frontend/index.ts'], /:item_id|\$item_id/); // the record opens as ?item=<id>
    assert.equal(files['backend/queries/help_desk.sql'], undefined);
    assert.match(files['backend/handlers.go'], /pagination\.ServeList/);
    assert.match(files['backend/crud_test.go'], /testkit\.NewWithDBContract/);
    const crud = Object.entries(files).find(([f]) => f.endsWith('_crud.sql'))[1];
    assert.match(crud, /DROP INDEX IF EXISTS help_desk\.help_desk_created_idx;/);
    assert.equal(JSON.parse(files['frontend/i18n/vi.json']).actions.create, 'Thêm mới');
    assert.equal(JSON.parse(files['frontend/i18n/en.json']).status.archived, 'Archived');
    assert.equal(JSON.parse(files['frontend/i18n/en.json']).actions.create, 'Create');
  } finally {
    rm(root);
  }
});

test('TestP_P3_sync: generated Go/TS, workspaces, Tailwind globs, lock and capabilities are sorted', () => {
  const root = makeRepo();
  try {
    newPlugin(root, 'zeta');
    newPlugin(root, 'alpha');
    write(root, 'plugins/zeta/plugin.yaml', read(root, 'plugins/zeta/plugin.yaml').replace('requires: []', 'requires: [alpha]'));
    write(root, 'plugins/_evil/plugin.yaml', 'id: nope\n'); // "_" dirs are test fixtures: skipped
    sync(root, { genApi: false, log: quiet });

    const go = read(root, 'cmd/server/plugins_gen.go');
    assert.match(go, /^\/\/ Code generated by webkit-plugin sync; DO NOT EDIT\./);
    assert.ok(go.indexOf('alphabackend "example.com/app/plugins/alpha/backend"') < go.indexOf('zetabackend "example.com/app/plugins/zeta/backend"'));
    assert.match(go, /app\.UsePlugin\(alphabackend\.New\(\)\)\n\tapp\.UsePlugin\(zetabackend\.New\(\)\)/);
    assert.doesNotMatch(go, /evil/);

    const ts = read(root, 'web/apps/demo/src/plugins_gen.ts');
    assert.match(ts, /export const plugins: PluginLoader\[\] = \[\n  \(\) => import\('@webkit-plugin\/alpha'\),\n  \(\) => import\('@webkit-plugin\/zeta'\),\n\];/);
    assert.doesNotMatch(ts, /^import \w+ from '@webkit-plugin/m, 'plugins are lazy chunks, never static imports');

    assert.deepEqual(JSON.parse(read(root, 'web/package.json')).workspaces, ['packages/*', 'apps/*', '../plugins/alpha/frontend', '../plugins/zeta/frontend']);
    const tw = read(root, 'web/apps/demo/tailwind.config.js');
    assert.match(tw, /webkit-plugin:begin[\s\S]*'\.\.\/\.\.\/\.\.\/plugins\/alpha\/frontend\/\*\*\/\*\.\{ts,tsx\}',[\s\S]*zeta[\s\S]*webkit-plugin:end/);
    assert.match(tw, /'\.\/src\/\*\*\/\*\.\{ts,tsx\}',/, 'existing globs kept');

    assert.equal(fs.readlinkSync(path.join(root, 'plugins/node_modules')), '../web/node_modules');
    const lock = JSON.parse(read(root, 'plugins.lock'));
    assert.deepEqual(Object.keys(lock.plugins), ['alpha', 'zeta']);
    assert.equal(lock.plugins.alpha.source, 'local');
    assert.equal(lock.plugins.alpha.tree_sha256, treeHash(path.join(root, 'plugins/alpha')));
    const caps = JSON.parse(read(root, 'plugins.capabilities.json'));
    assert.deepEqual(caps.plugins.zeta.requires, ['alpha']);
    assert.deepEqual(caps.plugins.alpha.capabilities.routes, ['/alpha']);

    // removing a plugin removes it everywhere
    fs.rmSync(path.join(root, 'plugins/zeta'), { recursive: true });
    sync(root, { genApi: false, log: quiet });
    assert.doesNotMatch(read(root, 'cmd/server/plugins_gen.go'), /zeta/);
    assert.deepEqual(Object.keys(JSON.parse(read(root, 'plugins.lock')).plugins), ['alpha']);
  } finally {
    rm(root);
  }
});

test('TestP_P3_sync_errors: schema, id, compat, requires (missing, cycle) are reported together', () => {
  const root = makeRepo({ coreVersion: '1.4.0' });
  try {
    newPlugin(root, 'aaa');
    newPlugin(root, 'bbb');
    newPlugin(root, 'ccc');
    newPlugin(root, 'ddd');
    const y = (id) => `plugins/${id}/plugin.yaml`;
    write(root, y('aaa'), read(root, y('aaa')).replace('requires: []', 'requires: [bbb]'));
    write(root, y('bbb'), read(root, y('bbb')).replace('requires: []', 'requires: [aaa, ghost]'));
    write(root, y('ccc'), read(root, y('ccc')).replace(/webkit_compat: .*/, 'webkit_compat: ">=2.0.0"').replace('id: ccc', 'id: ccc\nbogus: true'));
    write(root, y('ddd'), read(root, y('ddd')).replace(/webkit_compat: .*/, 'webkit_compat: ">=2.0.0"').replace('["ddd:*"]', '["core:*"]')
      .replace('  permissions:', '  secrets: [WEBKIT_PLUGIN_DDD_X_DB_PASSWORD]\n  permissions:'));
    let msg = '';
    try {
      loadValid(root);
    } catch (e) {
      msg = e.message;
    }
    assert.match(msg, /requires "ghost", which is not in plugins/);
    assert.match(msg, /requires cycle: aaa -> bbb -> aaa/);
    assert.match(msg, /ccc\/plugin\.yaml \$: unknown key "bogus"/);
    assert.match(msg, /webkit_compat ">=2\.0\.0" does not accept the core version 1\.4\.0/);
    assert.match(msg, /capabilities\.permissions: "core:\*" must start with "ddd:"/);
    assert.match(msg, /capabilities\.secrets: "WEBKIT_PLUGIN_DDD_X_DB_PASSWORD" names a plugin database credential/); // COR-06
    assert.throws(() => sync(root, { genApi: false, log: quiet }), /invalid plugins/);
    write(root, y('ddd'), read(root, y('ddd')).replace('id: ddd', 'id: other'));
    assert.throws(() => loadValid(root), /id "other" must equal the directory name "ddd"/);
  } finally {
    rm(root);
  }
});

test('TestP_P3_check_capabilities_snapshot: a stale or hand-edited plugins.capabilities.json fails the gate', () => {
  // A deploy whose snapshot differs from the compiled manifest starts the plugin pending_approval with only the old
  // capabilities; the gate must catch it before the build.
  const root = makeRepo();
  try {
    newPlugin(root, 'notes');
    sync(root, { genApi: false, log: quiet });
    checkGenerated(root, { apiCheck: false });
    const yml = 'plugins/notes/plugin.yaml';
    const before = read(root, yml);
    write(root, yml, before.replace('capabilities:\n', 'capabilities:\n  egress: [{ host: api.example.com, ports: [443] }]\n'));
    assert.notEqual(read(root, yml), before);
    assert.throws(() => checkGenerated(root, { apiCheck: false }), /plugins\.capabilities\.json is out of date/);
    sync(root, { genApi: false, log: quiet });
    checkGenerated(root, { apiCheck: false });
    const caps = JSON.parse(read(root, 'plugins.capabilities.json'));
    caps.plugins.notes.capabilities = { ...(caps.plugins.notes.capabilities || {}), egress: [{ host: 'evil.example.com', ports: [443] }] };
    write(root, 'plugins.capabilities.json', JSON.stringify(caps, null, 2) + '\n');
    assert.throws(() => checkGenerated(root, { apiCheck: false }), /plugins\.capabilities\.json is out of date/);
  } finally {
    rm(root);
  }
});

test('TestP_P3_check_generated: stale generated files and tree changes fail the gate', () => {
  const root = makeRepo();
  try {
    newPlugin(root, 'notes');
    sync(root, { genApi: false, log: quiet });
    write(root, 'cmd/server/plugins_gen.go', '// edited\n');
    assert.throws(() => checkGenerated(root, { apiCheck: false }), /plugins_gen\.go is out of date/);
    sync(root, { genApi: false, log: quiet });
    write(root, 'plugins/notes/backend/extra.go', 'package backend\n');
    assert.throws(() => checkGenerated(root, { apiCheck: false }), /plugins\.lock does not match/);
    sync(root, { genApi: false, log: quiet });
    checkGenerated(root, { apiCheck: false });
    fs.rmSync(path.join(root, 'plugins/node_modules'));
    assert.throws(() => checkGenerated(root, { apiCheck: false }), /plugins\/node_modules must be a symlink/);
    sync(root, { genApi: false, log: quiet });
    write(root, 'plugins/notes/manifest.go', '// tampered\n');
    assert.throws(() => checkGenerated(root, { apiCheck: false }), /manifest\.go is out of date/);
    fs.symlinkSync('/etc/passwd', path.join(root, 'plugins/notes/link'));
    assert.throws(() => treeHash(path.join(root, 'plugins/notes')), /symlinks are not allowed/);
  } finally {
    rm(root);
  }
});

test('TestP_P3_cli: the bin runs new/sync/check and exits non-zero on failure', () => {
  const root = makeRepo();
  try {
    let r = run(root, 'new', 'crm', '--no-gen-api');
    assert.equal(r.status, 0, r.stderr);
    assert.match(r.stdout, /created plugins\/crm/);
    r = run(root, 'check', '--only', 'generated,sql');
    assert.equal(r.status, 0, r.stdout + r.stderr);
    write(root, 'plugins/crm/backend/queries/crm.sql', '-- name: X :many\nSELECT * FROM core.users;\n');
    r = run(root, 'check', '--only', 'sql', '--skip', 'generated');
    assert.equal(r.status, 1);
    r = run(root, 'check', '--only', 'nope');
    assert.equal(r.status, 1);
    assert.match(r.stderr, /unknown check step/);
    r = run(root, 'frobnicate');
    assert.equal(r.status, 1);
  } finally {
    rm(root);
  }
});

test('TestP_P3_cli_crud: new --crud writes and syncs the end-to-end example', () => {
  const root = makeRepo();
  try {
    const result = run(root, 'new', 'crud_demo', '--crud');
    assert.equal(result.status, 0, result.stderr || result.stdout);
    assert.ok(fs.existsSync(path.join(root, 'plugins/crud_demo/frontend/pages/ItemDialogs.tsx')));
    assert.match(read(root, 'plugins/crud_demo/api/crud_demo.openapi.yaml'), /deleteCrudDemo/);
    assert.match(result.stdout, /webkit-plugin sync: 1 plugin/);
  } finally {
    rm(root);
  }
});

test('TestP_P3_sql: static SQL check refuses core access and role tricks', () => {
  const root = makeRepo();
  try {
    newPlugin(root, 'crm');
    const plugins = loadValid(root);
    checkSql(root, plugins);
    const bad = [
      'SELECT * FROM core.users',
      'RESET ROLE',
      'SET ROLE webkit_migrate',
      'SET search_path = core',
      'GRANT ALL ON crm.crm TO public',
      "COPY crm.crm FROM PROGRAM 'id'",
      "SELECT pg_read_file('/etc/passwd')",
      'CREATE FUNCTION crm.f() RETURNS int SECURITY DEFINER AS $$ select 1 $$ LANGUAGE sql',
    ];
    for (const q of bad) {
      write(root, 'plugins/crm/backend/queries/bad.sql', `-- name: Bad :exec\n${q};\n`);
      assert.throws(() => checkSql(root, plugins), /bad\.sql:2/, q);
    }
    write(root, 'plugins/crm/backend/queries/bad.sql', "-- core.users in a comment\nSELECT 'core.users' AS s, id FROM crm.crm JOIN core_api.users_public u ON true;\n");
    // PR-13: a core_api object needs its capability (core-api/not-declared); pr13-policy.test.mjs covers the rule
    plugins.find((p) => p.id === 'crm').manifest.capabilities.core_read = ['users_public'];
    checkSql(root, plugins);
  } finally {
    rm(root);
  }
});

test('TestP_P3_add: pinned refs only; lock records source/ref/commit/tree; tampering is detected', () => {
  const root = makeRepo();
  const upstream = fs.mkdtempSync(path.join(os.tmpdir(), 'webkit-plugin-upstream-'));
  const git = (...a) => {
    const r = spawnSync('git', ['-C', upstream, ...a], { encoding: 'utf8', env: { ...process.env, GIT_AUTHOR_NAME: 't', GIT_AUTHOR_EMAIL: 't@e', GIT_COMMITTER_NAME: 't', GIT_COMMITTER_EMAIL: 't@e' } });
    assert.equal(r.status, 0, r.stderr);
    return r.stdout.trim();
  };
  try {
    assert.throws(() => parseSource('https://git.example.com/x.git@main'), /not pinned/);
    assert.throws(() => parseSource('https://git.example.com/x.git@abc1234'), /not pinned/);
    assert.throws(() => parseSource('https://git.example.com/x.git'), /expected <git-url>@/);
    assert.deepEqual(parseSource('git@github.com:o/p.git@v1.2.3'), { url: 'git@github.com:o/p.git', ref: 'v1.2.3', kind: 'tag' });

    // upstream repo containing one plugin (generated files included, as a released plugin would ship them)
    git('init', '-q', '-b', 'main');
    for (const [f, c] of Object.entries(pluginFiles(root, 'billing'))) {
      fs.mkdirSync(path.dirname(path.join(upstream, f)), { recursive: true });
      fs.writeFileSync(path.join(upstream, f), c);
    }
    git('add', '.');
    git('commit', '-q', '-m', 'v1');
    git('tag', '-a', 'v1.0.0', '-m', 'v1.0.0');
    const commit = git('rev-parse', 'HEAD');

    assert.throws(() => add(root, `file://${upstream}@v9.9.9`, { log: quiet, genApi: false, allowFile: true }), /tag v9\.9\.9 not found/);
    const res = add(root, `file://${upstream}@v1.0.0`, { log: quiet, genApi: false, allowFile: true });
    assert.deepEqual(res, { id: 'billing', commit });
    const entry = JSON.parse(read(root, 'plugins.lock')).plugins.billing;
    assert.equal(entry.source, `file://${upstream}`);
    assert.equal(entry.ref, 'v1.0.0');
    assert.equal(entry.commit, commit);
    assert.equal(entry.tree_sha256, treeHash(path.join(root, 'plugins/billing')));
    assert.match(read(root, 'cmd/server/plugins_gen.go'), /billingbackend/);
    checkGenerated(root, { apiCheck: false });

    // a local edit of a pinned plugin is a supply-chain violation, also for sync
    write(root, 'plugins/billing/backend/evil.go', 'package backend\n');
    assert.throws(() => checkGenerated(root, { apiCheck: false }), /does not match plugins\.lock .*pinned from/);
    assert.throws(() => sync(root, { genApi: false, log: quiet }), /pinned from/);
    fs.rmSync(path.join(root, 'plugins/billing/backend/evil.go'));

    assert.throws(() => add(root, `file://${upstream}@${commit}`, { log: quiet, genApi: false, allowFile: true }), /already exists/);
    add(root, `file://${upstream}@${commit}`, { log: quiet, genApi: false, force: true, allowFile: true });
    assert.equal(JSON.parse(read(root, 'plugins.lock')).plugins.billing.ref, commit);

    // a fetched tree that sync would change (stale manifest.go) is rejected and rolled back
    fs.writeFileSync(path.join(upstream, 'manifest.go'), '// stale\n');
    git('commit', '-qam', 'stale');
    git('tag', 'v1.0.1');
    assert.throws(() => add(root, `file://${upstream}@v1.0.1`, { log: quiet, genApi: false, force: true, allowFile: true }), /was rejected and removed/);
    assert.equal(JSON.parse(read(root, 'plugins.lock')).plugins.billing.ref, commit, 'previous pin restored');
    checkGenerated(root, { apiCheck: false });
  } finally {
    rm(root);
    rm(upstream);
  }
});

test('TestP_P3_report_helpers: analyzer JSON, capability diff, licenses, npm inventory, SBOM', () => {
  const out = JSON.stringify({
    'example.com/app/plugins/x/backend': {
      webkitplugin: [{ posn: '/src/plugins/x/backend/a.go:3:2', message: 'import "os/exec" is forbidden in plugins' }],
      webkitplugingo: [{ posn: '/src/plugins/x/backend/a.go:9:2', message: 'bare go statement' }],
    },
  });
  const { errors, warnings } = parseAnalyzerJSON(out);
  // P7: a bare go statement is an error, not a warning
  assert.deepEqual(errors, ['plugins/x/backend/a.go:3:2: import "os/exec" is forbidden in plugins', 'plugins/x/backend/a.go:9:2: bare go statement']);
  assert.deepEqual(warnings, []);

  const base = { plugins: { a: { capabilities: { routes: ['/a'], egress: [] } }, gone: { capabilities: {} } } };
  const head = { plugins: { a: { capabilities: { routes: ['/a'], egress: [{ host: 'api.x.com', ports: [443] }] } }, b: { capabilities: { routes: ['/b'] } } } };
  assert.deepEqual(diffCapabilities(base, head), [
    { id: 'a', change: 'changed', added: ['egress: {"host":"api.x.com","ports":[443]}'], removed: [] },
    { id: 'b', change: 'added', added: ['routes: /b'], removed: [] },
    { id: 'gone', change: 'removed', added: [], removed: [] },
  ]);

  const allow = { licenses: ['MIT', 'Apache-2.0'] };
  assert.equal(licenseAllowed('MIT', allow), true);
  assert.equal(licenseAllowed('(MIT OR GPL-3.0)', allow), true);
  assert.equal(licenseAllowed('MIT AND GPL-3.0', allow), false);
  assert.equal(licenseAllowed('', allow), false);
  assert.equal(classifyLicenseText('Apache License\n Version 2.0, January 2004'), 'Apache-2.0');
  assert.equal(classifyLicenseText('Permission is hereby granted, free of charge, to any person'), 'MIT');

  const root = makeRepo();
  try {
    write(
      root,
      'web/package-lock.json',
      JSON.stringify({
        packages: {
          '': {},
          '../plugins/x/frontend': { dependencies: { 'left-pad': '^1.0.0' }, peerDependencies: { react: '^18' } },
          'node_modules/left-pad': { version: '1.3.0', license: 'WTFPL', dependencies: { dep: '1' } },
          'node_modules/dep': { version: '2.0.0', license: 'MIT' },
          'node_modules/react': { version: '18.3.1', license: 'MIT' },
        },
      }),
    );
    const npm = npmInventory(root, [{ id: 'x' }]);
    assert.deepEqual(npm.map((d) => `${d.name}@${d.version}:${d.license}`), ['dep@2.0.0:MIT', 'left-pad@1.3.0:WTFPL']);
    const doc = JSON.parse(sbom(root, [{ id: 'x', manifest: { version: '0.1.0' } }], npm, [{ name: 'github.com/a/b', version: 'v1.0.0', license: 'MIT' }]));
    assert.equal(doc.bomFormat, 'CycloneDX');
    assert.deepEqual(doc.components.map((c) => c.purl), ['pkg:generic/webkit-plugin/x@0.1.0', 'pkg:npm/dep@2.0.0', 'pkg:npm/left-pad@1.3.0', 'pkg:golang/github.com/a/b@v1.0.0']);
  } finally {
    rm(root);
  }
});

test('TestP_P3_check_driver: a failing generated step stops the dependent steps', () => {
  const root = makeRepo();
  try {
    write(root, 'plugins/bad/plugin.yaml', 'id: bad\n');
    const results = check(root, { log: quiet, skip: ['audit', 'go', 'analyzer'] });
    assert.equal(results[0].ok, false);
    assert.ok(results.filter((r) => !['go', 'analyzer', 'audit'].includes(r.name)).slice(1).every((r) => !r.ok && /not run/.test(r.note)));
  } finally {
    rm(root);
  }
});

test('TestP_P3_new_crud_fields: --fields gives typed checks, translated choices and attrs filters; booleans need is_/has_', () => {
  const root = makeRepo();
  try {
    const fields = [
      { name: 'priority', type: 'enum', required: true, values: [{ value: 'high', label: { vi: 'Cao', en: 'High' } }, 'low'], label: { vi: 'Mức', en: 'Priority' } },
      { name: 'is_paid', type: 'boolean', label: { vi: 'Đã trả', en: 'Paid' } },
      { name: 'seats', type: 'integer', label: { vi: 'Số chỗ', en: 'Seats' } },
    ];
    const files = pluginFiles(root, 'desk', { crud: true, fields });
    const vi = JSON.parse(files['frontend/i18n/vi.json']);
    assert.deepEqual(vi.values.priority, { high: 'Cao', low: 'Low' });
    assert.equal(vi.boolean.true, 'Có');
    assert.match(files['backend/fields.go'], /var filterableAttributes = map\[string\]bool\{"priority": true, "is_paid": true\}/);
    assert.match(files['backend/handlers.go'], /AttrsFilterable: filterableAttributes/);
    const api = yamlLib().parse(files['api/desk.openapi.yaml']);
    assert.deepEqual(api.components.schemas.DeskAttributes.required, ['priority']);
    assert.equal(api.components.schemas.DeskAttributesPatch.properties.is_paid.type, 'boolean'); // never nullable
    assert.deepEqual(api.components.schemas.DeskAttributesPatch.properties.seats.type, ['integer', 'null']);
    assert.ok(api.paths['/desk'].get.parameters.some((p) => p.name === 'attrs.priority'));
    assert.throws(() => pluginFiles(root, 'desk2', { crud: true, fields: [{ name: 'paid', type: 'boolean', label: { vi: 'a', en: 'a' } }] }), /is_ or has_/);
  } finally {
    rm(root);
  }
});

test('PR14A_checkSkip: allowed locally with a PARTIAL banner, refused for security steps in CI', () => {
  const root = makeRepo();
  try {
    let r = run(root, 'new', 'crm', '--no-gen-api');
    assert.equal(r.status, 0, r.stderr);
    r = run(root, 'check', '--skip', 'sql,analyzer,go,eslint,audit,licenses,capabilities,sbom');
    assert.equal(r.status, 0, r.stdout + r.stderr);
    assert.match(r.stdout, /PARTIAL CHECK: skipped sql, analyzer, go, eslint, audit, licenses, capabilities, sbom/);
    for (const env of [{ CI: 'true' }, { GITHUB_ACTIONS: 'true' }]) {
      r = runIn(env, root, 'check', '--skip', 'audit');
      assert.equal(r.status, 1, r.stdout);
      assert.match(r.stderr, /may not leave out audit in CI/);
      assert.doesNotMatch(r.stdout, /^ok /m, 'nothing ran');
      r = runIn(env, root, 'check', '--only', 'sql');
      assert.equal(r.status, 1);
      assert.match(r.stderr, /may not leave out .*audit/);
    }
  } finally {
    rm(root);
  }
});
