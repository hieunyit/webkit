import type { PrivacyNotice } from '@hieunyit/webkit-core';
import type { Resolver } from '../lib/resolverQueue';

export interface OverlayState {
  maintenanceMessage: string | null;
  rateLimitSeconds: number | null;
  reauthResolvers: Resolver[];
  privacyNotice: PrivacyNotice | null;
  privacyResolvers: Resolver[];
}

/** Mutable state of one app instance that lives outside React: the API client hooks reach the shell through it. */
export function createSessionState() {
  const state = {
    setOverlayState: null as ((updater: (prev: OverlayState) => OverlayState) => void) | null,
    // Phiên từng hoạt động rồi bị 401 giữa chừng => trang "phiên hết hạn" thay vì đẩy thẳng về /login.
    sessionWasActive: false,
    rateLimitTimer: null as ReturnType<typeof setTimeout> | null,
    privacyFetch: null as Promise<PrivacyNotice> | null,
    activePrivacyNotice: null as PrivacyNotice | null,
    clearAuthRef: { current: null as (() => void) | null },
    unauthTarget: () => (state.sessionWasActive ? ('/session-expired' as const) : ('/login' as const)),
  };
  return state;
}

export type SessionState = ReturnType<typeof createSessionState>;
