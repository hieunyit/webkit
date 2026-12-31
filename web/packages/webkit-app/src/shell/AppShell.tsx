import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate } from '@tanstack/react-router';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  AlertTriangle,
  ChevronDown,
  KeyRound,
  LayoutDashboard,
  Server,
  Settings,
  Shield,
  SlidersHorizontal,
  Users,
  X,
} from 'lucide-react';
import {
  Slot,
  useAuth,
  useHasAnyPermission,
  usePermissions,
  useTheme,
  type PrivacyNotice,
  type WebkitModule,
  routeConflictKey,
  readPrefCache,
  readNavigationPreference,
  usePreferenceActions,
  writePrefCache,
} from '@hieunyit/webkit-core';
import {
  Button,
  EnvBadge,
  PageContainer,
} from '@hieunyit/webkit-ui';
import { ADMIN_ACCESS } from './adminAccess';
import { Breadcrumb, type BreadcrumbItem } from './Breadcrumb';
import { BreadcrumbTailContext } from './BreadcrumbTail';
import { NOTIFICATION_COUNT_KEY } from './notificationKeys';
import { Topbar } from './Topbar';

const UserMenu = lazy(() => import('./UserMenu'));
const ShellDialogs = lazy(() => import('./ShellDialogs'));
const Sidebar = lazy(() => import('./Sidebar').then((module) => ({ default: module.Sidebar })));
const SessionExpiryBanner = lazy(() => import('./SessionExpiryBanner').then((module) => ({ default: module.SessionExpiryBanner })));

function SidebarFallback({ collapsed }: { collapsed: boolean }) {
  return (
    <aside
      aria-hidden="true"
      className={`hidden shrink-0 bg-[var(--wk-nav-bg)] lg:block ${collapsed ? 'w-[var(--wk-sidebar-collapsed-width)]' : 'w-[var(--wk-sidebar-width)]'}`}
    />
  );
}

function UserMenuTrigger({ initials, label }: { initials: string; label: string }) {
  return (
    <button
      type="button"
      className="inline-flex h-9 items-center gap-2 rounded-[var(--wk-r-2)] pl-1 pr-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]"
    >
      <span className="flex h-7 w-7 items-center justify-center rounded-full bg-[var(--wk-primary-soft)] text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-primary)]">
        {initials}
      </span>
      <span className="sr-only">{label}</span>
      <ChevronDown className="h-3.5 w-3.5 text-[var(--wk-muted-fg)]" aria-hidden="true" />
    </button>
  );
}

export interface AppShellOverlays {
  reauthOpen: boolean;
  onReauthSubmit: (code: string) => Promise<void>;
  onReauthCancel: () => void;
  privacyNotice: PrivacyNotice | null;
  onPrivacyAcknowledge: () => Promise<void>;
  rateLimitSeconds: number | null;
}

const DEFAULT_ICONS: Record<string, React.ComponentType<{ className?: string }>> = {
  home: LayoutDashboard,
  server: Server,
  users: Users,
  shield: Shield,
  settings: Settings,
  sliders: SlidersHorizontal,
  key: KeyRound,
};

