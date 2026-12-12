import React from 'react';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { ChevronDown, LogOut, Moon, Settings, Sun } from 'lucide-react';
import { useAuth, usePreferenceActions, useTheme } from '@hieunyit/webkit-core';
import {
  Badge,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@hieunyit/webkit-ui';

/** Menu người dùng (Radix DropdownMenu) nạp lười từ AppShell để giảm bundle ban đầu. */
export default function UserMenu({ initials }: { initials: string }) {
  const { t, i18n } = useTranslation('core');
  const navigate = useNavigate();
  const { user, logout } = useAuth();
  const { resolvedTheme } = useTheme();
  const { setTheme, setLocale } = usePreferenceActions();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          className="inline-flex h-9 items-center gap-2 rounded-[var(--wk-r-2)] pl-1 pr-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)] transition-colors hover:bg-[var(--wk-subtle)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
        >
          <span className="flex h-7 w-7 items-center justify-center rounded-full bg-[var(--wk-primary-soft)] text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-primary)]">
            {initials}
          </span>
          <span className="sr-only">{t('nav.userMenu')}</span>
          <ChevronDown className="h-3.5 w-3.5 text-[var(--wk-muted-fg)]" aria-hidden="true" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56">
        {user && (
          <>
            <div className="px-2 py-1.5">
              <div className="truncate text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]">
                {user.name}
              </div>
              <div className="truncate text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                {user.email}
              </div>
            </div>
            <DropdownMenuSeparator />
          </>
        )}
        <DropdownMenuItem onSelect={() => void navigate({ to: '/settings/profile' })}>
          <Settings className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
          {t('nav.personalSettings')}
        </DropdownMenuItem>
        <DropdownMenuItem
          onSelect={(e) => {
            e.preventDefault();
            void setTheme(resolvedTheme === 'dark' ? 'light' : 'dark').catch(() => undefined);
          }}
        >
          {resolvedTheme === 'dark' ? (
            <Sun className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
          ) : (
            <Moon className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
          )}
          {resolvedTheme === 'dark' ? t('settings.themeLight') : t('settings.themeDark')}
        </DropdownMenuItem>
        <DropdownMenuItem
          className="justify-between"
          onSelect={(e) => {
            e.preventDefault();
            void setLocale(i18n.language === 'vi' ? 'en' : 'vi').catch(() => undefined);
          }}
        >
          <span>{t('settings.language')}</span>
          <Badge>{i18n.language.toUpperCase()}</Badge>
        </DropdownMenuItem>
        <DropdownMenuItem
          className="text-[var(--wk-danger)] data-[highlighted]:bg-[var(--wk-danger-soft)]"
          onSelect={() => void logout().then(() => navigate({ to: '/login' }))}
        >
          <LogOut className="h-4 w-4" aria-hidden="true" />
          {t('nav.signOut')}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
