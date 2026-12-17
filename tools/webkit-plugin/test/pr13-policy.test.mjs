// PR-13 (plan v2 §6.1, Agent 10): SQL lint policy. Every loosened rule has a "blocked before / allowed after" case
// and the dangerous neighbour that must stay blocked; the core_api names come from contracts/core-api/catalog.yaml.
import test from 'node:test';
import assert from 'node:assert/strict';
import { makeRepo, write, rm } from './helpers.mjs';
import { newPlugin } from '../lib/new.mjs';
import { loadValid } from '../lib/manifest.mjs';
import { scanSql, lintSql, checkSql, coreApiCatalog, grantsCoreApi, sqlFileKind, sqlQueryDirs, parseAnalyzerJSON, SQL_POLICY } from '../lib/check.mjs';

const catalog = coreApiCatalog(null);
const errs = (r) => r.errors.map((e) => e.rule);
const log = () => {
  const out = { warn: [], log: [] };
  return { out, warn: (m) => out.warn.push(m), log: (m) => out.log.push(m) };
};

// The rule as it was before PR-13 (check.mjs SQL_RULES): any identifier starting with lo_.
const OLD_LO_RULE = /\b(dblink\w*|lo_\w+|pg_read_file|pg_read_binary_file|pg_ls_dir|pg_stat_file|pg_execute_server_program|pg_terminate_backend|pg_cancel_backend|pg_advisory\w*|pg_try_advisory\w*|pg_notify)\b/gi;

test('TestPR13_loColumn: a column named lo_* was refused, is allowed; large-object function calls stay refused', () => {
  const ok = ['SELECT lo_limit, hi_limit FROM crm.ranges;', 'CREATE TABLE crm.prices (id uuid PRIMARY KEY, lo_price numeric, "lo_bound" int);', 'UPDATE crm.ranges SET lo_limit = 1 WHERE id = $1;'];
  for (const sql of ok) {
    assert.ok([...sql.matchAll(OLD_LO_RULE)].length > 0, `before: ${sql}`);
    assert.deepEqual(scanSql(sql), [], `after: ${sql}`);
  }
  const bad = [
    "SELECT lo_import('/etc/passwd');",
    "SELECT \"lo_export\"(1, '/tmp/x');",
    "SELECT pg_catalog.lo_import /* c */ ('/etc/passwd');",
    "SELECT lo_from_bytea(0, 'x');",
    "SELECT lo_get(16385);",
    "CREATE FUNCTION crm.f() RETURNS oid LANGUAGE sql AS 'SELECT lo_creat(-1)';",
    "SELECT LO_UNLINK\n(1);",
  ];
  for (const sql of bad) assert.match(scanSql(sql).map((f) => f.why).join(), /server-side file/, sql);
  // the other functions of the old rule are still refused as bare names
  assert.equal(scanSql('SELECT pg_read_file FROM crm.x;').length, 1);
});

test('TestPR13_preludeCoreApi: a sqlc prelude may declare schema core_api; migrations and other schemas may not', () => {
  const prelude = 'CREATE SCHEMA crm;\nCREATE SCHEMA core_api;\nCREATE VIEW core_api.users_public AS SELECT NULL::uuid AS id, NULL::text AS name, NULL::text AS status;\n';
  // before: the prelude went through scanSql with ownSchema only
  assert.equal(scanSql(prelude, { ownSchema: 'crm' }).length, 1);
  assert.deepEqual(lintSql(prelude, { kind: 'prelude', ownSchema: 'crm', catalog }).errors, []);
  // neighbours
  assert.deepEqual(errs(lintSql(prelude, { kind: 'migration', catalog })).sort(), ['core-api/in-migration', 'sql/forbidden', 'sql/forbidden']);
  assert.deepEqual(errs(lintSql('CREATE SCHEMA core;', { kind: 'prelude', ownSchema: 'crm', catalog })), ['sql/forbidden']);
  assert.deepEqual(errs(lintSql('CREATE SCHEMA core_api;\nGRANT USAGE ON SCHEMA core_api TO public;', { kind: 'prelude', ownSchema: 'crm', catalog })), ['sql/forbidden']);
  assert.deepEqual(errs(lintSql('CREATE VIEW core_api.x AS SELECT * FROM core.users;', { kind: 'prelude', ownSchema: 'crm', catalog })), ['sql/forbidden']);
  assert.equal(scanSql('CREATE SCHEMA core_api;', { sqlcPrelude: false }).length, 1);
});

