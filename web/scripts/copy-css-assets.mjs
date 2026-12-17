// TypeScript leaves CSS imports in emitted JavaScript, so copy those assets alongside their source-relative modules.
import fs from 'node:fs';
import path from 'node:path';

const src = path.resolve(process.argv[2] ?? 'src');
const dist = path.resolve(process.argv[3] ?? 'dist');

function copy(dir) {
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    const from = path.join(dir, ent.name);
    const rel = path.relative(src, from);
    const to = path.join(dist, rel);
    if (ent.isDirectory()) copy(from);
    else if (ent.isFile() && ent.name.endsWith('.css')) {
      fs.mkdirSync(path.dirname(to), { recursive: true });
      fs.copyFileSync(from, to);
    }
  }
}

if (fs.existsSync(src)) copy(src);
