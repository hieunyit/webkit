import React, { lazy } from 'react';
import { createRoute, useNavigate } from '@tanstack/react-router';
import { safeInternalPath } from '../lib/safePath';
import { sanitizeSearch } from '../lib/urlState';
import { LazyPage } from './LazyPage';
import type { RootRouteType } from './rootRoute';

const LoginPage = lazy(() => import('../pages/auth/LoginPage'));
const MfaPage = lazy(() => import('../pages/auth/MfaPage'));
const EnrollMfaPage = lazy(() => import('../pages/auth/EnrollMfaPage'));
const ForgotPasswordPage = lazy(() =>
  import('../pages/auth/AuthFlowsPages').then((m) => ({ default: m.ForgotPasswordPage })),
);
const ResetPasswordPage = lazy(() =>
  import('../pages/auth/AuthFlowsPages').then((m) => ({ default: m.ResetPasswordPage })),
);
const AcceptInvitePage = lazy(() =>
  import('../pages/auth/AuthFlowsPages').then((m) => ({ default: m.AcceptInvitePage })),
);
const ConfirmEmailPage = lazy(() =>
  import('../pages/auth/AuthFlowsPages').then((m) => ({ default: m.ConfirmEmailPage })),
);
const ReactivatePage = lazy(() =>
  import('../pages/auth/AuthFlowsPages').then((m) => ({ default: m.ReactivatePage })),
);
const ConfirmSsoLinkPage = lazy(() =>
  import('../pages/auth/AuthFlowsPages').then((m) => ({ default: m.ConfirmSsoLinkPage })),
);
const SessionExpiredPage = lazy(() =>
  import('../pages/errors/RareErrorPages').then((m) => ({ default: m.SessionExpiredPage })),
);

export function createPublicRoutes(rootRoute: RootRouteType) {
  // Public auth routes (outside AppShell)
  const loginRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/login',
    component: () => (
      <LazyPage>
        <LoginPage />
      </LazyPage>
    ),
  });
  const mfaRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/login/mfa',
    component: () => (
      <LazyPage>
        <MfaPage />
      </LazyPage>
    ),
  });
  const enrollRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/login/enroll',
    component: () => (
      <LazyPage>
        <EnrollMfaPage />
      </LazyPage>
    ),
  });
  const linkRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/login/link',
    component: () => (
      <LazyPage>
        <ConfirmSsoLinkPage />
      </LazyPage>
    ),
  });
  const forgotRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/forgot',
    component: () => (
      <LazyPage>
        <ForgotPasswordPage />
      </LazyPage>
    ),
  });
  const resetRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/reset/$token',
    component: () => (
      <LazyPage>
        <ResetPasswordPage />
      </LazyPage>
    ),
  });
  const inviteRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/invite/$token',
    component: () => (
      <LazyPage>
        <AcceptInvitePage />
      </LazyPage>
    ),
  });
  const reactivateRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/reactivate/$token',
    component: () => (
      <LazyPage>
        <ReactivatePage />
      </LazyPage>
    ),
  });
  const sessionExpiredRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/session-expired',
    validateSearch: sanitizeSearch,
    component: function SessionExpiredRoute() {
      const navigate = useNavigate();
      return (
        <main className="flex min-h-screen items-center justify-center bg-[var(--wk-frame)] p-4">
          <LazyPage>
            <SessionExpiredPage
              onSignIn={() => {
                const returnTo = safeInternalPath(new URLSearchParams(window.location.search).get('return_to'));
                void navigate({ to: '/login', search: { return_to: returnTo } as any });
              }}
            />
          </LazyPage>
        </main>
      );
    },
  });
  const emailRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/email/$token',
    component: () => (
      <LazyPage>
        <ConfirmEmailPage />
      </LazyPage>
    ),
  });

  return [
    loginRoute,
    mfaRoute,
    enrollRoute,
    linkRoute,
    forgotRoute,
    resetRoute,
    inviteRoute,
    reactivateRoute,
    emailRoute,
    sessionExpiredRoute,
  ] as const;
}
