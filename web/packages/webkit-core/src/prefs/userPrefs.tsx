import { useCallback, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { useAuth, useOptionalAuth } from '../auth/AuthContext';
import { SUPPORTED_LOCALES, type SupportedLocale } from '../i18n/index';
import { writePrefCache } from './prefCache';
import { useOptionalTheme, useTheme, type DensityMode, type ThemeMode } from '../theme/ThemeContext';

/**
 * Tuỳ chọn người dùng (theme, density, ngôn ngữ, múi giờ): SERVER là nguồn chuẩn
 * (GET /me/preferences, GET /me; ghi bằng PATCH /me/preferences và PATCH /me).
 * localStorage chỉ là cache để vẽ ngay khi tải trang, trước khi đăng nhập/tải xong.
 */
export function isSupportedLocale(v: unknown): v is SupportedLocale {
  return typeof v === 'string' && (SUPPORTED_LOCALES as readonly string[]).includes(v);
}

/** Đồng bộ server -> giao diện mỗi khi hồ sơ/tuỳ chọn từ server về (đăng nhập, làm mới). Đặt trong AuthProvider + ThemeProvider. */
export function PreferencesSync(): null {
  const { preferences, user } = useAuth();
  const { setTheme, setDensity } = useTheme();
  const { i18n } = useTranslation();

  const theme = preferences?.theme;
  const density = preferences?.table_density;
  const timezone = preferences?.timezone;
  const locale = user?.locale;

  useEffect(() => {
    if (theme) setTheme(theme as ThemeMode);
  }, [theme, setTheme]);
  useEffect(() => {
    if (density) setDensity(density as DensityMode);
  }, [density, setDensity]);
  useEffect(() => {
    if (timezone !== undefined) writePrefCache('timezone', timezone);
  }, [timezone]);
  // Apply the server's locale when it changes (sign-in, a newer profile), not on every render: the language switch
  // changes i18n first and the profile in this context may still hold the old locale (refreshSession does not reload
  // /me), so comparing with i18n.language on each render switched the language straight back until a page reload.
  const appliedLocale = useRef<string | null>(null);
  useEffect(() => {
    if (!isSupportedLocale(locale) || appliedLocale.current === locale) return;
    appliedLocale.current = locale;
    writePrefCache('locale', locale);
    if (i18n.language !== locale) void i18n.changeLanguage(locale);
  }, [locale, i18n]);
  return null;
}

/** Hàm đổi tuỳ chọn: áp ngay (lạc quan) rồi lưu lên server; lỗi thì hoàn về giá trị trước và ném lại. */
export function usePreferenceActions() {
  const { api, updatePreferences, refreshSession } = useAuth();
  const theme = useTheme();
  const { i18n } = useTranslation();

  const setThemeMode = useCallback(
    async (mode: ThemeMode) => {
      const prev = theme.theme;
      theme.setTheme(mode);
      try {
        await updatePreferences({ theme: mode });
      } catch (err) {
        theme.setTheme(prev);
        throw err;
      }
    },
    [theme, updatePreferences],
  );

  const setDensityMode = useCallback(
    async (mode: DensityMode) => {
      const prev = theme.density;
      theme.setDensity(mode);
      try {
        await updatePreferences({ table_density: mode });
      } catch (err) {
        theme.setDensity(prev);
        throw err;
      }
    },
    [theme, updatePreferences],
  );

  const setTimezone = useCallback(
    async (tz: string) => {
      await updatePreferences({ timezone: tz });
      writePrefCache('timezone', tz);
    },
    [updatePreferences],
  );

  const setLocale = useCallback(
    async (locale: SupportedLocale) => {
      const prev = i18n.language;
      await i18n.changeLanguage(locale);
      try {
        await api.PATCH('/me', { body: { locale } });
        writePrefCache('locale', locale);
        await refreshSession();
      } catch (err) {
        await i18n.changeLanguage(prev);
        throw err;
      }
    },
    [api, i18n, refreshSession],
  );

  /** UI-01: trạng thái thu gọn sidebar theo người dùng. Ghi cache ngay rồi lưu server; lỗi lưu thì giữ cache (không chặn UI). */
  const setSidebarCollapsed = useCallback(
    async (collapsed: boolean) => {
      writePrefCache('sidebarCollapsed', String(collapsed));
      await updatePreferences({ is_sidebar_collapsed: collapsed });
    },
    [updatePreferences],
  );

  return { setTheme: setThemeMode, setDensity: setDensityMode, setTimezone, setLocale, setSidebarCollapsed };
}

/**
 * Mật độ bảng theo tuỳ chọn tài khoản (preferences.table_density) cho DataTable: đọc từ ThemeProvider,
 * đổi thì áp ngay rồi lưu server (lỗi thì hoàn lại). Ngoài ThemeProvider (story/test) trả null.
 */
export function useDensityPreference(): { density: DensityMode; setDensity: (mode: DensityMode) => Promise<void> } | null {
  const theme = useOptionalTheme();
  const auth = useOptionalAuth();
  const update = auth?.updatePreferences;
  const themeSet = theme?.setDensity;
  const current = theme?.density;
  const setDensity = useCallback(
    async (mode: DensityMode) => {
      if (!themeSet) return;
      const prev = current;
      themeSet(mode);
      if (!update) return;
      try {
        await update({ table_density: mode });
      } catch (err) {
        if (prev) themeSet(prev);
        throw err;
      }
    },
    [themeSet, current, update],
  );
  if (!theme) return null;
  return { density: theme.density, setDensity };
}
