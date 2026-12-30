import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { useAuth, useTheme } from '@hieunyit/webkit-core';
import { Card, EnvBadge } from '@hieunyit/webkit-ui';

/** GET /auth/sso/providers (công khai): chế độ SSO, danh sách IdP, nhãn môi trường. Dùng chung một lần tải. */
export function usePublicSignInConfig(enabled = true) {
  const { api } = useAuth();
  return useQuery({
    queryKey: ['auth', 'sign-in-config'],
    enabled,
    retry: false,
    staleTime: 60_000,
    meta: { silent: true },
    queryFn: () => api.GET('/auth/sso/providers', { skipErrorHooks: true, background: true }),
  });
}

export function AuthCardShell({
  title,
  subtitle,
  children,
}: {
  title: string;
  subtitle?: string;
  children: React.ReactNode;
}) {
  const { brand } = useTheme();
  const { meta: authMeta } = useAuth();
  // GET /meta cần đăng nhập: trước đó nhãn môi trường lấy từ cấu hình công khai của trang đăng nhập.
  const publicConfig = usePublicSignInConfig(!authMeta);
  const deployEnv = (authMeta?.deploy_env ?? publicConfig.data?.deploy_env)?.toLowerCase();
  const showEnv = Boolean(deployEnv && deployEnv !== 'production' && deployEnv !== 'prod');
  const brandLetter = (brand.name || 'W').trim().charAt(0).toUpperCase();

  return (
    <main className="flex min-h-screen items-center justify-center bg-[var(--wk-frame)] p-6">
      <Card className="w-full max-w-[400px] space-y-5 p-8 [box-shadow:var(--wk-shadow-2)]">
        <div className="flex items-center gap-2">
          {brand.logo ? (
            <img src={brand.logo} alt={brand.name} className="h-7 w-7 shrink-0 rounded-[var(--wk-r-2)]" />
          ) : (
            <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--wk-r-2)] bg-[var(--wk-primary)] text-[length:var(--wk-text-sm)] font-bold text-[var(--wk-primary-fg)]">
              {brandLetter}
            </span>
          )}
          <span className="text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]">
            {brand.name}
          </span>
          {showEnv && <EnvBadge env={deployEnv!} />}
        </div>

        <div className="space-y-1">
          <h1 className="text-[length:var(--wk-text-lg)] font-semibold leading-7 text-[var(--wk-fg)]">
            {title}
          </h1>
          {subtitle && (
            <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{subtitle}</p>
          )}
        </div>

        {children}
      </Card>
    </main>
  );
}
