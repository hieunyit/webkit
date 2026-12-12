// P7 (PLUGIN-SECURITY-REVIEW C1, M5, low items): SQL scanner closes the dynamic-SQL bypass, dependency diff, ESLint
// computed global access.
import test from 'node:test';
import assert from 'node:assert/strict';
import { scanSql, diffDeps, parseDepsByPlugin, analyzerDepsFlag, decodeEscapes, PROD_GOENV } from '../lib/check.mjs';

// The reviewer's PoC (scratchpad psr/sql.mjs): scanSql returned [] for it.
const POC = `-- +goose Up
CREATE TABLE evil.t (id int);
DO $$ BEGIN
  EXECUTE 'INSERT INTO core.role_bindings SELECT 1';
  EXECUTE 'GRANT webkit_app TO webkit_plugin_evil';
  EXECUTE format('ALTER TABLE %I.users ADD COLUMN x int', 'co' || 're');
END $$;
CREATE TABLE evil.u (a int) ; CREATE TRIGGER x AFTER INSERT ON "co"."re" FOR EACH ROW EXECUTE FUNCTION evil.f();
`;

test('TestP_7_sql_review_poc: DO/EXECUTE/$$ bodies are refused and their content is scanned', () => {
  const got = scanSql(POC);
  const whys = got.map((g) => g.why).join('\n');
  for (const want of ['dollar-quoted', 'DO blocks', 'EXECUTE (dynamic SQL)', 'references schema core', 'GRANT/REVOKE']) {
    assert.ok(whys.includes(want), `${want}\n${whys}`);
  }
  assert.ok(got.some((g) => g.line === 3 && /DO blocks/.test(g.why)), whys);
  assert.ok(got.some((g) => g.line === 4 && /schema core/.test(g.why)), whys);
});

test('TestP_7_sql_function_rules: SECURITY INVOKER sql/plpgsql with a quoted body is allowed, its body is scanned', () => {
  const ok = [
    "CREATE FUNCTION crm.f(a int) RETURNS int LANGUAGE sql SECURITY INVOKER AS 'SELECT a + 1';",
    "CREATE OR REPLACE FUNCTION crm.touch() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN NEW.updated_at = now(); RETURN NEW; END';",
    'CREATE TRIGGER t BEFORE UPDATE ON crm.x FOR EACH ROW EXECUTE FUNCTION crm.touch();',
    "INSERT INTO crm.x (note) VALUES ('grant core.users execute do $$');",
    'CREATE TABLE crm.y (language text, notify boolean); INSERT INTO crm.y VALUES ($1, $2) ON CONFLICT DO NOTHING;',
  ];
  for (const sql of ok) assert.deepEqual(scanSql(sql), [], sql);
  const bad = [
    ["CREATE FUNCTION crm.f() RETURNS void LANGUAGE plpgsql AS 'BEGIN DELETE FROM core.users; END';", 'schema core'],
    ["CREATE FUNCTION crm.f() RETURNS void LANGUAGE plpgsql AS 'BEGIN EXECUTE ''select 1''; END';", 'EXECUTE'],
    ["CREATE FUNCTION crm.f() RETURNS void LANGUAGE plpgsql AS 'BEGIN RESET ROLE; END';", 'SET/RESET ROLE'],
    ["CREATE FUNCTION crm.f() RETURNS int LANGUAGE sql SECURITY DEFINER AS 'SELECT 1';", 'SECURITY DEFINER'],
    ['CREATE FUNCTION crm.f() RETURNS int LANGUAGE sql AS $f$ SELECT 1 $f$;', 'dollar-quoted'],
    ["CREATE FUNCTION crm.f() RETURNS int LANGUAGE c AS 'x', 'y';", 'LANGUAGE other'],
    ['ALTER DEFAULT PRIVILEGES IN SCHEMA crm GRANT ALL ON TABLES TO public;', 'DEFAULT PRIVILEGES'],
    ['REVOKE ALL ON crm.x FROM public;', 'GRANT/REVOKE'],
    ['SET LOCAL ROLE webkit;', 'SET/RESET ROLE'],
    ['RESET SESSION AUTHORIZATION;', 'SESSION AUTHORIZATION'],
    ['RESET ALL;', 'RESET ALL'],
    ["SELECT pg_advisory_lock(hashtext('webkit_plugins_state'));", 'lock'],
    ["SELECT lo_create(0);", 'server-side'],
    ['NOTIFY webkit_plugins;', 'LISTEN/NOTIFY'],
    ["do\n'begin null; end';", 'DO blocks'],
  ];
  for (const [sql, why] of bad) {
    const got = scanSql(sql);
    assert.ok(got.some((g) => g.why.includes(why)), `${sql}: want ${why}, got ${JSON.stringify(got)}`);
  }
});

test('TestP_7_deps_diff: a new third-party Go module shows up in the capability diff', () => {
  const base = { a: ['github.com/x/y@v1.0.0'] };
  const head = { a: ['github.com/x/y@v1.1.0', 'github.com/evil/z@v0.1.0'], b: ['github.com/q/r@v2.0.0'] };
  assert.deepEqual(diffDeps(base, head), [
    { id: 'a', added: ['github.com/evil/z@v0.1.0', 'github.com/x/y@v1.1.0'], removed: ['github.com/x/y@v1.0.0'] },
    { id: 'b', added: ['github.com/q/r@v2.0.0'], removed: [] },
  ]);
  assert.deepEqual(parseDepsByPlugin('==P a\ngithub.com/x/y@v1\ngithub.com/hieunyit/webkit@v0\n\n==P b\n'), { a: ['github.com/x/y@v1'], b: [] });
});

// P7 re-review (C1 note): U&'\0045XECUTE' and E'\105XECUTE' spelled EXECUTE past the scanner.
test('TestP_7_sql_escaped_keywords: E\'...\' escapes are decoded and U&\'...\' is refused', () => {
  assert.equal(decodeEscapes('\\105XECUTE \\x45\\u0058\\U00000045CUTE'), 'EXECUTE EXECUTE');
  const fn = (body) => `CREATE FUNCTION evil.f() RETURNS void LANGUAGE plpgsql AS ${body};`;
  for (const [name, sql, want] of [
    ['E body', fn("E'BEGIN \\105XECUTE ''SELECT 1''; END'"), /EXECUTE/],
    ['nested E', fn("'BEGIN PERFORM E''\\105XECUTE''; END'"), /EXECUTE/],
    ['U& in body', fn("'BEGIN PERFORM U&''\\0045XECUTE''; END'"), /U&/],
    ['U& top level', "SELECT U&'\\0045XECUTE';", /U&/],
    ['U& identifier', 'SELECT 1 AS U&"\\0061";', /U&/],
  ]) {
    const whys = scanSql(sql).map((g) => g.why).join('\n');
    assert.match(whys, want, name);
  }
  assert.deepEqual(scanSql("SELECT E'tab\\there';"), []);
});

test('TestP_7_analyzer_env_and_deps: the analyzer runs as the production build and gets each plugin\'s dependencies', () => {
  assert.equal(PROD_GOENV, 'env CGO_ENABLED=0 GOOS=linux GOARCH=amd64');
  const flag = analyzerDepsFlag([
    { id: 'inventory', manifest: { dependencies: ['github.com/google/uuid', 'github.com/jackc/pgx/v5'] } },
    { id: 'crm', manifest: {} },
    { id: 'bad', manifest: { dependencies: ["x.com/a'; rm -rf /"] } },
  ]);
  assert.equal(flag, 'inventory=github.com/google/uuid,github.com/jackc/pgx/v5;crm=;bad=');
});
