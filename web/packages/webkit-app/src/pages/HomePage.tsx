import React, { lazy, Suspense } from 'react';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { Slot, useAuth, useHasAnyPermission, usePermission } from '@hieunyit/webkit-core';
import { LoadingState, PageContainer, PageHeader } from '@hieunyit/webkit-ui';
import { RequireBundle } from '../i18n/lazyBundles';
import { ADMIN_ACCESS } from '../shell/adminAccess';

const ReportsHome = lazy(() => import('./reports/ReportsHome'));

/**
 * Home is the core reports dashboard surface. Without reports:read it greets the user instead of rendering an empty
 * page. Plugins keep their extension point below it: the `home.widgets` slot (docs/en/guides/plugins.md), each widget in
 * its own PluginErrorBoundary.
 */
export default function HomePage() {
  const canRead = usePermission('reports:read').allowed;
  return (
    <>
      {canRead ? (
        <Suspense fallback={<PageContainer><LoadingState rows={4} /></PageContainer>}>
          <ReportsHome />
        </Suspense>
      ) : (
        <Suspense fallback={<PageContainer><LoadingState rows={1} /></PageContainer>}>
          <RequireBundle name="reports">
            <Greeting />
          </RequireBundle>
        </Suspense>
      )}
      <Slot name="home.widgets" className="mx-auto mt-6 grid w-full max-w-[var(--wk-page-max-width)] grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3" />
    </>
  );
}

/** Home without reports:read (texts in the lazy reports bundle, to keep them out of the initial JS). */
function Greeting() {
  const { t } = useTranslation('reports');
  const { user } = useAuth();
  return (
    <PageContainer>
      <PageHeader title={t('home.greeting', { name: user?.name || user?.email || '' })} description={t('home.noDashboards')} />
      <Shortcuts />
    </PageContainer>
  );
}

/** Links to the core pages the user can open, so a home without dashboards still leads somewhere. */
function Shortcuts() {
  const { t } = useTranslation('reports');
  const canIam = useHasAnyPermission([...ADMIN_ACCESS.iam]);
  const canRbac = useHasAnyPermission([...ADMIN_ACCESS.rbac]);
  const canSecurity = useHasAnyPermission([...ADMIN_ACCESS.security]);
  const canSystem = useHasAnyPermission([...ADMIN_ACCESS.system]);
  const items: Array<{ to: string; label: string }> = [
    ...(canIam ? [{ to: '/admin/iam', label: t('core:nav.adminIam') }] : []),
    ...(canRbac ? [{ to: '/admin/rbac', label: t('core:nav.adminRbac') }] : []),
    ...(canSecurity ? [{ to: '/admin/security', label: t('core:nav.adminSecurity') }] : []),
    ...(canSystem ? [{ to: '/admin/system', label: t('core:nav.adminSystem') }] : []),
    { to: '/settings/profile', label: t('core:nav.personalSettings') },
  ];
  return (
    <nav aria-label={t('home.shortcuts')} className="mt-4">
      <ul className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {items.map((item) => (
          <li key={item.to}>
            <Link
              to={item.to}
              className="flex min-h-11 items-center rounded-[var(--wk-radius-md)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-4 py-3 font-medium text-[var(--wk-fg)] hover:bg-[var(--wk-muted)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
            >
              {item.label}
            </Link>
          </li>
        ))}
      </ul>
    </nav>
  );
}
