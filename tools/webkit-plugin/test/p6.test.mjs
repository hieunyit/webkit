// P6 (EXTERNAL-6 P1 item 6): add.mjs source/path hardening, multi-line SQL check, frontend slots vs capabilities.slots.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { makeRepo, read, write, rm, quiet } from './helpers.mjs';
import { newPlugin } from '../lib/new.mjs';
import { sync } from '../lib/sync.mjs';
import { parseSource, checkSourceURL, resolveSubdir } from '../lib/add.mjs';
import { checkGenerated, checkSql, scanSql } from '../lib/check.mjs';
import { frontendSlots } from '../lib/frontend.mjs';
import { loadValid } from '../lib/manifest.mjs';

test('TestP_6_add_url_allowlist: only https://, ssh:// and git@ sources', () => {
  for (const ok of ['https://git.example.com/o/p.git', 'https://x-access-token:t@github.com/o/p.git', 'ssh://git@git.example.com:2222/o/p.git', 'git@github.com:o/p.git']) {
    assert.doesNotThrow(() => checkSourceURL(ok), ok);
  }
  for (const bad of ['file:///tmp/repo', 'file://host/x', 'ext::sh -c id', 'git://git.example.com/p.git', 'http://git.example.com/p.git', '/tmp/repo', '../repo', 'git@github.com:-oProxyCommand=id', 'ssh://-oProxyCommand=id/x', 'fd::17']) {
    assert.throws(() => checkSourceURL(bad), /not allowed/, bad);
  }
  assert.throws(() => parseSource('file:///tmp/repo@v1.0.0'), /not allowed/);
  assert.equal(parseSource('file:///tmp/repo@v1.0.0', { allowFile: true }).url, 'file:///tmp/repo', 'tests only');
});

test('TestP_6_add_path_containment: --path cannot leave the checkout, also through symlinks or a sibling prefix', () => {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), 'p6-add-'));
  const tmp = path.join(base, 'repo');
  try {
    fs.mkdirSync(path.join(tmp, 'plugins', 'crm'), { recursive: true });
    fs.mkdirSync(path.join(base, 'repo-evil'), { recursive: true });
    fs.mkdirSync(path.join(base, 'outside'), { recursive: true });
    fs.symlinkSync(path.join(base, 'outside'), path.join(tmp, 'link'));
    fs.symlinkSync(path.join(tmp, 'plugins'), path.join(tmp, 'inner-link'));
    assert.equal(resolveSubdir(tmp, ''), fs.realpathSync(tmp));
    assert.equal(resolveSubdir(tmp, 'plugins/crm'), fs.realpathSync(path.join(tmp, 'plugins', 'crm')));
    assert.throws(() => resolveSubdir(tmp, '../repo-evil'), /escapes/);
    assert.throws(() => resolveSubdir(tmp, 'plugins/../../outside'), /escapes/);
    assert.throws(() => resolveSubdir(tmp, path.join(base, 'outside')), /escapes/);
    assert.throws(() => resolveSubdir(tmp, 'link'), /escapes the repository \(symlink\)/);
    assert.throws(() => resolveSubdir(tmp, 'inner-link/crm'), /symlinks are not allowed/);
    assert.throws(() => resolveSubdir(tmp, 'nope'), /does not exist/);
  } finally {
    rm(base);
  }
});

