import { useCallback, useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { useAuth } from '../auth/AuthContext';
import { SUPPORTED_LOCALES, type SupportedLocale } from '../i18n/index';
import { writePrefCache } from './prefCache';
import { useTheme, type DensityMode, type ThemeMode } from '../theme/ThemeContext';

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
    if (timezone) writePrefCache('timezone', timezone);
  }, [timezone]);
  useEffect(() => {
    if (!isSupportedLocale(locale)) return;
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

  return { setTheme: setThemeMode, setDensity: setDensityMode, setTimezone, setLocale };
}
