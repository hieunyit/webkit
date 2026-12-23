// Discovery and validation of plugins/*/plugin.yaml.
import fs from 'node:fs';
import path from 'node:path';
import { yaml, goModulePath, coreVersion, CliError } from './util.mjs';
import { loadSchema, validate } from './schema.mjs';
import { satisfies, parseRange } from './semver.mjs';
import { expandProfile } from './profiles.mjs';

/**
 * Plugin directories under <root>/plugins, sorted. Directories starting with "_" or "." are skipped (test-only
 * fixtures such as plugins/_evil; `go build ./...` skips them the same way).
 */
export function pluginDirs(root) {
  const dir = path.join(root, 'plugins');
  if (!fs.existsSync(dir)) return [];
  return fs
    .readdirSync(dir, { withFileTypes: true })
    .filter((d) => d.isDirectory() && !d.name.startsWith('_') && !d.name.startsWith('.'))
    .map((d) => d.name)
    .sort();
}

/**
 * Loads every plugin: { id, dir, manifest (with defaults, profile bundles expanded), declared ({profile, use} as
 * written), raw, errors[] }. Never throws for a bad plugin; the caller collects errors from all plugins at once.
 */
export function loadPlugins(root) {
  const schema = loadSchema();
  const gomod = goModulePath(root);
  const Y = yaml(root);
  return pluginDirs(root).map((name) => {
    const dir = path.join(root, 'plugins', name);
    const file = path.join(dir, 'plugin.yaml');
    const p = { id: name, dir, manifest: null, raw: '', errors: [] };
    if (!fs.existsSync(file)) {
      p.errors.push(`plugins/${name}: missing plugin.yaml`);
      return p;
    }
    p.raw = fs.readFileSync(file, 'utf8');
    let doc;
    try {
      const parsed = Y.parseDocument(p.raw, { uniqueKeys: true });
      if (parsed.errors.length) throw parsed.errors[0];
      doc = parsed.toJS();
    } catch (e) {
      p.errors.push(`plugins/${name}/plugin.yaml: ${e.message}`);
      return p;
    }
    for (const e of validate(schema, doc ?? {})) p.errors.push(`plugins/${name}/plugin.yaml ${e}`);
    if (p.errors.length) return p;
    // PR-06: capabilities.use -> explicit capabilities, as module.ParseManifest does before anything reads them
    const expanded = expandProfile(doc);
    for (const e of expanded.errors) p.errors.push(`plugins/${name}/plugin.yaml: ${e}`);
    if (p.errors.length) return p;
    p.declared = { profile: doc.profile ?? '', use: doc.capabilities?.use ?? [] };
    p.manifest = withDefaults(expanded.manifest, gomod);
    if (!fs.existsSync(path.join(dir, p.manifest.openapi))) {
      if (doc.openapi) p.errors.push(`plugins/${name}/plugin.yaml: openapi ${doc.openapi} does not exist`);
      p.manifest.openapi = '';
    }
    p.errors.push(...semanticErrors(root, p));
    return p;
  });
}

/** Defaults as module.ParseManifest applies them, plus the in-repo backend package path. */
export function withDefaults(doc, gomod) {
  const m = structuredClone(doc);
  m.requires ??= [];
  m.capabilities ??= {};
  if (!m.capabilities.routes?.length) m.capabilities.routes = [`/${m.id}`];
  m.backend ??= {};
  m.backend.package ??= `${gomod}/plugins/${m.id}/backend`;
  m.backend.constructor ??= 'New';
  m.frontend ??= {};
  m.frontend.entry ??= 'frontend/index.ts';
  m.openapi ??= `api/${m.id}.openapi.yaml`;
  return m;
}

