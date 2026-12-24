import React, { Suspense, lazy, useEffect, useRef, useState } from 'react';
import { Outlet, createRoute } from '@tanstack/react-router';
import { useAuth, type ModuleI18nResource } from '@hieunyit/webkit-core';
import { settleAll } from '../lib/resolverQueue';
import { useScopeUrlSync } from '../lib/urlState';
import type { AppShellOverlays } from '../shell/AppShell';
import { useActiveModules } from '../shell/plugins';
import { AppLoadingFallback, LazyPage } from './LazyPage';
import { MaintenancePage } from './ProtectedRouteGuard';
import type { RootRouteType } from './rootRoute';
import type { OverlayState, SessionState } from './sessionState';

// Signed-in chrome only: the sign-in pages do not need it in the initial chunk.
const AppShell = lazy(() => import('../shell/AppShell').then((m) => ({ default: m.AppShell })));

/** Suspends until every module i18n bundle is registered (X7). */
function ModuleI18nGate({ resource, children }: { resource: ModuleI18nResource; children: React.ReactNode }) {
  resource.read();
  return <>{children}</>;
}

/** Shell layout route */
export function createShellRoute(rootRoute: RootRouteType, session: SessionState, moduleI18n: ModuleI18nResource) {
  return createRoute({
    getParentRoute: () => rootRoute,
    id: '_shell',
    component: function ShellLayout() {
      const { api: ctxApi, reauthenticate, status: authStatus } = useAuth();
      const activeModules = useActiveModules();
      useScopeUrlSync();
      useEffect(() => {
        if (authStatus === 'active') session.sessionWasActive = true;
      }, [authStatus]);
      const [overlay, setOverlay] = useState<OverlayState>({
        maintenanceMessage: null,
        rateLimitSeconds: null,
        reauthResolvers: [],
        privacyNotice: null,
        privacyResolvers: [],
      });
      const overlaySetterRef = useRef(setOverlay);
      overlaySetterRef.current = setOverlay;
      const overlayRef = useRef(overlay);
      overlayRef.current = overlay;

      useEffect(() => {
        session.setOverlayState = (updater) => overlaySetterRef.current(updater);
        return () => {
          session.setOverlayState = null;
          if (session.rateLimitTimer !== null) {
            clearTimeout(session.rateLimitTimer);
            session.rateLimitTimer = null;
          }
          session.activePrivacyNotice = null;
          settleAll(overlayRef.current.reauthResolvers, false);
          settleAll(overlayRef.current.privacyResolvers, false);
        };
      }, []);

      if (overlay.maintenanceMessage !== null) {
        return (
          <LazyPage>
            <MaintenancePage
              message={overlay.maintenanceMessage || undefined}
              onRetry={() => setOverlay((prev) => ({ ...prev, maintenanceMessage: null }))}
            />
          </LazyPage>
        );
      }

      const overlays: AppShellOverlays = {
        reauthOpen: overlay.reauthResolvers.length > 0,
        onReauthSubmit: async (code: string) => {
          await reauthenticate(code);
          setOverlay((prev) => ({ ...prev, reauthResolvers: settleAll(prev.reauthResolvers, true) }));
        },
        onReauthCancel: () => {
          setOverlay((prev) => ({ ...prev, reauthResolvers: settleAll(prev.reauthResolvers, false) }));
        },
        privacyNotice: overlay.privacyNotice,
        onPrivacyAcknowledge: async () => {
          if (overlay.privacyNotice) {
            await ctxApi.post('/me/privacy-notice:acknowledge', {
              version: overlay.privacyNotice.version,
            });
          }
          session.activePrivacyNotice = null;
          setOverlay((prev) => ({ ...prev, privacyNotice: null, privacyResolvers: settleAll(prev.privacyResolvers, true) }));
        },
        rateLimitSeconds: overlay.rateLimitSeconds,
      };

      return (
        <Suspense fallback={<AppLoadingFallback />}>
          <ModuleI18nGate resource={moduleI18n}>
            <AppShell modules={activeModules} overlays={overlays}>
              <Outlet />
            </AppShell>
          </ModuleI18nGate>
        </Suspense>
      );
    },
  });
}

export type ShellRouteType = ReturnType<typeof createShellRoute>;
