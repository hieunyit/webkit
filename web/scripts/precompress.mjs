// Post-build step of the SPA (PRF-04): write .br and .gz next to index.html and the files under assets/, which the Go
// server (go/webkit/spa_static.go) picks by Accept-Encoding, plus a .sha256 of the source: the server ignores the
// variants once the source no longer matches it. Old outputs are removed first, and a variant that is not smaller than
// its source is not written.
// Usage (from an app directory): node ../../scripts/precompress.mjs [distDir=dist]
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';

const dist = path.resolve(process.argv[2] ?? 'dist');
const compressible = new Set(['.js', '.mjs', '.css', '.html', '.svg', '.json']);
const variants = {
  '.br': (buf) =>
    zlib.brotliCompressSync(buf, { params: { [zlib.constants.BROTLI_PARAM_QUALITY]: zlib.constants.BROTLI_MAX_QUALITY } }),
  '.gz': (buf) => zlib.gzipSync(buf, { level: zlib.constants.Z_BEST_COMPRESSION }),
};

// Own recursion: Dirent.parentPath needs Node 20.12, and engines allows any Node 20.
function walk(dir) {
  return fs
    .readdirSync(dir, { withFileTypes: true })
    .flatMap((ent) => (ent.isDirectory() ? walk(path.join(dir, ent.name)) : [path.join(dir, ent.name)]));
}

const assets = path.join(dist, 'assets');
const files = [path.join(dist, 'index.html'), ...(fs.existsSync(assets) ? walk(assets) : [])];

let written = 0;
for (const file of files) {
  if (!compressible.has(path.extname(file))) continue;
  const raw = fs.readFileSync(file);
  fs.rmSync(file + '.sha256', { force: true });
  let kept = 0;
  for (const [suffix, compress] of Object.entries(variants)) {
    fs.rmSync(file + suffix, { force: true });
    const out = compress(raw);
    if (out.length >= raw.length) continue;
    fs.writeFileSync(file + suffix, out);
    kept++;
  }
  if (kept) fs.writeFileSync(file + '.sha256', createHash('sha256').update(raw).digest('hex'));
  written += kept;
}
console.log(`precompress: wrote ${written} variant(s) in ${path.relative(process.cwd(), dist) || dist}`);
