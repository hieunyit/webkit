// PR-06: capability profiles, canonical form, approval hash and capability diff. The fixtures of fixtures/profiles are
// shared with Go (go/internal/plugins/approval_profiles_test.go): expected.json is written by this test with
// WEBKIT_PROFILE_FIXTURES_UPDATE=1 and checked by both sides, so the CLI and the server cannot drift apart.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';
import { yaml as yamlLib, TOOL_DIR } from '../lib/util.mjs';
import { loadSchema, validate } from '../lib/schema.mjs';
import { withDefaults, loadPlugins } from '../lib/manifest.mjs';
import { capabilitiesJson } from '../lib/gen.mjs';
import { expandProfile, loadCapabilityCatalog } from '../lib/profiles.mjs';
import { approvalHash, capabilitiesHash, canonicalCapabilities, goJSON, parseDuration, explainChanges, formatChanges } from '../lib/capabilities.mjs';
import { capabilityReport } from '../lib/check.mjs';
import { sync } from '../lib/sync.mjs';
import { makeRepo, read, write, rm, quiet } from './helpers.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const repo = path.resolve(here, '..', '..', '..');
const FIX = path.join(here, 'fixtures', 'profiles');
const EXPECTED = path.join(FIX, 'expected.json');
const spawn = (cmd, args, cwd) => spawnSync(cmd, args, { cwd, encoding: 'utf8' });

// name -> manifest file relative to the repository root
const FIXTURES = {
  inventory: 'plugins/inventory/plugin.yaml',
  assets_use: 'tools/webkit-plugin/test/fixtures/profiles/assets_use.yaml',
  assets_explicit: 'tools/webkit-plugin/test/fixtures/profiles/assets_explicit.yaml',
  assets_reordered: 'tools/webkit-plugin/test/fixtures/profiles/assets_reordered.yaml',
  standard_use: 'tools/webkit-plugin/test/fixtures/profiles/standard_use.yaml',
  reports_use: 'tools/webkit-plugin/test/fixtures/profiles/reports_use.yaml',
  reports_explicit: 'tools/webkit-plugin/test/fixtures/profiles/reports_explicit.yaml',
  mcp_tools: 'tools/webkit-plugin/test/fixtures/profiles/mcp_tools.yaml',
  integrations: 'tools/webkit-plugin/test/fixtures/profiles/integrations.yaml',
};

// Manifests both sides must refuse, with a substring of the error.
const REJECTED = {
  use_without_profile: { yaml: 'capabilities: {use: [iam.directory]}', error: 'capabilities.use needs profile' },
  bare_profile: { yaml: 'profile: internal\ncapabilities: {use: [iam.directory]}', error: 'internal' },
  unknown_version: { yaml: 'profile: internal@7', error: 'internal@7' },
  other_profile_bundle: { yaml: 'profile: standard@1\ncapabilities: {use: [iam.membership]}', error: 'it is in internal@1' },
  unsupported_bundle: { yaml: 'profile: internal@1\ncapabilities: {use: [jobs.background]}', error: 'declare capabilities.jobs' },
  email_never_bundled: { yaml: 'profile: internal@1\ncapabilities: {use: [iam.contact]}', error: 'never part of a bundle' },
  unknown_bundle: { yaml: 'profile: internal@1\ncapabilities: {use: [iam.everything]}', error: 'not a bundle of profile internal@1' },
  bad_integration_id: { yaml: 'capabilities: {integrations: [Company-ERP]}', error: 'integrations' },
  reporting_in_v1: { yaml: 'profile: internal@1\ncapabilities: {use: [reporting.security]}', error: 'it is in internal@2' },
  reporting_not_standard: { yaml: 'profile: standard@1\ncapabilities: {use: [reporting.iam]}', error: 'it is in internal@2' },
  reporting_read_all: { yaml: 'profile: internal@2\ncapabilities: {use: [reporting.read]}', error: 'no bundle grants every core dataset' },
  trusted_profile: { yaml: 'isolation: trusted\nprofile: internal@1\ncapabilities: {use: [iam.directory]}', error: 'isolation: isolated' },
};
const REJECTED_BASE = 'id: demo\nname: {vi: Demo, en: Demo}\nversion: 1.0.0\n';

