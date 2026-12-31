import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync, spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { buildFiles, parseArgs, releaseGate, releasePublished, scaffoldApp, WEB_PUBLISHED } from './index.mjs';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const wsRoot = path.resolve(__dirname, '../..');
const tmpRoot = path.join(wsRoot, '.orch', 'tmp', `create-webkit-app-test-${Date.now()}`);
const goImage = process.env.WEBKIT_GO_IMAGE || 'golang:1.27';

test.after(() => {
  fs.rmSync(tmpRoot, { recursive: true, force: true });
});

test('parseArgs validates app and module names', () => {
  assert.throws(() => parseArgs([]), /App name is required/);
  assert.throws(() => parseArgs(['BadName']), /Invalid app name/);
  assert.throws(() => parseArgs(['good-app', '--module', 'BadMod']), /Invalid module name/);
  assert.throws(() => parseArgs(['good-app', '--primary', 'red']), /Invalid primary color/);

  const opts = parseArgs(['asset-hub', '--module', 'assets', '--dir', tmpRoot]);
  assert.equal(opts.appName, 'asset-hub');
  assert.equal(opts.moduleName, 'assets');
  assert.equal(opts.baseUrl, 'https://asset-hub.example.internal');
});

test('CLI rejects Go keywords before creating a project', () => {
  for (const keyword of ['type', 'range']) {
    const target = path.join(tmpRoot, keyword);
    const result = spawnSync(process.execPath, [path.join(__dirname, 'index.mjs'),
      'orders-app', '--module', keyword, '--dir', target], { encoding: 'utf8' });
    assert.equal(result.status, 1);
    assert.match(result.stderr, /Go keyword.*orders/);
    assert.equal(fs.existsSync(target), false);
  }
});

test('scaffoldApp generates complete spec-compliant project layout without secrets', () => {
  const target = path.join(tmpRoot, 'my-app');
  const opts = parseArgs(['my-app', '--module', 'orders', '--dir', target]);
  const created = scaffoldApp(opts);

  const expected = [
    'cmd/server/main.go',
    'cmd/server/plugins_gen.go',
    'web/index.html',
    'modules/orders/module.go',
    'web/src/main.tsx',
    'web/src/plugins_gen.ts',
    'web/src/modules/orders/index.ts',
    'api/orders.openapi.yaml',
    'brand/logo.svg',
    'brand/theme.css',
    'webkit.yaml',
    'deploy/values.yaml',
    '.github/workflows/ci.yml',
    'go.mod',
  ];
  for (const rel of expected) {
    assert.ok(created.includes(rel), `Missing generated file: ${rel}`);
    assert.ok(fs.existsSync(path.join(target, rel)), `File not written: ${rel}`);
  }

  const mig = fs.readdirSync(path.join(target, 'modules/orders/migrations'));
  assert.equal(mig.length, 1);
  assert.match(mig[0], /^\d{12}_init\.sql$/);
  const pkg = JSON.parse(fs.readFileSync(path.join(target, 'web/package.json'), 'utf8'));
  assert.equal(pkg.dependencies.zod, '^4.6.7');
  assert.equal(pkg.dependencies.i18next, '^26.7.2');
  assert.equal(pkg.dependencies['react-i18next'], '^16.6.6');
  assert.equal(pkg.dependencies['@hookform/resolvers'], '^5.9.2');
  assert.match(fs.readFileSync(path.join(target, 'deploy/values.yaml'), 'utf8'), /migrateSecret: my-app-migrate-secrets/);

  // No secrets in webkit.yaml
  const cfg = fs.readFileSync(path.join(target, 'webkit.yaml'), 'utf8');
  assert.doesNotMatch(cfg, /(password|secret|db_url|smtp_url|client_key)/i);
  assert.match(cfg, /name: my-app/);
  // config.strict is on by default (COR-14): a dead key such as seed.roles would refuse the start.
  assert.doesNotMatch(cfg, /^seed:/m);
  assert.ok(!fs.existsSync(path.join(target, 'seed/roles.yaml')), 'seed/roles.yaml is read by nothing');
  assert.match(cfg, /base_url: https:\/\/my-app\.example\.internal/);

  // No copied framework code (go/webkit or go/internal/core)
  assert.equal(fs.existsSync(path.join(target, 'go')), false);

  // Refuses non-empty target directory
  assert.throws(() => scaffoldApp(opts), /already exists/);
});

