// PR-11 / PR-12: new --profile, add capability, explain, doctor, preflight and dev on a temp repo (the acceptance
// flow of plan v2 Agent 09 without the Go toolchain; tools/webkit-plugin/test/generated-e2e.sh covers the Go gates).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawn, spawnSync } from 'node:child_process';
import { once } from 'node:events';
import { makeRepo, read, write, rm } from './helpers.mjs';
import { missingGoDeps } from '../lib/util.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const bin = path.join(here, '..', 'bin', 'webkit-plugin.mjs');
const run = (root, args, { cwd = root, env = {} } = {}) =>
  spawnSync(process.execPath, [bin, '--root', root, ...args], { cwd, encoding: 'utf8', env: { ...process.env, WEBKIT_ROOT: '', WEBKIT_PLUGIN_GO: 'none', ...env } });
const git = (root, ...args) => spawnSync('git', ['-c', 'user.email=t@example.test', '-c', 'user.name=t', ...args], { cwd: root, encoding: 'utf8' });

function repoWithAssets() {
  const root = makeRepo();
  const r = run(root, ['new', 'assets', '--crud', '--profile', 'internal', '--no-gen-api']);
  assert.equal(r.status, 0, r.stderr + r.stdout);
  git(root, 'init', '-q');
  git(root, 'add', '-A');
  git(root, 'commit', '-qm', 'base');
  return root;
}

test('new --crud --profile: pinned profile, iam.directory, owner names through the Directory SDK', () => {
  const root = repoWithAssets();
  try {
    const y = read(root, 'plugins/assets/plugin.yaml');
    assert.match(y, /^profile: internal@2$/m);
    assert.match(y, /^ {2}use: \[iam\.directory\]/m);
    const go = read(root, 'plugins/assets/backend/directory.go');
    assert.match(go, /module\.UserNames\(ctx, dir\.Users, ids\)/);
    assert.match(go, /dir\.Available\(\)/);
    assert.match(read(root, 'plugins/assets/backend/directory_test.go'), /moduletest\.NewDirectory\(\)/);
    assert.match(read(root, 'plugins/assets/backend/handlers.go'), /withOwnerNames\(ctx, m\.deps\.Directory, items\)/);
    assert.match(read(root, 'plugins/assets/api/assets.openapi.yaml'), /owner_name:/);
    assert.match(read(root, 'plugins/assets/frontend/pages/ListPage.tsx'), /owner_name/);
    assert.match(fs.readdirSync(path.join(root, 'plugins/assets/backend/migrations')).map((f) => read(root, `plugins/assets/backend/migrations/${f}`)).join(''), /ADD COLUMN owner_id uuid/);
    const caps = JSON.parse(read(root, 'plugins.capabilities.json')).plugins.assets.capabilities;
    assert.deepEqual(caps.core_read, ['users_directory', 'users_public']);
    assert.equal('use' in caps, false, 'only the expansion is in the snapshot');
    // without --profile the CRUD sample is unchanged: no directory code, no core_read
    const plain = run(root, ['new', 'plain', '--crud', '--no-gen-api']);
    assert.equal(plain.status, 0, plain.stderr);
    assert.equal(fs.existsSync(path.join(root, 'plugins/plain/backend/directory.go')), false);
    assert.doesNotMatch(read(root, 'plugins/plain/plugin.yaml'), /profile:|use:/);
    assert.doesNotMatch(read(root, 'plugins/plain/backend/fields.go'), /filterableAttributes/);
  } finally {
    rm(root);
  }
});