/** Rules the schema cannot express (the Go Validate repeats the capability ones at startup). */
function semanticErrors(root, p) {
  const errs = [];
  const m = p.manifest;
  const at = `plugins/${p.id}/plugin.yaml`;
  const gomod = goModulePath(root);
  if (m.id !== p.id) errs.push(`${at}: id "${m.id}" must equal the directory name "${p.id}"`);
  if (m.id.endsWith('_api')) errs.push(`${at}: id "${m.id}" must not end in _api (schema <id>_api holds a plugin's exports)`);
  if (!m.backend.package.startsWith(`${gomod}/plugins/${p.id}/`)) {
    errs.push(`${at}: backend.package "${m.backend.package}" must be inside plugins/${p.id}/ (${gomod}/plugins/${p.id}/...)`);
  }
  const backendDir = path.join(root, m.backend.package.slice(gomod.length + 1));
  if (!fs.existsSync(backendDir)) errs.push(`${at}: backend.package directory ${path.relative(root, backendDir)} does not exist`);
  if (m.webkit_compat) {
    try {
      parseRange(m.webkit_compat);
      const core = coreVersion(root);
      if (!satisfies(core, m.webkit_compat)) errs.push(`${at}: webkit_compat "${m.webkit_compat}" does not accept the core version ${core}`);
    } catch (e) {
      errs.push(`${at}: webkit_compat: ${e.message}`);
    }
  }
  if (m.requires.includes(m.id)) errs.push(`${at}: requires itself`);
  // yaml.v3 refuses a number for a time.Duration: the server would not start with it
  for (const k of ['timeout', 'statement_timeout', 'lock_timeout', 'idle_in_transaction_timeout']) {
    if (typeof m.limits?.[k] === 'number') errs.push(`${at}: limits.${k}: write a duration string such as "30s" (the Go loader refuses numbers)`);
  }
  const own = (field, sep, vals = []) => {
    const res = m.capabilities.resources || [];
    for (const v of vals) {
      if (!v.startsWith(m.id + sep) && !res.some((r) => v.startsWith(r + sep))) {
        errs.push(`${at}: capabilities.${field}: "${v}" must start with "${m.id}${sep}" or a declared resource`);
      }
    }
  };
  const c = m.capabilities;
  own('permissions', ':', c.permissions);
  own('audit_actions', '.', c.audit_actions);
  own('events_publish', '.', c.events_publish);
  own('jobs', '.', c.jobs);
  own('settings', '.', c.settings);
  const secretPrefix = `WEBKIT_PLUGIN_${m.id.toUpperCase()}_`;
  for (const s of c.secrets || []) {
    if (!s.startsWith(secretPrefix)) errs.push(`${at}: capabilities.secrets: "${s}" must start with ${secretPrefix}`);
    // COR-06, as module.IsPluginDBCredentialEnv: below the prefix of plugin inv it can be the DB credential of inv_x.
    else if (/_DB_(PASSWORD|URL)$/.test(s)) errs.push(`${at}: capabilities.secrets: "${s}" names a plugin database credential (*_DB_PASSWORD, *_DB_URL), which only the core reads`);
  }
  // R1 (plugin-contract §R.1), as module.PluginManifest.Validate
  const iso = m.isolation || 'isolated';
  const mode = m.approval_mode || (iso === 'remote' ? 'ui' : 'git');
  if (iso === 'trusted' && mode !== 'git') errs.push(`${at}: isolation: trusted requires approval_mode: git (approved by the CODEOWNERS review)`);
  if (iso === 'remote' && mode !== 'ui') errs.push(`${at}: isolation: remote requires approval_mode: ui`);
  if (iso !== 'isolated' && (c.plugin_read?.length || c.exports?.length || c.core_references?.length)) {
    errs.push(`${at}: capabilities.plugin_read, exports and core_references are for isolation: isolated only`);
  }
  for (const e of c.plugin_read || []) {
    const [pid] = e.split('.');
    if (pid === m.id) errs.push(`${at}: capabilities.plugin_read: "${e}" names the plugin itself`);
    else if (!m.requires.includes(pid)) errs.push(`${at}: capabilities.plugin_read: "${e}" needs "${pid}" in requires`);
  }
  for (const l of m.backend.csv_lists || []) {
    if (!(c.csv_exports || []).includes(l)) errs.push(`${at}: backend.csv_lists "${l}" is not in capabilities.csv_exports`);
  }
  if (fs.existsSync(path.join(p.dir, 'frontend'))) {
    if (!fs.existsSync(path.join(p.dir, m.frontend.entry))) errs.push(`${at}: frontend.entry ${m.frontend.entry} does not exist`);
    const pkgFile = path.join(p.dir, 'frontend', 'package.json');
    if (!fs.existsSync(pkgFile)) errs.push(`plugins/${p.id}/frontend: missing package.json`);
    else {
      const pkg = JSON.parse(fs.readFileSync(pkgFile, 'utf8'));
      if (pkg.name !== `@webkit-plugin/${p.id}`) errs.push(`plugins/${p.id}/frontend/package.json: name must be "@webkit-plugin/${p.id}"`);
    }
  }
  return errs;
}

/** requires: every target exists; the graph is acyclic. Returns errors and a deterministic topological order. */
export function checkRequires(plugins) {
  const errors = [];
  const byId = new Map(plugins.filter((p) => p.manifest).map((p) => [p.id, p]));
  for (const p of byId.values()) {
    for (const r of p.manifest.requires) {
      if (!byId.has(r)) errors.push(`plugins/${p.id}/plugin.yaml: requires "${r}", which is not in plugins/`);
    }
  }
  const state = new Map();
  const order = [];
  const visit = (id, stack) => {
    if (state.get(id) === 'done') return;
    if (state.get(id) === 'active') {
      errors.push(`requires cycle: ${[...stack.slice(stack.indexOf(id)), id].join(' -> ')}`);
      return;
    }
    state.set(id, 'active');
    for (const r of [...byId.get(id).manifest.requires].sort()) if (byId.has(r)) visit(r, [...stack, id]);
    state.set(id, 'done');
    order.push(id);
  };
  for (const id of [...byId.keys()].sort()) visit(id, []);
  return { errors: [...new Set(errors)], order };
}

/** plugin_read (R1): every "<plugin>.<object>" names a plugin of the tree that lists <object> in capabilities.exports. */
export function checkPluginRead(plugins) {
  const errors = [];
  const byId = new Map(plugins.filter((p) => p.manifest).map((p) => [p.id, p]));
  for (const p of byId.values()) {
    for (const e of p.manifest.capabilities.plugin_read || []) {
      const [pid, obj] = e.split('.');
      const t = byId.get(pid);
      if (t && !(t.manifest.capabilities.exports || []).includes(obj)) {
        errors.push(`plugins/${p.id}/plugin.yaml: capabilities.plugin_read "${e}": plugin ${pid} does not list "${obj}" in capabilities.exports`);
      }
    }
  }
  return errors;
}

/** Loads and validates everything; throws a CliError listing all problems. */
export function loadValid(root) {
  const plugins = loadPlugins(root);
  const errors = plugins.flatMap((p) => p.errors);
  const { errors: reqErrors } = checkRequires(plugins);
  errors.push(...reqErrors, ...checkPluginRead(plugins));
  if (errors.length) throw new CliError(`invalid plugins:\n  - ${errors.join('\n  - ')}`);
  return plugins;
}

export { CliError };
