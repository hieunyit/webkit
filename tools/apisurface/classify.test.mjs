import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

import { classify, isApproved } from './classify.mjs';

const BASE = `# header
func Do(string) error
type Options comparable struct
field Options.Name string
[impl:user] type Module interface
[impl:user] ifacemethod Module.Name() string
[impl:framework] type Router interface
[impl:framework] ifacemethod Router.Get(string)
[exp] [impl:framework] type Machines interface
[exp] [impl:framework] ifacemethod Machines.Revoke() error
[exp] func Young(int)
`;

const reasons = (head) => classify(BASE, head).map((b) => b.reason);
const without = (line) => BASE.replace(`${line}\n`, '');

test('removing or changing a declaration is breaking', () => {
  assert.deepEqual(reasons(without('func Do(string) error')), ['removed or changed']);
  assert.deepEqual(reasons(BASE.replace('func Do(string) error', 'func Do(string, int) error')), ['removed or changed']);
  assert.deepEqual(reasons(BASE.replace('field Options.Name string', 'field Options.Name int')), ['removed or changed']);
  assert.deepEqual(reasons(without('[impl:framework] ifacemethod Router.Get(string)')), ['removed or changed']);
  assert.equal(reasons('').length, 7); // the three [exp] lines may go
});

test('adding declarations is compatible', () => {
  const head = `${BASE}func More()
field Options.Extra string
[impl:user] type Optional interface
[impl:user] ifacemethod Optional.Extra()
`;
  assert.deepEqual(reasons(head), []);
});

test('adding a method: framework interfaces grow, user interfaces do not', () => {
  assert.deepEqual(reasons(`${BASE}[impl:framework] ifacemethod Router.Batch(string)\n`), []);
  assert.deepEqual(reasons(`${BASE}[exp] [impl:framework] ifacemethod Machines.Rotate() error\n`), []);
  assert.deepEqual(reasons(`${BASE}[impl:user] ifacemethod Module.Extra()\n`), [
    'method added to an interface that downstream code implements',
  ]);
  // marking the new method experimental does not help: implementers of the stable interface still break
  assert.equal(reasons(`${BASE}[exp] [impl:user] ifacemethod Module.Extra()\n`).length, 1);
});

test('experimental declarations may change or go; stable ones may not become experimental', () => {
  assert.deepEqual(reasons(without('[exp] func Young(int)')), []);
  assert.deepEqual(reasons(BASE.replace('Machines.Revoke() error', 'Machines.Revoke(int) error')), []);
  assert.deepEqual(reasons(BASE.replace('[exp] func Young', 'func Young')), []);
  assert.deepEqual(reasons(BASE.replace('func Do', '[exp] func Do')), ['a stable declaration became experimental']);
});

test('reclassifying a user interface to hide a new method is refused', () => {
  const head = `${BASE.replaceAll('[impl:user]', '[impl:framework]')}[impl:framework] ifacemethod Module.Extra()\n`;
  assert.ok(reasons(head).includes('method added to an interface that downstream code implements'));
  assert.ok(reasons(head).includes('user-implemented interface reclassified as framework-implemented'));
});

test('approval needs both the label and a new DECISIONS section', () => {
  const base = '# Decisions\n\n## Old\n\ntext\n';
  const approved = (head, labels = ['api-break-approved']) => isApproved(labels, base, head);
  assert.equal(approved(`${base}\n## 2026-01-01: why\n`), true);
  assert.equal(approved(`${base}one more line\n`), false);
  assert.equal(approved(`${base}\n## 2026-01-01: why\n`, ['bug']), false);
});

test('approval: editing an existing heading is not a new section', () => {
  const base = '# Decisions\n\n## Old\n\ntext\n\n## Older\n';
  const approved = (head) => isApproved(['api-break-approved'], base, head);
  assert.equal(approved(base.replace('## Old\n', '## Updated\n')), false, 'renamed');
  assert.equal(approved(base.replace('## Old\n', '## Old \n')), false, 'trailing whitespace');
  assert.equal(approved(base.replace('## Old\n', '##  Old\n')), false, 'spacing');
  assert.equal(approved(`${base}\n## Old\n`), false, 'repeated heading');
  assert.equal(approved('# Decisions\n\n## Older\n\n## Old\n\ntext\n'), false, 'reordered');
  assert.equal(approved(`${base.replace('## Old\n', '## Updated\n')}\n## New\n`), true, 'renamed and added');
});

