import React, { useMemo, useState } from 'react';
import type { ColumnDef } from '@tanstack/react-table';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { CheckCheck } from 'lucide-react';
import { useAuth } from '@hieunyit/webkit-core';
import { useLocalPagination } from '../lib/urlState';
import { enumLabel } from '../lib/enumLabel';
import { Badge, Button, ListPage, RelativeTime } from '@hieunyit/webkit-ui';

export default function InboxPage() {
  const { t, i18n } = useTranslation('core');
  const { api } = useAuth();
  const queryClient = useQueryClient();
  const [unreadOnly, setUnreadOnly] = useState(false);

  const [tok, setTok] = useState('');
  const query = useQuery({
    queryKey: ['me', 'notifications', i18n.language, unreadOnly, tok],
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

  const markReadMutate = markRead.mutate;
  const items = useMemo(() => query.data?.items ?? [], [query.data]);
  type Note = (typeof items)[number];
  const columns = useMemo<ColumnDef<Note, any>[]>(
    () => [
      {
        id: 'title',
        header: t('inbox.colNotification'),
        enableSorting: false,
        cell: ({ row }) => {
          const n = row.original;
          return (
            <div className="space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                {!n.is_read && (
                  <Badge variant="primary" dot>
                    {t('inbox.unreadBadge')}
                  </Badge>
                )}
                <span className="font-medium text-[var(--wk-fg)]">{n.title}</span>
              </div>
              {n.body && <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{n.body}</p>}
            </div>
          );
        },
      },
      {
        id: 'type',
        header: t('inbox.colType'),
        enableSorting: false,
        cell: ({ row }) => <Badge>{enumLabel(t, 'notificationType', row.original.type)}</Badge>,
      },
      {
        id: 'created_at',
        header: t('admin.colTime'),
        enableSorting: false,
        cell: ({ row }) => <RelativeTime value={row.original.created_at} className="text-[length:var(--wk-text-xs)]" />,
      },
      {
        id: 'actions',
        header: t('app.actions'),
        enableSorting: false,
        cell: ({ row }) =>
          row.original.is_read ? null : (
            <Button size="sm" variant="ghost" onClick={() => markReadMutate({ ids: [row.original.id] })}>
              {t('inbox.markRead')}
            </Button>
          ),
      },
    ],
    [t, markReadMutate],
  );

  return (
    <ListPage
      title={t('inbox.title')}
      filters={[
        {
          key: 'read',
          label: t('inbox.filterRead'),
          value: unreadOnly ? 'unread' : '',
          options: [{ value: 'unread', label: t('inbox.unreadOnly') }],
          onChange: (v) => {
            setUnreadOnly(v === 'unread');
            setTok('');
          },
        },
      ]}
      primaryAction={
        <Button variant="outline" disabled={markRead.isPending} onClick={() => markRead.mutate({ all: true })}>
          <CheckCheck className="h-4 w-4" aria-hidden="true" />
          {t('inbox.markAllRead')}
        </Button>
      }
      tableProps={{
        tableId: 'me.inbox',
        data: items,
        columns,
        isLoading: query.isLoading,
        error: query.error,
        onRetry: () => void query.refetch(),
        ...pager,
      }}
    />
  );
}
