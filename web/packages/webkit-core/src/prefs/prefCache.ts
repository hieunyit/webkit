/** Cache cho tuỳ chọn người dùng và tuỳ chọn hiển thị chỉ có hiệu lực trên trình duyệt. */
export const PREF_CACHE_KEYS = {
  theme: 'wk.theme',
  density: 'wk.density',
  locale: 'wk.locale',
  timezone: 'wk.timezone',
  sidebarCollapsed: 'wk.sidebar.collapsed',
  navigation: 'wk.navigation',
} as const;

export interface NavigationPreference {
  order: string[];
  hidden: string[];
}

export function readNavigationPreference(): NavigationPreference {
  try {
    const raw = readPrefCache('navigation');
    if (!raw) return { order: [], hidden: [] };
    const value: unknown = JSON.parse(raw);
    if (!value || typeof value !== 'object') return { order: [], hidden: [] };
    const record = value as Record<string, unknown>;
    const paths = (candidate: unknown) =>
      Array.isArray(candidate)
        ? [...new Set(candidate.filter((item): item is string => typeof item === 'string' && /^\/[A-Za-z0-9_./:-]{0,254}$/.test(item)))].slice(0, 100)
        : [];
    return { order: paths(record.order), hidden: paths(record.hidden) };
  } catch {
    return { order: [], hidden: [] };
  }
}

export function writeNavigationPreference(preference: NavigationPreference): void {
  writePrefCache('navigation', JSON.stringify(preference));
  if (typeof window !== 'undefined') window.dispatchEvent(new Event('wk:navigation-preferences'));
}

export function readPrefCache(key: keyof typeof PREF_CACHE_KEYS): string | null {
  try {
    return typeof window === 'undefined' ? null : window.localStorage.getItem(PREF_CACHE_KEYS[key]);
  } catch {
    return null;
  }
}

export function writePrefCache(key: keyof typeof PREF_CACHE_KEYS, value: string | null | undefined): void {
  try {
    if (typeof window === 'undefined') return;
    if (value) window.localStorage.setItem(PREF_CACHE_KEYS[key], value);
    else window.localStorage.removeItem(PREF_CACHE_KEYS[key]);
  } catch {
    // cache không khả dụng: bỏ qua
  }
}