/** Drawer thanh bên (dưới breakpoint lg): focus trap, Esc đóng, trả focus về nút mở. */
function MobileDrawer({ label, closeLabel, onClose, children }: { label: string; closeLabel: string; onClose: () => void; children: React.ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  // Lock page scroll behind the drawer (own attribute: Radix dialogs manage data-scroll-locked themselves).
  useEffect(() => {
    document.body.setAttribute('data-wk-drawer-locked', '');
    return () => document.body.removeAttribute('data-wk-drawer-locked');
  }, []);
  // The drawer is CSS-hidden from lg up: close it there, or the page would stay locked.
  useEffect(() => {
    const wide = window.matchMedia?.('(min-width: 1024px)');
    if (!wide) return;
    const onChange = () => {
      if (wide.matches) onClose();
    };
    wide.addEventListener('change', onChange);
    return () => wide.removeEventListener('change', onChange);
  }, [onClose]);
  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null;
    const focusables = () =>
      Array.from(ref.current?.querySelectorAll<HTMLElement>('button, a[href], input, select, textarea, [tabindex]:not([tabindex="-1"])') ?? []).filter(
        (el) => !el.hasAttribute('disabled'),
      );
    focusables()[0]?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
        return;
      }
      if (e.key !== 'Tab') return;
      const f = focusables();
      if (f.length === 0) return;
      const first = f[0]!;
      const last = f[f.length - 1]!;
      const active = document.activeElement;
      if (!ref.current?.contains(active)) {
        e.preventDefault();
        first.focus();
      } else if (e.shiftKey && active === first) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && active === last) {
        e.preventDefault();
        first.focus();
      }
    };
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('keydown', onKey);
      prev?.focus?.();
    };
  }, [onClose]);
  return (
    <div className="fixed inset-0 z-40 lg:hidden" data-testid="wk-mobile-drawer">
      <div className="absolute inset-0 bg-[var(--wk-overlay)] motion-safe:animate-[wk-fade-in_150ms_ease-out]" onClick={onClose} aria-hidden="true" />
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        aria-label={label}
        className="absolute inset-y-0 left-0 flex w-[var(--wk-sidebar-width)] max-w-[85vw] flex-col overflow-y-auto bg-[var(--wk-nav-bg)] [box-shadow:var(--wk-shadow-3)] motion-safe:animate-[wk-drawer-in_160ms_ease-out]"
      >
        <div className="flex justify-end px-2 pt-2">
          <Button variant="ghost" size="icon" className="text-[var(--wk-nav-fg)] hover:bg-[var(--wk-nav-hover)]" aria-label={closeLabel} onClick={onClose}>
            <X className="h-4 w-4" aria-hidden="true" />
          </Button>
        </div>
        {children}
      </div>
    </div>
  );
}

function isEditableElement(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName.toLowerCase();
  return tag === 'input' || tag === 'textarea' || tag === 'select' || target.isContentEditable;
}

function getInitials(name?: string, email?: string): string {
  const source = (name || email || 'U').trim();
  const parts = source.split(/\s+/).filter(Boolean);
  if (parts.length >= 2) {
    return `${parts[0]![0] ?? ''}${parts[parts.length - 1]![0] ?? ''}`.toUpperCase();
  }
  return source.slice(0, 2).toUpperCase();
}

