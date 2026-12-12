/** Cache cục bộ của tuỳ chọn người dùng (server là nguồn chuẩn). */
export const PREF_CACHE_KEYS = {
  theme: 'wk.theme',
  density: 'wk.density',
  locale: 'wk.locale',
  timezone: 'wk.timezone',
  sidebarCollapsed: 'wk.sidebar.collapsed',
} as const;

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

