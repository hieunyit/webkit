import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { createTypedClient, useAuth, usePermission } from '@hieunyit/webkit-core';
import { Badge, Button, ListPage as ListTemplate, RelativeTime, type ListFilter } from '@hieunyit/webkit-ui';
import { FIELDS, display, type Item } from '../fields';
import type { paths } from '../api/schema';
import { CreateDialog, EditDialog } from './ItemDialogs';

// Filters, sort, page and the open record live in the URL: a list can be shared and the back button works.
const URL_SPEC = {
  q: { default: '' },
  status: { default: '', oneOf: ['', 'active', 'archived'] },
  order: { default: '' },
  page_token: { default: '' },
  item: { default: '' },
} as const;

export default function ListPage() {
  const { t, i18n } = useTranslation('dxfix');
  const { api } = useAuth();
  const client = useMemo(() => createTypedClient<paths>(api), [api]);
  const canWrite = usePermission('dxfix:write').allowed;
  const [url, setUrl] = useUrlState(URL_SPEC);
  const [creating, setCreating] = useState(false);

  const query = useQuery({
    queryKey: ['dxfix', 'list', url.q, url.status, url.order, url.page_token],
    queryFn: () =>
      client.GET('/dxfix', {
        query: {
          q: url.q.length >= 2 ? url.q : undefined,
          status: (url.status || undefined) as 'active' | 'archived' | undefined,
          order_by: url.order || undefined,
          include_total: true,
          page_token: url.page_token || undefined,
        },
      }),
  });
  const paging = useUrlPagination(url.page_token, setUrl as never, query.data?.next_page_token);

  const columns = useMemo(
    () => [
      { id: 'name', accessorKey: 'name', header: t('fields.name'), cell: ({ row }: { row: { original: Item } }) => <span className="font-medium">{row.original.name}</span> },
      {
        id: 'status',
        accessorKey: 'status',
        header: t('fields.status'),
        cell: ({ row }: { row: { original: Item } }) => (
          <Badge variant={row.original.status === 'active' ? 'success' : 'default'} dot>
            {t(`status.${row.original.status}`)}
          </Badge>
        ),
      },
      ...FIELDS.map((f) => ({
        id: f.name,
        header: t(`fields.${f.name}`),
        enableSorting: false,
        meta: { hideOnMobile: true }, // shown in the edit dialog
        cell: ({ row }: { row: { original: Item } }) => display(f, (row.original.attributes as Record<string, unknown>)[f.name], t, i18n.language),
      })),
      {
        id: 'owner',
        header: t('fields.owner'),
        enableSorting: false,
        meta: { hideOnMobile: true },
        // owner_name: read by the backend through the Directory SDK (iam.directory); null when it cannot be read
        cell: ({ row }: { row: { original: Item } }) => row.original.owner_name ?? '—',
      },
      {
        id: 'updated_at',
        accessorKey: 'updated_at',
        header: t('fields.updated_at'),
        meta: { nowrap: true, hideOnMobile: true },
        cell: ({ row }: { row: { original: Item } }) => <RelativeTime value={row.original.updated_at} />,
      },
    ],
    [t, i18n.language],
  );

  const filters: ListFilter[] = [
    {
      key: 'status',
      label: t('fields.status'),
      value: url.status,
      options: [
        { value: 'active', label: t('status.active') },
        { value: 'archived', label: t('status.archived') },
      ],
      onChange: (v) => setUrl({ status: v, page_token: '' }),
    },
  ];
  const clear = () => setUrl({ q: '', status: '', page_token: '' });

  return (
    <>
      <ListTemplate
        title={t('title')}
        description={t('description')}
        searchValue={url.q}
        onSearchChange={(v) => setUrl({ q: v, page_token: '' }, { replace: true })}
        searchPlaceholder={t('searchPlaceholder')}
        filters={filters}
        onClearAllFilters={clear}
        primaryAction={
          <Button disabledReason={canWrite ? undefined : t('requiresWrite')} onClick={() => setCreating(true)}>
            {t('actions.create')}
          </Button>
        }
        tableProps={{
          tableId: 'dxfix.list',
          data: query.data?.items ?? [],
          columns,
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          getRowLabel: (it: Item) => it.name,
          onRowClick: (it: Item) => setUrl({ item: it.id }),
          totalSize: query.data?.total_size,
          orderBy: url.order,
          onOrderByChange: (v: string) => setUrl({ order: v, page_token: '' }),
          emptyTitle: t('states.empty'),
          emptyDescription: canWrite ? t('states.emptyHint') : undefined,
          onCreate: canWrite ? () => setCreating(true) : undefined,
          createLabel: t('actions.create'),
          onClearFilters: clear,
          hasPrevPage: paging.hasPrevPage,
          hasNextPage: paging.hasNextPage,
          onPrevPage: paging.onPrevPage,
          onNextPage: paging.onNextPage,
        }}
      />
      <CreateDialog open={creating} onClose={() => setCreating(false)} />
      <EditDialog itemId={url.item} canWrite={canWrite} onClose={() => setUrl({ item: '' })} />
    </>
  );
}
