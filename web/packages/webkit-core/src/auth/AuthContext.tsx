import { readPrefCache } from '../prefs/prefCache';
import { getDraftOwner, setDraftOwner } from './sessionEvents';
import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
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
  /**
   * Lỗi tạm thời (mạng, 5xx, 429) của lần tải phiên gần nhất; null khi đã tải được. Khi `status` vẫn là 'loading' thì
   * chưa biết người dùng còn phiên hay không: hiện trang lỗi kèm nút thử lại (`refreshSession`), không đẩy về /login.
   */
  sessionError: Error | null;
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

/** @internal Chỉ để PluginScope thu hẹp `api`; ứng dụng dùng useAuth(). */
export const AuthContext = createContext<AuthContextValue | null>(null);

export interface AuthProviderProps {
  api: WebkitApiClient;
  initialSession?: SessionSeed | null;
  initialUser?: UserSeed | null;
  initialMeta?: MetaSeed | null;
  initialPreferences?: PreferencesSeed | null;
  skipInitialFetch?: boolean;
  /** Người dùng bấm đăng xuất (gọi trước khi trạng thái đổi, để phân biệt với phiên hết hạn). */
  onLogout?: () => void;
  /**
   * Dữ liệu của phiên cũ không còn hợp lệ: đăng xuất, hết phiên, hoặc phiên đã thuộc về người dùng khác. Lớp ngoài dọn
   * mọi cache theo người dùng ở đây (huỷ truy vấn đang chạy rồi xoá cache React Query).
   */
  onSessionClear?: () => void;
  /** Cho phép lớp ngoài (hook 401 onUnauthenticated) xoá sạch trạng thái phiên của AuthProvider. */
  clearAuthRef?: { current: (() => void) | null };
  children: React.ReactNode;
}

