import React, { lazy, Suspense } from 'react';
import { LoadingState, PageContainer } from '@hieunyit/webkit-ui';

const ReportsHome = lazy(() => import('./reports/ReportsHome'));

/** Home is the core reports dashboard surface. */
export default function HomePage() {
  return (
    <Suspense fallback={<PageContainer><LoadingState rows={4} /></PageContainer>}>
      <ReportsHome />
    </Suspense>
  );
}
