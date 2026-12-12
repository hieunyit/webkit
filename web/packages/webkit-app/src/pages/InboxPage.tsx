import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { CheckCheck } from 'lucide-react';
import { useAuth } from '@hieunyit/webkit-core';
import { PagerBar } from '../lib/PagerBar';
import { useLocalPagination } from '../lib/urlState';
import { Badge, Button, DataRegion, RelativeTime } from '@hieunyit/webkit-ui';

export default function InboxPage() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const queryClient = useQueryClient();
  const [unreadOnly, setUnreadOnly] = useState(false);

  const [tok, setTok] = useState('');
  const query = useQuery({
    queryKey: ['me', 'notifications', unreadOnly, tok],
    queryFn: () =>
      api.GET('/me/notifications', {
        query: { ...(unreadOnly ? { is_read: false } : {}), ...(tok ? { page_token: tok } : {}) },
      }),
  });
  const pager = useLocalPagination(tok, setTok, query.data?.next_page_token);

  const markRead = useMutation({
    mutationFn: (payload: { ids?: string[]; all?: boolean }) =>
      api.POST('/me/notifications:markRead', { body: payload }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['me', 'notifications'] });
    },
  });

  const items = query.data?.items ?? [];

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
          {t('inbox.title')}
        </h1>
        <div className="flex items-center gap-2">
          <Button
            variant={unreadOnly ? 'primary' : 'outline'}
            size="sm"
            onClick={() => {
              setUnreadOnly((v) => !v);
              setTok('');
            }}
          >
            {unreadOnly ? t('inbox.unreadOnly') : t('inbox.all')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={markRead.isPending}
            onClick={() => markRead.mutate({ all: true })}
          >
            <CheckCheck className="h-4 w-4" />
            {t('inbox.markAllRead')}
          </Button>
        </div>
      </div>

      <DataRegion
        isLoading={query.isLoading}
        error={query.error}
        isEmpty={items.length === 0}
        filtered={unreadOnly}
        onRetry={() => void query.refetch()}
        onClearFilters={() => {
          setUnreadOnly(false);
          setTok('');
        }}
      >
        <div className="divide-y divide-[var(--wk-border)] rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] [box-shadow:var(--wk-shadow-1)]">
          {items.map((n) => (
            <div
              key={n.id}
              className="flex items-start justify-between gap-4 px-5 py-4"
            >
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  {!n.is_read && (
                    <Badge variant="primary" dot>
                      {t('inbox.unreadBadge')}
                    </Badge>
                  )}
                  <span className="font-medium text-[var(--wk-fg)]">{n.title}</span>
                  <Badge>{n.type}</Badge>
                </div>
                {n.body && (
                  <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{n.body}</p>
                )}
              </div>
              <div className="flex shrink-0 items-center gap-3">
                <RelativeTime value={n.created_at} className="text-[length:var(--wk-text-xs)]" />
                {!n.is_read && (
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => markRead.mutate({ ids: [n.id] })}
                  >
                    {t('inbox.markRead')}
                  </Button>
                )}
              </div>
            </div>
          ))}
        </div>
      </DataRegion>
      <PagerBar pager={pager} />
    </div>
  );
}
