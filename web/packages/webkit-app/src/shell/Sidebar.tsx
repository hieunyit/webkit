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
    <ul className="space-y-0.5">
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
                'flex h-8 w-full items-center gap-3 rounded-[var(--wk-r-2)] px-3 text-left text-[length:var(--wk-text-sm)] transition-colors duration-[var(--wk-motion-fast)]',
                active
                  ? 'bg-[var(--wk-frame-active)] font-medium text-[var(--wk-fg)]'
                  : 'text-[var(--wk-muted-fg)] hover:bg-[var(--wk-frame-active)]/60 hover:text-[var(--wk-fg)]',
              )}
            >
              <Icon
                className={cn(
                  'h-4 w-4 shrink-0',
                  active && 'text-[var(--wk-primary)]',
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
        'flex-col gap-1 px-3 py-4',
        mobile ? 'flex flex-1' : 'hidden shrink-0 overflow-y-auto border-r border-[var(--wk-border)] bg-[var(--wk-frame)] transition-[width] duration-[var(--wk-motion-base)] md:sticky md:top-[var(--wk-topbar-height)] md:flex md:h-[calc(100dvh-var(--wk-topbar-height))]',
        !mobile && (compact ? 'w-[var(--wk-sidebar-collapsed-width)]' : 'w-[var(--wk-sidebar-width)]'),
      )}
    >
      {!compact && (
          <div className="px-3 pb-2 pt-1 text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">
          {mainHeading}
        </div>
      )}
      {renderItems(mainItems)}

      {adminItems.length > 0 && (
        <div className="pt-4">
          {!compact && (
            <div className="px-3 pb-2 pt-1 text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">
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
          className="mt-auto flex h-8 w-full items-center gap-3 rounded-[var(--wk-r-1)] px-2 text-left text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)] transition-colors hover:bg-[var(--wk-frame-active)]/60 hover:text-[var(--wk-fg)]"
        >
          {compact ? (
            <PanelLeftOpen className="h-4 w-4 shrink-0" aria-hidden="true" />
          ) : (
            <PanelLeftClose className="h-4 w-4 shrink-0" aria-hidden="true" />
          )}
          {!compact && <span>{collapseLabel}</span>}
        </button>
      )}
    </nav>
  );
}
