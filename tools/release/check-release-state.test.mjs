// ARC-08: node --test tools/release/*.test.mjs. Each case copies the files the gate reads into a temp repository,
// pins them to version 1.0.0 whatever this checkout carries, changes one thing and runs the CLI.
import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { cpSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

import { bumpingChangesets, datedVersions } from './check-release-state.mjs';

const script = fileURLToPath(new URL('check-release-state.mjs', import.meta.url));
const repo = fileURLToPath(new URL('../..', import.meta.url));

const FILES = [
  'deploy/helm/webkit/Chart.yaml',
  'tools/create-webkit-app/index.mjs',
  'tools/create-webkit-app/package.json',
  'web/scripts/gen-api.mjs',
  'web/scripts/openapi-zod.mjs',
  ...readdirSync(join(repo, 'web/packages')).map((p) => `web/packages/${p}/package.json`),
];
const UNRELEASED = '# Changelog\n\n## [Unreleased]\n';
const DATED = `${UNRELEASED}\n## [1.0.0] - 2027-01-02\n`;

function fixture(t, { changelog = UNRELEASED, tags = [], edit = {} } = {}) {
  const root = mkdtempSync(join(tmpdir(), 'release-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const current = /^appVersion: "([^"]+)"/m.exec(readFileSync(join(repo, FILES[0]), 'utf8'))[1];
  for (const file of FILES) {
    cpSync(join(repo, file), join(root, file));
    let text = readFileSync(join(root, file), 'utf8').replaceAll(current, '1.0.0');
    for (const [from, to] of edit[file] ?? []) {
      assert.ok(text.includes(from), `${file} has no ${from}`);
      text = text.replace(from, to);
    }
    writeFileSync(join(root, file), text);
  }
  writeFileSync(join(root, 'CHANGELOG.md'), changelog);
  const git = (...args) => execFileSync('git', ['-C', root, ...args], { stdio: 'pipe' });
  git('init', '-q');
  git('-c', 'user.name=t', '-c', 'user.email=t@t', 'commit', '-qm', 'base', '--allow-empty');
  for (const tag of tags) git('tag', tag);
  const run = (...args) => {
    const r = spawnSync(process.execPath, [script, '--root', root, ...args], { encoding: 'utf8' });
    return { status: r.status, output: r.stdout + r.stderr };
  };
  return Object.assign(run, { root });
}

const expect = (result, status, pattern) => {
  assert.equal(result.status, status, result.output);
  if (pattern) assert.match(result.output, pattern);
};

test('dated headings', () => {
  assert.deepEqual(datedVersions('## [Unreleased]\n## [1.0.0] - 2026-12-12\n## 1.1.0 (2027-01-01)\n## [2.0.0]\n'), [
    '1.0.0',
    '1.1.0',
  ]);
});

test('--pr: unreleased and consistent', (t) => expect(fixture(t)('--pr'), 0));

test('--pr: the release PR may date the target version before its tag', (t) => {
  expect(fixture(t, { changelog: DATED })('--pr'), 0);
});

test('--pr: an older dated section or a release link needs the tag', (t) => {
  const older = `${DATED}\n## [0.9.0] - 2026-12-01\n`;
  expect(fixture(t, { changelog: older })('--pr'), 1, /no git tag v0\.9\.0/);
  const link = `${UNRELEASED}\n[1.0.0]: https://example.test/releases/tag/v1.0.0\n`;
  expect(fixture(t, { changelog: link })('--pr'), 1, /no git tag v1\.0\.0/);
  expect(fixture(t, { changelog: DATED, tags: ['v1.0.0'] })('--pr'), 0);
});

test('--pr: every version equals the Chart appVersion', (t) => {
  for (const [file, from, to] of [
    ['web/packages/webkit-ui/package.json', '"version": "1.0.0"', '"version": "1.0.1"'],
    ['web/packages/webkit-app/package.json', '"@hieunyit/webkit-ui": "1.0.0"', '"@hieunyit/webkit-ui": "1.0.1"'],
    ['deploy/helm/webkit/Chart.yaml', '\nversion: 1.0.0', '\nversion: 1.0.1'],
    ['tools/create-webkit-app/package.json', '"version": "1.0.0"', '"version": "1.0.1"'],
    ['tools/create-webkit-app/index.mjs', "webkitVersion: 'v1.0.0'", "webkitVersion: 'v1.0.1'"],
  ]) {
    expect(fixture(t, { edit: { [file]: [[from, to]] } })('--pr'), 1, /appVersion is 1\.0\.0/);
  }
});

test('--pr: the scaffold must refuse an untagged release', (t) => {
  const edit = { 'tools/create-webkit-app/index.mjs': [['if (published && webPublished) return', 'if (true) return']] };
  expect(fixture(t, { edit })('--pr'), 1, /without --webkit-ref or --webkit-path/);
});

test('--tag: the tree is that release', (t) => {
  expect(fixture(t, { changelog: DATED })('--tag', 'v1.0.0'), 0);
  expect(fixture(t)('--tag', 'v1.0.0'), 1, /no dated/);
  expect(fixture(t, { changelog: DATED })('--tag', 'v1.0.1'), 1, /does not match/);
  const edit = { 'deploy/helm/webkit/Chart.yaml': [['appVersion: "1.0.0"', 'appVersion: "1.0.1"']] };
  expect(fixture(t, { changelog: DATED, edit })('--tag', 'v1.0.0'), 1, /does not match/);
});

test('--tag: no changeset may still bump a version', (t) => {
  const run = fixture(t, { changelog: DATED });
  const dir = join(run.root, 'web/.changeset');
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, 'README.md'), '# Changesets\n');
  writeFileSync(join(dir, 'notes.md'), '---\n---\n\nText for the release.\n');
  expect(run('--tag', 'v1.0.0'), 0);
  writeFileSync(join(dir, 'settings.md'), "---\n'@hieunyit/webkit-core': major\n---\n\nBreaking.\n");
  expect(run('--tag', 'v1.0.0'), 1, /web\/\.changeset\/settings\.md still bumps a version/);
});

// The real tree, until 1.0.0 is tagged: "changeset version" must not move the packages away from the target version.
test('before the first tag no changeset bumps a version', () => {
  const tags = execFileSync('git', ['-C', repo, 'tag', '--list', 'v*'], { encoding: 'utf8' });
  if (tags.trim()) return;
  assert.deepEqual(bumpingChangesets(repo), []);
});

test('exactly one mode', (t) => {
  const run = fixture(t);
  assert.notEqual(run().status, 0);
  assert.notEqual(run('--pr', '--tag', 'v1.0.0').status, 0);
});
