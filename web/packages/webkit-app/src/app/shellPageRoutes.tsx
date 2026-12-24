import React, { lazy } from 'react';
import { createRoute, redirect, useNavigate } from '@tanstack/react-router';
import { sanitizeSearch } from '../lib/urlState';
import { NotFoundPage } from '../pages/errors/ErrorPages';
import { ADMIN_ACCESS } from '../shell/adminAccess';
import { ProtectedRouteGuard } from './ProtectedRouteGuard';
import type { ShellRouteType } from './shellRoute';

const HomePage = lazy(() => import('../pages/HomePage'));
const InboxPage = lazy(() => import('../pages/InboxPage'));
const PersonalSettingsPage = lazy(() => import('../pages/settings/PersonalSettingsPage'));
const AdminIamPage = lazy(() => import('../pages/admin/AdminIamPage'));
const AdminRbacPage = lazy(() => import('../pages/admin/AdminRbacPage'));
const AdminSecurityPage = lazy(() => import('../pages/admin/AdminSecurityPage'));
const AdminSystemPage = lazy(() => import('../pages/admin/AdminSystemPage'));

/** Built-in pages inside the shell; `notFoundRoute` is the catch-all and goes after the module routes. */
export function createShellPageRoutes(shellLayoutRoute: ShellRouteType, unauthTarget: () => '/login' | '/session-expired') {
  const homeRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/',
    component: () => (
      <ProtectedRouteGuard unauthTarget={unauthTarget}>
        <HomePage />
      </ProtectedRouteGuard>
    ),
  });

  // Any other path, once signed in: the 404 page inside the shell (menu and top bar stay, so the user is not lost).
  // Signed out, the guard sends to the login page first, as for every shell route. This catch-all takes every
  // unknown path, so the root route needs no notFoundComponent (nothing throws notFound()).
  const notFoundRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    path: '$',
    component: function ShellNotFound() {
      const navigate = useNavigate();
      return (
        <ProtectedRouteGuard unauthTarget={unauthTarget}>
          <NotFoundPage onGoHome={() => void navigate({ to: '/' })} />
        </ProtectedRouteGuard>
      );
    },
  });

  // Keep old bookmarks working while dashboards live on Home.
  const reportsRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    path: '/reports',
    beforeLoad: () => {
      throw redirect({ to: '/' });
    },
  });

  const inboxRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/inbox',
    component: () => (
      <ProtectedRouteGuard unauthTarget={unauthTarget}>
        <InboxPage />
      </ProtectedRouteGuard>
    ),
  });

  const settingsRoutes = (
    ['profile', 'security', 'appearance', 'notifications', 'filters', 'tokens'] as const
  ).map((section) =>
    createRoute({
      getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
      path: `/settings/${section}`,
      component: () => (
        <ProtectedRouteGuard bundle="settings" unauthTarget={unauthTarget}>
          <PersonalSettingsPage section={section} />
        </ProtectedRouteGuard>
      ),
    }),
  );
  const settingsIndexRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    path: '/settings',
    beforeLoad: () => {
      throw redirect({ to: '/settings/profile' });
    },
  });

  const adminIamRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/iam',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.iam} bundle="admin" unauthTarget={unauthTarget}>
        <AdminIamPage />
      </ProtectedRouteGuard>
    ),
  });
  const adminRbacRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/rbac',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.rbac} bundle="admin" unauthTarget={unauthTarget}>
        <AdminRbacPage />
      </ProtectedRouteGuard>
    ),
  });
  const adminSecurityRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/security',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.security} bundle="admin" unauthTarget={unauthTarget}>
        <AdminSecurityPage />
      </ProtectedRouteGuard>
    ),
  });
  const adminSystemRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/system',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.system} bundle="admin" unauthTarget={unauthTarget}>
        <AdminSystemPage />
      </ProtectedRouteGuard>
    ),
  });

  return {
    pageRoutes: [
      homeRoute,
      reportsRoute,
      inboxRoute,
      settingsIndexRoute,
      ...settingsRoutes,
      adminIamRoute,
      adminRbacRoute,
      adminSecurityRoute,
      adminSystemRoute,
    ] as const,
    notFoundRoute,
  };
}