// EXTERNAL-7 item 5.5: what a developer hits on day 1.
test('TestT_3_day_one_files: dev proxy, gen-api, Makefile, CODEOWNERS, a page that renders', () => {
  const files = buildFiles(parseArgs(['my-app', '--module', 'orders', '--go-module', 'github.com/acme/my-app']));
  assert.match(files['web/vite.config.ts'], /proxy: \{ '\/api': /);
  const pkg = JSON.parse(files['web/package.json']);
  for (const dep of ['openapi-typescript', 'yaml']) assert.ok(pkg.devDependencies[dep], `${dep} is needed by web/scripts`);
  for (const f of ['gen-api.mjs', 'openapi-zod.mjs']) {
    assert.equal(files[`web/scripts/${f}`], fs.readFileSync(path.join(wsRoot, 'web/scripts', f), 'utf8'));
  }
  assert.match(files['web/.npmrc'], /@hieunyit:registry=https:\/\/npm\.pkg\.github\.com/);
  // An unscoped `npx webkit-plugin` would run whatever package has that name on the public registry.
  assert.doesNotMatch(files.Makefile, /npx[^\n]* webkit-plugin/);
  for (const target of ['env', 'migrate', 'admin', 'dev-server', 'dev-web', 'plugin-sync', 'plugin-check', 'gen-api']) {
    assert.match(files.Makefile, new RegExp(`^${target}:`, 'm'));
  }
  assert.match(files['.gitignore'], /^\.env$/m);
  assert.doesNotMatch(files['web/src/modules/orders/pages/ListPage.tsx'], /return null/);

  // The icon exists in the shell; an unknown one silently falls back.
  const icon = /icon: '([^']+)'/.exec(files['web/src/modules/orders/index.ts'])[1];
  const shell = fs.readFileSync(path.join(wsRoot, 'web/packages/webkit-app/src/shell/AppShell.tsx'), 'utf8');
  const icons = /DEFAULT_ICONS[^{]*\{[^{]*\{([\s\S]*?)\n\};/.exec(shell)?.[1] ?? /const DEFAULT_ICONS[\s\S]*?= \{([\s\S]*?)\n\};/.exec(shell)[1];
  assert.match(icons, new RegExp(`^\\s*${icon}:`, 'm'));

  const rules = (f) => f['.github/CODEOWNERS'].split('\n').filter((l) => l && !l.startsWith('#'));
  assert.ok(rules(files).includes('/plugins/*/plugin.yaml @acme'));
  assert.ok(rules(buildFiles(parseArgs(['x-app', '--owner', '@acme/platform']))).every((l) => l.endsWith(' @acme/platform')));
  assert.deepEqual(rules(buildFiles(parseArgs(['x-app', '--go-module', 'example.com/x-app']))), [], 'no made-up owner');
  assert.throws(() => parseArgs(['x-app', '--owner', 'acme']), /Invalid owner/);
});

test('TestT_3_make_env writes a private .env once', () => {
  const target = path.join(tmpRoot, 'env-app');
  scaffoldApp(parseArgs(['env-app', '--dir', target]));
  execFileSync('make', ['env'], { cwd: target });
  const env = path.join(target, '.env');
  assert.equal(fs.statSync(env).mode & 0o077, 0);
  const keys = fs.readFileSync(env, 'utf8').match(/^WEBKIT_KEYS_(PAGE_TOKEN|TOTP|CSRF|SSO_COOKIE)='1:[A-Za-z0-9+/]{43}='$/gm);
  assert.equal(new Set(keys.map((k) => k.split('=')[1])).size, 4, 'one random key each');
  assert.notEqual(spawnSync('make', ['env'], { cwd: target }).status, 0, 'never overwrites');
});

test('CLI entrypoint runs end-to-end and generated OpenAPI passes Spectral', () => {
  const target = path.join(tmpRoot, 'cli-app');
  const out = execFileSync(
    process.execPath,
    [path.join(__dirname, 'index.mjs'), 'cli-app', '--module', 'catalog', '--dir', target, '--webkit-path', wsRoot],
    { encoding: 'utf8' }
  );
  assert.match(out, /Created webkit app "cli-app"/);

  const spectralOut = execFileSync(
    'npx',
    ['--yes', '@stoplight/spectral-cli', 'lint', '--ruleset', path.join(wsRoot, 'api/.spectral.yaml'), path.join(target, 'api/catalog.openapi.yaml')],
    { encoding: 'utf8' }
  );
  assert.match(spectralOut, /No results with a severity of 'error' found/);
});

function hasCmd(cmd) {
  return spawnSync(cmd, ['--version'], { stdio: 'ignore' }).status === 0;
}

test('generated project compiles against the real webkit API (go build) and its web app builds', { timeout: 600000 }, (t) => {
  const target = path.join(tmpRoot, 'build-app');
  const opts = parseArgs(['build-app', '--module', 'orders', '--dir', target, '--webkit-path', wsRoot]);
  scaffoldApp(opts);

  // main.go follows spec 4.1 exactly and the project carries no framework code.
  const main = fs.readFileSync(path.join(target, 'cmd/server/main.go'), 'utf8');
  assert.match(main, /webkit\.New\(webkit\.MustLoadConfig\(\)\)/);
  assert.match(main, /app\.Run\(\)/);
  assert.match(main, /app\.Use\(orders\.Module\(\)\)/);
  assert.equal(fs.existsSync(path.join(target, 'go', 'webkit')), false);

  const goCmd = 'go mod tidy && go build -o /dev/null ./... && go vet ./... && go test ./modules/...';
  if (hasCmd('go')) {
    execFileSync('sh', ['-c', goCmd], { cwd: target, stdio: 'inherit' });
  } else if (hasCmd('docker')) {
    execFileSync(
      'docker',
      ['run', '--rm', '--network', 'host', '-v', `${target}:${target}`, '-v', `${wsRoot}:${wsRoot}:ro`, '-v', 'webkit-gomod:/go/pkg/mod',
        '-e', 'GOFLAGS=-buildvcs=false', '-w', target, goImage, 'sh', '-c', goCmd],
      { stdio: 'inherit' }
    );
  } else {
    t.skip('neither go nor docker available');
    return;
  }

  execFileSync('npm', ['install', '--no-audit', '--no-fund'], { cwd: path.join(target, 'web'), stdio: 'inherit' });
  execFileSync('npm', ['run', 'build'], { cwd: path.join(target, 'web'), stdio: 'inherit' });
  assert.ok(fs.existsSync(path.join(target, 'web/dist/index.html')));
});

// P6 (EXTERNAL-6 item 8): the generated layout is what `webkit-plugin` expects. A project with one plugin
// (`webkit-plugin new` + `sync`) passes the generated/sql check steps, compiles (go build/vet/test) and its web app,
// plugin chunk included, builds.
test('TestP_6_generated_project_with_plugin_syncs_and_builds', { timeout: 900000 }, (t) => {
  const target = path.join(tmpRoot, 'plugin-app');
  scaffoldApp(parseArgs(['plugin-app', '--module', 'orders', '--dir', target, '--webkit-path', wsRoot]));
  const wp = path.join(wsRoot, 'tools/webkit-plugin/bin/webkit-plugin.mjs');
  const env = { ...process.env };
  delete env.WEBKIT_CORE_VERSION;
  delete env.WEBKIT_ROOT;
  // `check --only` below is a deliberately partial run; in CI a partial run of the security steps is refused.
  delete env.CI;
  delete env.GITHUB_ACTIONS;
  const cli = (...args) => execFileSync(process.execPath, [wp, '--root', target, ...args], { encoding: 'utf8', env, stdio: ['ignore', 'pipe', 'pipe'] });

  assert.match(cli('sync', '--no-gen-api'), /0 plugin\(s\); up to date/, 'a fresh project is already in sync');
  cli('new', 'tickets');
  const out = cli('sync', '--no-gen-api');
  assert.match(out, /1 plugin\(s\) \(tickets\)/);
  assert.match(fs.readFileSync(path.join(target, 'cmd/server/plugins_gen.go'), 'utf8'), /app\.UsePlugin\(ticketsbackend\.New\(\)\)/);
  assert.match(fs.readFileSync(path.join(target, 'web/src/plugins_gen.ts'), 'utf8'), /@webkit-plugin\/tickets/);
  assert.match(cli('check', '--only', 'generated,sql'), /ok\s+generated[\s\S]*ok\s+sql/);

  const goCmd = 'go mod tidy && go build -o /dev/null ./... && go vet ./... && go test ./plugins/...';
  if (hasCmd('go')) {
    execFileSync('sh', ['-c', goCmd], { cwd: target, stdio: 'inherit' });
  } else if (hasCmd('docker')) {
    execFileSync(
      'docker',
      ['run', '--rm', '--network', 'host', '-v', `${target}:${target}`, '-v', `${wsRoot}:${wsRoot}:ro`, '-v', 'webkit-gomod:/go/pkg/mod',
        '-e', 'GOFLAGS=-buildvcs=false', '-w', target, goImage, 'sh', '-c', goCmd],
      { stdio: 'inherit' }
    );
  } else {
    t.skip('neither go nor docker available');
    return;
  }

  execFileSync('npm', ['install', '--no-audit', '--no-fund'], { cwd: path.join(target, 'web'), stdio: 'inherit' });
  assert.ok(fs.existsSync(path.join(target, 'web/node_modules/@webkit-plugin/tickets')), 'plugin frontend is a workspace');
  cli('sync'); // TestT_3: the real sync (no --no-gen-api) generates the plugin's types with the project's own scripts
  assert.ok(fs.existsSync(path.join(target, 'plugins/tickets/frontend/api/schema.d.ts')), 'sync generated the plugin API types');
  assert.match(cli('sync', '--no-gen-api'), /up to date/, 'npm install does not make the generated files stale');
  execFileSync('npm', ['run', 'build'], { cwd: path.join(target, 'web'), stdio: 'inherit' });
  const assets = fs.readdirSync(path.join(target, 'web/dist/assets'));
  assert.ok(
    assets.some((f) => f.endsWith('.js') && fs.readFileSync(path.join(target, 'web/dist/assets', f), 'utf8').includes('tickets')),
    'the plugin chunk is in the build'
  );
});

// A version no checkout has a tag for, so the "unpublished" tests do not depend on the release state of the repo.
const NO_TAG = 'v0.0.0-no-such-tag';
const cli = (args) => spawnSync(process.execPath, [path.join(__dirname, 'index.mjs'), ...args], { encoding: 'utf8' });

test('CQ-07: without --webkit-path an unpublished release is refused with exit code 2 and creates nothing', () => {
  const target = path.join(tmpRoot, 'refused');
  const r = cli(['refused', '--dir', target, '--webkit-version', NO_TAG]);
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /not published/);
  assert.match(r.stderr, /--webkit-path/);
  assert.match(r.stderr, /--webkit-ref/);
  assert.match(r.stderr, /--allow-unpublished/);
  assert.equal(fs.existsSync(target), false);
});

test('CQ-07: --allow-unpublished generates with a warning', () => {
  const target = path.join(tmpRoot, 'allowed');
  const r = cli(['allowed', '--dir', target, '--webkit-version', NO_TAG, '--allow-unpublished']);
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stderr, /Warning: webkit .* is not published/);
  assert.match(fs.readFileSync(path.join(target, 'go.mod'), 'utf8'), new RegExp(`require github.com/hieunyit/webkit ${NO_TAG}`));
});

