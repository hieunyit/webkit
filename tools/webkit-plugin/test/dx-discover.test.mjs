// PR-11: capabilities list / describe, the SDK table and the problem codes.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';
import { loadCapabilityCatalog } from '../lib/profiles.mjs';
import { listLines, describeLines } from '../lib/discover.mjs';
import { SDK_CALLS, SDK_USES } from '../lib/sdk-map.mjs';
import { PROBLEMS, problem, formatProblem, Report } from '../lib/problems.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const repo = path.resolve(here, '..', '..', '..');
const bin = path.join(here, '..', 'bin', 'webkit-plugin.mjs');
const run = (...args) => spawnSync(process.execPath, [bin, ...args], { cwd: repo, encoding: 'utf8' });

test('catalog carries summaries, columns and read functions for describe', () => {
  const cat = loadCapabilityCatalog();
  assert.deepEqual(cat.core_read.users_directory.functions, ['users_search', 'users_page']);
  assert.deepEqual(cat.core_read.users_contact.columns, ['id', 'name', 'email', 'status']);
  assert.equal(cat.functions.group_has_member.capability, 'core_read:group_members_public');
  assert.equal(cat.functions.notify_send.capability, 'notify');
  for (const v of Object.values(cat.core_read)) assert.ok(v.summary, 'every view has a summary');
});

test('capabilities list names every profile, bundle, view and unsupported name', () => {
  const cat = loadCapabilityCatalog();
  const text = listLines(cat).join('\n');
  for (const n of [...Object.keys(cat.profiles), ...Object.keys(cat.bundles), ...Object.keys(cat.core_read), ...Object.keys(cat.unsupported)]) {
    assert.match(text, new RegExp(n.replace(/\./g, '\\.')), n);
  }
  assert.match(text, /users_contact\s+L3 .*explicit only/);
});

test('capabilities describe: bundle, view, function, capability, profile, unsupported', () => {
  const b = describeLines('iam.directory').join('\n');
  assert.match(b, /Expands to\s+core_read: \[users_public, users_directory\]/);
  assert.match(b, /Deps\.Directory\.Users\.Search/);
  assert.match(b, /needs profile: internal@1 or internal@2 or standard@1/);
  const v = describeLines('core_read:users_contact').join('\n');
  assert.match(v, /Risk\s+L3 \(never part of a bundle/);
  assert.match(v, /Personal data\s+name, email/);
  assert.match(describeLines('users_search').join('\n'), /EXECUTE follows capabilities\.core_read: \[users_directory\]/);
  assert.match(describeLines('notify').join('\n'), /core_api\.notify_send/);
  assert.match(describeLines('internal').join('\n'), /^profile internal@2/);
  assert.match(describeLines('iam.contact').join('\n'), /not a bundle/);
  assert.throws(() => describeLines('directory'), (e) => e.code === 'WEBKIT-CAP-001' && /iam\.directory/.test(e.hint));
});

test('CLI: capabilities describe prints; an unknown name is a coded error with a hint', () => {
  const ok = run('capabilities', 'describe', 'iam.groups');
  assert.equal(ok.status, 0, ok.stderr);
  assert.match(ok.stdout, /groups_public/);
  const bad = run('capabilities', 'describe', 'groupz.thing');
  assert.equal(bad.status, 1);
  assert.match(bad.stderr, /^webkit-plugin: error WEBKIT-CAP-001: /);
  assert.match(bad.stderr, /\n {2}docs: docs\/en\/guides\/plugin-profiles\.md/);
  const json = run('capabilities', 'list', '--json');
  assert.deepEqual(Object.keys(JSON.parse(json.stdout).profiles).sort(), ['internal@1', 'internal@2', 'standard@1']);
});

test('SDK table: keys are catalog objects; every core_api object the SDK reads is in it', () => {
  const cat = loadCapabilityCatalog();
  for (const k of Object.keys(SDK_CALLS)) assert.ok(cat.core_read[k] || cat.functions[k], `${k} is not a catalog object`);
  for (const f of ['go/internal/platform/pluginiso/sdk_directory.go', 'go/internal/platform/pluginiso/deps.go']) {
    const src = fs.readFileSync(path.join(repo, f), 'utf8');
    const used = new Set([...src.matchAll(/core_api\.([a-z_]+)/g)].map((m) => m[1]).filter(Boolean));
    // membershipPage builds "core_api." + fn from these literals
    for (const m of src.matchAll(/"((?:group_members|user_groups)_page)"/g)) used.add(m[1]);
    for (const o of used) assert.ok(SDK_CALLS[o]?.length, `${f} reads core_api.${o}: add it to SDK_CALLS (lib/sdk-map.mjs)`);
  }
  for (const u of SDK_USES) for (const v of u.anyOf) assert.ok(cat.core_read[v], v);
  assert.ok(SDK_USES[0].re.test('m.deps.Directory.Users.Search(ctx, q, p)'));
  assert.ok(!SDK_USES.find((u) => u.what.startsWith('read users with Deps.Users')).re.test('m.deps.Directory.Users.GetMany(ctx, ids)'));
});

test('problems: registered codes, standard format, report counts', () => {
  for (const code of Object.keys(PROBLEMS)) assert.match(code, /^WEBKIT-[A-Z]+-\d{3}$/);
  assert.throws(() => problem('WEBKIT-NOPE-001', 'x'));
  const e = problem('WEBKIT-PERM-002', 'Plugin "assets" cannot search users', { hint: 'webkit-plugin add capability iam.directory' });
  assert.deepEqual(formatProblem(e), [
    'error WEBKIT-PERM-002: Plugin "assets" cannot search users',
    '  hint: webkit-plugin add capability iam.directory',
    '  docs: docs/en/guides/core-api/directory.md',
  ]);
  const r = new Report();
  r.section('S');
  r.ok('fine');
  r.warn('WEBKIT-SDK-002', 'w');
  r.error('WEBKIT-GEN-001', 'e', { hint: 'webkit-plugin sync' });
  assert.equal(r.failed, true);
  assert.equal(r.count('warning'), 1);
  assert.match(r.lines().join('\n'), /FAIL {2}WEBKIT-GEN-001: e\n\s+hint: webkit-plugin sync/);
});
