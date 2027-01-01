import type { AnyRouter } from '@tanstack/react-router';
import { SESSION_LOST_EVENT, type createWebkitI18n, type WebkitApiClient } from '@hieunyit/webkit-core';
import { pushResolver } from '../lib/resolverQueue';
import type { SessionState } from './sessionState';

/** Wire global UI-08 error hooks on the API client. */
export function installApiHooks({
  api,
  i18n,
  router,
  session,
  rateWaitSink,
}: {
  api: WebkitApiClient;
  i18n: ReturnType<typeof createWebkitI18n>;
  router: AnyRouter;
  session: SessionState;
  rateWaitSink: { current: ((seconds: number) => void) | null };
}) {
  api.setHooks({
    getLocale: () => i18n.language || 'vi',
    onUnauthenticated: () => {
      const loc = router.state.location;
      if (!loc.pathname.startsWith('/login') && !loc.pathname.startsWith('/session-expired')) {
        // Forms with a draftKey keep their unsaved edits for after the new sign-in (useWebkitForm).
        window.dispatchEvent(new Event(SESSION_LOST_EVENT));
        void router.navigate({
          to: session.unauthTarget(),
          search: { return_to: `${loc.pathname}${loc.searchStr ?? ''}` } as any,
        });
        // Bỏ trạng thái phiên cũ: nếu giữ 'active' thì bấm Back sẽ mở lại trang và bắn một loạt 401 nữa. Chỉ làm khi
        // đang ở trong app: 401 về muộn lúc người kế tiếp đang đăng nhập không được xoá phiên dở của họ.
        session.clearAuthRef.current?.();
      }
    },
    onReauthRequired: () =>
      new Promise<boolean>((resolve) => {
        if (!session.setOverlayState) {
          resolve(false);
          return;
        }
        session.setOverlayState((prev) => ({ ...prev, reauthResolvers: pushResolver(prev.reauthResolvers, resolve) }));
      }),
    onPrivacyNoticeRequired: async () => {
      if (!session.setOverlayState) return false;
      try {
        let notice = session.activePrivacyNotice;
        if (!notice) {
          if (!session.privacyFetch) {
            session.privacyFetch = api
              .GET('/privacy-notice', { skipErrorHooks: true })
              .then((n) => {
                session.activePrivacyNotice = n;
                return n;
              })
              .finally(() => {
                session.privacyFetch = null;
              });
          }
          notice = await session.privacyFetch;
        }
        const resolvedNotice = notice;
        return await new Promise<boolean>((resolve) => {
          if (!session.setOverlayState) {
            resolve(false);
            return;
          }
          session.setOverlayState((prev) => ({
            ...prev,
            privacyNotice: prev.privacyNotice ?? resolvedNotice,
            privacyResolvers: pushResolver(prev.privacyResolvers, resolve),
          }));
        });
      } catch {
        return false;
      }
    },
    onRateLimitWait: (seconds) => rateWaitSink.current?.(seconds),
    onRateLimited: (_err, seconds) => {
      if (session.rateLimitTimer !== null) clearTimeout(session.rateLimitTimer);
      session.setOverlayState?.((prev) => ({ ...prev, rateLimitSeconds: seconds }));
      session.rateLimitTimer = setTimeout(() => {
        session.rateLimitTimer = null;
        session.setOverlayState?.((prev) => ({ ...prev, rateLimitSeconds: null }));
      }, Math.min(seconds, 60) * 1000);
    },
    onMaintenance: (err) => {
      session.setOverlayState?.((prev) => ({
        ...prev,
        maintenanceMessage: err.problem.detail || err.problem.title || '',
      }));
    },
  });
}