test('CQ-07: --webkit-ref writes a go get hint and needs no tag', () => {
  const target = path.join(tmpRoot, 'by-ref');
  const r = cli(['by-ref', '--dir', target, '--webkit-version', NO_TAG, '--webkit-ref', 'abc1234', '--allow-unpublished']);
  assert.equal(r.status, 0, r.stderr);
  assert.match(fs.readFileSync(path.join(target, 'go.mod'), 'utf8'), /go get github.com\/hieunyit\/webkit@abc1234/);
  assert.equal(cli(['x-app', '--webkit-ref', 'not-a-commit']).status, 1);
  assert.equal(cli(['x-app', '--webkit-ref', 'abc1234', '--webkit-path', wsRoot]).status, 1);
});

test('CQ-07: --help lists the release and path flags and exits 0', () => {
  const r = cli(['--help']);
  assert.equal(r.status, 0);
  for (const flag of ['--webkit-path', '--webkit-ref', '--allow-unpublished', '--absolute-paths', '--module', '--dir']) {
    assert.ok(r.stdout.includes(flag), flag);
  }
});

test('CQ-07: the release state follows a tag lookup, no tag lookup (installed package) means published', () => {
  assert.equal(releasePublished('v1.0.0', () => true), true);
  assert.equal(releasePublished('v1.0.0', () => false), false);
  assert.equal(releasePublished('v1.0.0', () => null), true);
  assert.equal(releaseGate(parseArgs(['a-app']), false).ok, false);
  assert.equal(releaseGate(parseArgs(['a-app']), true, true).ok, true);
  assert.equal(releaseGate(parseArgs(['a-app', '--webkit-path', wsRoot]), false).ok, true);
});