test('new --profile refuses trusted plugins and unknown profiles before writing anything', () => {
  const root = makeRepo();
  try {
    write(root, '.github/CODEOWNERS', '/go/module/ @owner\n');
    const t = run(root, ['new', 'core_ext', '--profile', 'standard', '--isolation', 'trusted', '--no-gen-api']);
    assert.equal(t.status, 1);
    assert.match(t.stderr, /WEBKIT-CAP-005/);
    assert.equal(fs.existsSync(path.join(root, 'plugins/core_ext')), false);
    assert.doesNotMatch(read(root, '.github/CODEOWNERS'), /core_ext/);
    const u = run(root, ['new', 'other', '--profile', 'premium', '--no-gen-api']);
    assert.match(u.stderr, /WEBKIT-CLI-003: --profile: profile "premium"/);
  } finally {
    rm(root);
  }
});

test('add capability: edits in place, syncs, reports re-approval; refuses without writing', () => {
  const root = repoWithAssets();
  try {
    const before = read(root, 'plugins/assets/plugin.yaml');
    const r = run(root, ['add', 'capability', 'iam.groups', '--no-gen-api'], { cwd: path.join(root, 'plugins/assets/backend') });
    assert.equal(r.status, 0, r.stderr);
    assert.match(r.stdout, /\+ use: iam\.groups/);
    assert.match(r.stdout, /\+ core_read: groups_public {2}\[L1\]/);
    assert.match(r.stdout, /approval: differs from HEAD: re-approval needed/);
    const after = read(root, 'plugins/assets/plugin.yaml');
    assert.equal(after, before.replace('use: [iam.directory]', 'use: [iam.directory, iam.groups]'));
    assert.ok(JSON.parse(read(root, 'plugins.capabilities.json')).plugins.assets.capabilities.core_read.includes('groups_public'));
    assert.match(run(root, ['add', 'capability', 'iam.groups', '--plugin', 'assets', '--no-gen-api']).stdout, /already declared/);

    // PR-16C: an integration profile id is declared like any other list capability (it was refused before)
    const integ = run(root, ['add', 'capability', 'integrations:erp', '--plugin', 'assets', '--no-gen-api']);
    assert.equal(integ.status, 0, integ.stderr);
    assert.match(integ.stdout, /\+ integrations: erp {2}\[sensitive\]/);
    assert.match(read(root, 'plugins/assets/plugin.yaml'), /integrations: \[erp\]/);
    fs.writeFileSync(path.join(root, 'plugins/assets/plugin.yaml'), after);
    run(root, ['sync', '--no-gen-api']);

    const bad = run(root, ['add', 'capability', 'jobs:other.cleanup', '--plugin', 'assets', '--no-gen-api']);
    assert.equal(bad.status, 1);
    assert.match(bad.stderr, /WEBKIT-MANIFEST-001: the change was refused/);
    assert.equal(read(root, 'plugins/assets/plugin.yaml'), after, 'reverted');

    const noProfile = run(root, ['new', 'legacy', '--no-gen-api']);
    assert.equal(noProfile.status, 0, noProfile.stderr);
    const e3 = run(root, ['add', 'capability', 'iam.membership', '--plugin', 'legacy', '--no-gen-api']);
    assert.match(e3.stderr, /WEBKIT-CAP-003/);
    assert.match(e3.stderr, /--profile internal@1, or without a profile: webkit-plugin add capability group_members_public group_member_counts/);
    const std = run(root, ['add', 'capability', 'iam.groups', '--plugin', 'legacy', '--profile', 'standard', '--no-gen-api']);
    assert.equal(std.status, 0, std.stderr);
    assert.match(read(root, 'plugins/legacy/plugin.yaml'), /^tier: standard\nprofile: standard@1$/m);
    const e4 = run(root, ['add', 'capability', 'iam.membership', '--plugin', 'legacy', '--no-gen-api']);
    assert.match(e4.stderr, /WEBKIT-CAP-004: "iam\.membership" is not in profile standard@1/);
    assert.match(run(root, ['add', 'capability', 'storage.files', '--plugin', 'legacy']).stderr, /WEBKIT-CAP-002/);
    assert.match(run(root, ['add', 'capability', 'iam.groups']).stderr, /WEBKIT-CLI-002: which plugin\?/);
  } finally {
    rm(root);
  }
});

