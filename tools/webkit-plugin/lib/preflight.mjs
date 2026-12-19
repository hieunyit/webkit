// `webkit-plugin preflight <plugin>` (plan v2 §7.1, PR-12): the local equivalent of the CI gate for one plugin,
// before a commit. It runs what `webkit-plugin check` runs (restricted to the plugin where a step allows it), the
// checks of `doctor`, and the plugin's Go build and tests. A step that needs a tool the machine lacks is reported as
// skipped with the reason; it is never reported as passed. Preflight writes nothing: CI (`check`) stays the gate.
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { CliError } from './util.mjs';
import { genApi } from './sync.mjs';
import { generatedFiles } from './gen.mjs';
import { checkAnalyzer, checkGoTools, checkEslint, checkAudit, npmInventory, goInventory, checkLicenses, goExtraMounts, GO_IMAGE } from './check.mjs';
import { doctor, goToolchain } from './doctor.mjs';
import { resolvePluginId, loadTarget } from './target.mjs';
import { explainLines } from './explain.mjs';
import { formatProblem } from './problems.mjs';

const FULL_ONLY = new Set(['analyzer', 'build-test', 'go', 'audit', 'licenses']);

/** go vet + go test of the plugin packages, and a build of the server that registers it. */
export function goBuildTest(root, id, goMode) {
  const pkgs = `./plugins/${id}/...`;
  const server = fs.existsSync(path.join(root, 'cmd', 'server')) ? ' && echo "# go build ./cmd/server" && go build -o /dev/null ./cmd/server' : '';
  const script = `set -e; echo "# go vet ${pkgs}"; go vet ${pkgs}; echo "# go test ${pkgs}"; go test -count=1 ${pkgs}${server}`;
  const db = process.env.WEBKIT_TEST_DB ? ['-e', 'WEBKIT_TEST_DB'] : [];
  const r =
    goMode === 'local'
      ? spawnSync('sh', ['-c', script], { cwd: root, encoding: 'utf8', env: { ...process.env, GOFLAGS: '-buildvcs=false' }, maxBuffer: 64 << 20 })
      : spawnSync(
          'docker',
          ['run', '--rm', '--network', 'host', '-v', `${root}:/src`, '-w', '/src', ...goExtraMounts(root).flatMap((d) => ['-v', `${d}:${d}:ro`]),
            '-v', 'webkit-gomod:/go/pkg/mod', '-v', 'webkit-gocache:/root/.cache/go-build', '-e', 'GOFLAGS=-buildvcs=false', ...db, GO_IMAGE, 'sh', '-c', script],
          { encoding: 'utf8', maxBuffer: 64 << 20 },
        );
  if (r.error) throw new CliError(`cannot run ${goMode === 'local' ? 'go' : 'docker'}: ${r.error.message}`);
  if (r.status !== 0) throw new CliError(`${r.stdout}${r.stderr}`.trim());
  const passed = (r.stdout.match(/^ok\s/gm) || []).length;
  return `${passed} package(s) ok${process.env.WEBKIT_TEST_DB ? ' (database tests on WEBKIT_TEST_DB)' : '; WEBKIT_TEST_DB not set: database tests skipped'}`;
}