test('R4-OPS-01: a git tag alone does not make the npm packages published', () => {
  assert.equal(WEB_PUBLISHED, false, 'set by the release that runs "changeset publish" (docs/en/RELEASING.md)');
  // the tag v1.0.0 exists (published = true), npm publish is on hold: the default app could not "npm install"
  const tagged = releaseGate(parseArgs(['a-app']), true);
  assert.equal(tagged.ok, false);
  assert.match(tagged.error, /npm packages @hieunyit\/webkit-\* \^1\.0\.0 are not published/);
  assert.match(tagged.error, /--webkit-path/);
  const allowed = releaseGate(parseArgs(['a-app', '--allow-unpublished']), true);
  assert.equal(allowed.ok, true);
  assert.match(allowed.warnings[0], /npm install in web\/ will fail/);
  assert.equal(releaseGate(parseArgs(['a-app', '--webkit-path', wsRoot]), true).ok, true);
  assert.equal(releaseGate({ webkitVersion: NO_TAG, webkitRef: 'abc1234' }, true).ok, false);
});

test('CQ-08: --webkit-path is written relative to go.mod, web/ and the Makefile', () => {
  const nested = path.join(tmpRoot, 'a', 'b', 'c', 'deep-app'); // three levels inside the tree
  const files = buildFiles(parseArgs(['deep-app', '--dir', nested, '--webkit-path', wsRoot]));
  const up3 = path.relative(nested, wsRoot).split(path.sep).join('/');
  assert.match(up3, /^(\.\.\/){5}/);
  assert.match(files['go.mod'], new RegExp(`replace github.com/hieunyit/webkit => ${up3.replace(/[.]/g, '\\.')}\\n`));
  const pkg = JSON.parse(files['web/package.json']);
  assert.equal(pkg.dependencies['@hieunyit/webkit-ui'], `file:../${up3}/web/packages/webkit-ui`);
  assert.ok(files.Makefile.includes(`PLUGIN_CLI ?= node $(CURDIR)/${up3}/tools/webkit-plugin/bin/webkit-plugin.mjs --root $(CURDIR)`));
  for (const f of ['go.mod', 'web/package.json', 'Makefile']) assert.equal(files[f].includes(wsRoot), false, f);
});

