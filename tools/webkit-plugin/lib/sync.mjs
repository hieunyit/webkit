// `webkit-plugin sync`: validate manifests, check compat and requires, regenerate everything derived from them.
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { loadValid } from './manifest.mjs';
import { generatedFiles, webApps, ensureNodeModulesLink, CAPS_FILE } from './gen.mjs';
import { expectedLock, renderLock, LOCK_FILE } from './lock.mjs';
import { writeIfChanged, rel, CliError } from './util.mjs';
import { explainChanges, formatChanges } from './capabilities.mjs';

/** Runs web/scripts/gen-api.mjs --plugins-only (TS types + zod for each plugin spec). */
export function genApi(root, { check = false, log = console } = {}) {
  const bin = path.join(root, 'web', 'node_modules', '.bin', 'openapi-typescript');
  const script = path.join(root, 'web', 'scripts', 'gen-api.mjs');
  const missing = !fs.existsSync(script)
    ? 'web/scripts/gen-api.mjs is missing (copy it and openapi-zod.mjs from a project created with create-webkit-app)'
    : !fs.existsSync(bin) && 'openapi-typescript is not installed (run `npm install` in web/; it must be a devDependency)';
  if (missing) {
    log.warn(`gen-api skipped: ${missing}`);
    return false;
  }
  const args = [script, '--plugins-only', ...(check ? ['--check'] : [])];
  const r = spawnSync(process.execPath, args, { cwd: path.join(root, 'web'), stdio: 'inherit' });
  if (r.status !== 0) throw new CliError(`gen-api for plugin specs failed${check ? ' (run `webkit-plugin sync`)' : ''}`);
  return true;
}

export function sync(root, { genApi: runGenApi = true, log = console } = {}) {
  const plugins = loadValid(root);
  if (runGenApi && plugins.some((p) => p.manifest.openapi && fs.existsSync(path.join(p.dir, 'frontend')))) genApi(root, { log });
  const files = generatedFiles(root, plugins);
  const capsFile = path.join(root, CAPS_FILE);
  const before = fs.existsSync(capsFile) ? JSON.parse(fs.readFileSync(capsFile, 'utf8')) : { plugins: {} };
  const changed = [];
  for (const [file, content] of files) if (writeIfChanged(file, content)) changed.push(rel(root, file));
  if (changed.includes(CAPS_FILE)) {
    // PR-06: what changed for the approver, flagged by catalog risk; metadata-only changes need no re-approval
    const lines = formatChanges(explainChanges(before, JSON.parse(files.get(capsFile))));
    if (lines.length) log.log(`${CAPS_FILE}:\n  ${lines.join('\n  ')}`);
  }
  if (ensureNodeModulesLink(root, plugins)) changed.push('plugins/node_modules (symlink)');
  // Hash after manifest.go / generated API types are written: they are part of the committed tree.
  const { lock, errors } = expectedLock(root, plugins);
  if (errors.length) throw new CliError(errors.join('\n'));
  const lockFile = path.join(root, LOCK_FILE);
  if ((plugins.length || fs.existsSync(lockFile)) && writeIfChanged(lockFile, renderLock(lock))) changed.push(LOCK_FILE);
  for (const w of warnings(root, plugins)) log.warn(`warning: ${w}`);
  log.log(`webkit-plugin sync: ${plugins.length} plugin(s)${plugins.length ? ` (${plugins.map((p) => p.id).join(', ')})` : ''}; ${changed.length ? `updated ${changed.join(', ')}` : 'up to date'}`);
  return { plugins, changed };
}

/**
 * `sync --dba-sql <file>` (R1, plugins.provisioning: external): writes the DBA script (roles, CONNECTION LIMIT,
 * ALTER ROLE guards, grants) with `go run ./cmd/server migrate --plugin-sql <file>` (docker golang by default). The
 * config (webkit.yaml / WEBKIT_* env) gives the database and the migrate role.
 */
export function dbaSql(root, file, { goMode = 'docker', log = console } = {}) {
  const out = path.resolve(root, file);
  const relOut = path.relative(root, out);
  if (relOut.startsWith('..')) throw new CliError('--dba-sql: the file must be inside the project');
  const script = `go run ./cmd/server migrate --plugin-sql '${relOut.split(path.sep).join('/')}'`;
  const r = goMode === 'local'
    ? spawnSync('sh', ['-c', script], { cwd: root, encoding: 'utf8', env: { ...process.env, GOFLAGS: '-buildvcs=false' } })
    : spawnSync('docker', ['run', '--rm', '-u', `${process.getuid?.() ?? 1000}:${process.getgid?.() ?? 1000}`, '-v', `${root}:/src`, '-w', '/src', '-v', 'webkit-gomod:/go/pkg/mod',
      '-e', 'GOFLAGS=-buildvcs=false', '-e', 'GOCACHE=/tmp/gocache', '-e', 'HOME=/tmp', ...Object.entries(process.env).filter(([k]) => k.startsWith('WEBKIT_')).flatMap(([k, v]) => ['-e', `${k}=${v}`]),
      process.env.WEBKIT_GO_IMAGE || 'golang:1.26', 'sh', '-c', script], { encoding: 'utf8' });
  if (r.error || r.status !== 0) throw new CliError(`--dba-sql failed: ${r.error?.message || ''}${r.stdout || ''}${r.stderr || ''}`.trim());
  log.log(`webkit-plugin sync: wrote ${relOut} (DBA script for plugins.provisioning: external)`);
  return out;
}

/** Things sync cannot fix itself. */
export function warnings(root, plugins) {
  const out = [];
  for (const app of webApps(root)) {
    const main = fs.readFileSync(path.join(root, app, 'src', 'main.tsx'), 'utf8');
    if (plugins.length && !/from\s+['"]\.\/plugins_gen['"]/.test(main)) {
      out.push(`${app}/src/main.tsx does not import ./plugins_gen: add \`import { plugins } from './plugins_gen';\` and \`loadPlugins(plugins).then((loaded) => createApp({ ..., plugins: loaded }).mount(...))\``);
    }
  }
  const lockFile = path.join(root, 'web', 'package-lock.json');
  if (fs.existsSync(lockFile)) {
    const lock = JSON.parse(fs.readFileSync(lockFile, 'utf8'));
    for (const p of plugins.filter((x) => x.hasFrontend)) {
      if (!lock.packages?.[`../plugins/${p.id}/frontend`]) out.push(`web/package-lock.json has no workspace ../plugins/${p.id}/frontend: run \`npm install\` in web/ and commit the lockfile`);
    }
  }
  const main = path.join(root, 'cmd', 'server', 'main.go');
  if (plugins.length && fs.existsSync(main) && !fs.readFileSync(main, 'utf8').includes('registerPlugins(')) {
    out.push('cmd/server/main.go does not call registerPlugins(app)');
  }
  return out;
}
