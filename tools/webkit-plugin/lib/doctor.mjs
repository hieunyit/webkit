// `webkit-plugin doctor <plugin>` (plan v2 §7.1, §7.3): environment, manifest, generated files, lock, approval state
// and common mistakes of one plugin, each with a code, the cause and what to run. Read-only: it never writes a file.
// Performance hints (N+1 and friends) are the analyzer's (`webkit-plugin check`), not repeated here.
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { yaml, rel, missingGoDeps, CliError } from './util.mjs';
import { checkRequires, checkPluginRead } from './manifest.mjs';
import { generatedFiles } from './gen.mjs';
import { expectedLock, readLock, LOCK_FILE } from './lock.mjs';
import { checkSql, isolationOf } from './check.mjs';
import { loadCapabilityCatalog, profileRefs } from './profiles.mjs';
import { approvalHash } from './capabilities.mjs';
import { loadTarget, snapshotEntry, gitSnapshot } from './target.mjs';
import { SDK_USES, DIRECTORY_USE_RE } from './sdk-map.mjs';
import { Report } from './problems.mjs';

const SKIP_DIRS = new Set(['node_modules', 'dist', '.git']);

/** Source files of a plugin (relative paths), tests excluded unless withTests. */
function sources(dir, exts, { withTests = false } = {}) {
  const out = [];
  const walk = (d, prefix) => {
    for (const e of fs.readdirSync(d, { withFileTypes: true })) {
      if (SKIP_DIRS.has(e.name)) continue;
      const r = prefix ? `${prefix}/${e.name}` : e.name;
      if (e.isDirectory()) walk(path.join(d, e.name), r);
      else if (e.isFile() && exts.some((x) => e.name.endsWith(x)) && (withTests || !e.name.endsWith('_test.go'))) out.push(r);
    }
  };
  walk(dir, '');
  return out.sort();
}

