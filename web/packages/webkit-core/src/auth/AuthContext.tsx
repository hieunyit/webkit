import { readPrefCache } from '../prefs/prefCache';
import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import type { WebkitApiClient } from '../api/client';
import { isApiError } from '../api/errors';
import { useTranslation } from 'react-i18next';
import { formatDateTime, resolveTimeZone } from '../i18n/index';
import type {
  AppMeta,
  MetaSeed,
  PreferencesSeed,
  SessionInfo,
  SessionSeed,
  SessionState,
  User,
  UserPreferences,
  UserSeed,
} from '../api/types';

export type AuthStatus = 'loading' | 'unauthenticated' | SessionState;

export interface AuthContextValue {
  api: WebkitApiClient;
  status: AuthStatus;
  session: SessionInfo | null;
  user: User | null;
  meta: AppMeta | null;
  preferences: UserPreferences | null;
  scope: string | null;
  setScope: (scope: string | null) => void;
  refreshSession: () => Promise<void>;
  /** Tải lại GET /meta (vd. sau khi bật/tắt plugin: enabled_plugins đổi → menu/route cập nhật không cần F5). */
  refreshMeta: () => Promise<void>;
  login: (email: string, password: string) => Promise<SessionInfo>;
  verifyMfa: (payload: { code?: string; recovery_code?: string; webauthn_assertion?: Record<string, unknown> }) => Promise<SessionInfo>;
  enrollMfa: () => Promise<{ otpauth_uri: string; secret: string }>;
  confirmMfa: (code: string) => Promise<{ session: SessionInfo; recovery_codes: string[] }>;
  confirmLink: (password: string, code?: string) => Promise<SessionInfo>;
  reauthenticate: (code: string) => Promise<{ elevated_until: string }>;
  logout: () => Promise<void>;
  updatePreferences: (patch: Partial<UserPreferences>) => Promise<UserPreferences>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export interface AuthProviderProps {
  api: WebkitApiClient;
  initialSession?: SessionSeed | null;
  initialUser?: UserSeed | null;
  initialMeta?: MetaSeed | null;
  initialPreferences?: PreferencesSeed | null;
  skipInitialFetch?: boolean;
  children: React.ReactNode;
}

export function AuthProvider({
  api,
  initialSession = null,
  initialUser = null,
  initialMeta = null,
  initialPreferences = null,
  skipInitialFetch = false,
  children,
}: AuthProviderProps) {
  const [session, setSession] = useState<SessionInfo | null>(initialSession as SessionInfo | null);
  const [user, setUser] = useState<User | null>(initialUser as User | null);
  const [meta, setMeta] = useState<AppMeta | null>(initialMeta as AppMeta | null);
  const [preferences, setPreferences] = useState<UserPreferences | null>(initialPreferences as UserPreferences | null);
  const [status, setStatus] = useState<AuthStatus>(
    initialSession ? initialSession.status : skipInitialFetch ? 'unauthenticated' : 'loading',
  );
  const [scope, setScope] = useState<string | null>(null);

  const loadUserAndMeta = useCallback(async () => {
    const [meRes, metaRes, prefRes] = await Promise.allSettled([
      api.GET('/me'),
      api.GET('/meta'),
      api.GET('/me/preferences'),
    ]);
    if (meRes.status === 'fulfilled') setUser(meRes.value);
    if (metaRes.status === 'fulfilled') setMeta(metaRes.value as AppMeta);
    if (prefRes.status === 'fulfilled') setPreferences(prefRes.value);
  }, [api]);

  const refreshMeta = useCallback(async () => {
    setMeta((await api.GET('/meta')) as AppMeta);
  }, [api]);

  const refreshSession = useCallback(async () => {
    try {
      const current = await api.GET('/auth/sessions/current', { skipErrorHooks: true });
      if (current.csrf_token) {
        api.setCsrfToken(current.csrf_token);
      }
      setSession(current);
      setStatus(current.status);
      if (current.status === 'active') {
        await loadUserAndMeta();
      }
    } catch (err) {
      if (isApiError(err) && err.status === 401) {
        setSession(null);
        setUser(null);
        setStatus('unauthenticated');
      } else {
        setStatus('unauthenticated');
      }
    }
  }, [api, loadUserAndMeta]);

  useEffect(() => {
    if (initialSession?.csrf_token) {
      api.setCsrfToken(initialSession.csrf_token);
    }
    if (!skipInitialFetch) {
      void refreshSession();
    }
  }, [api, initialSession, skipInitialFetch, refreshSession]);

  const login = useCallback(
    async (email: string, password: string) => {
      const next = await api.POST('/auth/sessions', {
        body: { email, password },
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      if (next.csrf_token) api.setCsrfToken(next.csrf_token);
      setSession(next);
      setStatus(next.status);
      if (next.status === 'active') {
        await loadUserAndMeta();
      }
      return next;
    },
    [api, loadUserAndMeta],
  );

  const verifyMfa = useCallback(
    async (payload: { code?: string; recovery_code?: string; webauthn_assertion?: Record<string, unknown> }) => {
      const next = await api.POST('/auth/sessions/current:verifyMfa', {
        body: payload,
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      if (next.csrf_token) api.setCsrfToken(next.csrf_token);
      setSession(next);
      setStatus(next.status);
      if (next.status === 'active') {
        await loadUserAndMeta();
      }
      return next;
    },
    [api, loadUserAndMeta],
  );

  const enrollMfa = useCallback(async () => {
    return api.POST('/auth/sessions/current:enrollMfa', {
      body: {},
      autoIdempotency: false,
      skipErrorHooks: true,
    });
  }, [api]);

  const confirmMfa = useCallback(
    async (code: string) => {
      const res = await api.POST('/auth/sessions/current:confirmMfa', {
        body: { code },
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      const { recovery_codes, ...rest } = res;
      const sess = rest;
      if (sess.csrf_token) api.setCsrfToken(sess.csrf_token);
      setSession(sess);
      setStatus(sess.status);
      if (sess.status === 'active') {
        await loadUserAndMeta();
      }
      return { session: sess, recovery_codes: recovery_codes ?? [] };
    },
    [api, loadUserAndMeta],
  );

  const confirmLink = useCallback(
    async (password: string, code?: string) => {
      const next = await api.POST('/auth/sessions/current:confirmLink', {
        body: { password, code: code ?? '' },
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      if (next.csrf_token) api.setCsrfToken(next.csrf_token);
      setSession(next);
      setStatus(next.status);
      if (next.status === 'active') {
        await loadUserAndMeta();
      }
      return next;
    },
    [api, loadUserAndMeta],
  );

  const reauthenticate = useCallback(
    async (code: string) => {
      const res = await api.POST('/auth/sessions/current:reauthenticate', {
        body: { code },
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      setSession((prev) => (prev ? { ...prev, elevated_until: res.elevated_until } : prev));
      return res;
    },
    [api],
  );

  const logout = useCallback(async () => {
    try {
      await api.DELETE('/auth/sessions/current', { skipErrorHooks: true });
    } finally {
      api.setCsrfToken(null);
      api.clearEtagCache();
      setSession(null);
      setUser(null);
      setPreferences(null);
      setStatus('unauthenticated');
    }
  }, [api]);

  const updatePreferences = useCallback(
    async (patch: Partial<UserPreferences>) => {
      try {
        const updated = await api.PATCH('/me/preferences', { body: patch });
        setPreferences(updated);
        return updated;
      } catch (err) {
        // 412: tab/thiết bị khác vừa đổi tuỳ chọn. Nạp lại bản mới (ETag + state) rồi ném lỗi để nơi gọi báo/hoàn tác.
        if (isApiError(err) && err.status === 412) {
          const latest = await api.GET('/me/preferences').catch(() => null);
          if (latest) setPreferences(latest);
        }
        throw err;
      }
    },
    [api],
  );

  const value = useMemo<AuthContextValue>(
    () => ({
      api,
      status,
      session,
      user,
      meta,
      preferences,
      scope,
      setScope,
      refreshSession,
      refreshMeta,
      login,
      verifyMfa,
      enrollMfa,
      confirmMfa,
      confirmLink,
      reauthenticate,
      logout,
      updatePreferences,
    }),
    [
      api,
      status,
      session,
      user,
      meta,
      preferences,
      scope,
      refreshSession,
      refreshMeta,
      login,
      verifyMfa,
      enrollMfa,
      confirmMfa,
      confirmLink,
      reauthenticate,
      logout,
      updatePreferences,
    ],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

/** Như useAuth nhưng trả null khi không có AuthProvider (component dùng được cả trong Storybook/test thuần). */
export function useOptionalAuth(): AuthContextValue | null {
  return useContext(AuthContext);
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error('useAuth must be used within AuthProvider');
  }
  return ctx;
}

/** Múi giờ hiệu lực của người dùng: preferences.timezone (spec: User không có timezone), rồi trình duyệt. */
export function useUserTimeZone(): string {
  const ctx = useContext(AuthContext);
  return resolveTimeZone(ctx?.preferences?.timezone ?? readPrefCache('timezone'));
}

/** Hook trả hàm định dạng ngày giờ theo múi giờ và ngôn ngữ của người dùng. */
export function useFormatDateTime(): (value: string | Date) => string {
  const tz = useUserTimeZone();
  const { i18n } = useTranslation();
  const lang = i18n.language || 'vi';
  return useCallback((value: string | Date) => formatDateTime(value, { locale: lang, timeZone: tz }), [tz, lang]);
}
