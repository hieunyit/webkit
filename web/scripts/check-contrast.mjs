// UI-05 / §5 #25, #27: kiểm tương phản WCAG 2.1 AA của token màu (light + dark) lúc build, không chỉ lúc chạy.
// - Chữ: >= 4.5:1 (1.4.3). - Thành phần giao diện / vòng focus: >= 3:1 (1.4.11).
// Dùng: node scripts/check-contrast.mjs [--brand '#1d5fd1'] [--brand-fg '#ffffff'] [--css path/to/tokens.css]
// --brand kiểm thêm màu thương hiệu của dự án (ghi đè --wk-primary) trên cả hai theme.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

export const TEXT_MIN = 4.5;
export const UI_MIN = 3;

const DEFAULT_CSS = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../packages/webkit-ui/src/styles/tokens.css');

/** Cặp [màu chữ/thành phần, màu nền, ngưỡng, mô tả]. Màu là tên token (không có tiền tố --wk-). */
export const PAIRS = [
  // Chữ thường trên các bề mặt
  ...['bg', 'surface', 'subtle'].flatMap((bg) => [
    ['fg', bg, TEXT_MIN, 'chữ chính'],
    ['muted-fg', bg, TEXT_MIN, 'chữ phụ'],
    ['primary', bg, TEXT_MIN, 'liên kết / chữ nhấn'],
  ]),
  ['primary', 'primary-soft', TEXT_MIN, 'chữ nhấn trên nền nhấn nhạt (mục đang chọn)'],
  ['fg', 'primary-soft', TEXT_MIN, 'chữ trên nền nhấn nhạt'],
  ['muted-fg', 'primary-soft', TEXT_MIN, 'chữ phụ trên nền nhấn nhạt'],
  ['primary-fg', 'primary', TEXT_MIN, 'chữ trên nút chính'],
  // Trạng thái: chữ/biểu tượng trên nền nhạt và chữ trên nền đặc
  ...['success', 'warning', 'danger'].flatMap((s) => [
    [s, `${s}-soft`, TEXT_MIN, `chữ ${s} trên nền ${s} nhạt (Alert/Badge)`],
    [s, 'surface', TEXT_MIN, `chữ ${s} trên bề mặt`],
    [`${s}-fg`, s, TEXT_MIN, `chữ trên nút/badge ${s}`],
    ['fg', `${s}-soft`, TEXT_MIN, `chữ chính trong Alert ${s}`],
    ['muted-fg', `${s}-soft`, TEXT_MIN, `chữ phụ trong Alert ${s} (vd. ghi chú hộp xung đột 412)`],
  ]),
  // Khung điều hướng (thanh bên, thanh trên) và mục đang chọn
  ...['frame', 'frame-active'].flatMap((bg) => [
    ['fg', bg, TEXT_MIN, 'chữ điều hướng'],
    ['muted-fg', bg, TEXT_MIN, 'mục chưa chọn'],
  ]),
  ['focus', 'frame', UI_MIN, 'vòng focus trên khung điều hướng'],
  // Màu nhận diện (avatar): chữ 12px trên nền nhạt
  ...[1, 2, 3, 4, 5, 6].map((n) => [`accent-${n}`, `accent-${n}-soft`, TEXT_MIN, `avatar ${n}`]),
  // Nhãn môi trường
  ...['dev', 'staging', 'prod'].flatMap((e) => [
    [`env-${e}`, `env-${e}-bg`, TEXT_MIN, `nhãn ${e}`],
    ['on-env', `env-${e}`, TEXT_MIN, `chữ trên dải ${e}`],
  ]),
  // Thành phần giao diện (1.4.11): vòng focus, checkbox/radio, nút chính so với bề mặt
  ...['bg', 'surface'].flatMap((bg) => [
    ['focus', bg, UI_MIN, 'vòng focus'],
    ['primary', bg, UI_MIN, 'nút chính / checkbox'],
  ]),
  // Viền ô nhập là ranh giới duy nhất của control (subtle: trạng thái read-only/disabled)
  ...['bg', 'surface', 'subtle'].map((bg) => ['control-border', bg, UI_MIN, 'viền ô nhập']),
];

