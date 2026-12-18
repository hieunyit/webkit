// PR-11: add capability edits plugin.yaml in place (comments, order, quoting kept) or refuses without writing.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { yaml } from '../lib/util.mjs';
import { editManifest, yamlScalar } from '../lib/manifest-edit.mjs';

const Y = yaml();
const BASE = `# top comment
id: demo # trailing
name: {vi: Demo, en: Demo}
version: 1.0.0
description:
  en: A long description line that a YAML round trip would fold because it is longer than eighty characters wide
isolation: isolated
tier: standard
limits:
  timeout: 10s
capabilities:
  # routes comment
  routes: [/demo]
  permissions: ["demo:*"]
  jobs:
    - demo.one # keep me
  notify: false
`;

test('appends to flow and block lists and adds keys; nothing else changes', () => {
  const out = editManifest(Y, BASE, [
    { op: 'append', path: ['capabilities', 'permissions'], value: 'demo:extra' },
    { op: 'append', path: ['capabilities', 'jobs'], value: 'demo.two' },
    { op: 'append', path: ['capabilities', 'use'], value: 'iam.groups' },
    { op: 'set', path: ['profile'], value: 'internal@1', after: 'tier' },
    { op: 'set', path: ['capabilities', 'notify'], value: true },
  ]);
  assert.equal(
    out,
    BASE.replace('["demo:*"]', '["demo:*", "demo:extra"]')
      .replace('    - demo.one # keep me\n', '    - demo.one # keep me\n    - demo.two\n')
      .replace('tier: standard\n', 'tier: standard\nprofile: internal@1\n')
      .replace('  notify: false\n', '  notify: true\n  use: [iam.groups]\n'),
  );
  assert.equal(editManifest(Y, out, [{ op: 'append', path: ['capabilities', 'use'], value: 'iam.groups' }]), out, 'idempotent');
});

test('creates the capabilities block when missing', () => {
  const out = editManifest(Y, 'id: demo\nversion: 1.0.0\n', [{ op: 'append', path: ['capabilities', 'core_read'], value: 'groups_public' }]);
  assert.equal(out, 'id: demo\nversion: 1.0.0\ncapabilities:\n  core_read: [groups_public]\n');
});

test('refuses what it cannot edit in place (WEBKIT-MANIFEST-002)', () => {
  const flow = 'id: demo\ncapabilities: {routes: [/demo]}\n';
  assert.throws(() => editManifest(Y, flow, [{ op: 'append', path: ['capabilities', 'use'], value: 'iam.groups', hint: 'by hand' }]), (e) => e.code === 'WEBKIT-MANIFEST-002' && e.hint === 'by hand');
  assert.throws(() => editManifest(Y, 'id: demo\ncapabilities:\n  routes: /demo\n', [{ op: 'append', path: ['capabilities', 'routes'], value: '/x' }]), /not a list/);
});

test('scalars are quoted when plain YAML would change their meaning', () => {
  assert.equal(yamlScalar('iam.groups'), 'iam.groups');
  assert.equal(yamlScalar('demo:*'), '"demo:*"');
  assert.equal(yamlScalar('yes'), '"yes"');
  assert.equal(yamlScalar(true), 'true');
});
