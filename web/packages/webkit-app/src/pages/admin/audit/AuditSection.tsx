import React, { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import type { ColumnDef } from '@tanstack/react-table';
import { useAuth, type AuditEvent } from '@hieunyit/webkit-core';
import { Badge, CopyableValue, ListPage, RelativeTime } from '@hieunyit/webkit-ui';
import { ExportDialog } from '../../../dataio/ExportDialog';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '../../../lib/urlState';
import { useLocalized } from '../rbac/permissions';

function useAuditActions() {
  const { api } = useAuth();
  return useQuery({
    queryKey: ['admin', 'audit-actions'],
    staleTime: 5 * 60_000,
    queryFn: async () => {
      const all: Array<{ code: string; label: { vi: string; en: string }; module: string }> = [];
      let token: string | undefined;
      for (let i = 0; i < 20; i++) {
        const res = await api.GET('/audit-actions', { query: { page_size: 200, page_token: token } });
        all.push(...res.items);
        token = res.next_page_token || undefined;
        if (!token) break;
      }
      return all;
    },
  });
}

export function ResultBadge({ result }: { result: string }) {
  const { t } = useTranslation('core');
  return (
    <Badge variant={result === 'success' ? 'success' : 'danger'} dot>
      {result === 'success' ? t('admin.resultSuccess') : result === 'denied' ? t('admin.resultDenied') : t('admin.resultFailure')}
    </Badge>
  );
}

/** Danh sách audit: filter (action, result) nằm trên URL; mỗi dòng/hành động dẫn tới chi tiết `?event=<id>`. */
export function AuditSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const loc = useLocalized();
  const [url, setUrl] = useUrlState({
    action: { default: '' },
    result: { default: '', oneOf: ['', 'success', 'failed', 'denied'] },
    event: { default: '' },
    page_token: PAGE_TOKEN_FIELD,
    page_size: PAGE_SIZE_FIELD,
  });
  const [exportOpen, setExportOpen] = useState(false);
  const actions = useAuditActions();

  const query = useQuery({
    queryKey: ['admin', 'audit-events', url.action, url.result, url.page_token, url.page_size],
    queryFn: () =>
      api.GET('/audit-events', {
        query: {
          action: url.action || undefined,
          result: (url.result || undefined) as AuditEvent['result'] | undefined,
          order_by: '-occurred_at',
          page_token: url.page_token || undefined,
          page_size: Number(url.page_size),
        },
      }),
  });
  const pager = useUrlPagination(url.page_token, setUrl, query.data?.next_page_token);

  const grouped = useMemo(() => {
    const m = new Map<string, NonNullable<typeof actions.data>>();
    for (const a of actions.data ?? []) m.set(a.module, [...(m.get(a.module) ?? []), a]);
    return [...m.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  }, [actions.data]);
  const known = (actions.data ?? []).some((a) => a.code === url.action);

  const columns = useMemo<ColumnDef<AuditEvent, any>[]>(
    () => [
      { id: 'occurred_at', accessorKey: 'occurred_at', header: t('admin.colTime'), cell: ({ getValue }) => <RelativeTime value={getValue()} /> },
      { id: 'actor_name', accessorFn: (e) => e.actor.name, header: t('admin.colActor'), cell: ({ row }) => row.original.actor.name || row.original.actor.id || t('admin.audit.system') },
      {
        id: 'action',
        accessorKey: 'action',
        header: t('admin.colAction'),
        cell: ({ row }) => (
          <Link
            to={'.' as never}
            search={((prev: Record<string, unknown>) => ({ ...prev, event: row.original.id })) as never}
            aria-label={`${t('admin.audit.viewDetail')}: ${row.original.action}`}
            className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-primary)] hover:underline"
            onClick={(e) => e.stopPropagation()}
          >
            {row.original.action}
          </Link>
        ),
      },
      { id: 'result', accessorKey: 'result', header: t('admin.colResult'), cell: ({ getValue }) => <ResultBadge result={String(getValue())} /> },
      {
        id: 'request_id',
        accessorKey: 'request_id',
        header: t('app.requestId'),
        cell: ({ getValue }) => (getValue() ? <CopyableValue value={String(getValue())} /> : '—'),
      },
    ],
    [t],
  );

  return (
    <>
    <ListPage
      filters={[
        {
          key: 'action',
          label: t('admin.audit.actionFilter'),
          value: url.action,
          valueLabel: url.action && !known ? url.action : undefined,
          options: grouped.flatMap(([module, items]) =>
            items.map((a) => ({ value: a.code, label: `${loc(a.label) || a.code} (${a.code})`, group: module })),
          ),
          onChange: (v) => setUrl({ action: v }),
        },
        {
          key: 'result',
          label: t('admin.colResult'),
          value: url.result,
          options: [
            { value: 'success', label: t('admin.resultSuccess') },
            { value: 'failed', label: t('admin.resultFailure') },
            { value: 'denied', label: t('admin.resultDenied') },
          ],
          onChange: (v) => setUrl({ result: v }),
        },
      ]}
      tableProps={{
        tableId: 'admin.audit',
        data: query.data?.items ?? [],
        columns,
        isLoading: query.isLoading,
        error: query.error,
        onRetry: () => void query.refetch(),
        onRowClick: (e) => setUrl({ event: e.id }),
        ...pagerProps(pager),
        ...pageSizeProps(url.page_size, setUrl),
        onExportCsv: () => setExportOpen(true),
      }}
    />
      <ExportDialog
        open={exportOpen}
        onClose={() => setExportOpen(false)}
        kind="core.audit_events"
        filter={{ action: url.action || undefined, result: url.result || undefined }}
        title={t('admin.audit.exportTitle')}
      />
    </>
  );
}
