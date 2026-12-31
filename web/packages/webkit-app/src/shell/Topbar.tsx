import React from 'react';
import { Bell, Menu, Search } from 'lucide-react';
import { Button, cn } from '@hieunyit/webkit-ui';

interface TopbarProps {
  brand: { name: string; logo?: string };
  brandLetter: string;
  deployBadge?: React.ReactNode;
  openSearchLabel: string;
  openMenuLabel: string;
  inboxLabel: string;
  unreadLabel: string;
  unreadCount: number;
  menuExpanded: boolean;
  sidebarCollapsed: boolean;
  contextSlot?: React.ReactNode;
  actionsSlot?: React.ReactNode;
  userMenu: React.ReactNode;
  onHome: () => void;
  onOpenSearch: () => void;
  onOpenMenu: () => void;
  onOpenInbox?: () => void;
}

export function Topbar({
  brand,
  brandLetter,
  deployBadge,
  openSearchLabel,
  openMenuLabel,
  inboxLabel,
  unreadLabel,
  unreadCount,
  menuExpanded,
  sidebarCollapsed,
  contextSlot,
  actionsSlot,
  userMenu,
  onHome,
  onOpenSearch,
  onOpenMenu,
  onOpenInbox,
}: TopbarProps) {
  return (
    <header
      className={cn(
        'sticky top-0 z-30 flex min-h-[var(--wk-topbar-height)] flex-wrap items-center gap-2 border-b border-[var(--wk-border)] bg-[var(--wk-surface)] px-3 py-2',
        'sm:h-[var(--wk-topbar-height)] sm:flex-nowrap sm:gap-4 sm:px-5 sm:py-0',
      )}
    >
      <Button
        variant="ghost"
        size="icon"
        className="lg:hidden"
        aria-label={openMenuLabel}
        aria-expanded={menuExpanded}
        onClick={onOpenMenu}
      >
        <Menu className="h-[18px] w-[18px]" aria-hidden="true" />
      </Button>
      <div className={cn('flex shrink-0 items-center gap-2', !sidebarCollapsed && 'lg:w-[var(--wk-sidebar-width)]')}>
        <button
          type="button"
          onClick={onHome}
          className="flex min-w-0 items-center gap-2 text-left text-[length:var(--wk-text-md)] tracking-tight font-bold text-[var(--wk-fg)]"
        >
          {brand.logo ? (
            <img src={brand.logo} alt="" className="h-8 w-8 shrink-0 rounded-[var(--wk-r-2)]" />
          ) : (
            <span
              aria-hidden="true"
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--wk-r-2)] bg-[var(--wk-primary)] text-[length:var(--wk-text-sm)] font-bold text-[var(--wk-primary-fg)]"
            >
              {brandLetter}
            </span>
          )}
          <span className="sr-only truncate sm:not-sr-only">{brand.name}</span>
        </button>
        {deployBadge}
      </div>

      <div className="order-last flex w-full min-w-0 items-center max-sm:[&_select]:w-full sm:order-none sm:w-auto">
        {contextSlot}
      </div>

      <div className="ml-auto flex shrink-0 items-center gap-1 sm:gap-2">
        <Button
          variant="ghost"
          size="icon"
          className="h-[var(--wk-control-h)] w-[var(--wk-control-h)] shrink-0 p-0 sm:h-9 sm:w-[clamp(150px,28vw,260px)] sm:justify-start sm:gap-2 sm:border sm:border-[var(--wk-border)] sm:bg-[var(--wk-subtle)] sm:px-3 sm:font-normal sm:text-[var(--wk-muted-fg)] sm:hover:border-[var(--wk-control-border)] lg:w-[clamp(240px,26vw,400px)]"
          aria-label={`${openSearchLabel} Ctrl K`}
          aria-keyshortcuts="Control+K"
          onClick={onOpenSearch}
        >
          <Search className="h-[18px] w-[18px] shrink-0 sm:h-4 sm:w-4" aria-hidden="true" />
          <span className="hidden min-w-0 flex-1 truncate text-left text-[length:var(--wk-text-sm)] font-normal text-[var(--wk-muted-fg)] sm:inline-flex">
            {openSearchLabel}
          </span>
          {' '}
          <kbd aria-hidden="true" className="hidden rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-1 font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] sm:inline">
            Ctrl K
          </kbd>
        </Button>

        <div className="flex items-center gap-1">{actionsSlot}</div>
        {onOpenInbox && (
          <Button
            variant="ghost"
            size="icon"
            aria-label={unreadCount > 0 ? unreadLabel : inboxLabel}
            onClick={onOpenInbox}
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
        )}
        {userMenu}
      </div>
    </header>
  );
}
