import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { useAuth, useTheme } from '@hieunyit/webkit-core';
import { Card, EnvBadge } from '@hieunyit/webkit-ui';
import { LockKeyhole } from 'lucide-react';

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
    <main className="relative flex min-h-screen items-center justify-center overflow-hidden bg-[var(--wk-bg)] p-3 sm:p-6 lg:p-10">
      <Card className="relative grid w-full max-w-[520px] lg:max-w-[960px] overflow-hidden p-0 [box-shadow:var(--wk-shadow-3)] lg:grid-cols-[minmax(260px,0.8fr)_minmax(400px,1.2fr)]">
        <aside
          className="relative flex flex-col justify-between overflow-hidden bg-[radial-gradient(ellipse_at_center,var(--wk-nav-selected),var(--wk-nav-base))] p-5 sm:p-8 lg:min-h-[560px] xl:p-10"
        >
          <div className="relative z-10 flex items-center gap-3">
            {brand.logo ? (
              <img src={brand.logo} alt="" className="h-10 w-10 shrink-0 rounded-[var(--wk-r-2)] object-cover" />
            ) : (
              <span aria-hidden="true" className="flex h-10 w-10 shrink-0 items-center justify-center rounded-[var(--wk-r-2)] bg-[var(--wk-primary)] text-[length:var(--wk-text-base)] font-bold text-[var(--wk-primary-fg)] shadow-sm">
                {brandLetter}
              </span>
            )}
            <span className="min-w-0 flex-1 break-words text-[length:var(--wk-text-base)] font-semibold tracking-tight text-[var(--wk-nav-fg)]">
              {brand.name}
            </span>
            {showEnv && <EnvBadge env={deployEnv!} className="bg-[var(--wk-surface)]" />}
          </div>

          <div className="relative hidden flex-1 items-center justify-center py-10 lg:flex" aria-hidden="true">
            <div className="absolute h-64 w-64 rounded-full border border-[var(--wk-nav-accent)] opacity-20" />
            <div className="absolute h-48 w-48 rounded-full border border-[var(--wk-nav-accent)] opacity-30" />
            <div className="absolute h-32 w-32 rounded-full bg-[var(--wk-nav-hover)]" />
            <div className="relative flex h-20 w-20 items-center justify-center rounded-[28px] border border-[var(--wk-border)] bg-[var(--wk-surface)] text-[var(--wk-primary)] [box-shadow:var(--wk-shadow-2)]">
              <LockKeyhole className="h-8 w-8" strokeWidth={1.7} />
            </div>
            <span className="absolute left-[14%] top-[24%] h-2 w-2 rounded-full bg-[var(--wk-nav-accent)] opacity-50" />
            <span className="absolute bottom-[24%] right-[16%] h-3 w-3 rounded-full bg-[var(--wk-nav-accent)] opacity-35" />
          </div>

          <div className="relative z-10 hidden h-px w-full bg-[var(--wk-nav-hover)] lg:block" />
        </aside>

        <section className="flex min-w-0 flex-col justify-center gap-6 p-5 sm:p-8 lg:p-10 xl:p-12">
          <div className="space-y-2 break-words">
            <h1 className="text-[length:var(--wk-text-2xl)] font-semibold leading-tight tracking-tight text-[var(--wk-fg)] sm:text-[length:var(--wk-text-3xl)]">
              {title}
            </h1>
            {subtitle && <p className="max-w-prose text-[length:var(--wk-text-sm)] leading-6 text-[var(--wk-muted-fg)]">{subtitle}</p>}
          </div>

          <div className="space-y-5">{children}</div>
        </section>
      </Card>
    </main>
  );
}
