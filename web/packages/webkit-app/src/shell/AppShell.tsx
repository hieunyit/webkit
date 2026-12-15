import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate } from '@tanstack/react-router';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  AlertTriangle,
  Bell,
  ChevronDown,
  KeyRound,
  LayoutDashboard,
  Menu,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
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
  usePreferenceActions,
  writePrefCache,
} from '@hieunyit/webkit-core';
import {
  Button,
  EnvBadge,
  cn,
} from '@hieunyit/webkit-ui';
import { ADMIN_ACCESS } from './adminAccess';
import { BreadcrumbTailContext } from './BreadcrumbTail';
import { NOTIFICATION_COUNT_KEY } from './notificationKeys';

const UserMenu = lazy(() => import('./UserMenu'));
const ShellDialogs = lazy(() => import('./ShellDialogs'));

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

/** Drawer thanh bên (dưới breakpoint md): focus trap, Esc đóng, trả focus về nút mở. */
function MobileDrawer({ label, closeLabel, onClose, children }: { label: string; closeLabel: string; onClose: () => void; children: React.ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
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
    <div className="fixed inset-0 z-40 md:hidden" data-testid="wk-mobile-drawer">
      <div className="absolute inset-0 bg-black/40" onClick={onClose} aria-hidden="true" />
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        aria-label={label}
        className="absolute inset-y-0 left-0 flex w-64 max-w-[85vw] flex-col overflow-y-auto bg-[var(--wk-surface)] shadow-lg"
      >
        <div className="flex justify-end px-2 pt-2">
          <Button variant="ghost" size="icon" aria-label={closeLabel} onClick={onClose}>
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
  const serverCollapsed = preferences?.is_sidebar_collapsed;
  useEffect(() => {
    if (typeof serverCollapsed !== 'boolean') return;
    setCollapsed(serverCollapsed);
    writePrefCache('sidebarCollapsed', String(serverCollapsed));
  }, [serverCollapsed]);
  const [crumbTail, setCrumbTail] = useState<string | null>(null);
  const [searchOpen, setSearchOpen] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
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
  const unreadQuery = useQuery({
    queryKey: NOTIFICATION_COUNT_KEY,
    queryFn: () => api.GET('/me/notifications:count', { background: true, skipErrorHooks: true }),
    enabled: status === 'active',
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

    return [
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
  }, [modules, hasPermission, t, i18n]);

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

    return [...items, ...modAdmin];
  }, [canSeeIam, canSeeRbac, canSeeSecurity, canSeeSystem, modules, hasPermission, t, i18n]);

  const deployEnv = meta?.deploy_env?.toLowerCase();
  const showDeployEnvBadge = Boolean(deployEnv && deployEnv !== 'production' && deployEnv !== 'prod');

  // Cảnh báo sắp hết phiên: đo theo mốc đến sớm hơn trong idle_expires_at và expires_at (tuyệt đối), cập nhật mỗi 15 giây.
  const [nowMs, setNowMs] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNowMs(Date.now()), 15_000);
    return () => clearInterval(timer);
  }, []);
  const idleAt = session?.idle_expires_at ? Date.parse(session.idle_expires_at) : Infinity;
  const absAt = session?.expires_at ? Date.parse(session.expires_at) : Infinity;
  const msLeft = Math.min(idleAt, absAt) - nowMs;
  const sessionExpiringSoon = Number.isFinite(msLeft) && msLeft > 0 && msLeft < 5 * 60 * 1000;
  /** Chỉ gia hạn được khi giới hạn gần nhất là idle (mỗi request hợp lệ làm trượt idle); hạn tuyệt đối thì phải đăng nhập lại. */
  const canExtend = idleAt <= absAt;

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

  const renderNav = (mobile: boolean) => {
    const collapsed = mobile ? false : collapsedDesktop;
    return (
        <nav
          aria-label={t('nav.mainNav')}
          data-mobile={mobile ? 'true' : undefined}
          className={cn(
            'flex-col gap-1 bg-[var(--wk-surface)] px-3 py-4',
            mobile ? 'flex flex-1' : 'hidden shrink-0 border-r border-[var(--wk-border)] transition-all md:flex',
            !mobile && (collapsed ? 'w-16' : 'w-60'),
          )}
        >
          {!collapsed && (
            <div className="px-2 pb-1 text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-muted-fg)]">
              {t('nav.sectionMain')}
            </div>
          )}
          <ul className="space-y-1">
            {mainNav.map((item) => {
              const Icon = ICON_MAP[item.icon] ?? Server;
              const active =
                item.to === '/'
                  ? location.pathname === '/'
                  : location.pathname === item.to || location.pathname.startsWith(`${item.to}/`);
              return (
                <li key={item.to}>
                  <button
                    type="button"
                    onClick={() => void navigate({ to: item.to as any })}
                    aria-current={active ? 'page' : undefined}
                    title={collapsed ? item.label : undefined}
                    className={cn(
                      'flex h-8 w-full items-center gap-3 rounded-[var(--wk-r-1)] px-2 text-left text-[length:var(--wk-text-sm)] transition-colors',
                      active
                        ? 'bg-[var(--wk-primary-soft)] font-semibold text-[var(--wk-primary)]'
                        : 'text-[var(--wk-fg)] hover:bg-[var(--wk-subtle)]',
                    )}
                  >
                    <Icon
                      className={cn(
                        'h-4 w-4 shrink-0',
                        active ? 'text-[var(--wk-primary)]' : 'text-[var(--wk-muted-fg)]',
                      )}
                    />
                    {!collapsed && <span className="truncate">{item.label}</span>}
                  </button>
                </li>
              );
            })}
          </ul>

          {adminNav.length > 0 && (
            <div className="pt-4">
              {!collapsed && (
                <div className="px-2 pb-1 text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-muted-fg)]">
                  {t('nav.sectionAdmin')}
                </div>
              )}
              <ul className="space-y-1">
                {adminNav.map((item) => {
                  const Icon = ICON_MAP[item.icon] ?? Settings;
                  const active = location.pathname === item.to || location.pathname.startsWith(`${item.to}/`);
                  return (
                    <li key={item.to}>
                      <button
                        type="button"
                        onClick={() => void navigate({ to: item.to as any })}
                        aria-current={active ? 'page' : undefined}
                        title={collapsed ? item.label : undefined}
                        className={cn(
                          'flex h-8 w-full items-center gap-3 rounded-[var(--wk-r-1)] px-2 text-left text-[length:var(--wk-text-sm)] transition-colors',
                          active
                            ? 'bg-[var(--wk-primary-soft)] font-semibold text-[var(--wk-primary)]'
                            : 'text-[var(--wk-fg)] hover:bg-[var(--wk-subtle)]',
                        )}
                      >
                        <Icon
                          className={cn(
                            'h-4 w-4 shrink-0',
                            active ? 'text-[var(--wk-primary)]' : 'text-[var(--wk-muted-fg)]',
                          )}
                        />
                        {!collapsed && <span className="truncate">{item.label}</span>}
                      </button>
                    </li>
                  );
                })}
              </ul>
            </div>
          )}

          {!mobile && <button
            type="button"
            onClick={toggleSidebar}
            aria-label={collapsed ? t('nav.expandSidebar') : t('nav.collapseSidebar')}
            className="mt-auto flex h-8 w-full items-center gap-3 rounded-[var(--wk-r-1)] px-2 text-left text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)] transition-colors hover:bg-[var(--wk-subtle)] hover:text-[var(--wk-fg)]"
          >
            {collapsed ? (
              <PanelLeftOpen className="h-4 w-4 shrink-0" />
            ) : (
              <PanelLeftClose className="h-4 w-4 shrink-0" />
            )}
            {!collapsed && <span>{t('nav.collapseSidebar')}</span>}
          </button>}
        </nav>
    );
  };

  return (
    <div className="flex min-h-screen flex-col bg-[var(--wk-bg)] text-[var(--wk-fg)]">
      {/* Topbar (56px, surface bg) */}
      <header className="sticky top-0 z-30 flex min-h-14 flex-wrap items-center gap-2 border-b border-[var(--wk-border)] bg-[var(--wk-surface)] px-3 py-2 sm:h-14 sm:flex-nowrap sm:gap-4 sm:px-4 sm:py-0">
        <Button
          variant="ghost"
          size="icon"
          className="md:hidden"
          aria-label={t('nav.openMenu')}
          aria-expanded={drawerOpen}
          onClick={() => setDrawerOpen(true)}
        >
          <Menu className="h-[18px] w-[18px]" aria-hidden="true" />
        </Button>
        <div className="flex shrink-0 items-center gap-2 md:w-[224px]">
          <button
            type="button"
            onClick={() => void navigate({ to: '/' })}
            className="flex min-w-0 items-center gap-2 text-left text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]"
          >
            {brand.logo ? (
              <img src={brand.logo} alt="" className="h-7 w-7 shrink-0 rounded-[var(--wk-r-2)]" />
            ) : (
              <span aria-hidden="true" className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--wk-r-2)] bg-[var(--wk-primary)] text-[length:var(--wk-text-sm)] font-bold text-[var(--wk-primary-fg)]">
                {brandLetter}
              </span>
            )}
            {/* O4: <640px ẩn tên thương hiệu (chỉ còn cho trình đọc màn hình) để topbar còn chỗ cho các nút.
                Không dùng aria-label: tên truy cập phải chứa chữ nhìn thấy (axe label-content-name-mismatch). */}
            <span className="sr-only truncate sm:not-sr-only">{brand.name}</span>
          </button>
          {showDeployEnvBadge && <EnvBadge env={deployEnv!} />}
        </div>

        {/* <640px: bộ chọn phạm vi chiếm hàng thứ hai, đủ rộng để đọc được phạm vi đang chọn. */}
        <Slot
          name="topbar.context"
          className="order-last flex w-full min-w-0 items-center max-sm:[&_select]:w-full sm:order-none sm:w-auto"
        />

        <div className="ml-auto flex shrink-0 items-center gap-1 sm:gap-2">
          <Button
            variant="ghost"
            size="icon"
            className="sm:hidden"
            aria-label={t('nav.openSearch')}
            aria-keyshortcuts="Control+K"
            onClick={() => setSearchOpen(true)}
          >
            <Search className="h-[18px] w-[18px]" aria-hidden="true" />
          </Button>
          <button
            type="button"
            onClick={() => setSearchOpen(true)}
            aria-keyshortcuts="Control+K"
            className="hidden h-8 w-[260px] items-center gap-2 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] pl-3 pr-2 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)] transition-colors hover:border-[var(--wk-primary)]/40 sm:flex lg:w-[360px]"
          >
            <Search className="h-4 w-4 shrink-0" aria-hidden="true" />
            <span className="min-w-0 flex-1 truncate text-left">{t('app.searchPlaceholder')}</span>
            <kbd className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-1 font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
              Ctrl K
            </kbd>
          </button>

          <Slot name="topbar.actions" className="flex items-center gap-1" />

          <Button
            variant="ghost"
            size="icon"
            aria-label={
              unreadCount > 0
                ? t('nav.unreadNotifications', { count: unreadCount })
                : t('nav.inbox')
            }
            onClick={() => void navigate({ to: '/inbox' })}
            className="relative"
          >
            <Bell className="h-[18px] w-[18px]" aria-hidden="true" />
            {unreadCount > 0 && (
              <span
                data-testid="wk-unread-badge"
                className="absolute right-2 top-2 h-2 w-2 rounded-full bg-[var(--wk-primary)] ring-2 ring-[var(--wk-surface)]"
              >
                <span className="sr-only">{unreadCount}</span>
              </span>
            )}
          </Button>

          <Suspense fallback={<UserMenuTrigger initials={initials} label={t('nav.userMenu')} />}>
            <UserMenu initials={initials} />
          </Suspense>
        </div>
      </header>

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
      {sessionExpiringSoon && (
        <div
          role="status"
          className="flex items-center gap-3 border-b border-[var(--wk-border)] bg-[var(--wk-warning-soft)] px-4 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]"
        >
          <AlertTriangle className="h-4 w-4 shrink-0 text-[var(--wk-warning)]" aria-hidden="true" />
          <span>{t('banners.sessionExpiring')}</span>
          {canExtend && (
            <button type="button" onClick={() => void refreshSession()} className="ml-auto font-medium text-[var(--wk-primary)] hover:underline">
              {t('banners.extendSession')}
            </button>
          )}
        </div>
      )}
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
        {renderNav(false)}

        {/* Main Content */}
        <main className="min-w-0 flex-1 px-4 py-6 md:px-6 lg:px-8">
          {/* Breadcrumbs */}
          {segments.length > 0 && (
            <nav
              aria-label={t('nav.breadcrumb')}
              className="mb-3 flex flex-wrap items-center gap-1.5 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]"
            >
              {segments.map((seg, i) => {
                const path = `/${segments.slice(0, i + 1).join('/')}`;
                const label = routeTitleFor(path) ?? segmentLabelMap[seg] ?? seg;
                const isLast = i === segments.length - 1 && !crumbTail;
                return (
                  <React.Fragment key={path}>
                    {i > 0 && <span aria-hidden="true">/</span>}
                    {isLast ? (
                      <span aria-current="page" className="text-[var(--wk-muted-fg)]">
                        {label}
                      </span>
                    ) : (
                      <button
                        type="button"
                        onClick={() => void navigate({ to: (seg === 'admin' ? (adminNav[0]?.to ?? '/') : path) as any })}
                        className="text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
                      >
                        {label}
                      </button>
                    )}
                  </React.Fragment>
                );
              })}
              {crumbTail && (
                <>
                  <span aria-hidden="true">/</span>
                  <span aria-current="page" className="text-[var(--wk-muted-fg)]">
                    {crumbTail}
                  </span>
                </>
              )}
            </nav>
          )}
          <BreadcrumbTailContext.Provider value={setCrumbTail}>{children}</BreadcrumbTailContext.Provider>
        </main>
      </div>

      {drawerOpen && (
        <MobileDrawer label={t('nav.mainNav')} closeLabel={t('nav.closeMenu')} onClose={closeDrawer}>
          {renderNav(true)}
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