test('TestPR13_coreApiCatalogSql: SQL on every catalog view and function passes when declared, fails when not', () => {
  assert.ok(catalog && catalog.size >= 24, 'catalog loaded');
  const ids = [...catalog.values()];
  assert.ok(ids.some((o) => o.kind === 'view') && ids.some((o) => o.kind === 'function'));
  for (const o of ids) {
    const sql = o.kind === 'view' ? `-- name: R :many\nSELECT v.* FROM core_api.${o.id} v JOIN crm.crm c ON true LIMIT $1;\n` : `-- name: F :many\nSELECT * FROM core_api.${o.id}($1, $2);\n`;
    const [key, sub] = o.capability.split(':');
    const caps = sub ? { [key]: [sub] } : { [key]: key === 'notify' ? true : ['crm.x'] };
    assert.ok(grantsCoreApi(caps, o), o.id);
    const r = lintSql(sql, { kind: 'query', capabilities: caps, catalog });
    assert.deepEqual(r.errors, [], `${o.id} declared`);
    assert.deepEqual(r.warnings, [], `${o.id}: no hint on a plain read`);
    assert.deepEqual(errs(lintSql(sql, { kind: 'query', capabilities: {}, catalog })), ['core-api/not-declared'], `${o.id} undeclared`);
    // quoted and spaced spellings are the same object
    assert.deepEqual(errs(lintSql(`SELECT * FROM "core_api" . "${o.id}";`, { kind: 'query', capabilities: {}, catalog })), ['core-api/not-declared']);
  }
  // an e-mail only through users_contact: users_public does not give users_contact
  assert.deepEqual(errs(lintSql('SELECT email FROM core_api.users_contact;', { kind: 'query', capabilities: { core_read: ['users_public'] }, catalog })), ['core-api/not-declared']);
  assert.deepEqual(errs(lintSql('SELECT * FROM core_api.users_secret;', { kind: 'query', capabilities: { core_read: ['users_public'] }, catalog })), ['core-api/unknown-object']);
  // notify: false / empty arrays give nothing
  assert.equal(grantsCoreApi({ notify: false }, catalog.get('notify_send')), false);
  assert.equal(grantsCoreApi({ jobs: [] }, catalog.get('enqueue_job')), false);
  // G10: a migration never reads core_api (server migrate refuses it), comments and strings do not count
  assert.deepEqual(errs(lintSql('CREATE VIEW crm.v AS SELECT id FROM core_api.users_public;', { kind: 'migration', capabilities: { core_read: ['users_public'] }, catalog })), ['core-api/in-migration']);
  assert.deepEqual(lintSql("-- core_api.users_public\nSELECT 'core_api.users_public' AS s FROM crm.crm;", { kind: 'migration', catalog }).errors, []);
});

test('TestPR13_fileKinds: queries are backend/queries and the sqlc.yaml queries paths; everything else is a migration', () => {
  assert.equal(sqlFileKind('backend/sqlc/prelude.sql'), 'prelude');
  assert.equal(sqlFileKind('backend/queries/a.sql'), 'query');
  assert.equal(sqlFileKind('backend/migrations/1_a.sql'), 'migration');
  assert.equal(sqlFileKind('backend/db/v2/00009_x.SQL'), 'migration');
  const root = makeRepo();
  try {
    newPlugin(root, 'crm');
    write(root, 'plugins/crm/backend/sqlc.yaml', 'version: "2"\nsql:\n  - engine: postgresql\n    schema: [migrations]\n    queries: [sql/read, ../../../etc, migrations]\n');
    const dirs = sqlQueryDirs(`${root}/plugins/crm`);
    assert.deepEqual(dirs, ['backend/queries/', 'backend/sql/read/']);
    assert.equal(sqlFileKind('backend/sql/read/users.sql', dirs), 'query');
  } finally {
    rm(root);
  }
});

