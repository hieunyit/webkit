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

const pairs = [
  ['packages/webkit-app/src/i18n/admin.vi.json', 'packages/webkit-app/src/i18n/admin.en.json'],
  ['packages/webkit-app/src/i18n/settings.vi.json', 'packages/webkit-app/src/i18n/settings.en.json'],
  ['packages/webkit-app/src/i18n/bulk.vi.json', 'packages/webkit-app/src/i18n/bulk.en.json'],
  ['packages/webkit-core/src/i18n/vi.json', 'packages/webkit-core/src/i18n/en.json'],
  ['apps/demo/src/modules/inventory/i18n/vi.json', 'apps/demo/src/modules/inventory/i18n/en.json'],
];

let failed = false;
for (const [viPath, enPath] of pairs) {
  const viFull = path.resolve(viPath);
  const enFull = path.resolve(enPath);
  if (!fs.existsSync(viFull) || !fs.existsSync(enFull)) continue;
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
