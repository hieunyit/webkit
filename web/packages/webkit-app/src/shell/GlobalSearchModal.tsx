import React, { useEffect, useId, useState } from 'react';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { Search } from 'lucide-react';
import {
  PluginErrorBoundary,
  PluginScope,
  useAuth,
  type SearchResultItem,
  type WebkitModule,
} from '@hieunyit/webkit-core';
import { safeInternalPath } from '../lib/safePath';
import { reportUncaught } from '../lib/clientErrors';

/** Dòng kết quả mặc định (tiêu đề + phụ đề); cũng là phương án dự phòng khi renderer của plugin ném lỗi. */
function DefaultResult({ item, onSelect }: { item: SearchResultItem; onSelect: () => void }) {
  return (
    // Không lồng nút trong option (axe nested-interactive): bàn phím đi qua combobox, chuột bấm cả dòng.
    <div
      onClick={onSelect}
      className="flex w-full cursor-pointer flex-col items-start gap-1 rounded-[var(--wk-r-2)] px-3 py-2.5 text-left [overflow-wrap:anywhere] motion-safe:transition-colors hover:bg-[var(--wk-subtle)]"
    >
      <span className="text-[length:var(--wk-text-sm)] font-medium text-[var(--wk-fg)]">{item.title}</span>
      {item.subtitle && <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{item.subtitle}</span>}
    </div>
  );
}
import { Alert, Button, Dialog, Input } from '@hieunyit/webkit-ui';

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
  const { api, scope, meta } = useAuth();
  const navigate = useNavigate();
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<SearchResultItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [active, setActive] = useState(0);
  const [attempt, setAttempt] = useState(0);
  const listId = useId();

  useEffect(() => {
    if (!open) {
      setQuery('');
      setResults([]);
      setError(null);
    }
  }, [open]);

  useEffect(() => {
    if (!open || query.trim().length < 2) {
      setResults([]);
      setError(null);
      setLoading(false);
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
          if (cancelled) return;
          setResults(res.items ?? []);
          setError(null);
          setActive(0);
        })
        .catch((err: unknown) => {
          // Lỗi mạng/server: hiện trạng thái lỗi + Thử lại, không giả làm "không có kết quả".
          if (cancelled) return;
          setResults([]);
          setError(err ?? new Error('search failed'));
        })
        .finally(() => {
          if (!cancelled) setLoading(false);
        });
    }, 150);

    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [open, query, api, scope, attempt]);

  const moduleMap = new Map(modules.map((m) => [m.id, m]));

  const selectItem = (item: SearchResultItem) => {
    onClose();
    const path = safeInternalPath(item.link_path, '');
    if (path) void navigate({ to: path as any });
  };

  const optionId = (i: number) => `${listId}-opt-${i}`;
  useEffect(() => {
    if (!open || results.length === 0) return;
    document.getElementById(`${listId}-opt-${active}`)?.scrollIntoView?.({ block: 'nearest' });
  }, [active, open, results.length, listId]);

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (results.length === 0) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActive((i) => (i + 1) % results.length);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActive((i) => (i - 1 + results.length) % results.length);
    } else if (e.key === 'Home') {
      e.preventDefault();
      setActive(0);
    } else if (e.key === 'End') {
      e.preventDefault();
      setActive(results.length - 1);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      const item = results[active];
      if (item) selectItem(item);
    }
  };

  const hasQuery = query.trim().length >= 2;
  const showList = results.length > 0;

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
            role="combobox"
            aria-label={t('shortcuts.globalSearch')}
            aria-autocomplete="list"
            aria-expanded={showList}
            aria-controls={listId}
            aria-activedescendant={showList ? optionId(active) : undefined}
            autoComplete="off"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={onKeyDown}
            placeholder={t('app.searchPlaceholder')}
            className="pl-8"
          />
        </div>

        {loading && (
          <p role="status" className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('app.loading')}</p>
        )}

        {!loading && hasQuery && error !== null && (
          <Alert variant="danger" data-testid="wk-global-search-error">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span>{t('app.searchError')}</span>
              <Button size="sm" variant="outline" onClick={() => setAttempt((n) => n + 1)}>
                {t('app.retry')}
              </Button>
            </div>
          </Alert>
        )}

        {!loading && hasQuery && error === null && results.length === 0 && (
          <p role="status" className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
            {t('app.noMatchingData')}
          </p>
        )}

        {showList && (
        <ul
          id={listId}
          role="listbox"
          aria-label={t('shortcuts.globalSearch')}
          className="max-h-[min(55dvh,420px)] space-y-1 overflow-y-auto"
        >
          {results.map((item, i) => {
            const mod = moduleMap.get(item.module);
            const CustomRenderer = mod?.search?.renderResult;
            const isActive = i === active;
            return (
              <li
                key={`${item.module}:${item.id}`}
                id={optionId(i)}
                role="option"
                aria-selected={isActive}
                onMouseEnter={() => setActive(i)}
                className={isActive ? 'rounded-[var(--wk-r-2)] bg-[var(--wk-primary-soft)]' : undefined}
              >
                {CustomRenderer ? (
                  // EXTERNAL-6 P1-7: renderer của plugin ném lỗi chỉ làm hỏng dòng của nó (hiện dòng mặc định),
                  // không làm sập hộp tìm kiếm hay cả shell.
                  <PluginErrorBoundary
                    pluginId={item.module}
                    fallback={() => <DefaultResult item={item} onSelect={() => selectItem(item)} />}
                    onError={(err) => reportUncaught(api, err, { appVersion: meta?.version ?? 'dev' })}
                  >
                    <PluginScope pluginId={item.module}>
                      <CustomRenderer item={item} onSelect={() => selectItem(item)} />
                    </PluginScope>
                  </PluginErrorBoundary>
                ) : (
                  <DefaultResult item={item} onSelect={() => selectItem(item)} />
                )}
              </li>
            );
          })}
        </ul>
        )}
      </div>
    </Dialog>
  );
}