test('TestPR13_hints: users name scans and large OFFSET are warnings, never errors', () => {
  const caps = { core_read: ['users_public', 'users_directory', 'users_contact'] };
  const hint = (sql) => lintSql(sql, { kind: 'query', capabilities: caps, catalog });
  for (const sql of [
    'SELECT id, name FROM core_api.users_public WHERE name ILIKE $1 LIMIT 20;',
    'SELECT u.id FROM core_api.users_directory AS u WHERE lower(u.name) LIKE $1;',
    'SELECT id FROM core_api.users_public u ORDER BY u.name, id LIMIT 50;',
    'SELECT id FROM core_api.users_public ORDER BY lower(name) LIMIT 50;',
    'SELECT r.id FROM crm.r r JOIN core_api.users_public u ON u.id = r.owner WHERE u.name ~* $1;',
  ]) {
    const r = hint(sql);
    assert.deepEqual(r.errors, [], sql);
    assert.deepEqual(r.warnings.map((w) => w.rule), ['perf/users-name-scan'], sql);
    assert.match(r.warnings[0].why, /users_search|users_page/);
  }
  for (const sql of [
    'SELECT * FROM core_api.users_search($1, NULL, NULL, 20);',
    'SELECT * FROM core_api.users_page($1, $2, 50);',
    'SELECT id, name FROM core_api.users_public WHERE id = ANY($1::uuid[]);',
    'SELECT r.name FROM crm.r r JOIN core_api.users_public u ON u.id = r.owner WHERE r.name ILIKE $1 ORDER BY r.name;',
    'SELECT id FROM crm.r WHERE name ILIKE $1 ORDER BY name;', // the plugin's own table
    'SELECT email FROM core_api.users_contact WHERE id = $1;',
    'SELECT id FROM crm.r ORDER BY id LIMIT 20 OFFSET 40;',
  ]) assert.deepEqual(hint(sql).warnings, [], sql);
  for (const sql of ['SELECT id FROM crm.r ORDER BY id LIMIT $1 OFFSET $2;', 'SELECT id FROM crm.r OFFSET 5000;', 'SELECT id FROM crm.r OFFSET sqlc.arg(skip);']) {
    assert.deepEqual(hint(sql).warnings.map((w) => w.rule), ['perf/offset-pagination'], sql);
  }
  // hints only for queries (a migration has no reads to tune), and never for the prelude
  assert.deepEqual(lintSql('SELECT id FROM crm.r OFFSET $1;', { kind: 'migration', catalog }).warnings, []);
  for (const [rule, sev] of Object.entries(SQL_POLICY)) if (rule.startsWith('perf/')) assert.equal(sev, 'warning', rule);
});

test('TestPR13_suppression: per rule, per line, with a reason, reported; error rules cannot be suppressed', () => {
  const caps = { core_read: ['users_public'] };
  const run = (sql) => lintSql(sql, { kind: 'query', capabilities: caps, catalog });
  let r = run('-- webkit:allow perf/offset-pagination admin export, at most 3 pages\nSELECT id FROM crm.r ORDER BY id OFFSET $1;');
  assert.deepEqual(r.warnings, []);
  assert.deepEqual(r.suppressed.map((s) => [s.line, s.rule, s.reason]), [[2, 'perf/offset-pagination', 'admin export, at most 3 pages']]);
  r = run('SELECT id FROM crm.r ORDER BY id OFFSET $1; -- webkit:allow perf/offset-pagination same line');
  assert.equal(r.suppressed.length, 1);
  // only the named rule and only the next line
  r = run('-- webkit:allow perf/offset-pagination bounded\nSELECT id FROM core_api.users_public WHERE name ILIKE $1 OFFSET $2;');
  assert.deepEqual(r.warnings.map((w) => w.rule), ['perf/users-name-scan']);
  r = run('-- webkit:allow perf/offset-pagination bounded\n\nSELECT id FROM crm.r OFFSET $1;');
  assert.deepEqual(r.warnings.map((w) => w.rule).sort(), ['perf/offset-pagination', 'policy/unused-suppression']);
  // no reason: an error, and the warning stays
  r = run('-- webkit:allow perf/offset-pagination\nSELECT id FROM crm.r OFFSET $1;');
  assert.deepEqual(errs(r), ['policy/suppression']);
  assert.deepEqual(r.warnings.map((w) => w.rule), ['perf/offset-pagination']);
  // data-protection rules: the allow is an error and the finding stays
  for (const [rule, sql] of [
    ['sql/forbidden', 'SELECT * FROM core.users;'],
    ['core-api/not-declared', 'SELECT * FROM core_api.users_contact;'],
    ['core-api/unknown-object', 'SELECT * FROM core_api.nope;'],
  ]) {
    r = run(`-- webkit:allow ${rule} reviewed by security\n${sql}`);
    assert.deepEqual(errs(r).sort(), [rule, 'policy/suppression'].sort(), rule);
  }
  assert.deepEqual(errs(run('-- webkit:allow all everything\nSELECT 1;')), ['policy/suppression']);
  assert.deepEqual(errs(run('-- webkit:allow * everything\nSELECT 1;')), ['policy/suppression']);
});

