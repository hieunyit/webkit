#!/usr/bin/env node
// ARC-08: release-consistency gate (docs/adr/ADR-release-state.md). "Version X is released" means the git tag vX
// exists; everything is derived from that and from the files, there is no stored state. Checks only, writes nothing.
//
//   node check-release-state.mjs --pr          pull requests: one target version everywhere, and no claim of a release
//                                              that has no tag
//   node check-release-state.mjs --tag vX.Y.Z  push of a tag, before the image is published: the tree is that release
//   [--root <dir>]                             repository root (default: this checkout)
import { execFileSync } from 'node:child_process';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { parseArgs } from 'node:util';

const CHART = 'deploy/helm/webkit/Chart.yaml';
const SCAFFOLD = 'tools/create-webkit-app/index.mjs';
const SEMVER = /^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/;

/** Versions of the `## [X] - <date>` sections of a CHANGELOG. */
export const datedVersions = (changelog) =>
  [...changelog.matchAll(/^##[ \t]+\[?v?(\d+\.\d+\.\d+[\w.+-]*)\]?[^\n]*?\b\d{4}-\d{2}-\d{2}\b/gm)].map((m) => m[1]);

const chartValue = (chart, key) => new RegExp(`^${key}:[ \\t]*["']?([^"'\\s#]+)`, 'm').exec(chart)?.[1];

/** Changesets whose frontmatter names a package: the next "changeset version" would move the packages. */
export function bumpingChangesets(root) {
  const dir = join(root, 'web/.changeset');
  if (!existsSync(dir)) return [];
  return readdirSync(dir)
    .filter((file) => file.endsWith('.md') && file !== 'README.md')
    .sort()
    .filter((file) => /^---[ \t]*\r?\n(?!---)/.test(readFileSync(join(dir, file), 'utf8')))
    .map((file) => `web/.changeset/${file}`);
}

/** Every place that carries the target version, as [where, version]. */
async function versions(root) {
  const read = (path) => readFileSync(join(root, path), 'utf8');
  const json = (path) => JSON.parse(read(path));
  const chart = read(CHART);
  const found = [
    [`${CHART} version`, chartValue(chart, 'version')],
    [`${CHART} appVersion`, chartValue(chart, 'appVersion')],
  ];
  const manifests = readdirSync(join(root, 'web/packages'))
    .sort()
    .map((dir) => `web/packages/${dir}/package.json`);
  for (const path of [...manifests, 'tools/create-webkit-app/package.json']) {
    const manifest = json(path);
    found.push([path, manifest.version]);
    for (const [name, range] of Object.entries(manifest.dependencies ?? {})) {
      if (name.startsWith('@hieunyit/webkit-')) found.push([`${path} dependencies.${name}`, range]);
    }
  }
  const scaffold = await import(pathToFileURL(join(root, SCAFFOLD)).href);
  const options = scaffold.parseArgs(['release-check']);
  found.push([`${SCAFFOLD} default --webkit-version`, options.webkitVersion.replace(/^v/, '')]);
  return { found, scaffold, options };
}

/** Returns the list of problems; empty means consistent. `tag` selects the tag mode, `tags` are the existing ones. */
export async function check(root, { tag, tags = [] } = {}) {
  const problems = [];
  const { found, scaffold, options } = await versions(root);
  const target = found.find(([where]) => where.endsWith('appVersion'))?.[1];
  if (!target || !SEMVER.test(target)) return [`${CHART} appVersion is missing or not a version: ${target}`];
  for (const [where, version] of found) {
    if (version !== target) problems.push(`${where} is ${version}, ${CHART} appVersion is ${target}`);
  }

  // What a generated app asks npm for (^X.Y.Z) must accept the target version.
  const web = JSON.parse(scaffold.buildFiles(options)['web/package.json']);
  for (const [name, range] of Object.entries(web.dependencies ?? {})) {
    if (!name.startsWith('@hieunyit/webkit-')) continue;
    const major = /^\^(\d+)\./.exec(range)?.[1];
    if (major !== target.split('.')[0]) problems.push(`${SCAFFOLD} generates ${name} ${range}, which excludes ${target}`);
  }

  const changelog = readFileSync(join(root, 'CHANGELOG.md'), 'utf8');
  if (tag !== undefined) {
    if (tag !== `v${target}`) problems.push(`tag ${tag} does not match the version of the tree, ${target}`);
    if (!datedVersions(changelog).includes(target)) {
      problems.push(`CHANGELOG.md has no dated "## [${target}] - YYYY-MM-DD" section`);
    }
    for (const file of bumpingChangesets(root)) {
      problems.push(`${file} still bumps a version: run "changeset version" (not for 1.0.0, docs/en/RELEASING.md §4)`);
    }
    return problems;
  }

  // The release PR dates the section of the target version and is merged before its tag: the tag is then put on the
  // merge commit, which is on master (docs/en/RELEASING.md §4). Only that version may be dated without a tag; an older
  // dated version, or a release link, still needs one.
  const linked = [...changelog.matchAll(/releases\/tag\/v(\d+\.\d+\.\d+[\w.+-]*)/g)].map((m) => m[1]);
  const dated = datedVersions(changelog).filter((version) => version !== target);
  for (const version of new Set([...dated, ...linked])) {
    if (!tags.includes(`v${version}`)) {
      problems.push(`CHANGELOG.md presents ${version} as released (date or release link) but there is no git tag v${version}`);
    }
  }
  if (!tags.includes(`v${target}`) && scaffold.releaseGate(options, false).ok) {
    problems.push(`${SCAFFOLD} generates an app for the untagged v${target} without --webkit-ref or --webkit-path`);
  }
  return problems;
}

async function main() {
  const { values } = parseArgs({
    options: { pr: { type: 'boolean' }, tag: { type: 'string' }, root: { type: 'string' } },
  });
  if (Boolean(values.pr) === (values.tag !== undefined)) {
    throw new Error('usage: check-release-state.mjs (--pr | --tag vX.Y.Z) [--root <dir>]');
  }
  const root = resolve(values.root ?? fileURLToPath(new URL('../..', import.meta.url)));
  // Needs the tags in the checkout (actions/checkout with fetch-depth: 0); a missing tag fails closed.
  const tags = values.pr
    ? execFileSync('git', ['-C', root, 'tag', '--list', 'v*'], { encoding: 'utf8' }).split('\n').filter(Boolean)
    : [];
  const problems = await check(root, { tag: values.tag, tags });
  for (const p of problems) console.error(`release-check: ${p}`);
  if (problems.length) {
    console.error(`release-check: ${problems.length} problem(s); see docs/adr/ADR-release-state.md and docs/en/RELEASING.md.`);
    process.exitCode = 1;
  } else {
    console.log(`release-check: consistent (${values.tag ?? `tags: ${tags.join(', ') || 'none'}`}).`);
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) await main();
