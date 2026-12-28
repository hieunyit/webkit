// Sinh type TS từ api/core.openapi.yaml và từ spec của module (examples/<mod>/api/*.openapi.yaml và api/<mod>.openapi.yaml).
// Module dùng type sinh ra qua `createTypedClient<paths>(api)` (xem docs/vi/guides/module-authoring.md).
// `--check`: sinh vào file tạm và so với bản đã commit.
// Đích của module: examples/<mod>/web/api/schema.d.ts (bản chuẩn đi kèm module) và
// apps/demo/src/modules/<mod>/api/schema.d.ts (bản dùng trong workspace web để typecheck; chỉ khi thư mục module tồn tại).
// Cạnh mỗi schema.d.ts còn sinh schema.zod.ts (zod v4, xem openapi-zod.mjs) cho form; `--check` so cả hai.
import { execFileSync } from 'node:child_process';
import { readFileSync, mkdtempSync, rmSync, readdirSync, existsSync, mkdirSync, copyFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { openapiToZod } from './openapi-zod.mjs';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const repo = join(root, '..');
const bin = join(root, 'node_modules/.bin/openapi-typescript');
const check = process.argv.includes('--check');

/** @type {{spec: string, targets: string[]}[]} */
const jobs = [];
// Chỉ repo webkit có spec lõi; dự án do create-webkit-app sinh dùng cùng script này cho module và plugin của nó.
const coreSpec = join(repo, 'api', 'core.openapi.yaml');
if (existsSync(coreSpec)) jobs.push({ spec: coreSpec, targets: [join(root, 'packages/webkit-core/src/api/schema.d.ts')] });
const exDir = join(repo, 'examples');
if (existsSync(exDir)) {
  for (const mod of readdirSync(exDir)) {
    const apiDir = join(exDir, mod, 'api');
    if (!existsSync(apiDir)) continue;
    for (const f of readdirSync(apiDir).filter((n) => n.endsWith('.openapi.yaml'))) {
      const targets = [join(exDir, mod, 'web', 'api', 'schema.d.ts')];
      const demoMod = join(root, 'apps/demo/src/modules', mod);
      if (existsSync(demoMod)) targets.push(join(demoMod, 'api', 'schema.d.ts'));
      jobs.push({ spec: join(apiDir, f), targets });
    }
  }
}

// Dự án ứng dụng (spec 4.1): api/<mod>.openapi.yaml ở gốc repo -> <app>/src/modules/<mod>/api/schema.d.ts
// cho mọi app trong apps/* (và src/ của workspace web) đã có thư mục module tương ứng.
const apiDir = join(repo, 'api');
for (const f of readdirSync(apiDir).filter((n) => n.endsWith('.openapi.yaml') && n !== 'core.openapi.yaml')) {
  const mod = f.replace(/\.openapi\.yaml$/, '');
  const appsDir = join(root, 'apps');
  const bases = [join(root, 'src'), ...(existsSync(appsDir) ? readdirSync(appsDir).map((a) => join(appsDir, a, 'src')) : [])];
  const targets = bases.map((b) => join(b, 'modules', mod)).filter((d) => existsSync(d)).map((d) => join(d, 'api', 'schema.d.ts'));
  if (targets.length === 0) {
    console.warn(`gen:api: ${f} không có thư mục web module tương ứng (src/modules/${mod}); bỏ qua.`);
    continue;
  }
  jobs.push({ spec: join(apiDir, f), targets });
}

// Plugin (tools/webkit-plugin): plugins/<id>/api/<id>.openapi.yaml -> plugins/<id>/frontend/api/schema.d.ts (+ schema.zod.ts),
// for every plugin with a frontend/ (directories starting with "_" or "." are test fixtures, skipped).
// `--plugins-only` regenerates just these (`webkit-plugin sync`).
const pluginJobs = [];
const pluginsDir = join(repo, 'plugins');
if (existsSync(pluginsDir)) {
  for (const id of readdirSync(pluginsDir).sort()) {
    if (id.startsWith('_') || id.startsWith('.')) continue;
    const spec = join(pluginsDir, id, 'api', `${id}.openapi.yaml`);
    const fe = join(pluginsDir, id, 'frontend');
    if (existsSync(spec) && existsSync(fe)) pluginJobs.push({ spec, targets: [join(fe, 'api', 'schema.d.ts')] });
  }
}
if (process.argv.includes('--plugins-only')) jobs.length = 0;
jobs.push(...pluginJobs);

const tmp = mkdtempSync(join(tmpdir(), 'wk-api-'));
let bad = false;
jobs.forEach((j, i) => {
  const out = join(tmp, `${i}.d.ts`);
  execFileSync(bin, [j.spec, '-o', out], { stdio: 'inherit' });
  const zodOut = join(tmp, `${i}.zod.ts`);
  writeFileSync(zodOut, openapiToZod(j.spec));
  for (const t of j.targets) {
    for (const [src, dst] of [
      [out, t],
      [zodOut, t.replace(/schema\.d\.ts$/, 'schema.zod.ts')],
    ]) {
      if (!check) {
        mkdirSync(dirname(dst), { recursive: true });
        copyFileSync(src, dst);
      } else if (!existsSync(dst) || readFileSync(src, 'utf8') !== readFileSync(dst, 'utf8')) {
        console.error(`${dst} lệch ${j.spec}. Chạy \`npm run gen:api\` rồi commit.`);
        bad = true;
      }
    }
  }
});
rmSync(tmp, { recursive: true, force: true });
if (check) {
  if (bad) process.exit(1);
  console.log('check:api OK');
}
