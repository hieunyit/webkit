import i18next, { type i18n as I18nInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';
import viCore from './vi.json';
import type { WebkitModule } from '../modules/types';
import { setErrorTranslator } from '../api/errorText';

export const CORE_NAMESPACE = 'core';
export const SUPPORTED_LOCALES = ['vi', 'en'] as const;
export type SupportedLocale = (typeof SUPPORTED_LOCALES)[number];

let sharedI18n: I18nInstance | null = null;

/**
 * Core strings other than Vietnamese load on demand: Vietnamese is the default and the fallback, so it ships in the
 * initial JS; English (about 6 KB gzip) is fetched only when it is the active language. i18next waits for it before
 * `changeLanguage` resolves, and `useTranslation().ready` stays false until it is in (createApp shows the loading state).
 * Other namespaces are added by addResourceBundle (modules, lazy bundles): the backend returns nothing for them.
 */
const coreLocaleBackend = {
  type: 'backend' as const,
  init() {},
  read(lng: string, ns: string, callback: (err: unknown, data?: Record<string, unknown> | boolean) => void) {
    if (ns === CORE_NAMESPACE && lng === 'en') {
      import('./en.json').then(
        (m) => callback(null, (m.default ?? m) as Record<string, unknown>),
        (err: unknown) => callback(err, false),
      );
    } else {
      callback(null, {});
    }
  },
};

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
  void instance.use(coreLocaleBackend).use(initReactI18next).init({
    lng: initial,
    fallbackLng: 'vi',
    supportedLngs: [...SUPPORTED_LOCALES],
    defaultNS: CORE_NAMESPACE,
    ns: [CORE_NAMESPACE],
    resources: {
      vi: { [CORE_NAMESPACE]: viCore },
    },
    // Bundled Vietnamese plus the backend above for the rest; init runs at once (Vietnamese needs no fetch).
    partialBundledLanguages: true,
    initAsync: false,
    interpolation: {
      escapeValue: false,
    },
    react: {
      useSuspense: false,
      // Re-render translated pages immediately on language changes and when lazy namespaces are added.
      bindI18n: 'languageChanged loaded',
      bindI18nStore: 'added removed',
    },
  });
  // O2: hàm hiển thị lỗi không có sẵn `t` (applyProblemErrorsToForm...) dịch theo instance mới nhất.
  setErrorTranslator((key, opts) => String(instance.t(key, { ns: CORE_NAMESPACE, ...opts } as never)));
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
  const loads: Promise<void>[] = [];
  for (const mod of modules) {
    if (!mod.i18n) continue;
    if (mod.id === CORE_NAMESPACE) {
      throw new Error('Module cannot overwrite core i18n namespace');
    }
    for (const lng of SUPPORTED_LOCALES) {
      const loader = mod.i18n[lng];
      if (!loader) continue;
      // Song song: mọi bundle của mọi module tải cùng lúc thay vì tuần tự.
      loads.push(
        loader().then((bundle) => {
          instance.addResourceBundle(lng, mod.id, bundle.default ?? bundle, true, false);
        }),
      );
    }
  }
  await Promise.all(loads);
}

/** Tài nguyên kiểu Suspense cho i18n của module: `read()` ném promise tới khi mọi bundle đã nạp. */
export interface ModuleI18nResource {
  readonly promise: Promise<void>;
  read(): void;
}

/**
 * X7: bắt đầu nạp i18n của module ngay (lúc createApp) và trả tài nguyên cho Suspense, để shell/trang module
 * chỉ vẽ sau khi bundle có mặt (không nháy key thô). Lỗi nạp không chặn ứng dụng: ghi console và hiển thị key.
 */
export function createModuleI18nResource(instance: I18nInstance, modules: WebkitModule[]): ModuleI18nResource {
  let done = !modules.some((m) => m.i18n);
  const promise = registerModuleI18n(instance, modules).then(
    () => {
      done = true;
    },
    (err: unknown) => {
      done = true;
      console.error('[webkit] module i18n failed to load', err);
    },
  );
  return {
    promise,
    read() {
      if (!done) throw promise;
    },
  };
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
