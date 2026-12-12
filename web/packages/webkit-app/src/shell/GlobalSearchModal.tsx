import React, { useEffect, useState } from 'react';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { Search } from 'lucide-react';
import {
  useAuth,
  type SearchResultItem,
  type WebkitModule,
} from '@hieunyit/webkit-core';
import { safeInternalPath } from '../lib/safePath';
import { Dialog, Input } from '@hieunyit/webkit-ui';

export function GlobalSearchModal({
  open,
  onClose,
  modules,
}: {
  open: boolean;
  onClose: () => void;
  modules: WebkitModule[];
}) {
  const { t } = useTranslation('core');
  const { api, scope } = useAuth();
  const navigate = useNavigate();
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<SearchResultItem[]>([]);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!open) {
      setQuery('');
      setResults([]);
    }
  }, [open]);

  useEffect(() => {
    if (!open || query.trim().length < 2) {
      setResults([]);
      return;
    }
    let cancelled = false;
    setLoading(true);
    const timer = setTimeout(() => {
      api
        .GET('/search', {
          query: { q: query.trim(), scope: scope || undefined },
        })
        .then((res) => {
          if (!cancelled) setResults(res.items ?? []);
        })
        .catch(() => {
          if (!cancelled) setResults([]);
        })
        .finally(() => {
          if (!cancelled) setLoading(false);
        });
    }, 150);

    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [open, query, api, scope]);

  const moduleMap = new Map(modules.map((m) => [m.id, m]));

  const selectItem = (item: SearchResultItem) => {
    onClose();
    const path = safeInternalPath(item.link_path, '');
    if (path) void navigate({ to: path as any });
  };

  return (
    <Dialog open={open} onClose={onClose} title={t('shortcuts.globalSearch')}>
      <div className="space-y-3" data-testid="wk-global-search">
        <div className="relative">
          <Search
            className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-[var(--wk-muted-fg)]"
            aria-hidden="true"
          />
          <Input
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t('app.searchPlaceholder')}
            className="pl-8"
          />
        </div>

        {loading && (
          <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('app.loading')}</p>
        )}

        {!loading && query.trim().length >= 2 && results.length === 0 && (
          <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
            {t('app.noMatchingData')}
          </p>
        )}

        <ul className="divide-y divide-[var(--wk-border)]">
          {results.map((item) => {
            const mod = moduleMap.get(item.module);
            const CustomRenderer = mod?.search?.renderResult;
            return (
              <li key={`${item.module}:${item.id}`}>
                {CustomRenderer ? (
                  <CustomRenderer item={item} onSelect={() => selectItem(item)} />
                ) : (
                  <button
                    type="button"
                    onClick={() => selectItem(item)}
                    className="flex w-full flex-col items-start gap-0.5 px-2 py-2 text-left hover:bg-[var(--wk-muted)]"
                  >
                    <span className="text-[length:var(--wk-text-sm)] font-medium text-[var(--wk-fg)]">
                      {item.title}
                    </span>
                    {item.subtitle && (
                      <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                        {item.subtitle}
                      </span>
                    )}
                  </button>
                )}
              </li>
            );
          })}
        </ul>
      </div>
    </Dialog>
  );
}
