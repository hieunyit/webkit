import i18next, { type i18n as I18nInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';
import viCore from './vi.json';
import enCore from './en.json';
import type { WebkitModule } from '../modules/types';

export const CORE_NAMESPACE = 'core';
export const SUPPORTED_LOCALES = ['vi', 'en'] as const;
export type SupportedLocale = (typeof SUPPORTED_LOCALES)[number];

let sharedI18n: I18nInstance | null = null;

export function createWebkitI18n(defaultLocale: SupportedLocale = 'vi'): I18nInstance {
  const instance = i18next.createInstance();
  // Cache cục bộ (server vẫn là nguồn chuẩn, PreferencesSync ghi đè sau khi đăng nhập): vẽ đúng ngôn ngữ ngay khi tải trang.
  let cached: string | null = null;
  try {
    cached = typeof window === 'undefined' ? null : window.localStorage.getItem('wk.locale');
  } catch {
    cached = null;
  }
  const initial = (SUPPORTED_LOCALES as readonly string[]).includes(cached ?? '') ? (cached as SupportedLocale) : defaultLocale;
  void instance.use(initReactI18next).init({
    lng: initial,
    fallbackLng: 'vi',
    supportedLngs: [...SUPPORTED_LOCALES],
    defaultNS: CORE_NAMESPACE,
    ns: [CORE_NAMESPACE],
    resources: {
      vi: { [CORE_NAMESPACE]: viCore },
      en: { [CORE_NAMESPACE]: enCore },
    },
    interpolation: {
      escapeValue: false,
    },
    react: {
      useSuspense: false,
    },
  });
  return instance;
}

export function getWebkitI18n(): I18nInstance {
  if (!sharedI18n) {
    sharedI18n = createWebkitI18n('vi');
  }
  return sharedI18n;
}

export async function registerModuleI18n(
  instance: I18nInstance,
  modules: WebkitModule[],
): Promise<void> {
  for (const mod of modules) {
    if (!mod.i18n) continue;
    if (mod.id === CORE_NAMESPACE) {
      throw new Error('Module cannot overwrite core i18n namespace');
    }
    if (mod.i18n.vi) {
      const bundle = await mod.i18n.vi();
      instance.addResourceBundle('vi', mod.id, bundle.default ?? bundle, true, false);
    }
    if (mod.i18n.en) {
      const bundle = await mod.i18n.en();
      instance.addResourceBundle('en', mod.id, bundle.default ?? bundle, true, false);
    }
  }
}

/** Múi giờ của trình duyệt (mặc định khi người dùng chưa chọn). */
export function browserTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  } catch {
    return 'UTC';
  }
}

/** Múi giờ hiệu lực: tuỳ chọn hợp lệ (IANA) của người dùng, ngược lại theo trình duyệt. */
export function resolveTimeZone(preferred?: string | null): string {
  if (preferred) {
    try {
      new Intl.DateTimeFormat('en', { timeZone: preferred });
      return preferred;
    } catch {
      // IANA không hợp lệ: rơi về trình duyệt
    }
  }
  return browserTimeZone();
}

/** Bộ định dạng giờ DUY NHẤT của ứng dụng; luôn có múi giờ rõ ràng. */
export function formatDateTime(
  value: string | Date,
  options?: { locale?: string; timeZone?: string },
): string {
  const date = typeof value === 'string' ? new Date(value) : value;
  if (Number.isNaN(date.getTime())) return String(value);
  return new Intl.DateTimeFormat(options?.locale ?? 'vi', {
    dateStyle: 'medium',
    timeStyle: 'medium',
    timeZone: resolveTimeZone(options?.timeZone),
  }).format(date);
}

export function formatRelativeTime(
  value: string | Date,
  options?: { locale?: string; now?: Date },
): string {
  const date = typeof value === 'string' ? new Date(value) : value;
  if (Number.isNaN(date.getTime())) return String(value);
  const now = options?.now ?? new Date();
  const diffSec = Math.round((date.getTime() - now.getTime()) / 1000);
  const absSec = Math.abs(diffSec);
  const rtf = new Intl.RelativeTimeFormat(options?.locale ?? 'vi', { numeric: 'auto' });

  if (absSec < 60) return rtf.format(diffSec, 'second');
  const diffMin = Math.round(diffSec / 60);
  if (Math.abs(diffMin) < 60) return rtf.format(diffMin, 'minute');
  const diffHr = Math.round(diffMin / 60);
  if (Math.abs(diffHr) < 24) return rtf.format(diffHr, 'hour');
  const diffDay = Math.round(diffHr / 24);
  if (Math.abs(diffDay) < 30) return rtf.format(diffDay, 'day');
  const diffMonth = Math.round(diffDay / 30);
  if (Math.abs(diffMonth) < 12) return rtf.format(diffMonth, 'month');
  return rtf.format(Math.round(diffDay / 365), 'year');
}

export function formatNumber(value: number, locale = 'vi'): string {
  return new Intl.NumberFormat(locale).format(value);
}