test('TestP_6_sql_multiline: statements split over lines are caught, with the line where they start', () => {
  const cases = [
    ['SELECT *\nFROM core\n  .users;', 2],
    ['SELECT * FROM "core"."users";', 1],
    ['SET\n  ROLE webkit_migrate;', 1],
    ['RESET\nROLE;', 1],
    ['SET SESSION\nAUTHORIZATION x;', 1],
    ['CREATE FUNCTION crm.f() RETURNS int\nLANGUAGE sql\nSECURITY\nDEFINER AS $$ select 1 $$;', 3],
    ["COPY crm.crm\nFROM\nPROGRAM 'id';", 1],
    ["SELECT set_config('role', 'x', false);", 1],
    ['/* multi\nline */ GRANT\nALL ON crm.crm TO public;', 2],
    ['CREATE\nEXTENSION dblink;', 1],
    ["SELECT 'a\nb', 1;\nALTER\nDEFAULT PRIVILEGES GRANT SELECT ON TABLES TO x;", 3],
  ];
  for (const [sql, line] of cases) {
    const got = scanSql(sql);
    assert.ok(got.length > 0, sql);
    assert.equal(got[0].line, line, sql);
  }
  assert.deepEqual(scanSql("-- core.users\nSELECT 'core.users\n SET ROLE' AS s FROM crm.crm JOIN core_api.users_public u ON true;"), []);
  assert.deepEqual(scanSql('CREATE SCHEMA IF NOT EXISTS\n  crm;', { ownSchema: 'crm' }), []);
  assert.equal(scanSql('CREATE SCHEMA other;', { ownSchema: 'crm' }).length, 1);
  // R2: the exported-views schema <id>_api, in the sqlc prelude only; migrations (no ownSchema) still may not create it
  assert.deepEqual(scanSql('CREATE SCHEMA crm_api;', { ownSchema: 'crm' }), []);
  assert.equal(scanSql('CREATE SCHEMA other_api;', { ownSchema: 'crm' }).length, 1);
  assert.equal(scanSql('CREATE SCHEMA core_api;', { ownSchema: 'crm' }).length, 1);
  assert.equal(scanSql('CREATE SCHEMA crm_api;').length, 1);

  const root = makeRepo();
  try {
    newPlugin(root, 'crm');
    const plugins = loadValid(root);
    write(root, 'plugins/crm/backend/queries/bad.sql', '-- name: Bad :many\nSELECT *\nFROM core\n.users;\n');
    assert.throws(() => checkSql(root, plugins), /bad\.sql:3: references schema core/);
  } finally {
    rm(root);
  }
});

test('TestP_6_slots: frontend slots are extracted, emitted for the startup check and compared with capabilities.slots', () => {
  const root = makeRepo();
  try {
    newPlugin(root, 'crm');
    const entry = 'plugins/crm/frontend/index.ts';
    const src = read(root, entry);
    const withSlots = src.replace(
      /defineModule\(\{/,
      "defineModule({\n  // slots: { 'user.detail.tabs': [] } in a comment does not count\n  slots: {\n    'home.widgets': [{ id: 'w', component: () => import('./slots/W') }],\n    \"list.bulkActions\": [],\n  },\n  contextSwitcher: () => import('./slots/S'),\n  search: { renderResult: () => null },",
    );
    write(root, entry, withSlots);
    const p = loadValid(root).find((x) => x.id === 'crm');
    assert.deepEqual(frontendSlots(p.dir, p.manifest), { slots: ['context.switcher', 'home.widgets', 'list.bulkActions', 'search.result'], problems: [] });

    sync(root, { genApi: false, log: quiet });
    assert.match(read(root, 'cmd/server/plugins_gen.go'), /app\.PluginFrontendSlots\("crm", "context\.switcher", "home\.widgets", "list\.bulkActions", "search\.result"\)/);
    assert.throws(() => checkGenerated(root, { apiCheck: false }), /frontend contributes slot "home\.widgets" which is not in capabilities\.slots/);

    const manifest = read(root, 'plugins/crm/plugin.yaml');
    write(root, 'plugins/crm/plugin.yaml', manifest.replace(/capabilities:\n/, 'capabilities:\n  slots: [context.switcher, home.widgets, list.bulkActions, search.result]\n'));
    sync(root, { genApi: false, log: quiet });
    checkGenerated(root, { apiCheck: false });

    write(root, entry, src.replace(/defineModule\(\{/, 'defineModule({\n  slots: { ...extra },'));
    sync(root, { genApi: false, log: quiet });
    assert.throws(() => checkGenerated(root, { apiCheck: false }), /spread or computed key/);
  } finally {
    rm(root);
  }
});

test('TestP_6_codeowners: plugins.lock and plugins.capabilities.json need a code owner review', () => {
  const repo = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..', '..', '..');
  const owners = fs.readFileSync(path.join(repo, '.github', 'CODEOWNERS'), 'utf8');
  for (const f of ['/plugins.lock', '/plugins.capabilities.json', '/tools/webkit-plugin/']) {
    assert.match(owners, new RegExp(`^${f.replace(/[.*/]/g, '\\$&')}\\s+@\\S+`, 'm'), f);
  }
});