/** Runs the steps; returns [{name, status: ok|fail|skip, note, ms}]. */
export function preflight(root, plugin, { go: goPref = '', base = 'HEAD', fast = false, log = console } = {}) {
  const id = resolvePluginId(root, plugin);
  const goMode = fast ? '' : goToolchain(goPref || undefined);
  const webInstalled = fs.existsSync(path.join(root, 'web', 'node_modules', '.bin', 'openapi-typescript'));
  const results = [];
  let p;
  let all;
  const noGo = 'no Go toolchain (docker or go): CI runs it';
  const noWeb = 'web/node_modules not installed (cd web && npm ci): CI runs it';
  const steps = [
    ['doctor', () => {
      const r = doctor(root, id, { base, env: false });
      const problems = r.items.filter((i) => i.kind === 'problem' && i.severity !== 'info');
      if (r.failed) throw new CliError(r.lines().filter((l) => l.trim()).join('\n'));
      ({ all, p } = loadTarget(root, id));
      generatedFiles(root, all); // sets hasFrontend for the npm steps
      return problems.length ? `${problems.length} warning(s): webkit-plugin doctor ${id}` : 'manifest, generated files, lock, SQL, capabilities of the code';
    }],
    ['api-types', () => {
      if (!webInstalled) return { skip: noWeb };
      if (!p.manifest.openapi || !p.hasFrontend) return 'no OpenAPI spec with a frontend';
      let warning;
      if (!genApi(root, { check: true, log: { warn: (message) => { warning = message; } } })) return { skip: warning };
      return 'frontend/api types match the spec';
    }],
    ['analyzer', () => (goMode ? (checkAnalyzer(root, [p], { goMode, log }), 'go/analysis rules of the plugin') : { skip: noGo })],
    ['build-test', () => (goMode ? goBuildTest(root, id, goMode) : { skip: noGo })],
    ['go', () => (goMode ? (checkGoTools(root, [p], { goMode }), 'go vet, gosec, govulncheck') : { skip: noGo })],
    ['eslint', () => {
      if (!fs.existsSync(path.join(p.dir, 'frontend'))) return 'no frontend';
      if (!webInstalled) return { skip: noWeb };
      checkEslint(root, [p], { log });
      return 'plugin frontend rules';
    }],
    ['audit', () => {
      if (!p.hasFrontend) return 'no frontend';
      if (!webInstalled || !fs.existsSync(path.join(root, 'web', 'package-lock.json'))) return { skip: noWeb };
      checkAudit(root, [p]);
      return 'npm audit --audit-level=high';
    }],
    ['licenses', () => {
      if (!goMode) return { skip: noGo };
      checkLicenses(npmInventory(root, [p]), goInventory(root, [p], { goMode }));
      return 'npm and Go dependencies in license-allowlist.json';
    }],
    ['capabilities', () => {
      const lines = explainLines(root, id, { base });
      const i = lines.indexOf('Approval');
      return lines.slice(i + 1, lines.findIndex((l, j) => j > i && l === '')).map((l) => l.trim()).join('\n');
    }],
  ];
  for (const [name, fn] of steps) {
    const t = Date.now();
    if (name !== 'doctor' && results[0]?.status === 'fail') {
      results.push({ name, status: 'skip', note: 'not run (doctor failed: fix it first)', ms: 0 });
      continue;
    }
    if (fast && FULL_ONLY.has(name)) {
      results.push({ name, status: 'skip', note: 'fast mode; run preflight without --fast for this step', ms: 0 });
      continue;
    }
    try {
      const r = fn();
      if (r && typeof r === 'object') results.push({ name, status: 'skip', note: r.skip, ms: Date.now() - t });
      else results.push({ name, status: 'ok', note: r || '', ms: Date.now() - t });
    } catch (e) {
      if (!(e instanceof CliError)) throw e;
      results.push({ name, status: 'fail', note: e.code ? formatProblem(e).join('\n') : e.message, ms: Date.now() - t });
    }
  }
  return { id, goMode, fast, results };
}

export function formatPreflight({ id, goMode, fast, results }, ms) {
  const mode = fast ? 'fast' : `Go: ${goMode ? (goMode === 'docker' ? `docker ${GO_IMAGE}` : 'local go') : 'unavailable'}`;
  const out = [`webkit-plugin preflight ${id} (${mode})`];
  for (const r of results) {
    const label = { ok: 'ok  ', fail: 'FAIL', skip: 'skip' }[r.status];
    const time = r.ms >= 100 ? ` (${(r.ms / 1000).toFixed(1)}s)` : '';
    out.push(`${label} ${r.name}${time}${r.note ? `: ${r.note.split('\n').join('\n       ')}` : ''}`);
  }
  const failed = results.filter((r) => r.status === 'fail').map((r) => r.name);
  const skipped = results.filter((r) => r.status === 'skip').map((r) => r.name);
  const summary = fast ? 'preflight (fast)' : 'preflight';
  out.push(
    failed.length
      ? `${summary}: FAILED (${failed.join(', ')}) in ${(ms / 1000).toFixed(1)}s`
      : `${summary}: passed in ${(ms / 1000).toFixed(1)}s${skipped.length ? `; skipped: ${skipped.join(', ')} (CI runs them)` : ''}`,
  );
  return out;
}
