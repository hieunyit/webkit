// Which plugin a per-plugin command (explain, doctor, preflight, dev, add capability) works on, and its loaded state.
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { loadPlugins, pluginDirs } from './manifest.mjs';
import { capabilitiesJson, CAPS_FILE } from './gen.mjs';
import { problem } from './problems.mjs';

/**
 * The plugin id: the argument, else the plugin directory the command runs in (plugins/<id>/...). Errors list the
 * plugins of the repo.
 */
export function resolvePluginId(root, arg, cwd = process.cwd()) {
  const ids = pluginDirs(root);
  const known = ids.length ? `plugins: ${ids.join(', ')}` : 'no plugin yet: webkit-plugin new <id>';
  if (arg) {
    if (!ids.includes(arg)) throw problem('WEBKIT-CLI-001', `no plugin "${arg}" in plugins/`, { hint: known });
    return arg;
  }
  const rel = path.relative(path.join(root, 'plugins'), path.resolve(cwd));
  const first = rel.split(path.sep)[0];
  if (rel && !rel.startsWith('..') && !path.isAbsolute(rel) && ids.includes(first)) return first;
  throw problem('WEBKIT-CLI-002', 'which plugin? name it, or run the command inside plugins/<id>/', { hint: `--plugin <id> (${known})` });
}

/** Every plugin loaded (never throws) and the one named id. */
export function loadTarget(root, id) {
  const all = loadPlugins(root);
  return { all, p: all.find((x) => x.id === id) };
}

/** The capability snapshot entry (plugins.capabilities.json form) of a loaded, valid plugin. */
export function snapshotEntry(p) {
  return JSON.parse(capabilitiesJson([p])).plugins[p.id];
}

/**
 * plugins.capabilities.json at git ref (default HEAD): the reviewed snapshot an approval_mode git deploy approves.
 * { doc, ref, error }: doc is null when git or the file is not there (a new repo, a new file).
 */
export function gitSnapshot(root, ref = 'HEAD') {
  const r = spawnSync('git', ['show', `${ref}:${CAPS_FILE}`], { cwd: root, encoding: 'utf8' });
  if (r.error) return { doc: null, ref, error: `git: ${r.error.message}` };
  if (r.status !== 0) return { doc: null, ref, error: (r.stderr || '').trim().split('\n')[0] };
  try {
    return { doc: JSON.parse(r.stdout), ref, error: '' };
  } catch (e) {
    return { doc: null, ref, error: `${CAPS_FILE} at ${ref}: ${e.message}` };
  }
}

/** The working-tree plugins.capabilities.json (null when missing). */
export function workingSnapshot(root) {
  const f = path.join(root, CAPS_FILE);
  return fs.existsSync(f) ? JSON.parse(fs.readFileSync(f, 'utf8')) : null;
}
