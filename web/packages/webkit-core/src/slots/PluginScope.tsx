import React, { createContext, useContext, useMemo } from 'react';
import { AuthContext } from '../auth/AuthContext';
import { pluginApi } from '../api/pluginApi';

export interface PluginScopeValue {
  /** Id này là plugin (không phải module của ứng dụng). */
  isPlugin: (id: string) => boolean;
  /** Bọc giao diện của plugin bằng QueryClient riêng của nó. Nằm ở webkit-app vì core không phụ thuộc React Query. */
  Wrapper: React.ComponentType<{ pluginId: string; children: React.ReactNode }>;
}

export const PluginScopeContext = createContext<PluginScopeValue | null>(null);

/** Trong giao diện plugin, `useAuth().api` là bản thu hẹp (pluginApi); phần còn lại của phiên giữ nguyên. */
function PluginAuthScope({ children }: { children: React.ReactNode }) {
  const ctx = useContext(AuthContext);
  const value = useMemo(() => ctx && { ...ctx, api: pluginApi(ctx.api) }, [ctx]);
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

/**
 * T4: giao diện của plugin chạy với QueryClient riêng và `useAuth().api` đã thu hẹp (không đổi được hook hay CSRF của client
 * chung). Module của ứng dụng, hoặc không có PluginScopeContext, thì render nguyên. Đây là chặn ở tầng API công khai, không
 * phải sandbox: plugin vẫn chạy cùng JavaScript realm với trang (docs/en/guides/plugin-isolation.md).
 */
export function PluginScope({ pluginId, children }: { pluginId: string; children: React.ReactNode }) {
  const scope = useContext(PluginScopeContext);
  if (!scope?.isPlugin(pluginId)) return <>{children}</>;
  return (
    <scope.Wrapper pluginId={pluginId}>
      <PluginAuthScope>{children}</PluginAuthScope>
    </scope.Wrapper>
  );
}
