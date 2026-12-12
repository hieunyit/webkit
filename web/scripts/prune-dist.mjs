// postbuild of every web/packages/* (N5): delete dist files whose source in src/ no longer exists.
// tsc never removes output, so a deleted or renamed source left e.g. dist/pages/admin/groups/etag.* behind, and with
// `files: ["dist", ...]` it would ship in the npm package. Pruning after the build (instead of `rm -rf dist` before it)
// keeps dist usable at all times, so a parallel build of a dependent package never sees it missing.
// Usage (from a package directory): node ../../scripts/prune-dist.mjs [distDir=dist] [srcDir=src]
import fs from 'node:fs';
import path from 'node:path';

const dist = path.resolve(process.argv[2] ?? 'dist');
const src = path.resolve(process.argv[3] ?? 'src');
const outSuffixes = ['.d.ts.map', '.js.map', '.d.ts', '.js'];
const srcExts = ['.ts', '.tsx', '.d.ts', '.js', '.jsx', '.mjs'];

function hasSource(rel) {
  if (fs.existsSync(path.join(src, rel))) return true; // copied as is (json, css, a hand-written .d.ts)
  const suffix = outSuffixes.find((s) => rel.endsWith(s));
  if (!suffix) return false;
  const base = rel.slice(0, -suffix.length);
  return srcExts.some((ext) => fs.existsSync(path.join(src, base + ext)));
}

let removed = 0;
function walk(dir) {
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, ent.name);
    if (ent.isDirectory()) {
      walk(p);
      if (fs.readdirSync(p).length === 0) fs.rmdirSync(p);
    } else if (!hasSource(path.relative(dist, p))) {
      fs.rmSync(p);
      removed++;
    }
  }
}
if (fs.existsSync(dist) && fs.existsSync(src)) walk(dist);
if (removed) console.log(`prune-dist: removed ${removed} stale file(s) from ${path.relative(process.cwd(), dist) || dist}`);
