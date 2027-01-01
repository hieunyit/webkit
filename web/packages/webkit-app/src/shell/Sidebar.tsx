import React from 'react';
import { PanelLeftClose, PanelLeftOpen } from 'lucide-react';
import { cn } from '@hieunyit/webkit-ui';

interface SidebarItem {
  to: string;
  label: string;
  icon: React.ComponentType<{ className?: string }>;
}

interface SidebarProps {
  mainItems: SidebarItem[];
  adminItems: SidebarItem[];
  pathname: string;
  collapsed?: boolean;
  mobile?: boolean;
  navLabel: string;
  mainHeading: string;
  adminHeading: string;
  expandLabel: string;
  collapseLabel: string;
  onNavigate: (to: string) => void;
  onToggleCollapse?: () => void;
}

function isActive(pathname: string, to: string) {
  return to === '/' ? pathname === '/' : pathname === to || pathname.startsWith(`${to}/`);
}

export function Sidebar({
  mainItems,
  adminItems,
  pathname,
  collapsed = false,
  mobile = false,
  navLabel,
  mainHeading,
  adminHeading,
  expandLabel,
  collapseLabel,
  onNavigate,
  onToggleCollapse,
}: SidebarProps) {
  const compact = collapsed && !mobile;

  const renderItems = (items: SidebarItem[]) => (
    <ul className="space-y-1">
      {items.map(({ to, label, icon: Icon }) => {
        const active = isActive(pathname, to);
        return (
          <li key={to}>
            {/* A real link: open in a new tab, copy the address. A plain click stays in the app. */}
            <a
              href={to}
              onClick={(e) => {
                if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
                e.preventDefault();
                onNavigate(to);
              }}
              aria-current={active ? 'page' : undefined}
              aria-label={compact ? label : undefined}
              title={compact ? label : undefined}
              className={cn(
                'relative flex min-h-11 lg:min-h-10 w-full items-center gap-3 rounded-[var(--wk-r-2)] px-3 text-left text-[length:var(--wk-text-sm)] no-underline transition-[background-color,color] duration-150 motion-reduce:transition-none',
                compact && 'justify-center px-0',
                active
                  ? 'bg-[var(--wk-nav-selected)] font-semibold text-[var(--wk-nav-fg)] before:absolute before:bottom-2 before:left-0 before:top-2 before:w-[3px] before:rounded-full before:bg-[var(--wk-nav-accent)]'
                  : 'text-[var(--wk-nav-fg)] hover:bg-[var(--wk-nav-hover)]',
              )}
            >
              <Icon
                className={cn(
                  'h-[18px] w-[18px] shrink-0',
                  active ? 'text-[var(--wk-nav-accent)]' : 'text-[var(--wk-nav-muted)]',
                )}
                aria-hidden="true"
              />
              {!compact && <span className="truncate">{label}</span>}
            </a>
          </li>
        );
      })}
    </ul>
  );

  return (
    <nav
      aria-label={navLabel}
      data-mobile={mobile ? 'true' : undefined}
      className={cn(
        'flex-col gap-1 bg-[linear-gradient(var(--wk-nav-bg),var(--wk-nav-base))] px-3 py-5 [--wk-focus:var(--wk-nav-accent)]',
        mobile ? 'flex flex-1' : 'sticky top-[var(--wk-topbar-height)] hidden h-[calc(100dvh-var(--wk-topbar-height))] shrink-0 overflow-y-auto motion-safe:transition-[width] lg:flex',
        !mobile && (compact ? 'w-[var(--wk-sidebar-collapsed-width)]' : 'w-[var(--wk-sidebar-width)]'),
      )}
    >
      {!compact && (
        <div className="px-3 pb-2 pt-1 text-[length:var(--wk-text-xs)] font-semibold uppercase tracking-[0.12em] text-[var(--wk-nav-muted)]">
          {mainHeading}
        </div>
      )}
      {renderItems(mainItems)}

      {adminItems.length > 0 && (
        <div className="mb-4 mt-4 border-t border-[var(--wk-nav-hover)] pt-5">
          {!compact && (
            <div className="px-3 pb-2 pt-1 text-[length:var(--wk-text-xs)] font-semibold uppercase tracking-[0.12em] text-[var(--wk-nav-muted)]">
              {adminHeading}
            </div>
          )}
          {renderItems(adminItems)}
        </div>
      )}

      {!mobile && onToggleCollapse && (
        <button
          type="button"
          onClick={onToggleCollapse}
          aria-label={compact ? expandLabel : collapseLabel}
          className="mt-auto flex min-h-10 w-full items-center gap-3 rounded-[var(--wk-r-2)] px-3 text-left text-[length:var(--wk-text-sm)] text-[var(--wk-nav-muted)] transition-colors hover:bg-[var(--wk-nav-hover)] hover:text-[var(--wk-nav-fg)]"
        >
          {compact ? (
            <PanelLeftOpen className="h-[18px] w-[18px] shrink-0" aria-hidden="true" />
          ) : (
            <PanelLeftClose className="h-[18px] w-[18px] shrink-0" aria-hidden="true" />
          )}
          {!compact && <span>{collapseLabel}</span>}
        </button>
      )}
    </nav>
  );
}
