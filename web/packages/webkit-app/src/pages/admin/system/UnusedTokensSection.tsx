import React, { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import type { ColumnDef } from '@tanstack/react-table';
import { useAuth, type components } from '@hieunyit/webkit-core';
import { Alert, Badge, ListPage, RelativeTime } from '@hieunyit/webkit-ui';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '../../../lib/urlState';

type UnusedApiToken = components['schemas']['UnusedApiToken'];

const URL_SPEC = { page_token: PAGE_TOKEN_FIELD, page_size: PAGE_SIZE_FIELD } as const;

/** IAM-11: GET /unused-api-tokens (user:manage) — token cá nhân và service account lâu không dùng, cần xử lý. */
export function UnusedTokensSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const [pg, setPg] = useUrlState(URL_SPEC);
  const query = useQuery({
    queryKey: ['admin', 'unused-api-tokens', pg.page_token, pg.page_size],
    queryFn: () => api.GET('/unused-api-tokens', { query: { page_token: pg.page_token || undefined, page_size: Number(pg.page_size) } }),
  });
  const pager = useUrlPagination(pg.page_token, setPg, query.data?.next_page_token);
  const days = query.data?.threshold_days;

  const cols = useMemo<ColumnDef<UnusedApiToken, any>[]>(
    () => [
      {
        id: 'name',
        header: t('admin.unusedTokens.name'),
        cell: ({ row }) => (
          <span>
            {row.original.name} <code className="text-[var(--wk-muted-fg)]">{row.original.prefix}</code>
          </span>
        ),
      },
      {
        id: 'owner',
        header: t('admin.unusedTokens.owner'),
        cell: ({ row }) => (
          <span className="flex items-center gap-2">
            {row.original.owner_name}
            <Badge>{row.original.owner_type === 'user' ? t('admin.unusedTokens.ownerUser') : t('admin.unusedTokens.ownerSa')}</Badge>
          </span>
        ),
      },
      {
        id: 'last_used_at',
        header: t('admin.unusedTokens.lastUsed'),
        cell: ({ row }) => (row.original.last_used_at ? <RelativeTime value={row.original.last_used_at} /> : t('admin.unusedTokens.never')),
      },
      { id: 'idle_days', accessorKey: 'idle_days', header: t('admin.unusedTokens.idleDays') },
      { id: 'expires_at', header: t('admin.unusedTokens.expires'), cell: ({ row }) => <RelativeTime value={row.original.expires_at} /> },
    ],
    [t],
  );

  return (
    <div className="space-y-4">
      {days === 0 && <Alert variant="warning">{t('admin.unusedTokens.disabled')}</Alert>}
      <ListPage
        headingLevel={2}
        title={t('admin.unusedTokens.title', { days: days ?? '…' })}
        description={days === 0 ? undefined : t('admin.unusedTokens.desc', { days: days ?? '…' })}
        tableProps={{
          tableId: 'admin.unusedTokens',
          data: query.data?.items ?? [],
          columns: cols,
          requiredPermission: 'user:manage',
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          ...pagerProps(pager),
          ...pageSizeProps(pg.page_size, setPg),
        }}
      />
    </div>
  );
}
