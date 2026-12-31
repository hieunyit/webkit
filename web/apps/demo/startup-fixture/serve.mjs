import { once } from 'node:events';
import { readdir, readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { extname, join } from 'node:path';
import { URL } from 'node:url';
import { gzipSync } from 'node:zlib';

const contentTypes = {
  '.css': 'text/css',
  '.html': 'text/html',
  '.js': 'text/javascript',
  '.svg': 'image/svg+xml',
  '.woff2': 'font/woff2',
};

export async function serveFixture(dist) {
  const files = new Map();
  for (const entry of await readdir(dist, { recursive: true, withFileTypes: true })) {
    if (!entry.isFile()) continue;
    const type = contentTypes[extname(entry.name)];
    if (!type) continue;
    const absolutePath = join(entry.parentPath, entry.name);
    const url = absolutePath.slice(dist.length).split('\\').join('/');
    const raw = await readFile(absolutePath);
    files.set(url, { type, raw, gzip: type.startsWith('text/') ? gzipSync(raw) : undefined });
  }

  const server = createServer((request, response) => {
    const { pathname } = new URL(request.url, 'http://localhost');
    const file = files.get(pathname === '/' ? '/index.html' : pathname);
    if (!file) {
      response.writeHead(404).end();
      return;
    }
    const compressed = file.gzip && /\bgzip\b/.test(request.headers['accept-encoding'] ?? '');
    const body = compressed ? file.gzip : file.raw;
    response.setHeader('Cache-Control', pathname.startsWith('/assets/') ? 'public, max-age=31536000, immutable' : 'no-store');
    response.setHeader('Content-Type', file.type);
    response.setHeader('Content-Length', body.length);
    response.setHeader('Vary', 'Accept-Encoding');
    if (compressed) response.setHeader('Content-Encoding', 'gzip');
    response.end(body);
  });

  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  return {
    origin: `http://127.0.0.1:${server.address().port}`,
    close: () => new Promise((resolve, reject) =>
      server.close((error) => error ? reject(error) : resolve())),
  };
}