test('CQ-08: a target outside the webkit tree and a sibling checkout resolve correctly', () => {
  const root = path.join(tmpRoot, 'sib');
  const files = buildFiles(parseArgs(['sib-app', '--dir', path.join(root, 'sib-app'), '--webkit-path', path.join(root, 'webkit')]));
  assert.match(files['go.mod'], /replace github.com\/hieunyit\/webkit => \.\.\/webkit\n/);
  assert.equal(JSON.parse(files['web/package.json']).dependencies['@hieunyit/webkit-core'], 'file:../../webkit/web/packages/webkit-core');
  // a checkout inside the app gets ./
  const inner = buildFiles(parseArgs(['sib-app', '--dir', path.join(root, 'sib-app'), '--webkit-path', path.join(root, 'sib-app', 'vendor', 'webkit')]));
  assert.match(inner['go.mod'], /replace github.com\/hieunyit\/webkit => \.\/vendor\/webkit\n/);
});

test('CQ-08: --absolute-paths keeps the absolute path', () => {
  const files = buildFiles(parseArgs(['abs-app', '--dir', path.join(tmpRoot, 'abs-app'), '--webkit-path', wsRoot, '--absolute-paths']));
  assert.ok(files['go.mod'].includes(`replace github.com/hieunyit/webkit => ${wsRoot}\n`));
  assert.ok(files['web/package.json'].includes(`file:${wsRoot}/web/packages/webkit-ui`));
  assert.ok(files.Makefile.includes(`node ${wsRoot}/tools/webkit-plugin`));
});

