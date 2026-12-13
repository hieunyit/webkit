import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import type { BrandConfig } from '../modules/types';

export type ThemeMode = 'light' | 'dark' | 'system';
export type DensityMode = 'comfortable' | 'compact';

export interface ThemeContextValue {
  theme: ThemeMode;
  resolvedTheme: 'light' | 'dark';
  density: DensityMode;
  brand: BrandConfig;
  setTheme: (mode: ThemeMode) => void;
  setDensity: (density: DensityMode) => void;
}

const ThemeContext = createContext<ThemeContextValue | null>(null);

const HEX_COLOR_RE = /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/;

/** Chỉ nhận `#rgb` hoặc `#rrggbb` (chặn chèn CSS qua màu thương hiệu). */
export function isHexColor(v: unknown): v is string {
  return typeof v === 'string' && HEX_COLOR_RE.test(v);
}

function parseHexColor(hex: string): [number, number, number] | null {
  if (!HEX_COLOR_RE.test(hex)) return null;
  const clean = hex.slice(1);
  if (clean.length === 3) {
    const r = Number.parseInt(clean[0]! + clean[0]!, 16);
    const g = Number.parseInt(clean[1]! + clean[1]!, 16);
    const b = Number.parseInt(clean[2]! + clean[2]!, 16);
    return Number.isNaN(r) || Number.isNaN(g) || Number.isNaN(b) ? null : [r, g, b];
  }
  if (clean.length === 6) {
    const r = Number.parseInt(clean.slice(0, 2), 16);
    const g = Number.parseInt(clean.slice(2, 4), 16);
    const b = Number.parseInt(clean.slice(4, 6), 16);
    return Number.isNaN(r) || Number.isNaN(g) || Number.isNaN(b) ? null : [r, g, b];
  }
  return null;
}

function relativeLuminance([r, g, b]: [number, number, number]): number {
  const channel = (v: number) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
}

export function contrastRatio(hexA: string, hexB: string): number {
  const a = parseHexColor(hexA);
  const b = parseHexColor(hexB);
  if (!a || !b) return 0;
  const l1 = relativeLuminance(a);
  const l2 = relativeLuminance(b);
  const lighter = Math.max(l1, l2);
  const darker = Math.min(l1, l2);
  return (lighter + 0.05) / (darker + 0.05);
}

export function meetsWCAGAA(foregroundHex: string, backgroundHex: string, largeText = false): boolean {
  const ratio = contrastRatio(foregroundHex, backgroundHex);
  return ratio >= (largeText ? 3.0 : 4.5);
}

export function applyBrandTokens(brand: BrandConfig, root?: HTMLElement, resolvedTheme?: 'light' | 'dark'): void {
  const target = root ?? (typeof document !== 'undefined' ? document.documentElement : undefined);
  if (!target) return;
  const isDark =
    resolvedTheme === 'dark' ||
    (resolvedTheme === undefined && (target.classList.contains('dark') || target.getAttribute('data-theme') === 'dark'));
  if (brand.primaryColor) {
    const fg = brand.primaryForegroundColor ?? '#ffffff';
    if (!isHexColor(brand.primaryColor) || !isHexColor(fg)) {
      throw new Error(`Brand color must be #rgb or #rrggbb (got "${brand.primaryColor}" / "${fg}")`);
    }
    if (!meetsWCAGAA(fg, brand.primaryColor)) {
      throw new Error(
        `Brand primary color ${brand.primaryColor} with foreground ${fg} fails WCAG 2.1 AA contrast (>= 4.5:1)`,
      );
    }
    // Màu thương hiệu chỉ áp cho nền sáng: nền tối giữ --wk-primary của token (đủ tương phản trên nền tối).
    // Dùng CSSOM setProperty/removeProperty thay vì chèn <style> để không bị CSP style-src 'self' chặn.
    if (isDark) {
      target.style.removeProperty('--wk-primary');
      target.style.removeProperty('--wk-primary-fg');
    } else {
      target.style.setProperty('--wk-primary', brand.primaryColor);
      target.style.setProperty('--wk-primary-fg', fg);
    }
  } else {
    target.style.removeProperty('--wk-primary');
    target.style.removeProperty('--wk-primary-fg');
  }
}

function readStorage(key: string): string | null {
  try {
    return typeof window !== 'undefined' ? window.localStorage.getItem(key) : null;
  } catch {
    return null;
  }
}

function writeStorage(key: string, value: string): void {
  try {
    if (typeof window !== 'undefined') window.localStorage.setItem(key, value);
  } catch {
    // Ignore storage quota / private mode errors
  }
}

function getSystemTheme(): 'light' | 'dark' {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return 'light';
  }
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

export function ThemeProvider({
  brand,
  initialTheme = 'system',
  initialDensity = 'comfortable',
  children,
}: {
  brand: BrandConfig;
  initialTheme?: ThemeMode;
  initialDensity?: DensityMode;
  children: React.ReactNode;
}) {
  const [theme, setThemeState] = useState<ThemeMode>(() => {
    const saved = readStorage('wk.theme') as ThemeMode | null;
    if (saved === 'light' || saved === 'dark' || saved === 'system') return saved;
    return initialTheme;
  });

  const [density, setDensityState] = useState<DensityMode>(() => {
    const saved = readStorage('wk.density') as DensityMode | null;
    if (saved === 'comfortable' || saved === 'compact') return saved;
    return initialDensity;
  });

  const [systemTheme, setSystemTheme] = useState<'light' | 'dark'>(getSystemTheme);

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    const onChange = () => setSystemTheme(mq.matches ? 'dark' : 'light');
    mq.addEventListener?.('change', onChange);
    return () => mq.removeEventListener?.('change', onChange);
  }, []);

  const resolvedTheme: 'light' | 'dark' = theme === 'system' ? systemTheme : theme;

  useEffect(() => {
    if (typeof document === 'undefined') return;
    const el = document.documentElement;
    el.setAttribute('data-theme', resolvedTheme);
    el.classList.toggle('dark', resolvedTheme === 'dark');
    el.setAttribute('data-density', density);
    applyBrandTokens(brand, el, resolvedTheme);
  }, [resolvedTheme, density, brand]);

  const setTheme = useCallback((mode: ThemeMode) => {
    setThemeState(mode);
    writeStorage('wk.theme', mode);
  }, []);

  const setDensity = useCallback((mode: DensityMode) => {
    setDensityState(mode);
    writeStorage('wk.density', mode);
  }, []);

  const value = useMemo<ThemeContextValue>(
    () => ({
      theme,
      resolvedTheme,
      density,
      brand,
      setTheme,
      setDensity,
    }),
    [theme, resolvedTheme, density, brand, setTheme, setDensity],
  );

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

/** Như `useTheme` nhưng trả null khi không có ThemeProvider (component thư viện dùng được cả ngoài app). */
export function useOptionalTheme(): ThemeContextValue | null {
  return useContext(ThemeContext);
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) {
    throw new Error('useTheme must be used within ThemeProvider');
  }
  return ctx;
}