export function AuthProvider({
  api,
  initialSession = null,
  initialUser = null,
  initialMeta = null,
  initialPreferences = null,
  skipInitialFetch = false,
  onLogout,
  onSessionClear,
  clearAuthRef,
  children,
}: AuthProviderProps) {
  const [session, setSession] = useState<SessionInfo | null>(initialSession as SessionInfo | null);
  const sessionRef = useRef<SessionInfo | null>(initialSession as SessionInfo | null);
  sessionRef.current = session;
  const [user, setUser] = useState<User | null>(initialUser as User | null);
  const [meta, setMeta] = useState<AppMeta | null>(initialMeta as AppMeta | null);
  const [preferences, setPreferences] = useState<UserPreferences | null>(initialPreferences as UserPreferences | null);
  const [status, setStatus] = useState<AuthStatus>(
    initialSession ? initialSession.status : skipInitialFetch ? 'unauthenticated' : 'loading',
  );
  const [scope, setScope] = useState<string | null>(null);

  const [sessionError, setSessionError] = useState<Error | null>(null);
  // Mỗi lần phiên bị xoá thì tăng epoch: câu trả lời về muộn của phiên trước so epoch rồi tự bỏ, không ghi lại dữ liệu.
  const epochRef = useRef(0);
  const csrfRef = useRef<string | null>((initialSession as SessionInfo | null)?.csrf_token ?? null);
  const userIdRef = useRef<string | null>((initialUser as User | null)?.id ?? null);
  if (userIdRef.current !== null && getDraftOwner() !== userIdRef.current) setDraftOwner(userIdRef.current);
  const onSessionClearRef = useRef(onSessionClear);
  onSessionClearRef.current = onSessionClear;

  /** Bỏ mọi dữ liệu gắn với người dùng hiện tại (không đổi status). */
  const dropUserData = useCallback(() => {
    epochRef.current += 1;
    csrfRef.current = null;
    userIdRef.current = null;
    setDraftOwner(null);
    api.setCsrfToken(null);
    api.clearEtagCache();
    setUser(null);
    setMeta(null);
    setPreferences(null);
    setScope(null);
    setSessionError(null);
    onSessionClearRef.current?.();
  }, [api]);

  const clearAuth = useCallback(() => {
    dropUserData();
    setSession(null);
    setStatus('unauthenticated');
  }, [dropUserData]);

  const fetchUserAndMeta = useCallback(
    () => Promise.allSettled([api.GET('/me'), api.GET('/meta'), api.GET('/me/preferences')]),
    [api],
  );

  const loadUserAndMeta = useCallback(async () => {
    let epoch = epochRef.current;
    let [meRes, metaRes, prefRes] = await fetchUserAndMeta();
    if (epochRef.current !== epoch) return;
    if (meRes.status === 'fulfilled' && userIdRef.current !== null && meRes.value.id !== userIdRef.current) {
      // Cookie phiên dùng chung giữa các tab: tab khác đã đăng nhập bằng người khác. Session không mang user nên chỉ /me
      // cho biết. Dọn dữ liệu người cũ rồi tải lại (ETag vừa nhận cũng đã bị dọn).
      const csrf = csrfRef.current;
      dropUserData();
      csrfRef.current = csrf;
      api.setCsrfToken(csrf);
      setStatus('loading');
      epoch = epochRef.current;
      [meRes, metaRes, prefRes] = await fetchUserAndMeta();
      if (epochRef.current !== epoch) return;
      setStatus('active');
    }
    if (meRes.status === 'fulfilled') {
      setUser(meRes.value);
      userIdRef.current = meRes.value.id;
      setDraftOwner(meRes.value.id);
    }
    if (metaRes.status === 'fulfilled') setMeta(metaRes.value as AppMeta);
    if (prefRes.status === 'fulfilled') setPreferences(prefRes.value);
  }, [api, dropUserData, fetchUserAndMeta]);

  const refreshMeta = useCallback(async () => {
    const epoch = epochRef.current;
    const next = (await api.GET('/meta')) as AppMeta;
    if (epochRef.current === epoch) setMeta(next);
  }, [api]);

  const acceptSession = useCallback(
    async (next: SessionInfo) => {
      if (next.csrf_token) {
        csrfRef.current = next.csrf_token;
        api.setCsrfToken(next.csrf_token);
      }
      setSession(next);
      setSessionError(null);
      setStatus(next.status);
      if (next.status === 'active') await loadUserAndMeta();
    },
    [api, loadUserAndMeta],
  );

  useEffect(() => {
    if (!clearAuthRef) return;
    clearAuthRef.current = clearAuth;
    return () => {
      if (clearAuthRef.current === clearAuth) clearAuthRef.current = null;
    };
  }, [clearAuthRef, clearAuth]);

  const refreshSession = useCallback(async () => {
    const epoch = epochRef.current;
    try {
      const current = await api.GET('/auth/sessions/current', { skipErrorHooks: true });
      if (epochRef.current !== epoch) {
        api.setCsrfToken(csrfRef.current); // client tự nhận csrf_token trong body: trả lại token của phiên hiện tại
        return;
      }
      if (current.status === 'active' && sessionRef.current?.status === 'active' && userIdRef.current !== null) {
        if (current.csrf_token) {
          csrfRef.current = current.csrf_token;
          api.setCsrfToken(current.csrf_token);
        }
        setSession(current);
        setSessionError(null);
        // The session endpoint identifies its owner. A different account may have replaced the
        // shared cookie in another tab, so reload user-scoped state only when that identity changed.
        if (current.user && userIdRef.current !== current.user.id) {
          const csrf = csrfRef.current;
          dropUserData();
          csrfRef.current = csrf;
          api.setCsrfToken(csrf);
          setStatus('loading');
          const resetEpoch = epochRef.current;
          await loadUserAndMeta();
          if (epochRef.current === resetEpoch) setStatus('active');
        } else if (!current.user) await acceptSession(current);
      } else {
        await acceptSession(current);
      }
    } catch (err) {
      if (epochRef.current !== epoch) return;
      // Chỉ 401/403 nghĩa là không còn phiên. Lỗi mạng, 5xx, 429 giữ nguyên trạng thái đang có.
      if (isApiError(err) && (err.status === 401 || err.status === 403)) clearAuth();
      else setSessionError(err instanceof Error ? err : new Error(String(err)));
    }
  }, [api, acceptSession, clearAuth, dropUserData, loadUserAndMeta]);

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
      await acceptSession(next);
      return next;
    },
    [api, acceptSession],
  );

  const verifyMfa = useCallback(
    async (payload: { code?: string; recovery_code?: string; webauthn_assertion?: Record<string, unknown> }) => {
      const next = await api.POST('/auth/sessions/current:verifyMfa', {
        body: payload,
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      await acceptSession(next);
      return next;
    },
    [api, acceptSession],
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
      await acceptSession(sess);
      return { session: sess, recovery_codes: recovery_codes ?? [] };
    },
    [api, acceptSession],
  );

  const confirmLink = useCallback(
    async (password: string, code?: string) => {
      const next = await api.POST('/auth/sessions/current:confirmLink', {
        body: { password, code: code ?? '' },
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      await acceptSession(next);
      return next;
    },
    [api, acceptSession],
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
      onLogout?.();
      clearAuth();
    }
  }, [api, clearAuth, onLogout]);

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
      sessionError,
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
      sessionError,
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
