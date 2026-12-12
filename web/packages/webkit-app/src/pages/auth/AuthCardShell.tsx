import React, { useEffect, useState } from 'react';
import { useAuth, useTheme, type AppMeta } from '@hieunyit/webkit-core';
import { Card, EnvBadge } from '@hieunyit/webkit-ui';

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
  const { meta: authMeta, api } = useAuth();
  // /meta là endpoint public: chưa đăng nhập vẫn lấy được nhãn môi trường.
  const [publicMeta, setPublicMeta] = useState<AppMeta | null>(null);
  useEffect(() => {
    if (authMeta) return;
    let alive = true;
    api
      .GET('/meta', { skipErrorHooks: true, background: true })
      .then((m) => alive && setPublicMeta(m as AppMeta))
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [api, authMeta]);
  const meta = authMeta ?? publicMeta;
  const deployEnv = meta?.deploy_env?.toLowerCase();
  const showEnv = Boolean(deployEnv && deployEnv !== 'production' && deployEnv !== 'prod');
  const brandLetter = (brand.name || 'W').trim().charAt(0).toUpperCase();

  return (
    <main className="flex min-h-screen items-center justify-center bg-[var(--wk-bg)] p-6">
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
