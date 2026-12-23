import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { useAuth } from '../auth/AuthContext';

export interface PermissionCheckResult {
  allowed: boolean;
  isLoading: boolean;
  missingPermission?: string;
  scope?: string | null;
}

export interface PermissionContextValue {
  permissions: Set<string>;
  scopedPermissions: Record<string, Set<string>>;
  isLoading: boolean;
  /** Lần tải quyền gần nhất lỗi (mạng, 5xx): chưa kết luận được là thiếu quyền. */
  isError: boolean;
  hasPermission: (permission?: string, scope?: string | null) => boolean;
  refreshPermissions: (scope?: string | null) => Promise<void>;
}

const PermissionContext = createContext<PermissionContextValue | null>(null);

export interface PermissionProviderProps {
  initialPermissions?: string[];
  initialScopedPermissions?: Record<string, string[]>;
  skipInitialFetch?: boolean;
  children: React.ReactNode;
}

export function PermissionProvider({
  initialPermissions,
  initialScopedPermissions,
  skipInitialFetch = false,
  children,
}: PermissionProviderProps) {
  const { api, status, scope: activeScope, user } = useAuth();
  const [permissions, setPermissions] = useState<Set<string>>(
    () => new Set(initialPermissions ?? []),
  );
  const [scopedPermissions, setScopedPermissions] = useState<Record<string, Set<string>>>(() => {
    const map: Record<string, Set<string>> = {};
    if (initialScopedPermissions) {
      for (const [k, list] of Object.entries(initialScopedPermissions)) {
        map[k] = new Set(list);
      }
    }
    return map;
  });
  const [isLoading, setIsLoading] = useState<boolean>(
    !initialPermissions && !skipInitialFetch && status === 'active',
  );
  // Đã có câu trả lời đầu tiên của phiên này chưa: effect tải quyền chạy SAU lần vẽ đầu của status 'active', nên thiếu
  // cờ này thì trang 403 nháy lên mỗi lần tải lại trang, kể cả với người có đủ quyền.
  const [fetched, setFetched] = useState(Boolean(initialPermissions) || skipInitialFetch);
  // Theo dõi số thứ tự & AbortController theo từng luồng ('global' và 'scoped') để đổi scope nhanh không ghi đè ngược.
  const seqRef = useRef<Map<string, number>>(new Map());
  const controllersRef = useRef<Map<string, AbortController>>(new Map());
  const hadSessionRef = useRef(false);
  const previousUserIDRef = useRef(user?.id ?? null);
  const [failed, setFailed] = useState<ReadonlySet<string>>(new Set());

  const abortAll = useCallback(() => {
    for (const ac of controllersRef.current.values()) ac.abort();
    controllersRef.current.clear();
    for (const [k, v] of seqRef.current.entries()) seqRef.current.set(k, v + 1);
  }, []);

  /** Bỏ mọi quyền của phiên trước, kể cả câu trả lời đang trên đường về. */
  const reset = useCallback(() => {
    abortAll();
    setPermissions(new Set());
    setScopedPermissions({});
    setFailed(new Set());
    setIsLoading(false);
    setFetched(false);
  }, [abortAll]);

  useEffect(() => abortAll, [abortAll]);

  const refreshPermissions = useCallback(
    async (targetScope?: string | null) => {
      if (status !== 'active') {
        reset();
        return;
      }
      const lane = targetScope ? 'scoped' : 'global';
      controllersRef.current.get(lane)?.abort();
      const ac = new AbortController();
      controllersRef.current.set(lane, ac);
      const seq = (seqRef.current.get(lane) ?? 0) + 1;
      seqRef.current.set(lane, seq);

      setIsLoading(true);
      try {
        const res = await api.GET('/me/permissions', {
          query: targetScope ? { scope: targetScope } : undefined,
          signal: ac.signal,
        });
        if (ac.signal.aborted || seqRef.current.get(lane) !== seq) return;
        if (targetScope) {
          setScopedPermissions((prev) => ({
            ...prev,
            [targetScope]: new Set(res.permissions ?? []),
          }));
        } else {
          setPermissions(new Set(res.permissions ?? []));
        }
        setFailed((prev) => new Set([...prev].filter((l) => l !== lane)));
      } catch {
        // Giữ quyền đang có khi lỗi tạm thời; request bị huỷ (đổi scope, hết phiên) không tính là lỗi.
        if (seqRef.current.get(lane) === seq) setFailed((prev) => new Set(prev).add(lane));
      } finally {
        if (controllersRef.current.get(lane) === ac) controllersRef.current.delete(lane);
        if (seqRef.current.get(lane) === seq) {
          if (controllersRef.current.size === 0) setIsLoading(false);
          if (!targetScope) setFetched(true);
        }
      }
    },
    [api, status, reset],
  );

  useEffect(() => {
    const previousUserID = previousUserIDRef.current;
    const userChanged = Boolean(previousUserID && user?.id && previousUserID !== user.id);
    previousUserIDRef.current = user?.id ?? null;
    if (skipInitialFetch) return;
    if (status === 'active') {
      const shouldRefresh = !hadSessionRef.current || userChanged || (!fetched && !isLoading);
      hadSessionRef.current = true;
      if (shouldRefresh) {
        if (userChanged) reset();
        void refreshPermissions(null);
      }
    } else {
      if (status !== 'loading' || hadSessionRef.current) {
        // 'loading' sau khi đã có phiên = phiên vừa chuyển sang người dùng khác.
        reset();
      }
    }
  }, [status, user?.id, fetched, isLoading, skipInitialFetch, refreshPermissions, reset]);

  useEffect(() => {
    if (skipInitialFetch) return;
    if (status === 'active' && activeScope) {
      void refreshPermissions(activeScope);
    }
  }, [status, activeScope, skipInitialFetch, refreshPermissions]);

  // Scope vừa đổi nhưng quyền của nó chưa về (effect tải chạy sau lần vẽ đầu): vẫn là đang tải, không phải 403.
  const scopePending = !skipInitialFetch && Boolean(activeScope) && !scopedPermissions[activeScope!] && !failed.has('scoped');

  const hasPermission = useCallback(
    (permission?: string, targetScope?: string | null): boolean => {
      if (!permission) return true;
      if (permissions.has('*') || permissions.has(permission)) return true;
      const effectiveScope = targetScope ?? activeScope;
      if (effectiveScope) {
        const scoped = scopedPermissions[effectiveScope];
        if (scoped && (scoped.has('*') || scoped.has(permission))) {
          return true;
        }
      }
      return false;
    },
    [permissions, scopedPermissions, activeScope],
  );

  const value = useMemo<PermissionContextValue>(
    () => ({
      permissions,
      scopedPermissions,
      isLoading: isLoading || (status === 'active' && (!fetched || scopePending)),
      isError: failed.size > 0,
      hasPermission,
      refreshPermissions,
    }),
    [permissions, scopedPermissions, isLoading, status, fetched, scopePending, failed, hasPermission, refreshPermissions],
  );

  return <PermissionContext.Provider value={value}>{children}</PermissionContext.Provider>;
}

export function usePermissions(): PermissionContextValue {
  const ctx = useContext(PermissionContext);
  if (!ctx) {
    throw new Error('usePermissions must be used within PermissionProvider');
  }
  return ctx;
}

export function usePermission(permission?: string, scope?: string | null): PermissionCheckResult {
  const { hasPermission, isLoading } = usePermissions();
  const allowed = hasPermission(permission, scope);
  return {
    allowed,
    isLoading,
    missingPermission: allowed ? undefined : permission,
    scope,
  };
}

export function useHasAnyPermission(perms: string[], scope?: string | null): boolean {
  const { hasPermission } = usePermissions();
  if (perms.length === 0) return true;
  return perms.some((p) => hasPermission(p, scope));
}

export function useHasAllPermissions(perms: string[], scope?: string | null): boolean {
  const { hasPermission } = usePermissions();
  return perms.every((p) => hasPermission(p, scope));
}

export interface CanProps {
  permission: string;
  scope?: string | null;
  fallback?: React.ReactNode;
  children: React.ReactNode;
}

export function Can({ permission, scope, fallback = null, children }: CanProps) {
  const { allowed } = usePermission(permission, scope);
  return <>{allowed ? children : fallback}</>;
}