test('explain: effective set, approval hash and the state against git', () => {
  const root = repoWithAssets();
  try {
    let r = run(root, ['explain', 'assets']);
    assert.equal(r.status, 0, r.stderr);
    assert.match(r.stdout, /Profile {6}internal@2 {2}use: iam\.directory/);
    assert.match(r.stdout, /✓ Search and page users\s+users_directory\s+L1 {2}via iam\.directory/);
    assert.match(r.stdout, /✗ Read private contact information \(e-mail\)\s+users_contact\s+L3 {2}add: webkit-plugin add capability users_contact/);
    assert.match(r.stdout, /hash {9}sha256v2:[0-9a-f]{64}/);
    assert.match(r.stdout, /vs HEAD {6}✓ current capabilities approved/);
    run(root, ['add', 'capability', 'notify.send', '--plugin', 'assets', '--no-gen-api']);
    r = run(root, ['explain', 'assets']);
    assert.match(r.stdout, /✓ notify\s+core_api\.notify_send L2/);
    assert.match(r.stdout, /vs HEAD {6}✗ re-approval needed/);
    assert.match(r.stdout, /\+ capabilities\.notify|\+ notify: true/);
  } finally {
    rm(root);
  }
});

test('doctor: clean plugin passes; missing capability, stale generated file are coded; the Directory SDK is allowed in a trusted plugin', () => {
  const root = repoWithAssets();
  try {
    let r = run(root, ['doctor', 'assets']);
    assert.equal(r.status, 0, r.stdout + r.stderr);
    assert.match(r.stdout, /ok {4}every core_api \/ SDK use is covered/);
    write(root, 'plugins/assets/backend/members.go', 'package backend\n\nimport "context"\n\nfunc (m *Module) isMember(ctx context.Context) {\n\tif m.deps.Directory.Available() {\n\t\t_, _ = m.deps.Directory.Memberships.HasMember(ctx, [16]byte{}, [16]byte{})\n\t}\n}\n');
    write(root, 'plugins/assets/backend/queries.sql', 'SELECT n FROM core_api.group_member_counts;\n');
    fs.appendFileSync(path.join(root, 'plugins/assets/manifest.go'), '// edited\n');
    r = run(root, ['doctor', 'assets']);
    assert.equal(r.status, 1);
    assert.match(r.stdout, /FAIL {2}WEBKIT-PERM-002: plugin "assets" cannot read memberships .*plugins\/assets\/backend\/members\.go:7.*current profile internal@2/);
    assert.match(r.stdout, /hint: webkit-plugin add capability iam\.membership/);
    assert.match(r.stdout, /WEBKIT-PERM-001: plugins\/assets\/backend\/queries\.sql reads core_api\.group_member_counts/);
    assert.match(r.stdout, /WEBKIT-GEN-001: out of date: plugins\/assets\/manifest\.go/);
    assert.match(r.stdout, /WEBKIT-LOCK-001/);
    assert.match(r.stdout, /info {2}WEBKIT-APPROVAL-001|ok {4}effective capabilities unchanged/);

    write(root, '.github/CODEOWNERS', '/go/module/ @owner\n');
    assert.equal(run(root, ['new', 'core_ext', '--isolation', 'trusted', '--no-gen-api']).status, 0);
    write(root, 'plugins/core_ext/backend/names.go', 'package backend\n\nimport (\n\t"context"\n\n\t"github.com/hieunyit/webkit/go/module"\n)\n\nfunc (m *Module) names(ctx context.Context) { _, _ = module.UserNames(ctx, m.deps.Directory.Users, nil) }\n');
    r = run(root, ['doctor', 'core_ext']);
    assert.doesNotMatch(r.stdout, /WEBKIT-SDK-001/); // plan v2 A3: a trusted plugin has the Directory SDK too
    assert.match(r.stdout, /WEBKIT-SDK-002: plugins\/core_ext\/backend\/names\.go:9 uses the Directory SDK without Directory\.Available\(\)/);
  } finally {
    rm(root);
  }
});

