import React, { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { useLocation, useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import {
  AlertTriangle,
  Bell,
  ChevronDown,
  KeyRound,
  LayoutDashboard,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Server,
  Settings,
  Shield,
  SlidersHorizontal,
  Users,
} from 'lucide-react';
import {
  Slot,
  useAuth,
  useHasAnyPermission,
  usePermissions,
  useTheme,
  type PrivacyNotice,
  type WebkitModule,
} from '@hieuny/webkit-core';
import {
  Alert,
  Button,
  Dialog,
  EnvBadge,
  FormField,
  Input,
  cn,
} from '@hieuny/webkit-ui';
import { GlobalSearchModal } from './GlobalSearchModal';
import { BreadcrumbTailContext } from './BreadcrumbTail';

const UserMenu = lazy(() => import('./UserMenu'));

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

const ICON_MAP: Record<string, React.ComponentType<{ className?: string }>> = {
  home: LayoutDashboard,
  server: Server,
  users: Users,
  shield: Shield,
  settings: Settings,
  sliders: SlidersHorizontal,
  key: KeyRound,
};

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
  const { api, user, session, meta } = useAuth();
  const { hasPermission } = usePermissions();
  const { brand } = useTheme();
  const navigate = useNavigate();
  const location = useLocation();

  const [collapsed, setCollapsed] = useState<boolean>(() => {
    if (typeof window === 'undefined') return false;
    return window.localStorage.getItem('wk.sidebar.collapsed') === 'true';
  });
  const [crumbTail, setCrumbTail] = useState<string | null>(null);
  const [searchOpen, setSearchOpen] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [unreadCount, setUnreadCount] = useState(0);
  const [reauthCode, setReauthCode] = useState('');
  const [reauthError, setReauthError] = useState<string | null>(null);

  const toggleSidebar = () => {
    setCollapsed((prev) => {
      const next = !prev;
      if (typeof window !== 'undefined') {
        window.localStorage.setItem('wk.sidebar.collapsed', String(next));
      }
      return next;
    });
  };

  useEffect(() => {
    let active = true;
    const fetchCount = () => {
      api
        .GET('/me/notifications:count', { background: true, skipErrorHooks: true })
        .then((res) => {
          if (active) setUnreadCount(res.unread_count ?? 0);
        })
        .catch(() => {
          // Ignore background poll failures
        });
    };
    fetchCount();
    const timer = setInterval(fetchCount, 60000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [api]);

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

  const canSeeIam = useHasAnyPermission(['user:manage', 'group:manage', 'member:manage']);
  const canSeeRbac = useHasAnyPermission(['role:manage', 'member:manage']);
  const canSeeSecurity = useHasAnyPermission(['audit:read', 'system:manage', 'group:manage']);
  const canSeeSystem = useHasAnyPermission(['system:manage']);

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

  const sessionExpiringSoon = useMemo(() => {
    if (!session?.idle_expires_at) return false;
    const msLeft = Date.parse(session.idle_expires_at) - Date.now();
    return msLeft > 0 && msLeft < 5 * 60 * 1000;
  }, [session?.idle_expires_at]);

  const segmentLabelMap: Record<string, string> = {
    admin: t('nav.sectionAdmin'),
    iam: t('nav.adminIam'),
    rbac: t('nav.adminRbac'),
    security: t('nav.adminSecurity'),
    system: t('nav.adminSystem'),
    settings: t('nav.personalSettings'),
    profile: t('settings.profile'),
    appearance: t('settings.appearance'),
    notifications: t('settings.notifications'),
    filters: t('settings.filters'),
    tokens: t('settings.tokens'),
    inbox: t('nav.inbox'),
  };

  const segments = location.pathname.split('/').filter(Boolean);
  const initials = getInitials(user?.name, user?.email);
  const brandLetter = (brand.name || 'W').trim().charAt(0).toUpperCase();

  return (
    <div className="flex min-h-screen flex-col bg-[var(--wk-bg)] text-[var(--wk-fg)]">
      {/* Topbar (56px, surface bg) */}
      <header className="sticky top-0 z-30 flex h-14 items-center gap-4 border-b border-[var(--wk-border)] bg-[var(--wk-surface)] px-4">
        <div className="flex w-[224px] shrink-0 items-center gap-2">
          <button
            type="button"
            onClick={() => void navigate({ to: '/' })}
            className="flex min-w-0 items-center gap-2 text-left text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]"
          >
            {brand.logo ? (
              <img src={brand.logo} alt={brand.name} className="h-7 w-7 shrink-0 rounded-[var(--wk-r-2)]" />
            ) : (
              <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--wk-r-2)] bg-[var(--wk-primary)] text-[length:var(--wk-text-sm)] font-bold text-[var(--wk-primary-fg)]">
                {brandLetter}
              </span>
            )}
            <span className="truncate">{brand.name}</span>
          </button>
          {showDeployEnvBadge && <EnvBadge env={deployEnv!} />}
        </div>

        <Slot name="topbar.context" className="flex items-center" />

        <div className="ml-auto flex items-center gap-2">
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
        {/* Sidebar (240px expanded / 64px collapsed, surface bg) */}
        <nav
          aria-label={t('nav.mainNav')}
          className={cn(
            'flex shrink-0 flex-col gap-1 border-r border-[var(--wk-border)] bg-[var(--wk-surface)] px-3 py-4 transition-all',
            collapsed ? 'w-16' : 'w-60',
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
                  : location.pathname.startsWith(item.to);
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
                  const active = location.pathname.startsWith(item.to);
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

          <button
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
          </button>
        </nav>

        {/* Main Content */}
        <main className="min-w-0 flex-1 px-6 py-6 lg:px-8">
          {/* Breadcrumbs */}
          {segments.length > 0 && (
            <nav
              aria-label={t('nav.breadcrumb')}
              className="mb-3 flex flex-wrap items-center gap-1.5 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]"
            >
              {segments.map((seg, i) => {
                const path = `/${segments.slice(0, i + 1).join('/')}`;
                const label = segmentLabelMap[seg] ?? seg;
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
                        onClick={() => void navigate({ to: (seg === 'admin' ? '/admin/iam' : path) as any })}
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

      {/* Global Search (Ctrl+K) */}
      <GlobalSearchModal open={searchOpen} onClose={() => setSearchOpen(false)} modules={modules} />

      {/* Keyboard Shortcuts (?) */}
      <Dialog open={shortcutsOpen} onClose={() => setShortcutsOpen(false)} title={t('shortcuts.title')}>
        <dl className="space-y-2 text-[length:var(--wk-text-sm)]">
          <div className="flex items-center justify-between">
            <dt>{t('shortcuts.globalSearch')}</dt>
            <dd className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] px-2 py-0.5 font-mono text-[length:var(--wk-text-xs)]">
              Ctrl K
            </dd>
          </div>
          <div className="flex items-center justify-between">
            <dt>{t('shortcuts.pageSearch')}</dt>
            <dd className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] px-2 py-0.5 font-mono text-[length:var(--wk-text-xs)]">
              /
            </dd>
          </div>
          <div className="flex items-center justify-between">
            <dt>{t('shortcuts.showHelp')}</dt>
            <dd className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] px-2 py-0.5 font-mono text-[length:var(--wk-text-xs)]">
              ?
            </dd>
          </div>
          <div className="flex items-center justify-between">
            <dt>{t('shortcuts.closeModal')}</dt>
            <dd className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] px-2 py-0.5 font-mono text-[length:var(--wk-text-xs)]">
              Esc
            </dd>
          </div>
        </dl>
      </Dialog>

      {/* Re-authentication MFA Modal (UI-08: 403 reauthentication_required) */}
      {overlays && (
        <Dialog
          open={overlays.reauthOpen}
          onClose={overlays.onReauthCancel}
          title={t('auth.reauthTitle')}
          description={t('auth.reauthSubtitle')}
          footer={
            <>
              <Button variant="outline" onClick={overlays.onReauthCancel}>
                {t('app.cancel')}
              </Button>
              <Button
                onClick={() => {
                  setReauthError(null);
                  void overlays
                    .onReauthSubmit(reauthCode)
                    .then(() => setReauthCode(''))
                    .catch((err) => setReauthError(err instanceof Error ? err.message : t('errors.generic')));
                }}
              >
                {t('auth.verify')}
              </Button>
            </>
          }
        >
          <div className="space-y-3">
            {reauthError && <Alert variant="danger">{reauthError}</Alert>}
            <FormField label={t('auth.mfaCode')} required>
              <Input
                autoFocus
                inputMode="numeric"
                value={reauthCode}
                onChange={(e) => setReauthCode(e.target.value)}
              />
            </FormField>
          </div>
        </Dialog>
      )}

      {/* Privacy Notice Modal (403 privacy_notice_required) */}
      {overlays && (
        <Dialog
          open={Boolean(overlays.privacyNotice)}
          onClose={() => undefined}
          title={t('auth.privacyTitle')}
          footer={
            <Button onClick={() => void overlays.onPrivacyAcknowledge()}>
              {t('auth.privacyAcknowledge')}
            </Button>
          }
        >
          <div className="whitespace-pre-wrap text-[length:var(--wk-text-sm)]">
            {overlays.privacyNotice?.content}
          </div>
        </Dialog>
      )}
    </div>
  );
}