/** The CLI pipeline of loadPlugins without the plugin directory checks: schema, expansion, defaults. */
function load(text) {
  const doc = yamlLib().parse(text);
  const schemaErrors = validate(loadSchema(), doc);
  const { manifest, errors } = expandProfile(doc);
  return { errors: [...schemaErrors, ...errors], manifest: withDefaults(manifest, 'example.com/app') };
}

function compute() {
  const out = { fixtures: {}, equal: [['assets_use', 'assets_explicit', 'assets_reordered'], ['reports_use', 'reports_explicit']], rejected: {} };
  for (const [name, file] of Object.entries(FIXTURES)) {
    const { errors, manifest } = load(fs.readFileSync(path.join(repo, file), 'utf8'));
    assert.deepEqual(errors, [], `${name}: ${errors.join('; ')}`);
    out.fixtures[name] = {
      file,
      id: manifest.id,
      canonical: goJSON(canonicalCapabilities(manifest.capabilities)),
      capabilities_hash: capabilitiesHash(manifest.capabilities),
      approval_hash: approvalHash(manifest),
      snapshot: JSON.parse(capabilitiesJson([{ id: manifest.id, manifest }])).plugins[manifest.id],
    };
  }
  for (const [name, r] of Object.entries(REJECTED)) out.rejected[name] = { yaml: REJECTED_BASE + r.yaml + '\n', error: r.error };
  return out;
}

test('TestPR06_fixtures: CLI canonical form, snapshot and approval hash match the committed expected.json (checked by Go too)', () => {
  const got = compute();
  if (process.env.WEBKIT_PROFILE_FIXTURES_UPDATE === '1') fs.writeFileSync(EXPECTED, JSON.stringify(got, null, 2) + '\n');
  assert.deepEqual(got, JSON.parse(fs.readFileSync(EXPECTED, 'utf8')), 'run WEBKIT_PROFILE_FIXTURES_UPDATE=1 node --test tools/webkit-plugin/test/profiles.test.mjs and review the diff');
});

test('optional transaction capabilities preserve legacy approval hashes when disabled', () => {
  for (const field of ['human_tx', 'machine_tx']) {
    assert.equal(Object.hasOwn(canonicalCapabilities({ [field]: false }), field), false);
    assert.equal(goJSON(canonicalCapabilities({ [field]: true })).includes(`"${field}":true`), true);
  }
});

test('TestPR06_inventory_hash_unchanged: the reference plugin keeps its approved hashes', () => {
  const f = compute().fixtures.inventory;
  // pinned by go/internal/plugins/catalog_hash_test.go too
  assert.equal(f.approval_hash, 'sha256v2:1422d4a9d295ae9f04b1b31aa4563099ed1e7ad9e910f27e8009b9d83996cba4');
  assert.equal(f.capabilities_hash, 'sha256:0f592fa21fb4c950093b6f80a254c3721da774af967e17b80d074780cb96419c');
  const committed = JSON.parse(fs.readFileSync(path.join(repo, 'plugins.capabilities.json'), 'utf8')).plugins.inventory;
  assert.deepEqual(f.snapshot, committed, 'the snapshot writer still produces the committed entry byte for byte');
  assert.equal(approvalHash(committed, 'inventory'), f.approval_hash);
});

test('PR15C: internal@2 reporting bundles expand to datasets_read only; standard@1 and internal@1 are unchanged', () => {
  const { fixtures } = compute();
  assert.deepEqual(fixtures.reports_use.snapshot.capabilities.datasets_read, ['core.audit_daily', 'core.jobs', 'core.logins_daily', 'core.plugins']);
  const cat = loadCapabilityCatalog();
  assert.deepEqual(Object.keys(cat.profiles['internal@1'].bundles).sort(), ['iam.directory', 'iam.groups', 'iam.membership', 'notify.send']);
  assert.deepEqual(Object.keys(cat.profiles['standard@1'].bundles).sort(), ['iam.directory', 'iam.groups', 'notify.send']);
  assert.equal(cat.profiles['standard@2'], undefined);
  assert.deepEqual(Object.keys(cat.datasets_read).sort(), ['core.audit_daily', 'core.jobs', 'core.logins_daily', 'core.plugins', 'core.users_by_status']);
  for (const id of Object.keys(cat.datasets_read)) assert.equal(cat.datasets_read[id].permissions.length > 0, true, id);
});

