import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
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
  const { api, status, scope: activeScope } = useAuth();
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

  const refreshPermissions = useCallback(
    async (targetScope?: string | null) => {
      if (status !== 'active') {
        setPermissions(new Set());
        setScopedPermissions({});
        setIsLoading(false);
        return;
      }
      setIsLoading(true);
      try {
        const res = await api.GET('/me/permissions', {
          query: targetScope ? { scope: targetScope } : undefined,
        });
        if (targetScope) {
          setScopedPermissions((prev) => ({
            ...prev,
            [targetScope]: new Set(res.permissions ?? []),
          }));
        } else {
          setPermissions(new Set(res.permissions ?? []));
        }
      } catch {
        // Keep current permissions on transient error
      } finally {
        setIsLoading(false);
      }
    },
    [api, status],
  );

  useEffect(() => {
    if (skipInitialFetch) return;
    if (status === 'active') {
      void refreshPermissions(null);
    } else if (status === 'unauthenticated') {
      setPermissions(new Set());
      setScopedPermissions({});
      setIsLoading(false);
    }
  }, [status, skipInitialFetch, refreshPermissions]);

  useEffect(() => {
    if (skipInitialFetch) return;
    if (status === 'active' && activeScope) {
      void refreshPermissions(activeScope);
    }
  }, [status, activeScope, skipInitialFetch, refreshPermissions]);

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
      isLoading,
      hasPermission,
      refreshPermissions,
    }),
    [permissions, scopedPermissions, isLoading, hasPermission, refreshPermissions],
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