test('TestPR13_checkSql: errors fail the step, warnings and suppressions are printed and counted in the note', () => {
  const root = makeRepo();
  try {
    newPlugin(root, 'crm');
    const plugins = loadValid(root);
    const p = plugins.find((x) => x.id === 'crm');
    p.manifest.capabilities.core_read = ['users_public'];
    write(root, 'plugins/crm/backend/sqlc/prelude.sql', 'CREATE SCHEMA crm;\nCREATE SCHEMA core_api;\nCREATE VIEW core_api.users_public AS SELECT NULL::uuid AS id, NULL::text AS name, NULL::text AS status;\n');
    write(root, 'plugins/crm/backend/queries/users.sql', '-- name: Find :many\nSELECT id FROM core_api.users_public WHERE name ILIKE $1;\n-- name: Pg :many\n-- webkit:allow perf/offset-pagination admin-only export\nSELECT id FROM crm.crm ORDER BY id OFFSET $1;\n');
    const l = log();
    assert.equal(checkSql(root, plugins, { log: l }), '1 warning(s), 1 suppressed');
    assert.match(l.out.warn.join('\n'), /warning: plugins\/crm\/backend\/queries\/users\.sql:2: .*\[perf\/users-name-scan\]/);
    assert.match(l.out.warn.join('\n'), /suppressed: plugins\/crm\/backend\/queries\/users\.sql:5: \[perf\/offset-pagination\] admin-only export/);
    // undeclared view: error
    p.manifest.capabilities.core_read = [];
    assert.throws(() => checkSql(root, plugins, { log: log() }), /users\.sql:2: core_api\.users_public needs capability core_read: \[users_public\].*\[core-api\/not-declared\]/);
    // a migration reading core_api: error (G10: server migrate refuses it)
    p.manifest.capabilities.core_read = ['users_public'];
    write(root, 'plugins/crm/backend/migrations/9_v.sql', '-- +goose Up\nCREATE VIEW crm.v AS SELECT id FROM core_api.users_public;\n');
    assert.throws(() => checkSql(root, plugins, { log: log() }), /9_v\.sql:2: core_api\.users_public in a migration.*\[core-api\/in-migration\]/);
    // a trusted plugin: the same finding only warns (R1)
    p.manifest.isolation = 'trusted';
    const t = log();
    checkSql(root, plugins, { log: t });
    assert.match(t.out.warn.join('\n'), /warning: .*9_v\.sql:2: .*\[core-api\/in-migration\]/);
  } finally {
    rm(root);
  }
});

test('TestPR13_analyzerSuppressed: suppressed analyzer hints are listed apart, never as errors', () => {
  const out = JSON.stringify({
    'example.com/app/plugins/a/backend': {
      webkitplugin: [
        { posn: '/src/plugins/a/backend/a.go:3:1', category: 'warning', message: '[warning] module.DirectoryUsers.Get inside a loop [perf/n-plus-one]' },
        { posn: '/src/plugins/a/backend/a.go:9:1', category: 'suppressed', message: '[suppressed] module.UserReader.Get inside a loop [perf/n-plus-one]: bounded' },
        { posn: '/src/plugins/a/backend/a.go:12:1', category: 'error', message: 'webkit:allow webkitplugin cannot be used' },
      ],
    },
  });
  const r = parseAnalyzerJSON(out);
  assert.equal(r.errors.length, 1);
  assert.equal(r.warnings.length, 1);
  assert.deepEqual(r.suppressed, ['plugins/a/backend/a.go:9:1: [suppressed] module.UserReader.Get inside a loop [perf/n-plus-one]: bounded']);
});