/** Tách các khối token: `:root` (light) và `[data-theme='dark']` (dark kế thừa light rồi ghi đè). */
export function parseThemes(css) {
  const block = (re) => {
    const m = css.match(re);
    if (!m) return {};
    const out = {};
    for (const d of m[1].matchAll(/--wk-([\w-]+)\s*:\s*([^;]+);/g)) out[d[1]] = d[2].trim();
    return out;
  };
  const light = block(/:root\s*\{([\s\S]*?)\n\}/);
  const darkOwn = block(/\[data-theme='dark'\][^{]*\{([\s\S]*?)\n\}/);
  return { light, dark: { ...light, ...darkOwn } };
}

function resolve(tokens, name, seen = new Set()) {
  const v = tokens[name];
  if (v === undefined) throw new Error(`thiếu token --wk-${name}`);
  const ref = v.match(/^var\(--wk-([\w-]+)\)$/);
  if (!ref) return v;
  if (seen.has(name)) throw new Error(`token vòng lặp --wk-${name}`);
  seen.add(name);
  return resolve(tokens, ref[1], seen);
}

export function parseHex(hex) {
  const h = hex.trim().replace(/^#/, '');
  const full = h.length === 3 ? h.split('').map((c) => c + c).join('') : h;
  if (!/^[0-9a-f]{6}$/i.test(full)) throw new Error(`màu không phải hex: ${hex}`);
  return [0, 2, 4].map((i) => parseInt(full.slice(i, i + 2), 16) / 255);
}

function luminance(hex) {
  const [r, g, b] = parseHex(hex).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** Tỉ lệ tương phản WCAG 2.1 giữa hai màu hex (1..21). */
export function contrastRatio(a, b) {
  const [l1, l2] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (l1 + 0.05) / (l2 + 0.05);
}

/** Kiểm mọi cặp trên một bộ token; trả danh sách lỗi (rỗng = đạt). */
export function checkTokens(tokens, theme, pairs = PAIRS) {
  const failures = [];
  for (const [fg, bg, min, what] of pairs) {
    const ratio = contrastRatio(resolve(tokens, fg), resolve(tokens, bg));
    if (ratio + 1e-9 < min) {
      failures.push({ theme, fg, bg, min, ratio: Math.round(ratio * 100) / 100, what });
    }
  }
  return failures;
}

/** Kiểm cả hai theme của tokens.css, có thể kèm màu thương hiệu dự án. */
export function checkCss(css, { brand, brandFg } = {}) {
  const themes = parseThemes(css);
  const failures = [];
  for (const [name, tokens] of Object.entries(themes)) {
    failures.push(...checkTokens(tokens, name));
    if (brand) {
      const branded = { ...tokens, primary: brand, ...(brandFg ? { 'primary-fg': brandFg } : {}) };
      failures.push(...checkTokens(branded, `${name}+brand`));
    }
  }
  return failures;
}

function arg(name) {
  const i = process.argv.indexOf(name);
  return i > 0 ? process.argv[i + 1] : undefined;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const cssPath = arg('--css') ? path.resolve(arg('--css')) : DEFAULT_CSS;
  const failures = checkCss(fs.readFileSync(cssPath, 'utf8'), { brand: arg('--brand'), brandFg: arg('--brand-fg') });
  const checked = PAIRS.length * 2 * (arg('--brand') ? 2 : 1);
  if (failures.length > 0) {
    console.error(`FAILED: ${failures.length}/${checked} cặp màu dưới ngưỡng WCAG AA (${path.relative(process.cwd(), cssPath)}):`);
    for (const f of failures) {
      console.error(`  [${f.theme}] --wk-${f.fg} trên --wk-${f.bg}: ${f.ratio}:1 < ${f.min}:1 (${f.what})`);
    }
    process.exit(1);
  }
  console.log(`check:contrast OK: ${checked} cặp màu (light + dark) đạt WCAG AA (chữ ${TEXT_MIN}:1, UI ${UI_MIN}:1).`);
}
