import React, { lazy, Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { Slot, useAuth, usePermission } from '@hieunyit/webkit-core';
import { LoadingState, PageContainer, PageHeader } from '@hieunyit/webkit-ui';

const ReportsHome = lazy(() => import('./reports/ReportsHome'));

/**
 * Home is the core reports dashboard surface. Without reports:read it greets the user instead of rendering an empty
 * page. Plugins keep their extension point below it: the `home.widgets` slot (docs/guides/plugins.md), each widget in
 * its own PluginErrorBoundary.
 */
export default function HomePage() {
  const { t } = useTranslation('core');
  const { user } = useAuth();
  const canRead = usePermission('reports:read').allowed;
  return (
    <>
      {canRead ? (
        <Suspense fallback={<PageContainer><LoadingState rows={4} /></PageContainer>}>
          <ReportsHome />
        </Suspense>
      ) : (
        <PageContainer>
          <PageHeader
            title={user ? t('home.greeting', { name: user.name || user.email }) : t('nav.home')}
            description={t('home.noDashboards')}
          />
        </PageContainer>
      )}
      <Slot name="home.widgets" className="mx-auto mt-6 grid w-full max-w-[var(--wk-page-max-width)] grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3" />
    </>
  );
}
