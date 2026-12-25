#!/usr/bin/env node
// ARC-03: classifies the difference between two API surface snapshots (one declaration per line, see
// go/internal/apisurface/surface_test.go). Incompatible changes fail unless the PR has the label
// api-break-approved AND adds a section to docs/DECISIONS.md. No dependencies; also used for the TypeScript surface
// (web/api-surface, ARC-04).
//
//   node classify.mjs --base <git ref> --dir <snapshot dir> [--generated <file>:<source>]...
//   node classify.mjs --base <git ref> --approval    prints "approved=true|false" (for the oasdiff step of ci.yml)
//
// --generated: the snapshot <file> is generated from <source>, which has its own compatibility gate (oasdiff for the
// OpenAPI spec): when <source> changed in this diff, changes of <file> are reported but do not fail.
import { execFileSync } from 'node:child_process';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { parseArgs } from 'node:util';

export const APPROVAL_LABEL = 'api-break-approved';

function parse(text) {
  const entries = new Map();
  for (let line of text.split('\n')) {
    if (line === '' || line.startsWith('#')) continue;
    let exp = false;
    let impl = null;
    if (line.startsWith('[exp] ')) [exp, line] = [true, line.slice(6)];
    const m = /^\[impl:(framework|user)\] /.exec(line);
    if (m) [impl, line] = [m[1], line.slice(m[0].length)];
    entries.set(line, { exp, impl });
  }
  return entries;
}

const interfaceName = (body) => /^type (\w+)(?:\[.*\])? interface$/.exec(body)?.[1];
// TypeScript (web/scripts/api-surface.mjs): `member <owner> <text>` lines under `interface|type|params <owner>`.
const objectName = (body) => /^(?:interface|type|params) ([^\s<=]+)/.exec(body)?.[1];
const requiredMemberOf = (body) => {
  const m = /^member (\S+) (?:readonly )?("[^"]*"|'[^']*'|[\w$]+)(?=[:(<])/.exec(body);
  return m ? { owner: m[1], name: m[2] } : null;
};
const memberOf = (body) => /^(?:ifacemethod (\w+)\.|constraint (\w+) )/.exec(body)?.slice(1).find(Boolean);

/** Returns the incompatible changes between two snapshots of one file, as { line, reason }. */
export function classify(baseText, headText) {
  const base = parse(baseText);
  const head = parse(headText);
  const interfaces = new Map();
  for (const [body, entry] of base) {
    const name = interfaceName(body);
    if (name) interfaces.set(name, entry);
  }
  const objects = new Map();
  for (const [body, entry] of base) {
    const name = objectName(body);
    if (name) objects.set(name, entry);
  }
  const breaking = [];
  for (const [body, was] of base) {
    const now = head.get(body);
    if (!now) {
      if (!was.exp) breaking.push({ line: body, reason: 'removed or changed' });
    } else if (now.exp && !was.exp) {
      breaking.push({ line: body, reason: 'a stable declaration became experimental' });
    } else if (was.impl === 'user' && now.impl === 'framework') {
      breaking.push({ line: body, reason: 'user-implemented interface reclassified as framework-implemented' });
    }
  }
  for (const body of head.keys()) {
    if (base.has(body)) continue;
    // A new member of an interface that already existed breaks its implementers, unless only the framework
    // implements it (or the whole interface is experimental). The kind of the BASE decides.
    const owner = interfaces.get(memberOf(body));
    if (owner && !owner.exp && owner.impl !== 'framework') {
      breaking.push({ line: body, reason: 'method added to an interface that downstream code implements' });
    }
    // A new required member (or prop) of an existing TypeScript object type breaks whoever builds that object. As with
    // interface methods, only the owner being experimental exempts it: marking the member experimental does not help.
    const required = requiredMemberOf(body);
    const object = required && objects.get(required.owner);
    if (object && !object.exp) {
      breaking.push({ line: body, reason: 'required member added to an existing type' });
    }
  }
  return breaking;
}

const headings = (text) => new Set([...text.matchAll(/^## +(.*)$/gm)].map((m) => m[1].trim().replace(/\s+/g, ' ')));

/** A new section is a "## " heading the base file does not have, beyond those that merely replace a removed one. */
export function isApproved(labels, baseDecisions, headDecisions) {
  const before = headings(baseDecisions);
  const after = headings(headDecisions);
  const added = [...after].filter((h) => !before.has(h)).length;
  const removed = [...before].filter((h) => !after.has(h)).length;
  return labels.includes(APPROVAL_LABEL) && added > removed;
}

function main() {
  const { values } = parseArgs({
    options: {
      base: { type: 'string' },
      dir: { type: 'string' },
      generated: { type: 'string', multiple: true, default: [] },
      approval: { type: 'boolean' },
    },
  });
  if (!values.base || Boolean(values.dir) === Boolean(values.approval)) {
    throw new Error('usage: classify.mjs --base <git ref> (--dir <snapshot dir> | --approval)');
  }
  const git = (...args) => execFileSync('git', args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
  const base = git('merge-base', values.base, 'HEAD').trim();
  const approved = () => {
    const file = 'docs/DECISIONS.md';
    const before = git('ls-tree', '--name-only', base, '--', file).trim() ? git('show', `${base}:${file}`) : '';
    const after = existsSync(file) ? readFileSync(file, 'utf8') : '';
    return isApproved(JSON.parse(process.env.PR_LABELS || '[]') ?? [], before, after);
  };
  if (values.approval) {
    console.log(`approved=${approved()}`);
    return;
  }
  const changed = (path) => git('diff', '--name-only', base, '--', path).trim() !== '';
  const dir = values.dir.replace(/\/+$/, '');
  const inBase = git('ls-tree', '--name-only', base, '--', `${dir}/`)
    .split('\n')
    .filter((p) => p.endsWith('.txt'))
    .map((p) => p.slice(dir.length + 1));
  const inHead = existsSync(dir) ? readdirSync(dir).filter((f) => f.endsWith('.txt')) : [];
  const generated = new Map(values.generated.map((g) => g.split(':')));

  let failures = 0;
  for (const file of [...new Set([...inBase, ...inHead])].sort()) {
    const before = inBase.includes(file) ? git('show', `${base}:${dir}/${file}`) : '';
    const after = inHead.includes(file) ? readFileSync(join(dir, file), 'utf8') : '';
    const breaking = classify(before, after);
    if (breaking.length === 0) continue;
    const source = generated.get(file);
    const allowed = source !== undefined && changed(source);
    console.log(`${file}: ${breaking.length} incompatible change(s)${allowed ? `, allowed: generated from ${source}` : ''}`);
    for (const { line, reason } of breaking) console.log(`  ${reason}: ${line}`);
    if (!allowed) failures += breaking.length;
  }
  if (failures === 0) {
    console.log(`API surface ${dir}: no incompatible change.`);
    return;
  }
  if (approved()) {
    console.log(`Approved: label ${APPROVAL_LABEL} and a new docs/DECISIONS.md section.`);
    return;
  }
  console.error(
    `${failures} incompatible public API change(s). Keep the change additive (docs/adr/ADR-interface-evolution.md), ` +
      `or get the PR label ${APPROVAL_LABEL} AND add a "## " section to docs/DECISIONS.md, then push again ` +
      '(re-running the job keeps the old labels).',
  );
  process.exitCode = 1;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) main();
