// wk-changelog: info.x-changelog is the API changelog shown in /api/docs (rendered into info.description by the
// server's OpenAPI merge). Entries are newest first: {version, date: YYYY-MM-DD, changes: [string, ...]}; the first
// entry's version is info.version, versions never increase and dates never increase down the list.
const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;
const SEMVER_RE = /^(\d+)\.(\d+)\.(\d+)(?:[-+].*)?$/;

function cmp(a, b) {
  const x = SEMVER_RE.exec(a);
  const y = SEMVER_RE.exec(b);
  for (let i = 1; i <= 3; i++) {
    const d = Number(x[i]) - Number(y[i]);
    if (d !== 0) return d;
  }
  return 0;
}

module.exports = function checkChangelog(info) {
  const results = [];
  const at = (path, message) => results.push({ message, path: ['info', ...path] });
  if (!info || typeof info !== 'object') return results;
  const log = info['x-changelog'];
  if (!Array.isArray(log) || log.length === 0) {
    at([], 'info.x-changelog is required (newest first: {version, date, changes[]}); add an entry for every API change');
    return results;
  }
  log.forEach((e, i) => {
    const p = ['x-changelog', i];
    if (!e || typeof e !== 'object') return at(p, 'changelog entry must be an object');
    if (typeof e.version !== 'string' || !SEMVER_RE.test(e.version)) at([...p, 'version'], 'version must be semver (x.y.z)');
    if (typeof e.date !== 'string' || !DATE_RE.test(e.date)) at([...p, 'date'], 'date must be YYYY-MM-DD');
    if (!Array.isArray(e.changes) || e.changes.length === 0 || e.changes.some((c) => typeof c !== 'string' || !c.trim())) {
      at([...p, 'changes'], 'changes must be a non-empty list of strings');
    }
    if (i > 0) {
      const prev = log[i - 1];
      if (typeof prev?.date === 'string' && typeof e.date === 'string' && e.date > prev.date) {
        at([...p, 'date'], `entries must be newest first (${e.date} after ${prev.date})`);
      }
      if (SEMVER_RE.test(prev?.version ?? '') && SEMVER_RE.test(e.version ?? '') && cmp(e.version, prev.version) > 0) {
        at([...p, 'version'], `versions must not increase down the list (${e.version} after ${prev.version})`);
      }
    }
  });
  if (typeof log[0]?.version === 'string' && log[0].version !== info.version) {
    at(['x-changelog', 0, 'version'], `newest changelog entry ${log[0].version} must match info.version ${info.version}`);
  }
  return results;
};