test('TestPR06_equivalent_manifests: use, explicit and reordered forms give one snapshot and one hash', () => {
  const { fixtures } = compute();
  for (const k of ['assets_explicit', 'assets_reordered']) {
    assert.equal(fixtures[k].approval_hash, fixtures.assets_use.approval_hash, k);
    assert.equal(fixtures[k].canonical, fixtures.assets_use.canonical, k);
    assert.deepEqual(fixtures[k].snapshot, fixtures.assets_use.snapshot, k);
  }
  assert.equal(fixtures.assets_use.snapshot.capabilities.use, undefined, 'use is never in the snapshot');
  assert.equal(fixtures.assets_use.snapshot.profile, undefined, 'profile is never in the snapshot');
  assert.deepEqual(fixtures.standard_use.snapshot.capabilities, { core_read: ['users_directory', 'users_public'], notify: true, routes: ['/tickets'] });
  // G8: mcp_tools sorted like every other list
  assert.deepEqual(fixtures.mcp_tools.snapshot.capabilities.mcp_tools, ['crm.get_account', 'crm.search_contacts']);
  // A4: integrations sorted, after mcp_tools in the canonical JSON, absent from sets without them
  assert.deepEqual(fixtures.integrations.snapshot.capabilities.integrations, ['company_erp', 'internal_ticketing']);
  assert.ok(fixtures.integrations.canonical.endsWith('"integrations":["company_erp","internal_ticketing"]}'));
  assert.ok(!fixtures.inventory.canonical.includes('integrations'));
});

test('TestPR06_rejected: unknown, unsupported, other-profile and L3 bundles are errors, never ignored', () => {
  for (const [name, r] of Object.entries(compute().rejected)) {
    const { errors } = load(r.yaml);
    assert.ok(errors.some((e) => e.includes(r.error)), `${name}: ${errors.join('; ') || 'accepted'}`);
  }
});

test('TestPR06_catalog: no bundle grants L3+; the generated catalog matches the core_read enum of the schema', () => {
  const cat = loadCapabilityCatalog();
  for (const [ref, p] of Object.entries(cat.profiles)) {
    for (const [id, b] of Object.entries(p.bundles)) {
      for (const v of b.core_read || []) assert.ok(cat.core_read[v].risk < 'L3', `${ref} ${id}: ${v} is ${cat.core_read[v].risk}`);
    }
  }
  const schema = JSON.parse(fs.readFileSync(path.join(TOOL_DIR, 'plugin.schema.json'), 'utf8'));
  assert.deepEqual(Object.keys(cat.core_read).sort(), [...schema.$defs.coreApiView.enum].sort());
  assert.deepEqual(Object.keys(cat.profiles).sort(), [...schema.$defs.capabilityProfile.enum].sort());
});

test('TestPR06_parseDuration: time.ParseDuration semantics', () => {
  assert.equal(parseDuration('30s'), 30_000_000_000n);
  assert.equal(parseDuration('1m30s'), 90_000_000_000n);
  assert.equal(parseDuration('1.5s'), 1_500_000_000n);
  assert.equal(parseDuration('500ms'), 500_000_000n);
  assert.equal(parseDuration('0'), 0n);
  assert.throws(() => parseDuration(30), /duration string/);
  assert.throws(() => parseDuration('30'), /invalid duration/);
});

test('TestPR06_diff: permission vs metadata changes, flagged by catalog risk', () => {
  const { fixtures } = compute();
  const doc = (e) => ({ plugins: { assets: e } });
  const explicit = fixtures.assets_explicit.snapshot;
  // reorder / restyle / describe: nothing to approve
  assert.deepEqual(explainChanges(doc(explicit), doc(fixtures.assets_reordered.snapshot)), []);
  // version bump only: metadata, same hash
  const bumped = { ...explicit, version: '1.1.0' };
  const [meta] = explainChanges(doc(explicit), doc(bumped));
  assert.equal(meta.change, 'metadata');
  assert.match(formatChanges([meta])[0], /metadata only \(version 1\.0\.0 -> 1\.1\.0\).*no re-approval/);
  // adding the e-mail view: permission change, flagged L3 + personal data
  const without = structuredClone(explicit);
  without.capabilities.core_read = without.capabilities.core_read.filter((v) => v !== 'users_contact');
  const [perm] = explainChanges(doc(without), doc(explicit));
  assert.equal(perm.change, 'permission');
  assert.notEqual(perm.before, perm.after);
  assert.deepEqual(perm.items.map((x) => [x.op, x.kind, x.value, x.risk]), [['+', 'core_read', 'users_contact', 'L3']]);
  const text = formatChanges([perm]).join('\n');
  assert.match(text, /re-approval needed/);
  assert.match(text, /\+ core_read: users_contact {2}\[L3; personal data: name, email\] !/);
  // a limit change is a permission change too (review M1: the hash covers limits)
  const limited = structuredClone(explicit);
  limited.limits = { timeout: '10s' };
  assert.equal(explainChanges(doc(explicit), doc(limited))[0].change, 'permission');
});