test('N-03: --webkit-ref without published npm packages is refused unless --allow-unpublished', () => {
  const opts = { webkitVersion: NO_TAG, webkitRef: 'abc1234' };
  const refused = releaseGate(opts, false, false);
  assert.equal(refused.ok, false);
  assert.match(refused.error, /npm packages @hieunyit\/webkit-\* \^1\.0\.0 are not published/);
  assert.match(refused.error, /--webkit-path/);
  const allowed = releaseGate({ ...opts, allowUnpublished: true }, false, false);
  assert.equal(allowed.ok, true);
  assert.match(allowed.warnings[0], /npm install in web\/ will fail/);
  assert.deepEqual(releaseGate(opts, false, true), { ok: true, warnings: [] });
  assert.deepEqual(releaseGate({ webkitVersion: NO_TAG, webkitPath: '/x' }, false, false), { ok: true, warnings: [] });
});

test('DX4-01: the generated README lists the setup its dependency source needs', () => {
  const dir = path.join(tmpRoot, 'readme-app');
  const local = buildFiles(parseArgs(['readme-app', '--dir', dir, '--webkit-path', wsRoot]))['README.md'];
  const rel = path.relative(dir, wsRoot).split(path.sep).join('/');
  assert.ok(local.includes(`(cd ${rel}/web && npm ci && npm run build:libs)`), local);
  assert.ok(local.includes(`npm ci --prefix ${rel}/tools/webkit-plugin --ignore-scripts`));
  assert.doesNotMatch(local, /read:packages|GOPRIVATE|\\/);
  const release = buildFiles(parseArgs(['readme-app', '--dir', dir]))['README.md'];
  assert.match(release, /read:packages/);
  assert.doesNotMatch(release, /build:libs/);
  const byRef = buildFiles(parseArgs(['readme-app', '--dir', dir, '--webkit-ref', 'abc1234']))['README.md'];
  assert.match(byRef, /go get github\.com\/hieunyit\/webkit@abc1234/);
});
