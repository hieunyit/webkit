// Shared helpers: repo layout, YAML loading (no bundled dependency), hashing, file writes.
import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

export const TOOL_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

/**
 * An error the CLI reports without a stack trace. code (WEBKIT-<AREA>-<NNN>, lib/problems.mjs), hint (what to run or
 * change) and docs (a guide path) are optional: errors without them print as before (`webkit-plugin: <message>`).
 */
export class CliError extends Error {
  constructor(message, { code = '', hint = '', docs = '' } = {}) {
    super(message);
    this.code = code;
    this.hint = hint;
    this.docs = docs;
  }
}

/** Repo root: --root, $WEBKIT_ROOT, or the nearest ancestor of cwd with go.mod + web/package.json. */
export function findRoot(start = process.cwd()) {
  if (process.env.WEBKIT_ROOT) return path.resolve(process.env.WEBKIT_ROOT);
  let dir = path.resolve(start);
  for (;;) {
    if (fs.existsSync(path.join(dir, 'go.mod')) && fs.existsSync(path.join(dir, 'web', 'package.json'))) return dir;
    const up = path.dirname(dir);
    if (up === dir) throw new CliError('cannot find the webkit project root (go.mod + web/package.json); pass --root');
    dir = up;
  }
}

let yamlLib;
/**
 * The `yaml` package (already a devDependency of web/). Resolved from tools/webkit-plugin/node_modules first,
 * then from web/node_modules, so the CLI itself needs no install step inside a webkit checkout.
 */
export function yaml(root) {
  if (yamlLib) return yamlLib;
  const tries = [path.join(TOOL_DIR, 'package.json')];
  if (root) tries.push(path.join(root, 'web', 'package.json'));
  tries.push(path.join(TOOL_DIR, '..', '..', 'web', 'package.json')); // the webkit checkout this tool lives in
  for (const from of tries) {
    try {
      yamlLib = createRequire(from)('yaml');
      return yamlLib;
    } catch {
      /* next */
    }
  }
  const web = path.join(TOOL_DIR, '..', '..', 'web');
  throw new CliError(`the "yaml" package is missing: run \`npm ci --prefix ${TOOL_DIR} --ignore-scripts\` (or \`npm ci\` in ${path.resolve(web)})`);
}

export function goModulePath(root) {
  const m = /^module\s+(\S+)/m.exec(fs.readFileSync(path.join(root, 'go.mod'), 'utf8'));
  if (!m) throw new CliError('go.mod has no module line');
  return m[1];
}

/**
 * The `dependencies` of a plugin.yaml that <root>/go.mod does not require (text parse, no `go` run): [] when there is
 * no go.mod. A dependency may be a package path inside a required module; `/vN` is a different module.
 */
export function missingGoDeps(root, dependencies = []) {
  const file = path.join(root, 'go.mod');
  if (!Array.isArray(dependencies) || !dependencies.length || !fs.existsSync(file)) return [];
  const have = [];
  let block = false;
  for (const raw of fs.readFileSync(file, 'utf8').split('\n')) {
    const line = raw.replace(/\/\/.*$/, '').trim();
    if (block) {
      if (line === ')') block = false;
      else if (line) have.push(line.split(/\s+/)[0]);
    } else if (/^require\s*\($/.test(line)) block = true;
    else {
      const m = /^require\s+(\S+)\s+\S+$/.exec(line);
      if (m) have.push(m[1]);
    }
  }
  const mods = have.map((m) => m.replace(/^"|"$/g, ''));
  const own = /^module\s+(\S+)/m.exec(fs.readFileSync(file, 'utf8'))?.[1];
  if (own) mods.push(own);
  const provides = (mod, dep) => dep === mod || (dep.startsWith(`${mod}/`) && !/^v\d+(\/|$)/.test(dep.slice(mod.length + 1)));
  return dependencies.filter((d) => !mods.some((m) => provides(m, String(d))));
}

/**
 * Core version for webkit_compat (Go and npm share the version in 1.x), first found of:
 *   1. $WEBKIT_CORE_VERSION;
 *   2. web/packages/webkit-core/package.json (the webkit checkout itself);
 *   3. go.mod `replace github.com/hieunyit/webkit => <dir>`: <dir>/web/packages/webkit-core/package.json
 *      (a create-webkit-app project built against a local checkout);
 *   4. web/node_modules/@hieunyit/webkit-core/package.json (a project that installed the npm packages);
 *   5. go.mod `require github.com/hieunyit/webkit vX.Y.Z` (a project before `npm install`).
 */
export function coreVersion(root) {
  if (process.env.WEBKIT_CORE_VERSION) return process.env.WEBKIT_CORE_VERSION;
  const pkgVersion = (p) => (fs.existsSync(p) ? JSON.parse(fs.readFileSync(p, 'utf8')).version : '');
  const corePkg = (dir) => path.join(dir, 'web', 'packages', 'webkit-core', 'package.json');
  let v = pkgVersion(corePkg(root));
  if (v) return v;
  const gomodFile = path.join(root, 'go.mod');
  const gomod = fs.existsSync(gomodFile) ? fs.readFileSync(gomodFile, 'utf8') : '';
  const rep = /^\s*replace\s+github\.com\/hieunyit\/webkit(?:\s+v\S+)?\s+=>\s+(\S+)\s*$/m.exec(gomod);
  if (rep && (rep[1].startsWith('.') || path.isAbsolute(rep[1]))) {
    v = pkgVersion(corePkg(path.resolve(root, rep[1])));
    if (v) return v;
  }
  v = pkgVersion(path.join(root, 'web', 'node_modules', '@hieunyit', 'webkit-core', 'package.json'));
  if (v) return v;
  const req = /^\s*(?:require\s+)?github\.com\/hieunyit\/webkit\s+v(\d+\.\d+\.\d+)(?:[-+]\S*)?(?:\s*\/\/.*)?$/m.exec(gomod);
  if (req) return req[1];
  throw new CliError('cannot determine the webkit core version; set WEBKIT_CORE_VERSION');
}

export const sha256 = (buf) => crypto.createHash('sha256').update(buf).digest('hex');

export const rel = (root, p) => path.relative(root, p).split(path.sep).join('/');

/** Writes only when the content differs; returns true when written. */
export function writeIfChanged(file, content) {
  if (fs.existsSync(file) && fs.readFileSync(file, 'utf8') === content) return false;
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, content);
  return true;
}

/** JSON with sorted object keys (deterministic output for lock/capability files). */
export function stableJSON(v) {
  const sort = (x) => {
    if (Array.isArray(x)) return x.map(sort);
    if (x && typeof x === 'object') {
      return Object.fromEntries(Object.keys(x).sort().map((k) => [k, sort(x[k])]));
    }
    return x;
  };
  return JSON.stringify(sort(v), null, 2) + '\n';
}

export function camel(id) {
  return id.replace(/_([a-z0-9])/g, (_, c) => c.toUpperCase());
}

export function pascal(id) {
  const c = camel(id);
  return c[0].toUpperCase() + c.slice(1);
}