test('command line: compares the working tree with the merge base', (t) => {
  const repo = mkdtempSync(join(tmpdir(), 'apisurface-'));
  t.after(() => rmSync(repo, { recursive: true, force: true }));
  const git = (...args) =>
    execFileSync('git', ['-c', 'user.name=t', '-c', 'user.email=t@example.invalid', ...args], { cwd: repo });
  const write = (path, text) => {
    mkdirSync(dirname(join(repo, path)), { recursive: true });
    writeFileSync(join(repo, path), text);
  };
  const run = (labels = []) =>
    spawnSync(
      process.execPath,
      [fileURLToPath(new URL('./classify.mjs', import.meta.url)), '--base', 'base', '--dir', 'api', '--generated', 'gen.txt:spec.yaml'],
      { cwd: repo, encoding: 'utf8', env: { ...process.env, PR_LABELS: JSON.stringify(labels) } },
    );
  git('init', '-q');
  write('api/a.txt', 'func Do()\n');
  write('api/gen.txt', 'func Model()\n');
  write('spec.yaml', 'v1\n');
  write('docs/DECISIONS.md', '# Decisions\n');
  git('add', '.');
  git('commit', '-qm', 'base');
  git('branch', 'base');

  assert.equal(run().status, 0);
  write('api/gen.txt', '');
  assert.equal(run().status, 1, 'a generated file that changed without its source fails');
  write('spec.yaml', 'v2\n');
  assert.equal(run().status, 0);
  rmSync(join(repo, 'api/a.txt'));
  assert.equal(run().status, 1, 'a deleted snapshot removes every declaration');
  assert.equal(run(['api-break-approved']).status, 1);
  // --approval (the oasdiff step of ci.yml) answers the same question for the same inputs.
  const approval = (labels) =>
    spawnSync(
      process.execPath,
      [fileURLToPath(new URL('./classify.mjs', import.meta.url)), '--base', 'base', '--approval'],
      { cwd: repo, encoding: 'utf8', env: { ...process.env, PR_LABELS: JSON.stringify(labels) } },
    ).stdout;
  assert.equal(approval(['api-break-approved']), 'approved=false\n');
  write('docs/DECISIONS.md', '# Decisions\n\n## removed Do\n');
  assert.equal(run(['api-break-approved']).status, 0);
  assert.equal(approval(['api-break-approved']), 'approved=true\n');
  assert.equal(approval([]), 'approved=false\n');
});

test('TypeScript: a new required member of an existing type is breaking, an optional one is not', () => {
  const base = 'interface Props\nmember Props label?: string\nfunction Go(_: {…}): void\nparams Go#0\n';
  const add = (line) => classify(base, `${base}${line}\n`).map((b) => b.reason);
  const required = ['required member added to an existing type'];
  assert.deepEqual(add('member Props id: string'), required);
  assert.deepEqual(add('member Props onClick(e: Event): void'), required);
  assert.deepEqual(add('member Go#0 size: number'), required);
  assert.deepEqual(add('member Props id?: string'), []);
  assert.deepEqual(add('member Props [key: string]: unknown'), []);
  assert.deepEqual(add('member Fresh id: string'), [], 'a type that did not exist');
  assert.deepEqual(add('[exp] member Props young: string'), required, 'the owner is stable');
  assert.deepEqual(add('[exp] member Props young?: string'), []);
  const young = '[exp] interface Young\n';
  assert.deepEqual(classify(young, `${young}[exp] member Young id: string\n`), [], 'the owner is experimental');
  assert.deepEqual(classify(base, base.replace('label?: string', 'label: string')).length, 2, 'optional to required');
});