/** First "file:line" of re in the files (null when absent). */
function firstMatch(dir, files, re) {
  for (const f of files) {
    const lines = fs.readFileSync(path.join(dir, f), 'utf8').split('\n');
    const i = lines.findIndex((l) => re.test(l) && !/^\s*\/\//.test(l));
    if (i >= 0) return `${f}:${i + 1}`;
  }
  return null;
}

/** "Node >= 20", the yaml package, web tools, a Go toolchain and git. */
export function environment(root, report) {
  report.section('Environment');
  const major = Number(process.versions.node.split('.')[0]);
  if (major < 20) report.error('WEBKIT-ENV-001', `Node.js ${process.versions.node}; the CLI needs 20 or later`, { hint: 'install Node.js 20+ (the version in .nvmrc / CI)' });
  else report.ok(`node ${process.versions.node}`);
  try {
    yaml(root);
    report.ok('yaml package');
  } catch (e) {
    report.error('WEBKIT-ENV-002', e.message, { hint: 'cd web && npm ci' });
  }
  if (fs.existsSync(path.join(root, 'web', 'node_modules', '.bin', 'openapi-typescript'))) report.ok('web/node_modules (openapi-typescript, ESLint)');
  else report.warn('WEBKIT-ENV-002', 'web/node_modules is not installed: sync cannot generate the plugin API types and check cannot run ESLint', { hint: 'cd web && npm ci' });
  const go = goToolchain();
  if (go) report.ok(`Go toolchain: ${go}`);
  else report.warn('WEBKIT-ENV-003', 'neither docker nor go is available: preflight skips the Go build, tests and analyzer (CI still runs them)', { hint: 'install Docker (image golang:1.27) or Go 1.26+' });
  const g = spawnSync('git', ['rev-parse', '--is-inside-work-tree'], { cwd: root, encoding: 'utf8' });
  if (g.status === 0) report.ok('git work tree');
  else report.warn('WEBKIT-ENV-004', 'not a git work tree: the approval state against the reviewed snapshot cannot be shown', { hint: 'run inside the git checkout' });
}

/** 'docker' | 'local' | '' : the Go toolchain preflight would use (WEBKIT_PLUGIN_GO forces one). */
export function goToolchain(prefer = process.env.WEBKIT_PLUGIN_GO || '') {
  const docker = () => spawnSync('docker', ['version', '--format', '{{.Server.Version}}'], { encoding: 'utf8', timeout: 10000 }).status === 0;
  const local = () => spawnSync('go', ['version'], { encoding: 'utf8', timeout: 10000 }).status === 0;
  if (prefer === 'docker') return docker() ? 'docker' : '';
  if (prefer === 'local') return local() ? 'local' : '';
  if (prefer === 'none') return '';
  if (docker()) return 'docker';
  return local() ? 'local' : '';
}

function manifestChecks(root, id, all, p, report) {
  report.section('Manifest');
  if (p.errors.length) {
    for (const e of p.errors) {
      const hint = /capabilities\.use|profile/.test(e) ? 'webkit-plugin capabilities list' : /webkit_compat/.test(e) ? 'widen webkit_compat or upgrade the core' : `fix plugins/${id}/plugin.yaml (schema: tools/webkit-plugin/plugin.schema.json)`;
      report.error('WEBKIT-MANIFEST-001', e, { hint });
    }
    return false;
  }
  const iso = isolationOf(p);
  report.ok(`plugins/${id}/plugin.yaml is valid (isolation ${iso}${p.declared.profile ? `, profile ${p.declared.profile}` : ''})`);
  const req = checkRequires(all);
  const mine = [...req.errors, ...checkPluginRead(all)].filter((e) => e.includes(`plugins/${id}/`) || e.includes(` ${id} `) || e.includes(`${id} ->`));
  for (const e of mine) report.error('WEBKIT-MANIFEST-001', e, { hint: 'add the plugin it needs to plugins/, or drop it from requires / plugin_read' });
  if (p.declared.profile && !p.declared.use.length) {
    report.info('', `profile ${p.declared.profile} with an empty capabilities.use grants nothing`, { hint: 'webkit-plugin add capability <bundle> (webkit-plugin capabilities list)' });
  }
  const others = all.filter((x) => x.id !== id && x.errors.length).map((x) => x.id);
  if (others.length) report.warn('WEBKIT-MANIFEST-001', `other plugins are invalid (${others.join(', ')}): sync and check fail for the whole repo`, { hint: `webkit-plugin doctor ${others[0]}` });
  return !mine.length;
}

/** plugin.yaml dependencies that the project's go.mod does not require yet: `go build` would fail on them. */
function goModChecks(root, id, p, report) {
  const deps = p.manifest.dependencies || [];
  if (!deps.length || !fs.existsSync(path.join(root, 'go.mod'))) return;
  report.section('Go module');
  const missing = missingGoDeps(root, deps);
  if (missing.length) {
    report.warn('WEBKIT-ENV-005', `go.mod does not require ${missing.join(', ')} (dependencies of plugins/${id}/plugin.yaml): go build fails`, { hint: 'go mod tidy' });
  } else report.ok('go.mod requires the plugin dependencies');
}

function generatedChecks(root, id, all, p, report) {
  report.section('Generated files and lock');
  if (all.some((x) => x.errors.length)) {
    report.skip('generated files: not checked while a manifest is invalid');
    return;
  }
  const files = generatedFiles(root, all);
  const stale = [...files].filter(([f, c]) => !fs.existsSync(f) || fs.readFileSync(f, 'utf8') !== c).map(([f]) => rel(root, f));
  if (stale.length) {
    report.error('WEBKIT-GEN-001', `out of date: ${stale.join(', ')}`, { hint: 'webkit-plugin sync (never edit generated files by hand), then commit the result' });
  } else report.ok('generated files up to date (manifest.go, plugins_gen.*, workspaces, plugins.capabilities.json)');
  const webLock = path.join(root, 'web', 'package-lock.json');
  if (p.hasFrontend && fs.existsSync(webLock) && !JSON.parse(fs.readFileSync(webLock, 'utf8')).packages?.[`../plugins/${id}/frontend`]) {
    report.error('WEBKIT-GEN-001', `web/package-lock.json has no workspace ../plugins/${id}/frontend`, { hint: 'cd web && npm install --no-audit --no-fund (then commit web/package-lock.json)' });
  }
  const { lock, errors } = expectedLock(root, all);
  const cur = readLock(root).plugins[id];
  if (errors.some((e) => e.startsWith(`plugins/${id}:`))) {
    report.error('WEBKIT-LOCK-001', errors.find((e) => e.startsWith(`plugins/${id}:`)), { hint: 'a pinned plugin must not change: re-run webkit-plugin add <url>@<ref> --force, or set its source to "local" in plugins.lock to fork it deliberately' });
  } else if (!cur || cur.tree_sha256 !== lock.plugins[id].tree_sha256) {
    report.error('WEBKIT-LOCK-001', `${LOCK_FILE} does not match plugins/${id}/ (files changed since the last sync)`, { hint: 'webkit-plugin sync' });
  } else report.ok(`${LOCK_FILE} matches plugins/${id}/ (${cur.source})`);
}

function approvalChecks(root, id, p, report, base) {
  report.section('Approval');
  const entry = snapshotEntry(p);
  const git = gitSnapshot(root, base);
  const approved = git.doc?.plugins?.[id];
  if (!git.doc) report.info('', `no reviewed snapshot at ${base} (${git.error})`);
  else if (!approved) report.info('WEBKIT-APPROVAL-001', `plugin ${id} is not in plugins.capabilities.json at ${base}: it is approved by the review of its first merge`, { hint: `webkit-plugin explain ${id}` });
  else if (approvalHash(approved, id) !== approvalHash(entry, id)) {
    report.info('WEBKIT-APPROVAL-001', `the effective capabilities differ from ${base}: CODEOWNERS review, and admins re-approve after deploy`, { hint: `webkit-plugin explain ${id}` });
  } else report.ok(`effective capabilities unchanged since ${base} (no re-approval)`);
}

function sqlChecks(root, p, report) {
  report.section('SQL');
  const warnings = [];
  try {
    checkSql(root, [p], { log: { warn: (m) => warnings.push(m), log: () => {} } });
    report.ok('plugin SQL passes the scan of webkit-plugin check');
  } catch (e) {
    if (!(e instanceof CliError)) throw e;
    for (const l of e.message.split('\n')) report.error('WEBKIT-SQL-001', l, { hint: 'only the plugin schema; no DO/EXECUTE/$$, core.*, roles, search_path (docs/en/guides/plugins.md, check)' });
  }
  for (const w of warnings) report.warn('WEBKIT-SQL-001', w.replace(/^warning: /, ''));
}

/** Capabilities used by the code but not declared, and Directory SDK misuse. */
function codeChecks(root, id, p, report) {
  report.section('Code and capabilities');
  const cat = loadCapabilityCatalog();
  const coreRead = new Set(p.manifest.capabilities.core_read || []);
  const goFiles = sources(p.dir, ['.go']);
  const sqlFiles = [...goFiles, ...sources(p.dir, ['.sql'])];
  const profile = p.declared.profile || 'none';
  let found = 0;
  for (const u of SDK_USES) {
    const at = firstMatch(p.dir, goFiles, u.re);
    if (!at) continue;
    found++;
    if (u.anyOf.some((v) => coreRead.has(v))) continue;
    const bundleOk = u.bundle && profileRefs(cat).some((r) => r === p.declared.profile && cat.profiles[r].bundles[u.bundle]);
    const add = bundleOk ? u.bundle : u.anyOf[0];
    report.error('WEBKIT-PERM-002', `plugin "${id}" cannot ${u.what} (plugins/${id}/${at}): needs core_read ${u.anyOf.join(' or ')}; current profile ${profile}`, {
      hint: `webkit-plugin add capability ${add}${p.declared.profile || !u.bundle ? '' : `  (or with a profile: webkit-plugin add capability ${u.bundle} --profile standard@1)`}`,
    });
  }
  for (const f of sqlFiles) {
    const text = fs.readFileSync(path.join(p.dir, f), 'utf8');
    for (const name of new Set([...text.matchAll(/\bcore_api\.([a-z_][a-z0-9_]*)/g)].map((m) => m[1]))) {
      found++;
      const view = cat.core_read[name] ? name : cat.functions?.[name]?.capability.startsWith('core_read:') ? cat.functions[name].capability.slice(10) : '';
      if (view) {
        if (!coreRead.has(view)) {
          report.error('WEBKIT-PERM-001', `plugins/${id}/${f} reads core_api.${name}, which needs core_read ${view} (not declared)`, { hint: `webkit-plugin add capability ${view}` });
        }
        continue;
      }
      const fn = cat.functions?.[name];
      if (fn) {
        const v = p.manifest.capabilities[fn.capability];
        if (!(Array.isArray(v) ? v.length : v)) {
          report.error('WEBKIT-PERM-001', `plugins/${id}/${f} calls core_api.${name}, which needs capabilities.${fn.capability}`, { hint: `webkit-plugin capabilities describe ${name}` });
        }
        continue;
      }
      report.error('WEBKIT-PERM-001', `plugins/${id}/${f} names core_api.${name}, which is not in the core_api catalog`, { hint: 'webkit-plugin capabilities list' });
    }
  }
  const dirAt = firstMatch(p.dir, goFiles, DIRECTORY_USE_RE);
  if (dirAt) {
    found++;
    if (!firstMatch(p.dir, goFiles, /\.Available\(\)/)) {
      report.warn('WEBKIT-SDK-002', `plugins/${id}/${dirAt} uses the Directory SDK without Directory.Available(): Deps.Directory is zero in testkit.NewWithDB and in core components (a nil reader panics)`, {
        hint: 'if !m.deps.Directory.Available() { ... } before the call (module.LoadUsers / UserNames return an error instead of panicking)',
      });
    }
  }
  if (!found) report.ok('no core_api / Directory SDK use in the plugin code');
  else if (!report.items.some((i) => i.kind === 'problem' && /^WEBKIT-(PERM|SDK)/.test(i.code))) report.ok('every core_api / SDK use is covered by a declared capability');
}

/** Runs every check of one plugin; returns the Report (report.failed: errors found). */
export function doctor(root, id, { base = 'HEAD', env = true } = {}) {
  const report = new Report();
  if (env) environment(root, report);
  const { all, p } = loadTarget(root, id);
  const valid = manifestChecks(root, id, all, p, report);
  if (!p.errors.length) {
    goModChecks(root, id, p, report);
    generatedChecks(root, id, all, p, report);
    approvalChecks(root, id, p, report, base);
    sqlChecks(root, p, report);
    codeChecks(root, id, p, report);
  }
  report.valid = valid && !p.errors.length;
  return report;
}