test('fast preflight keeps doctor and reports deferred checks', () => {
  const root = repoWithAssets();
  try {
    const r = run(root, ['preflight', 'assets', '--fast']);
    assert.equal(r.status, 0, r.stdout + r.stderr);
    assert.match(r.stdout, /preflight assets \(fast\)/);
    assert.match(r.stdout, /^ok {3}doctor/m);
    assert.match(r.stdout, /^ok {3}capabilities/m);
    assert.match(r.stdout, /^skip api-types.*npm ci/m);
    assert.match(r.stdout, /^skip eslint.*npm ci/m);
    for (const step of ['analyzer', 'build-test', 'go', 'audit', 'licenses']) {
      assert.match(r.stdout, new RegExp(`^skip ${step}: fast mode`, 'm'));
    }
    fs.appendFileSync(path.join(root, 'plugins/assets/plugin.yaml'), 'bogus_key: 1\n');
    const invalid = run(root, ['preflight', 'assets', '--fast']);
    assert.equal(invalid.status, 1, invalid.stdout + invalid.stderr);
    assert.match(invalid.stdout, /^FAIL doctor/m);
    assert.match(invalid.stdout, /^skip eslint: not run \(doctor failed/m);
  } finally {
    rm(root);
  }
});

test('preflight skips (never passes) the steps without their tool; dev --once syncs and checks', () => {
  const root = repoWithAssets();
  try {
    let r = run(root, ['preflight', 'assets']);
    assert.equal(r.status, 0, r.stdout + r.stderr);
    assert.match(r.stdout, /^ok {3}doctor/m);
    assert.match(r.stdout, /^skip analyzer.*no Go toolchain/m);
    assert.match(r.stdout, /^skip build-test/m);
    assert.match(r.stdout, /^skip eslint.*npm ci/m);
    assert.match(r.stdout, /preflight: passed in .*; skipped: .*build-test/);
    fs.appendFileSync(path.join(root, 'plugins/assets/plugin.yaml'), 'bogus_key: 1\n');
    r = run(root, ['preflight', 'assets']);
    assert.equal(r.status, 1);
    assert.match(r.stdout, /^FAIL doctor/m);
    assert.match(r.stdout, /^skip analyzer: not run \(doctor failed/m);
    fs.writeFileSync(path.join(root, 'plugins/assets/plugin.yaml'), read(root, 'plugins/assets/plugin.yaml').replace('bogus_key: 1\n', ''));
    // dev --once: sync regenerates what was edited by hand, then the checks run
    fs.appendFileSync(path.join(root, 'plugins/assets/manifest.go'), '// edited\n');
    r = run(root, ['dev', 'assets', '--once', '--no-gen-api']);
    assert.equal(r.status, 0, r.stdout + r.stderr);
    assert.match(r.stdout, /dev assets: ok/);
    assert.doesNotMatch(read(root, 'plugins/assets/manifest.go'), /edited/);
  } finally {
    rm(root);
  }
});

test('dev watch prints commands for the demo and standalone project roots', { timeout: 15000 }, async (t) => {
  for (const standalone of [false, true]) {
    await t.test(standalone ? 'standalone' : 'demo', async () => {
      const root = repoWithAssets();
      if (standalone) {
        const main = read(root, 'web/apps/demo/src/main.tsx');
        fs.rmSync(path.join(root, 'web/apps'), { recursive: true });
        write(root, 'web/src/main.tsx', main);
        write(root, 'web/package.json', JSON.stringify({ name: 'standalone', scripts: { dev: 'vite' } }));
      }
      const child = spawn(process.execPath, [bin, '--root', root, 'dev', 'assets', '--no-gen-api'], {
        cwd: root,
        env: { ...process.env, WEBKIT_ROOT: '', WEBKIT_PLUGIN_GO: 'none' },
        signal: t.signal,
      });
      const exited = once(child, 'close');
      try {
        let output = '';
        child.stdout.setEncoding('utf8');
        for await (const chunk of child.stdout) {
          output += chunk;
          if (output.includes('Watching plugins/assets/')) break;
        }
        assert.match(output, /Watching plugins\/assets\//);
        if (standalone) {
          assert.match(output, /make migrate\n  make dev-server\n  make dev-web/);
          assert.doesNotMatch(output, /webkit-demo/);
        } else {
          assert.match(output, /npm --prefix web run dev -w @hieunyit\/webkit-demo/);
        }
      } finally {
        child.kill();
        await exited;
        rm(root);
      }
    });
  }
});

// CQ-09 (DX-03): the generated plugin needs Go modules the project does not require yet; new, sync and doctor say so.
test('CQ-09: new and sync print go mod tidy; doctor warns until go.mod requires the plugin dependencies', () => {
  const root = makeRepo();
  try {
    let r = run(root, ['new', 'tickets', '--crud', '--no-gen-api']);
    assert.equal(r.status, 0, r.stderr + r.stdout);
    assert.match(r.stdout, /^next: go mod tidy /m);
    r = run(root, ['sync', '--no-gen-api']);
    assert.match(r.stdout, /^next: go mod tidy \(go\.mod does not require .*github\.com\/jackc\/pgx\/v5/m);
    r = run(root, ['doctor', 'tickets']);
    assert.equal(r.status, 0, r.stdout + r.stderr); // a warning, so existing CI runs of doctor do not start failing
    assert.match(r.stdout, /warn {2}WEBKIT-ENV-005: go\.mod does not require github\.com\/go-chi\/chi\/v5, github\.com\/google\/uuid, github\.com\/jackc\/pgx\/v5 /);
    assert.match(r.stdout, /hint: go mod tidy/);

    // What go mod tidy leaves behind: a require block, an // indirect mark and a single-line require.
    write(root, 'go.mod', 'module example.com/app\n\ngo 1.26.0\n\nrequire (\n\tgithub.com/go-chi/chi/v5 v5.2.0\n\tgithub.com/google/uuid v1.6.0 // indirect\n)\n\nrequire github.com/jackc/pgx/v5 v5.7.0\n\nreplace github.com/hieunyit/webkit => ../webkit\n');
    r = run(root, ['doctor', 'tickets']);
    assert.doesNotMatch(r.stdout, /WEBKIT-ENV-005/);
    assert.match(r.stdout, /ok {4}go\.mod requires the plugin dependencies/);
    assert.doesNotMatch(run(root, ['sync', '--no-gen-api']).stdout, /go mod tidy/);
  } finally {
    rm(root);
  }
});

test('CQ-09: missingGoDeps parses go.mod text; no go.mod or no dependencies is not reported', () => {
  const root = makeRepo();
  try {
    write(root, 'go.mod', 'module example.com/app\n\nrequire (\n\t// github.com/commented/out v1.0.0\n\tgithub.com/jackc/pgx/v5 v5.7.0\n\tgithub.com/x/y v1.0.0\n)\nreplace github.com/only/replaced => ../r\n');
    const deps = ['github.com/jackc/pgx/v5/pgxpool', 'github.com/x/y/v2', 'github.com/commented/out', 'github.com/only/replaced', 'example.com/app/internal/x'];
    assert.deepEqual(missingGoDeps(root, deps), ['github.com/x/y/v2', 'github.com/commented/out', 'github.com/only/replaced']);
    assert.deepEqual(missingGoDeps(root, undefined), []);
    fs.rmSync(path.join(root, 'go.mod'));
    assert.deepEqual(missingGoDeps(root, deps), []);
  } finally {
    rm(root);
  }
});
