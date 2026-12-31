// `webkit-plugin dev <plugin> [--once]` (plan v2 §7.2, kept small): checks the environment and the plugin, runs sync,
// then watches the plugin's sources and re-runs sync + the doctor checks on every change, so generated files
// (manifest.go, API types, plugins_gen.*, plugins.capabilities.json, plugins.lock) are never edited by hand.
// It approves nothing and skips no check: capability changes still go through review and admin approval.
import fs from 'node:fs';
import path from 'node:path';
import { sync } from './sync.mjs';
import { doctor } from './doctor.mjs';
import { resolvePluginId } from './target.mjs';
import { CliError } from './util.mjs';
import { formatProblem } from './problems.mjs';

/** Files sync derives from the plugin's sources: a change of these never triggers a run (no loop). */
export function isGeneratedPath(relPath) {
  const p = relPath.split(path.sep).join('/');
  return p === 'manifest.go' || p.startsWith('frontend/api/') || p.split('/').some((s) => s === 'node_modules' || s === 'dist' || s.startsWith('.'));
}

/** Sources whose change can change a generated file or a check result. */
export function isWatchedPath(relPath) {
  const p = relPath.split(path.sep).join('/');
  if (isGeneratedPath(p)) return false;
  return p === 'plugin.yaml' || /\.(ya?ml|go|sql|json|tsx?)$/.test(p);
}

/** One cycle: sync, then the plugin checks (environment only on the first). Returns true when no error. */
export function devCycle(root, id, { first = false, genApi = true, log = console } = {}) {
  let ok = true;
  try {
    sync(root, { genApi, log });
  } catch (e) {
    if (!(e instanceof CliError)) throw e;
    ok = false;
    log.error(formatProblem({ code: e.code, message: `sync: ${e.message}`, hint: e.hint || 'fix the manifest; dev re-runs sync on the next save', docs: e.docs }).join('\n'));
  }
  const r = doctor(root, id, { env: first });
  for (const i of r.items.filter((x) => x.kind === 'problem')) log.log(formatProblem(i, '  ').join('\n'));
  log.log(`dev ${id}: ${r.failed || !ok ? `${r.count('error') + (ok ? 0 : 1)} error(s)` : 'ok'}${r.count('warning') ? `, ${r.count('warning')} warning(s)` : ''} at ${new Date().toLocaleTimeString()}`);
  return ok && !r.failed;
}

export function dev(root, plugin, { once = false, genApi = true, log = console } = {}) {
  const id = resolvePluginId(root, plugin);
  const ok = devCycle(root, id, { first: true, genApi, log });
  if (once) return ok;
  const standalone = fs.existsSync(path.join(root, 'web', 'src', 'main.tsx'));
  const commands = standalone
    ? '  make migrate\n  make dev-server\n  make dev-web'
    : '  go run ./cmd/server migrate\n  go run ./cmd/server serve\n  npm --prefix web run dev -w @hieunyit/webkit-demo';
  log.log(`
Run the app from your project root in other terminals (see README.md):
${commands}
A new or changed capability set is pending approval until approved (Plugins page or the reviewed snapshot):
dev never approves it.
Watching plugins/${id}/ (Ctrl-C to stop)...`);
  const dir = path.join(root, 'plugins', id);
  let timer = null;
  let running = false;
  let again = false;
  const run = () => {
    if (running) {
      again = true;
      return;
    }
    running = true;
    try {
      devCycle(root, id, { genApi, log });
    } finally {
      running = false;
      if (again) {
        again = false;
        schedule();
      }
    }
  };
  const schedule = () => {
    clearTimeout(timer);
    timer = setTimeout(run, 300);
  };
  const watcher = fs.watch(dir, { recursive: true }, (_event, file) => {
    if (file && isWatchedPath(String(file))) schedule();
  });
  process.on('SIGINT', () => {
    watcher.close();
    clearTimeout(timer);
    process.exit(0);
  });
  return ok;
}
