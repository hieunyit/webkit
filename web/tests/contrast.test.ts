import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
// @ts-expect-error script .mjs không có khai báo kiểu
import { checkCss, contrastRatio, parseThemes } from '../scripts/check-contrast.mjs';

const css = fs.readFileSync(path.resolve(__dirname, '../packages/webkit-ui/src/styles/tokens.css'), 'utf8');

describe('N4 UI-05: check:contrast (WCAG AA cho token light + dark)', () => {
  it('TestN_10_Contrast_RatioMatchesWcag', () => {
    expect(contrastRatio('#000000', '#ffffff')).toBeCloseTo(21, 5);
    expect(contrastRatio('#ffffff', '#ffffff')).toBeCloseTo(1, 5);
    expect(contrastRatio('#777777', '#ffffff')).toBeCloseTo(4.48, 2);
  });

  it('TestN_10_Contrast_TokensPassBothThemes', () => {
    const themes = parseThemes(css);
    expect(themes.light.primary).toBe('#1d5fd1');
    expect(themes.dark.primary).toBe('#5b97ff');
    // Token chỉ khai ở light (vd. font) vẫn được dark kế thừa.
    expect(themes.dark['text-sm']).toBe(themes.light['text-sm']);
    expect(checkCss(css)).toEqual([]);
  });

  it('TestN_10_Contrast_ReportsFailingToken', () => {
    const bad = css.replace(/--wk-muted-fg: #[a-f0-9]{6};/i, '--wk-muted-fg: #a0a4ab;');
    const failures = checkCss(bad);
    expect(failures.length).toBeGreaterThan(0);
    expect(failures.every((f: { theme: string; fg: string }) => f.theme === 'light' && f.fg === 'muted-fg')).toBe(true);
  });

  it('TestN_10_Contrast_ChecksProjectBrand', () => {
    // Vàng nhạt với chữ trắng: không đạt 4.5:1 trên nút chính.
    const failures = checkCss(css, { brand: '#f5c542' });
    expect(failures.some((f: { theme: string; fg: string; bg: string }) => f.theme === 'light+brand' && f.fg === 'primary-fg' && f.bg === 'primary')).toBe(true);
    expect(checkCss(css, { brand: '#1d4ed8' }).filter((f: { theme: string }) => f.theme === 'light+brand' && f.fg === 'primary-fg')).toEqual([]);
  });
});