test('TestPR06_sync_and_check: sync prints the diff; check reports permission vs metadata against the base ref', () => {
  const root = makeRepo();
  try {
    const plugin = (yaml) => {
      write(root, 'plugins/assets/plugin.yaml', yaml);
      write(root, 'plugins/assets/backend/backend.go', 'package backend\n');
    };
    plugin(fs.readFileSync(path.join(FIX, 'assets_explicit.yaml'), 'utf8'));
    sync(root, { genApi: false, log: quiet });
    const first = read(root, 'plugins.capabilities.json');
    // the profile form of the same set: snapshot byte-identical, nothing to approve
    plugin(fs.readFileSync(path.join(FIX, 'assets_use.yaml'), 'utf8'));
    const lines = [];
    const log = { log: (s) => lines.push(s), warn() {} };
    sync(root, { genApi: false, log });
    assert.equal(read(root, 'plugins.capabilities.json'), first);
    assert.match(lines.join('\n'), /up to date|updated plugins\/assets\/manifest\.go|plugins\.lock/);
    assert.doesNotMatch(lines.join('\n'), /re-approval/);
    // a bundle dropped: sync names the removed views with their risk
    plugin(fs.readFileSync(path.join(FIX, 'assets_use.yaml'), 'utf8').replace('    - iam.membership\n', ''));
    lines.length = 0;
    sync(root, { genApi: false, log });
    const out = lines.join('\n');
    assert.match(out, /assets: permission change, re-approval needed/);
    assert.match(out, /- core_read: group_member_counts {2}\[L2\]/);
    // check --base: markdown report from git
    const git = (...a) => {
      const r = spawn('git', a, root);
      assert.equal(r.status, 0, r.stderr);
    };
    write(root, 'plugins.capabilities.json', first);
    git('init', '-q');
    git('-c', 'user.email=t@e', '-c', 'user.name=t', 'add', 'plugins.capabilities.json');
    git('-c', 'user.email=t@e', '-c', 'user.name=t', 'commit', '-qm', 'base');
    sync(root, { genApi: false, log: quiet });
    const { markdown, changes } = capabilityReport(root, 'HEAD');
    assert.equal(changes[0].change, 'permission');
    assert.match(markdown, /`- core_read: group_member_counts {2}\[L2\]`/);
  } finally {
    rm(root);
  }
});

test('TestPR06_loadPlugins: declared profile is kept for display, the manifest is expanded', () => {
  const root = makeRepo();
  try {
    write(root, 'plugins/helpdesk/plugin.yaml', fs.readFileSync(path.join(FIX, 'standard_use.yaml'), 'utf8'));
    write(root, 'plugins/helpdesk/backend/backend.go', 'package backend\n');
    const [p] = loadPlugins(root);
    assert.deepEqual(p.errors, []);
    assert.deepEqual(p.declared, { profile: 'standard@1', use: ['notify.send', 'iam.directory'] });
    assert.equal(p.manifest.capabilities.use, undefined);
    assert.deepEqual(p.manifest.capabilities.core_read, ['users_public', 'users_directory']);
    write(root, 'plugins/helpdesk/plugin.yaml', fs.readFileSync(path.join(FIX, 'standard_use.yaml'), 'utf8') + 'limits: {timeout: 30}\n');
    assert.match(loadPlugins(root)[0].errors.join(), /\$\.limits\.timeout: must be string, got integer/);
  } finally {
    rm(root);
  }
});
