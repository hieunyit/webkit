// webkit_compat ranges, same grammar as module.ParseSemverRange (go/module/plugin.go): a space/comma separated AND
// of comparators >=, <=, >, <, = (or none), ^, ~ on full x.y.z versions; "*" / "x" match anything; no "||".
// Pre-release/build suffixes are ignored, as in Go.

export function parseSemver(s) {
  let v = String(s).trim().replace(/^v/, '');
  const i = v.search(/[-+]/);
  if (i >= 0) v = v.slice(0, i);
  const parts = v.split('.');
  if (parts.length !== 3 || !parts.every((p) => /^\d+$/.test(p))) return null;
  return parts.map(Number);
}

const cmp = (a, b) => {
  for (let i = 0; i < 3; i++) if (a[i] !== b[i]) return a[i] < b[i] ? -1 : 1;
  return 0;
};

export function parseRange(s) {
  const out = [];
  for (let f of String(s).replace(/,/g, ' ').split(/\s+/).filter(Boolean)) {
    if (f === '*' || f === 'x') continue;
    let op = '';
    for (const o of ['>=', '<=', '>', '<', '=', '^', '~']) {
      if (f.startsWith(o)) {
        op = o;
        f = f.slice(o.length);
        break;
      }
    }
    const v = parseSemver(f);
    if (!v) throw new Error(`invalid version "${f}" in range "${s}"`);
    if (op === '^') out.push(['>=', v], ['<', v[0] === 0 ? [0, v[1] + 1, 0] : [v[0] + 1, 0, 0]]);
    else if (op === '~') out.push(['>=', v], ['<', [v[0], v[1] + 1, 0]]);
    else out.push([op || '=', v]);
  }
  return out;
}

/** satisfies(version, range); an unparsable version (e.g. "dev") matches, as in Go. */
export function satisfies(version, range) {
  const v = parseSemver(version);
  const r = parseRange(range);
  if (!v) return true;
  return r.every(([op, w]) => {
    const d = cmp(v, w);
    return { '>=': d >= 0, '<=': d <= 0, '>': d > 0, '<': d < 0, '=': d === 0 }[op];
  });
}
