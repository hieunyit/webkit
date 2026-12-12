// `webkit-plugin add <git-url>@<tag|commit> [--path <subdir>]`: fetch a pinned plugin into plugins/<id>, record
// source/ref/commit/tree_sha256 in plugins.lock, then sync. Branches, short SHAs and HEAD are refused.
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { yaml, CliError } from './util.mjs';
import { treeHash, readLock, renderLock, LOCK_FILE } from './lock.mjs';
import { ID_RE } from './new.mjs';
import { sync } from './sync.mjs';

const SHA_RE = /^[0-9a-f]{40}$/;
const TAG_RE = /^v?\d+\.\d+\.\d+([-+][0-9A-Za-z.+-]+)?$/;

// Allowed sources: https://, ssh:// and scp-like git@host:path. file://, ext::, git://, http:// and local paths are
// refused (a local or ext:: source can read or run anything on the CI runner; http/git have no integrity).
const URL_RES = [/^https:\/\/([^@\s/]+@)?[A-Za-z0-9][A-Za-z0-9.-]*(:\d+)?\/\S+$/, /^ssh:\/\/([A-Za-z0-9._-]+@)?[A-Za-z0-9][A-Za-z0-9.-]*(:\d+)?\/\S+$/, /^git@[A-Za-z0-9][A-Za-z0-9.-]*:[^\s-]\S*$/];

/** Refuses any git URL outside the https://, ssh://, git@ allowlist (allowFile: tests only, never the CLI). */
export function checkSourceURL(url, { allowFile = false } = {}) {
  if (allowFile && /^file:\/\/\/\S+$/.test(url)) return;
  if (!URL_RES.some((re) => re.test(url))) {
    throw new CliError(`git URL "${url}" is not allowed: use https://, ssh:// or git@host:path (file://, ext::, git://, http:// and local paths are refused)`);
  }
}

/** Splits "<url>@<ref>" on the last "@" (ssh URLs such as git@host:x/y.git contain an earlier one). */
export function parseSource(spec, { allowFile = false } = {}) {
  const i = spec.lastIndexOf('@');
  if (i <= 0 || i === spec.length - 1) throw new CliError(`"${spec}": expected <git-url>@<tag|commit>`);
  const url = spec.slice(0, i);
  const ref = spec.slice(i + 1);
  if (url.endsWith(':') || /^[^/]*$/.test(url.replace(/^[a-z+]+:\/\//, ''))) {
    throw new CliError(`"${spec}": expected <git-url>@<tag|commit>`);
  }
  if (!SHA_RE.test(ref) && !TAG_RE.test(ref)) {
    throw new CliError(`ref "${ref}" is not pinned: use a semver tag (v1.2.3) or a full 40-character commit SHA`);
  }
  if (/^-/.test(url) || /\s/.test(url)) throw new CliError(`invalid git URL "${url}"`);
  checkSourceURL(url, { allowFile });
  return { url, ref, kind: SHA_RE.test(ref) ? 'commit' : 'tag' };
}

function gitRun(args, opts = {}, allowFile = false) {
  // GIT_ALLOW_PROTOCOL also covers submodules and redirects git itself would follow.
  const env = { ...process.env, GIT_TERMINAL_PROMPT: '0', GIT_ALLOW_PROTOCOL: allowFile ? 'https:ssh:file' : 'https:ssh' };
  const r = spawnSync('git', args, { encoding: 'utf8', ...opts, env });
  if (r.status !== 0) throw new CliError(`git ${args.join(' ')}: ${(r.stderr || r.stdout || '').trim()}`);
  return r.stdout.trim();
}

/** Fetches url@ref into a fresh temp dir; returns { dir, commit }. The ref must be a tag (refs/tags/) or a commit. */
export function fetchPinned({ url, ref, kind }, { allowFile = false } = {}) {
  checkSourceURL(url, { allowFile });
  const git = (args) => gitRun(args, {}, allowFile);
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'webkit-plugin-add-'));
  git(['init', '-q', tmp]);
  if (kind === 'tag') {
    const tags = git(['ls-remote', '--tags', '--', url, `refs/tags/${ref}`]);
    if (!tags) throw new CliError(`${url}: tag ${ref} not found (branches are not accepted)`);
    git(['-C', tmp, 'fetch', '-q', '--depth', '1', '--', url, `refs/tags/${ref}:refs/tags/${ref}`]);
    git(['-C', tmp, 'checkout', '-q', `refs/tags/${ref}^{commit}`]);
  } else {
    git(['-C', tmp, 'fetch', '-q', '--depth', '1', '--', url, ref]);
    git(['-C', tmp, 'checkout', '-q', 'FETCH_HEAD']);
  }
  const commit = git(['-C', tmp, 'rev-parse', 'HEAD^{commit}']);
  if (kind === 'commit' && commit !== ref) throw new CliError(`fetched ${commit}, expected ${ref}`);
  return { dir: tmp, commit };
}

