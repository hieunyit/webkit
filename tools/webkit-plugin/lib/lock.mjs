// plugins.lock: source, ref, commit and the sha256 of each plugin's source tree (PLATFORM-EXT-PLAN 1.9.6).
import fs from 'node:fs';
import path from 'node:path';
import { sha256, stableJSON, CliError } from './util.mjs';

export const LOCK_FILE = 'plugins.lock';

/** Not part of the hashed tree: install/build output that is never committed. */
const EXCLUDED = new Set(['node_modules', 'dist', '.git', 'coverage', 'storybook-static', '.turbo', '.DS_Store']);

/**
 * Deterministic hash of a plugin tree: sha256 over "<sha256(content)> <mode> <path>\n" for every file, sorted by
 * path; mode is 755 for executables, 644 otherwise. Symlinks are refused (they could point outside the tree).
 */
export function treeHash(dir) {
  const lines = [];
  const walk = (d, prefix) => {
    for (const e of fs.readdirSync(d, { withFileTypes: true })) {
      if (EXCLUDED.has(e.name)) continue;
      const abs = path.join(d, e.name);
      const relp = prefix ? `${prefix}/${e.name}` : e.name;
      if (e.isSymbolicLink()) throw new CliError(`${abs}: symlinks are not allowed in plugins`);
      if (e.isDirectory()) walk(abs, relp);
      else if (e.isFile()) {
        const mode = fs.statSync(abs).mode & 0o111 ? '755' : '644';
        lines.push(`${sha256(fs.readFileSync(abs))} ${mode} ${relp}`);
      } else throw new CliError(`${abs}: unsupported file type in a plugin`);
    }
  };
  walk(dir, '');
  lines.sort((a, b) => (a.split(' ')[2] < b.split(' ')[2] ? -1 : 1));
  return 'sha256:' + sha256(lines.join('\n') + '\n');
}

export function readLock(root) {
  const f = path.join(root, LOCK_FILE);
  if (!fs.existsSync(f)) return { lockfileVersion: 1, plugins: {} };
  const lock = JSON.parse(fs.readFileSync(f, 'utf8'));
  if (lock.lockfileVersion !== 1 || typeof lock.plugins !== 'object') throw new CliError(`${LOCK_FILE}: unsupported format`);
  return lock;
}

export const renderLock = (lock) => stableJSON(lock);

/**
 * Expected lock for the current tree. Local plugins (source "local", or not in the lock yet) get their hash
 * refreshed; plugins fetched by `add` keep source/ref/commit/tree_sha256 and a mismatch is an error: their tree
 * must not change after the pinned fetch (re-run `add`, or set source to "local" to fork deliberately).
 */
export function expectedLock(root, plugins, { strict = true } = {}) {
  const old = readLock(root);
  const lock = { lockfileVersion: 1, plugins: {} };
  const errors = [];
  for (const p of plugins) {
    const hash = treeHash(p.dir);
    const prev = old.plugins[p.id];
    if (prev && prev.source && prev.source !== 'local') {
      if (prev.tree_sha256 !== hash && strict) {
        errors.push(`plugins/${p.id}: tree ${hash} does not match ${LOCK_FILE} (${prev.tree_sha256}) pinned from ${prev.source}@${prev.ref}`);
      }
      lock.plugins[p.id] = { ...prev };
    } else {
      lock.plugins[p.id] = { source: 'local', tree_sha256: hash };
    }
  }
  return { lock, errors };
}
