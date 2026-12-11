// Máy chủ same-origin cho E2E thật: phục vụ bản build của apps/demo (SPA fallback) và proxy /api tới binary Go.
// Phục vụ qua HTTPS (chứng chỉ tự ký sinh bằng openssl): cookie phiên của server luôn `Secure`/`__Host-`, Chromium không lưu chúng trên http://.
// Không phụ thuộc gói ngoài. Env: E2E_PORT (mặc định 4174), E2E_API (mặc định http://127.0.0.1:28380).
import http from 'node:http';
import https from 'node:https';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { createReadStream, existsSync, statSync } from 'node:fs';
import { extname, join, normalize } from 'node:path';
import { fileURLToPath } from 'node:url';

const dist = join(fileURLToPath(new URL('.', import.meta.url)), '../../apps/demo/dist');
const port = Number(process.env.E2E_PORT ?? 4174);
const api = new URL(process.env.E2E_API ?? 'http://127.0.0.1:28380');
const types = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.css': 'text/css', '.json': 'application/json', '.svg': 'image/svg+xml', '.png': 'image/png', '.woff2': 'font/woff2', '.ico': 'image/x-icon' };

const dir = mkdtempSync(join(tmpdir(), 'wk-e2e-tls-'));
execFileSync('openssl', ['req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-keyout', join(dir, 'k.pem'), '-out', join(dir, 'c.pem'), '-days', '2', '-subj', '/CN=localhost', '-addext', 'subjectAltName=DNS:localhost,IP:127.0.0.1'], { stdio: 'ignore' });

https
  .createServer({ key: readFileSync(join(dir, 'k.pem')), cert: readFileSync(join(dir, 'c.pem')) }, (req, res) => {
    const url = new URL(req.url ?? '/', 'http://x');
    if (url.pathname.startsWith('/api/')) {
      const headers = { ...req.headers, host: `localhost:${port}`, 'x-forwarded-proto': 'https' };
      const up = http.request({ host: api.hostname, port: api.port, path: req.url, method: req.method, headers }, (r) => {
        res.writeHead(r.statusCode ?? 502, r.headers);
        r.pipe(res);
      });
      up.on('error', () => { res.writeHead(502); res.end('bad gateway'); });
      req.pipe(up);
      return;
    }
    let file = normalize(join(dist, decodeURIComponent(url.pathname)));
    if (!file.startsWith(dist) || !existsSync(file) || statSync(file).isDirectory()) file = join(dist, 'index.html');
    res.writeHead(200, { 'content-type': types[extname(file)] ?? 'application/octet-stream' });
    createReadStream(file).pipe(res);
  })
  .listen(port, '127.0.0.1', () => console.log(`e2e-real serve on https://localhost:${port} -> ${api.origin}`));
