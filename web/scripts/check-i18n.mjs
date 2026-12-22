import fs from 'node:fs';
import path from 'node:path';

function flatten(obj, prefix = '') {
  const out = {};
  for (const [k, v] of Object.entries(obj)) {
    const key = prefix ? `${prefix}.${k}` : k;
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      Object.assign(out, flatten(v, key));
    } else {
      out[key] = v;
    }
  }
  return out;
}

const corePairs = [
  ['packages/webkit-app/src/i18n/admin.vi.json', 'packages/webkit-app/src/i18n/admin.en.json'],
  ['packages/webkit-app/src/i18n/settings.vi.json', 'packages/webkit-app/src/i18n/settings.en.json'],
  ['packages/webkit-app/src/i18n/bulk.vi.json', 'packages/webkit-app/src/i18n/bulk.en.json'],
  ['packages/webkit-app/src/i18n/plugins.vi.json', 'packages/webkit-app/src/i18n/plugins.en.json'],
  ['packages/webkit-app/src/i18n/reports.vi.json', 'packages/webkit-app/src/i18n/reports.en.json'],
  ['packages/webkit-core/src/i18n/vi.json', 'packages/webkit-core/src/i18n/en.json'],
];

const pluginDirs = [];
const pluginPairs = [];
const pluginsRoot = path.resolve('../plugins');
if (fs.existsSync(pluginsRoot)) {
  for (const entry of fs.readdirSync(pluginsRoot, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue;
    const feDir = path.join('..', 'plugins', entry.name, 'frontend');
    if (!fs.existsSync(path.resolve(feDir))) continue;
    pluginDirs.push({ id: entry.name, dir: feDir });
    pluginPairs.push([`${feDir}/i18n/vi.json`, `${feDir}/i18n/en.json`]);
  }
}

const pairs = [...corePairs, ...pluginPairs];

let failed = false;
for (const [viPath, enPath] of pairs) {
  const viFull = path.resolve(viPath);
  const enFull = path.resolve(enPath);
  const hasVi = fs.existsSync(viFull);
  const hasEn = fs.existsSync(enFull);
  if (!hasVi && !hasEn) continue; // plugin không có chuỗi giao diện
  if (!hasVi || !hasEn) {
    failed = true;
    console.error(`i18n bundle missing: ${hasVi ? enPath : viPath} (its pair ${hasVi ? viPath : enPath} exists)`);
    continue;
  }
  const viKeys = new Set(Object.keys(flatten(JSON.parse(fs.readFileSync(viFull, 'utf8')))));
  const enKeys = new Set(Object.keys(flatten(JSON.parse(fs.readFileSync(enFull, 'utf8')))));
  const missingInEn = [...viKeys].filter((k) => !enKeys.has(k));
  const missingInVi = [...enKeys].filter((k) => !viKeys.has(k));
  if (missingInEn.length > 0 || missingInVi.length > 0) {
    failed = true;
    console.error(`i18n mismatch for ${viPath} <-> ${enPath}`);
    if (missingInEn.length) console.error('  Missing in en:', missingInEn.join(', '));
    if (missingInVi.length) console.error('  Missing in vi:', missingInVi.join(', '));
  }
}

if (failed) {
  process.exit(1);
}
console.log('i18n key completeness check passed.');

// O2 (C4): key dùng trong code (t('a.b'), i18n.t("a.b"), i18nKey="a.b") phải có trong bundle vi của namespace tương ứng.
// Namespace: tiền tố `ns:` của key, hoặc useTranslation('<ns>') của file; mặc định core (core + admin/settings/bulk).
// Key động (template literal) không kiểm được ở đây; dùng helper có fallback (enumLabel, describeError...).
const coreBundles = corePairs.map(([vi]) => vi);
const nsBundles = { core: coreBundles };
nsBundles.reports = ['packages/webkit-app/src/i18n/reports.vi.json'];
for (const dir of fs.existsSync('apps/demo/src/modules') ? fs.readdirSync('apps/demo/src/modules') : []) {
  const vi = `apps/demo/src/modules/${dir}/i18n/vi.json`;
  if (fs.existsSync(vi)) nsBundles[dir] = [vi];
}
for (const { id, dir } of pluginDirs) {
  const vi = `${dir}/i18n/vi.json`;
  if (fs.existsSync(path.resolve(vi))) nsBundles[id] = [vi];
}
const nsKeys = {};
for (const [ns, files] of Object.entries(nsBundles)) {
  nsKeys[ns] = new Set();
  for (const f of files) for (const k of Object.keys(flatten(JSON.parse(fs.readFileSync(path.resolve(f), 'utf8'))))) nsKeys[ns].add(k);
}
function hasKey(set, key) {
  if (set.has(key) || set.has(`${key}_one`) || set.has(`${key}_other`)) return true;
  for (const k of set) if (k.startsWith(`${key}.`)) return true; // key trỏ vào nhóm (returnObjects)
  return false;
}
function* sourceFiles(dir) {
  if (!fs.existsSync(dir)) return;
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) {
      if (!['node_modules', 'dist', 'stories', 'storybook-static'].includes(e.name)) yield* sourceFiles(p);
    } else if (/\.tsx?$/.test(e.name) && !/\.(test|stories)\.tsx?$/.test(e.name) && !e.name.endsWith('.d.ts')) {
      yield p;
    }
  }
}
const missingUsed = [];
const callRe = /(?:\bt|i18n\.t)\(\s*(['"])([A-Za-z0-9_.:-]+)\1|i18nKey=(['"])([A-Za-z0-9_.:-]+)\3/g;
const roots = [{ dir: 'packages' }, { dir: 'apps' }, ...pluginDirs.map((p) => ({ dir: p.dir, id: p.id }))];
for (const { dir: root, id: pluginNs } of roots) {
  for (const file of sourceFiles(root)) {
    const src = fs.readFileSync(file, 'utf8');
    const declaredNs = /useTranslation\(\s*(['"])([a-z0-9_-]+)\1\s*\)/.exec(src)?.[2];
    const fileNs = declaredNs ?? 'core';
    for (const m of src.matchAll(callRe)) {
      let key = m[2] ?? m[4];
      let ns = fileNs;
      const colon = key.indexOf(':');
      if (colon > 0) {
        ns = key.slice(0, colon);
        key = key.slice(colon + 1);
      }
      if (!key.includes('.') || !nsKeys[ns]) continue; // key không có nhóm hoặc namespace ngoài repo
      // a plugin helper that gets `t` as a parameter (CRUD template fields.ts) has no useTranslation: its keys may
      // be the plugin's own as well as core's
      const alsoPlugin = colon <= 0 && !declaredNs && pluginNs && nsKeys[pluginNs] && hasKey(nsKeys[pluginNs], key);
      if (!hasKey(nsKeys[ns], key) && !alsoPlugin) {
        const line = src.slice(0, m.index).split('\n').length;
        missingUsed.push(`${file}:${line} ${ns}:${key}`);
      }
    }
  }
}
if (missingUsed.length > 0) {
  console.error('i18n keys used in code but missing from the vi bundle:');
  for (const x of missingUsed) console.error(`  ${x}`);
  process.exit(1);
}
console.log('i18n used-key check passed.');