export function AppShell({
  modules,
  overlays,
  children,
}: {
  modules: WebkitModule[];
  overlays?: AppShellOverlays;
  children: React.ReactNode;
}) {
  const { t, i18n } = useTranslation('core');
  /** Thông điệp biểu ngữ là I18n {vi,en} của server: lấy theo ngôn ngữ hiện tại, rỗng thì dùng chữ mặc định. */
  const bannerText = (m?: { vi: string; en: string }) => (m ? (i18n.language.startsWith('en') ? m.en : m.vi) : '');
  const { api, status, user, session, meta, refreshSession, preferences } = useAuth();
  const { hasPermission } = usePermissions();
  const { brand } = useTheme();
  const navigate = useNavigate();
  const location = useLocation();

  // UI-01: server (/me/preferences.is_sidebar_collapsed) là nguồn chuẩn; localStorage chỉ là cache để vẽ ngay.
  const { setSidebarCollapsed } = usePreferenceActions();
  const [collapsedDesktop, setCollapsed] = useState<boolean>(() => readPrefCache('sidebarCollapsed') === 'true');
  const [navigationPreference, setNavigationPreference] = useState(readNavigationPreference);
  useEffect(() => {
    const refreshNavigation = () => setNavigationPreference(readNavigationPreference());
    window.addEventListener('wk:navigation-preferences', refreshNavigation);
    window.addEventListener('storage', refreshNavigation);
    return () => {
      window.removeEventListener('wk:navigation-preferences', refreshNavigation);
      window.removeEventListener('storage', refreshNavigation);
    };
  }, []);
  const serverCollapsed = preferences?.is_sidebar_collapsed;
  useEffect(() => {
    if (typeof serverCollapsed !== 'boolean') return;
    setCollapsed(serverCollapsed);
    writePrefCache('sidebarCollapsed', String(serverCollapsed));
  }, [serverCollapsed]);
  const [crumbTail, setCrumbTail] = useState<string | null>(null);
  const [searchOpen, setSearchOpen] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
  useEffect(() => {
    if (status !== 'active') return;
    let stop: (() => void) | undefined;
    let disposed = false;
    void import('./sessionActivity').then(({ watchSessionActivity }) => {
      if (disposed) return;
      stop = watchSessionActivity(refreshSession);
    });
    return () => { disposed = true; stop?.(); };
  }, [status, refreshSession]);
  const closeDrawer = React.useCallback(() => setDrawerOpen(false), []);
  const ICON_MAP = useMemo(() => Object.assign({}, DEFAULT_ICONS, ...modules.map((m) => m.icons ?? {})) as typeof DEFAULT_ICONS, [modules]);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const wantsDialogs = searchOpen || shortcutsOpen || Boolean(overlays?.reauthOpen) || Boolean(overlays?.privacyNotice);
  const [dialogsNeeded, setDialogsNeeded] = useState(false);
  if (wantsDialogs && !dialogsNeeded) setDialogsNeeded(true);

  useEffect(() => setDrawerOpen(false), [location.pathname]);

  const toggleSidebar = () => {
    const next = !collapsedDesktop;
    setCollapsed(next);
    // Lưu nền: lỗi (mất mạng, 412) chỉ để lại giá trị trong cache, không báo lỗi cho một thao tác giao diện.
    setSidebarCollapsed(next).catch(() => undefined);
  };

  // Chấm chưa đọc: query dùng chung khoá NOTIFICATION_COUNT_KEY (con của ['me','notifications']) nên Inbox đánh dấu
  // đã đọc → invalidate là chấm cập nhật ngay, không chờ lần poll 60 giây.
  const inboxEnabled = meta?.features?.inbox !== false;
  const unreadQuery = useQuery({
    queryKey: NOTIFICATION_COUNT_KEY,
    queryFn: () => api.GET('/me/notifications:count', { background: true, skipErrorHooks: true }),
    enabled: status === 'active' && inboxEnabled,
    refetchInterval: 60000,
    retry: false,
  });
  const unreadCount = unreadQuery.data?.unread_count ?? 0;

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setSearchOpen((v) => !v);
        return;
      }
      if (isEditableElement(e.target)) return;
      if (e.key === '/') {
        const pageSearch = document.querySelector<HTMLInputElement>('[data-wk-page-search="true"]');
        if (pageSearch) {
          e.preventDefault();
          pageSearch.focus();
        }
      } else if (e.key === '?') {
        e.preventDefault();
        setShortcutsOpen((v) => !v);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const canSeeIam = useHasAnyPermission([...ADMIN_ACCESS.iam]);
  const canSeeRbac = useHasAnyPermission([...ADMIN_ACCESS.rbac]);
  const canSeeSecurity = useHasAnyPermission([...ADMIN_ACCESS.security]);
  const canSeeSystem = useHasAnyPermission([...ADMIN_ACCESS.system]);

  const mainNav = useMemo(() => {
    const modItems = modules
      .flatMap((m) =>
        m.nav
          .filter((item) => item.section === 'main' && hasPermission(item.permission))
          .map((item) => ({ ...item, moduleId: m.id })),
      )
      .sort((a, b) => (a.order ?? 100) - (b.order ?? 100));

    const items = [
      { to: '/', label: t('nav.home'), icon: 'home', moduleId: 'core' },
      ...modItems.map((item) => ({
        to: item.to,
        label: i18n.exists(`${item.moduleId}:${item.label}`)
          ? i18n.t(`${item.moduleId}:${item.label}`)
          : item.label,
        icon: item.icon ?? 'server',
        moduleId: item.moduleId,
      })),
    ];
    const nav = navigationPreference;
    const order = new Map((nav?.order ?? []).map((path, index) => [path, index]));
    return items
      .filter((item) => !nav?.hidden?.includes(item.to))
      .sort((a, b) => (a.to === '/' ? -1 : b.to === '/' ? 1 : (order.get(a.to) ?? Number.MAX_SAFE_INTEGER) - (order.get(b.to) ?? Number.MAX_SAFE_INTEGER)));
  }, [modules, hasPermission, t, i18n, navigationPreference]);

  const adminNav = useMemo(() => {
    const items: Array<{ to: string; label: string; icon: string }> = [];
    if (canSeeIam) items.push({ to: '/admin/iam', label: t('nav.adminIam'), icon: 'users' });
    if (canSeeRbac) items.push({ to: '/admin/rbac', label: t('nav.adminRbac'), icon: 'shield' });
    if (canSeeSecurity) items.push({ to: '/admin/security', label: t('nav.adminSecurity'), icon: 'key' });
    if (canSeeSystem) items.push({ to: '/admin/system', label: t('nav.adminSystem'), icon: 'sliders' });

    const modAdmin = modules
      .flatMap((m) =>
        m.nav
          .filter((item) => item.section === 'admin' && hasPermission(item.permission))
          .map((item) => ({
            to: item.to,
            label: i18n.exists(`${m.id}:${item.label}`) ? i18n.t(`${m.id}:${item.label}`) : item.label,
            icon: item.icon ?? 'settings',
            order: item.order ?? 100,
          })),
      )
      .sort((a, b) => a.order - b.order);

    const all = [...items, ...modAdmin];
    const nav = navigationPreference;
    const order = new Map((nav?.order ?? []).map((path, index) => [path, index]));
    return all
      .filter((item) => !nav?.hidden?.includes(item.to))
      .sort((a, b) => (order.get(a.to) ?? Number.MAX_SAFE_INTEGER) - (order.get(b.to) ?? Number.MAX_SAFE_INTEGER));
  }, [canSeeIam, canSeeRbac, canSeeSecurity, canSeeSystem, modules, hasPermission, t, i18n, navigationPreference]);

  const deployEnv = meta?.deploy_env?.toLowerCase();
  const showDeployEnvBadge = Boolean(deployEnv && deployEnv !== 'production' && deployEnv !== 'prod');

  const segmentLabelMap: Record<string, string> = {
    admin: t('nav.sectionAdmin'),
    iam: t('nav.adminIam'),
    rbac: t('nav.adminRbac'),
    security: t('nav.adminSecurity'),
    system: t('nav.adminSystem'),
    settings: t('nav.personalSettings'),
    profile: t('settings.profile.title'),
    appearance: t('settings.appearance'),
    notifications: t('settings.notifications'),
    filters: t('settings.filters'),
    tokens: t('settings.tokens'),
    inbox: t('nav.inbox'),
  };

  /**
   * routeDef.title của module (i18n `<module>:<title>` nếu có) dùng làm nhãn breadcrumb. Khoá theo routeConflictKey
   * nên route có tham số (`/resources/$id`) cũng khớp; tính lại khi đổi ngôn ngữ.
   */
  const routeTitles = useMemo(() => {
    const m = new Map<string, string>();
    for (const mod of modules)
      for (const r of mod.routes)
        if (r.title) m.set(routeConflictKey(r.path), i18n.exists(`${mod.id}:${r.title}`) ? i18n.t(`${mod.id}:${r.title}`) : r.title);
    return m;
  // eslint-disable-next-line react-hooks/exhaustive-deps -- language change must recompute the labels
  }, [modules, i18n, i18n.language]);
  const routeTitleFor = (path: string): string | undefined => {
    const direct = routeTitles.get(routeConflictKey(path));
    if (direct) return direct;
    // Đoạn động (id): thử khớp mẫu thay đoạn cuối bằng tham số.
    const parts = path.split('/');
    parts[parts.length - 1] = '$';
    return routeTitles.get(parts.join('/'));
  };
  const segments = location.pathname.split('/').filter(Boolean);
  const initials = getInitials(user?.name, user?.email);
  const brandLetter = (brand.name || 'W').trim().charAt(0).toUpperCase();
  const breadcrumbItems: BreadcrumbItem[] = segments.map((seg, index) => {
    const path = `/${segments.slice(0, index + 1).join('/')}`;
    return {
      label: routeTitleFor(path) ?? segmentLabelMap[seg] ?? seg,
      to: seg === 'admin' ? (adminNav[0]?.to ?? '/') : path,
      current: index === segments.length - 1 && !crumbTail,
    };
  });
  if (crumbTail) breadcrumbItems.push({ label: crumbTail, current: true });

  const mainSidebarItems = mainNav.map((item) => ({
    to: item.to,
    label: item.label,
    icon: ICON_MAP[item.icon] ?? Server,
  }));
  const adminSidebarItems = adminNav.map((item) => ({
    to: item.to,
    label: item.label,
    icon: ICON_MAP[item.icon] ?? Settings,
  }));
  const navigateTo = (to: string) => void navigate({ to: to as any });
  const sidebarProps = {
    mainItems: mainSidebarItems,
    adminItems: adminSidebarItems,
    pathname: location.pathname,
    navLabel: t('nav.mainNav'),
    mainHeading: t('nav.sectionMain'),
    adminHeading: t('nav.sectionAdmin'),
    expandLabel: t('nav.expandSidebar'),
    collapseLabel: t('nav.collapseSidebar'),
    onNavigate: navigateTo,
  };

  return (
    <div className="flex min-h-screen flex-col bg-[var(--wk-bg)] text-[var(--wk-fg)]">
      <a
        href="#wk-main"
        onClick={(e) => {
          // Move focus without touching the router's URL.
          e.preventDefault();
          document.getElementById('wk-main')?.focus();
        }}
        className="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-50 focus:rounded-[var(--wk-r-2)] focus:bg-[var(--wk-surface)] focus:px-3 focus:py-2 focus:text-[var(--wk-primary)] focus:[box-shadow:var(--wk-shadow-2)]"
      >
        {t('nav.skipToContent')}
      </a>
      <Topbar
        sidebarCollapsed={collapsedDesktop}
        brand={brand}
        brandLetter={brandLetter}
        deployBadge={showDeployEnvBadge ? <EnvBadge env={deployEnv!} /> : undefined}
        openSearchLabel={t('nav.openSearch')}
        openMenuLabel={t('nav.openMenu')}
        inboxLabel={t('nav.inbox')}
        unreadLabel={t('nav.unreadNotifications', { count: unreadCount })}
        unreadCount={unreadCount}
        menuExpanded={drawerOpen}
        contextSlot={
          <Slot
            name="topbar.context"
            className="flex w-full min-w-0 items-center max-sm:[&_select]:w-full sm:w-auto"
          />
        }
        actionsSlot={<Slot name="topbar.actions" />}
        userMenu={
          <Suspense fallback={<UserMenuTrigger initials={initials} label={t('nav.userMenu')} />}>
            <UserMenu initials={initials} />
          </Suspense>
        }
        onHome={() => void navigate({ to: '/' })}
        onOpenSearch={() => setSearchOpen(true)}
        onOpenMenu={() => setDrawerOpen(true)}
        onOpenInbox={inboxEnabled ? () => void navigate({ to: '/inbox' }) : undefined}
      />

      {/* Global Banners (below topbar, soft warning bg) */}
      {meta?.banners?.is_maintenance && (
        <div
          role="status"
          className="flex items-center gap-3 border-b border-[var(--wk-border)] bg-[var(--wk-warning-soft)] px-4 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]"
        >
          <AlertTriangle className="h-4 w-4 shrink-0 text-[var(--wk-warning)]" aria-hidden="true" />
          <span>{bannerText(meta.banners.maintenance_message) || t('banners.maintenance')}</span>
        </div>
      )}
      {meta?.banners?.notice && bannerText(meta.banners.notice.message) && (
        <div
          role="status"
          className="flex items-center gap-3 border-b border-[var(--wk-border)] bg-[var(--wk-warning-soft)] px-4 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]"
        >
          <AlertTriangle className="h-4 w-4 shrink-0 text-[var(--wk-warning)]" aria-hidden="true" />
          <span>{bannerText(meta.banners.notice.message)}</span>
        </div>
      )}
      {meta?.banners?.is_relaxed_security && (
        <div
          role="status"
          className="flex items-center gap-3 border-b border-[var(--wk-border)] bg-[var(--wk-warning-soft)] px-4 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]"
        >
          <AlertTriangle className="h-4 w-4 shrink-0 text-[var(--wk-warning)]" aria-hidden="true" />
          <span>{bannerText(meta.banners.relaxed_security_message) || t('banners.relaxedSecurity')}</span>
          {canSeeSystem && (
            <button
              type="button"
              onClick={() => void navigate({ to: '/admin/system' })}
              className="ml-auto font-medium text-[var(--wk-primary)] hover:underline"
            >
              {t('banners.viewSystemPage')}
            </button>
          )}
        </div>
      )}
      <Suspense fallback={null}><SessionExpiryBanner session={session} onExtend={() => void refreshSession()} /></Suspense>
      {overlays?.rateLimitSeconds != null && overlays.rateLimitSeconds > 0 && (
        <div
          role="alert"
          className="flex items-center gap-3 border-b border-[var(--wk-border)] bg-[var(--wk-warning-soft)] px-4 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]"
        >
          <AlertTriangle className="h-4 w-4 shrink-0 text-[var(--wk-warning)]" aria-hidden="true" />
          <span>{t('banners.rateLimited', { seconds: overlays.rateLimitSeconds })}</span>
        </div>
      )}

      <div className="flex flex-1">
        <Suspense fallback={<SidebarFallback collapsed={collapsedDesktop} />}>
          <Sidebar {...sidebarProps} collapsed={collapsedDesktop} onToggleCollapse={toggleSidebar} />
        </Suspense>

        <main id="wk-main" tabIndex={-1} className="min-w-0 flex-1 focus:outline-none px-[var(--wk-page-padding)] py-5 sm:py-7">
          <PageContainer>
            <Breadcrumb items={breadcrumbItems} label={t('nav.breadcrumb')} onNavigate={navigateTo} />
            <BreadcrumbTailContext.Provider value={setCrumbTail}>{children}</BreadcrumbTailContext.Provider>
          </PageContainer>
        </main>
      </div>

      {drawerOpen && (
        <MobileDrawer label={t('nav.mainNav')} closeLabel={t('nav.closeMenu')} onClose={closeDrawer}>
          <Suspense fallback={<div className="flex-1 bg-[var(--wk-nav-bg)]" />}>
            <Sidebar {...sidebarProps} mobile />
          </Suspense>
        </MobileDrawer>
      )}

      {/* Hộp thoại toàn cục (tìm kiếm, phím tắt, xác thực lại, thông báo quyền riêng tư): nạp lười khi cần lần đầu. */}
      {dialogsNeeded && (
        <Suspense fallback={null}>
          <ShellDialogs
            modules={modules}
            overlays={overlays}
            searchOpen={searchOpen}
            onSearchClose={() => setSearchOpen(false)}
            shortcutsOpen={shortcutsOpen}
            onShortcutsClose={() => setShortcutsOpen(false)}
          />
        </Suspense>
      )}
    </div>
  );
}