function copyTree(src, dst) {
  for (const e of fs.readdirSync(src, { withFileTypes: true })) {
    if (e.name === '.git' || e.name === 'node_modules') continue;
    const a = path.join(src, e.name);
    const b = path.join(dst, e.name);
    if (e.isSymbolicLink()) throw new CliError(`${e.name}: symlinks are not allowed in plugins`);
    if (e.isDirectory()) {
      fs.mkdirSync(b, { recursive: true });
      copyTree(a, b);
    } else if (e.isFile()) fs.copyFileSync(a, b);
  }
}

/**
 * Resolves --path inside the fetched checkout: relative, no "..", and its real path (symlinks resolved) inside the
 * checkout's real path (`+ path.sep`, so /tmp/x-evil is not inside /tmp/x).
 */
export function resolveSubdir(tmp, subdir) {
  if (path.isAbsolute(subdir) || subdir.split(/[\\/]/).includes('..')) throw new CliError(`--path ${subdir} escapes the repository`);
  const realTmp = fs.realpathSync(tmp);
  const base = path.resolve(realTmp, subdir);
  if (base !== realTmp && !base.startsWith(realTmp + path.sep)) throw new CliError(`--path ${subdir} escapes the repository`);
  if (!fs.existsSync(base)) throw new CliError(`--path ${subdir} does not exist in the repository`);
  const real = fs.realpathSync(base);
  if (real !== realTmp && !real.startsWith(realTmp + path.sep)) throw new CliError(`--path ${subdir} escapes the repository (symlink)`);
  if (real !== base) throw new CliError(`--path ${subdir}: symlinks are not allowed in plugins`);
  return real;
}

export function add(root, spec, { subdir = '', force = false, log = console, genApi = true, allowFile = false } = {}) {
  const src = parseSource(spec, { allowFile });
  const { dir: tmp, commit } = fetchPinned(src, { allowFile });
  try {
    const base = resolveSubdir(tmp, subdir);
    const manifestFile = path.join(base, 'plugin.yaml');
    if (!fs.existsSync(manifestFile)) throw new CliError(`${src.url}@${src.ref}${subdir ? `/${subdir}` : ''}: no plugin.yaml`);
    if (fs.lstatSync(manifestFile).isSymbolicLink()) throw new CliError('plugin.yaml: symlinks are not allowed in plugins');
    const id = yaml(root).parse(fs.readFileSync(manifestFile, 'utf8'))?.id;
    if (typeof id !== 'string' || !ID_RE.test(id)) throw new CliError(`plugin.yaml: invalid id ${JSON.stringify(id)}`);
    const target = path.join(root, 'plugins', id);
    const lock = readLock(root);
    const lockFile = path.join(root, LOCK_FILE);
    const oldLock = fs.existsSync(lockFile) ? fs.readFileSync(lockFile, 'utf8') : null;
    let backup = null;
    if (fs.existsSync(target)) {
      if (!force) throw new CliError(`plugins/${id} already exists (use --force to replace it with ${src.ref})`);
      // Kept until the new tree passes sync ("."-prefixed directories are ignored by discovery).
      backup = path.join(root, 'plugins', `.${id}.replaced-${process.pid}`);
      fs.renameSync(target, backup);
    }
    fs.mkdirSync(target, { recursive: true });
    copyTree(base, target);
    lock.plugins[id] = { source: src.url, ref: src.ref, commit, ...(subdir ? { path: subdir } : {}), tree_sha256: treeHash(target) };
    fs.writeFileSync(lockFile, renderLock(lock));
    log.log(`added plugins/${id} from ${src.url}@${src.ref} (${commit})`);
    // sync may regenerate manifest.go / frontend/api in the plugin; a pinned tree must already contain them in
    // their generated form, otherwise sync reports the mismatch and the plugin is rejected.
    try {
      sync(root, { log, genApi });
    } catch (e) {
      // Roll back: the fetched tree is rejected as a whole.
      fs.rmSync(target, { recursive: true, force: true });
      if (backup) fs.renameSync(backup, target);
      if (oldLock === null) fs.rmSync(lockFile, { force: true });
      else fs.writeFileSync(lockFile, oldLock);
      try {
        sync(root, { log: { log() {}, warn() {} }, genApi: false });
      } catch {
        /* the previous state may itself be out of sync; the original error is what matters */
      }
      throw new CliError(`${e.message}\nplugins/${id} from ${src.url}@${src.ref} was rejected and removed${backup ? ' (previous version restored)' : ''}`);
    }
    if (backup) fs.rmSync(backup, { recursive: true, force: true });
    return { id, commit };
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}
