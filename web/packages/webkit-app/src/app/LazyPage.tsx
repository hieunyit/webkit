import React, { Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { RequireBundle, type LazyBundleName } from '../i18n/lazyBundles';

/** Tiny route fallback kept in the shell chunk; detailed table skeletons load with their destination page. */
export function AppLoadingFallback() {
  const { t } = useTranslation('core');
  return (
    <div
      role="status"
      aria-busy="true"
      aria-label={t('app.loading')}
      data-testid="wk-loading-state"
      className="flex min-h-[240px] items-center justify-center gap-3 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]"
    >
      <span
        aria-hidden="true"
        className="h-5 w-5 animate-spin rounded-full border-2 border-[var(--wk-primary)] border-r-transparent"
      />
      <span>{t('app.loading')}</span>
    </div>
  );
}

export function LazyPage({ children, bundle }: { children: React.ReactNode; bundle?: LazyBundleName }) {
  return (
    <Suspense fallback={<AppLoadingFallback />}>
      {bundle ? <RequireBundle name={bundle}>{children}</RequireBundle> : children}
    </Suspense>
  );
}
