import React, { useMemo, useState } from 'react';
import type { ColumnDef } from '@tanstack/react-table';
import { useLocalPagination } from '../../../lib/urlState';
import { enumLabel } from '../../../lib/enumLabel';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth, type ExportJob, type ImportSession } from '@hieunyit/webkit-core';
import { Badge, Button, ConfirmDialog, ListPage, RelativeTime, useToast } from '@hieunyit/webkit-ui';
import { downloadExport } from '../../../dataio/api';

const tone = (s: string) => (s === 'succeeded' || s === 'ready' ? 'success' : s === 'failed' ? 'danger' : 'default');

function ImportsHistory() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [target, setTarget] = useState<ImportSession | null>(null);
  const [tok, setTok] = useState('');
  const query = useQuery({
    queryKey: ['admin', 'imports', 'list', tok],
    queryFn: () => api.GET('/imports', { query: { page_token: tok || undefined } }),
  });
  const pager = useLocalPagination(tok, setTok, query.data?.next_page_token);
  const cancel = useMutation({
    mutationFn: async (imp: ImportSession) => {
      // Nạp ETag hiện tại (client tự gắn If-Match cho :cancel từ ETag của /imports/{id}).
      await api.GET('/imports/{import_id}', { path: { import_id: imp.id } });
      return api.POST('/imports/{import_id}:cancel', { path: { import_id: imp.id }, body: {} });
    },
    onSuccess: () => {
      setTarget(null);
      toast({ title: t('admin.system.importCancelled'), tone: 'success' });
      void qc.invalidateQueries({ queryKey: ['admin', 'imports'] });
    },
  });
  const columns = useMemo<ColumnDef<ImportSession, any>[]>(
    () => [
      { id: 'kind', accessorKey: 'kind', header: t('admin.colKind') },
      { id: 'mode', accessorKey: 'mode', header: t('admin.system.mode'), cell: ({ row }) => enumLabel(t, 'importMode', row.original.mode) },
      {
        id: 'status',
        accessorKey: 'status',
        header: t('admin.colStatus'),
        cell: ({ row }) => (
          <Badge variant={tone(row.original.status)} dot>
            {enumLabel(t, 'importStatus', row.original.status)}
          </Badge>
        ),
      },
      {
        id: 'summary',
        header: t('admin.system.importSummary'),
        enableSorting: false,
        cell: ({ row }) => (row.original.summary ? t('admin.system.importSummaryValue', row.original.summary) : '-'),
      },
      { id: 'created_at', accessorKey: 'created_at', header: t('admin.colCreated'), cell: ({ row }) => <RelativeTime value={row.original.created_at} /> },
      {
        id: 'actions',
        header: t('app.actions'),
        enableSorting: false,
        cell: ({ row }) =>
          row.original.status === 'validating' || row.original.status === 'ready' ? (
            <Button size="sm" variant="danger" onClick={() => setTarget(row.original)}>
              {t('admin.system.cancelImport')}
            </Button>
          ) : null,
      },
    ],
    [t],
  );
  return (
    <>
      <ListPage
        headingLevel={2}
        title={t('admin.system.importsTitle')}
        tableProps={{
          tableId: 'admin.imports',
          data: query.data?.items ?? [],
          columns,
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          ...pager,
        }}
      />
      <ConfirmDialog
        open={target !== null}
        onClose={() => setTarget(null)}
        onConfirm={async () => {
          if (target) await cancel.mutateAsync(target);
        }}
        title={t('admin.system.cancelImportTitle')}
        description={t('admin.system.cancelImportDesc')}
        loading={cancel.isPending}
      />
    </>
  );
}

function ExportsHistory() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const { toast } = useToast();
  const [tok, setTok] = useState('');
  const query = useQuery({
    queryKey: ['admin', 'exports', 'list', tok],
    queryFn: () => api.GET('/exports', { query: { page_token: tok || undefined } }),
  });
  const pager = useLocalPagination(tok, setTok, query.data?.next_page_token);
  const columns = useMemo<ColumnDef<ExportJob, any>[]>(
    () => [
      { id: 'kind', accessorKey: 'kind', header: t('admin.colKind') },
      { id: 'format', accessorKey: 'format', header: t('admin.system.format') },
      {
        id: 'status',
        accessorKey: 'status',
        header: t('admin.colStatus'),
        cell: ({ row }) => (
          <Badge variant={tone(row.original.status)} dot>
            {enumLabel(t, 'jobStatus', row.original.status)}
          </Badge>
        ),
      },
      { id: 'row_count', accessorKey: 'row_count', header: t('admin.system.rows'), cell: ({ row }) => row.original.row_count ?? '-' },
      { id: 'created_at', accessorKey: 'created_at', header: t('admin.colCreated'), cell: ({ row }) => <RelativeTime value={row.original.created_at} /> },
      { id: 'expires_at', accessorKey: 'expires_at', header: t('admin.system.expiresAt'), cell: ({ row }) => <RelativeTime value={row.original.expires_at} /> },
      {
        id: 'actions',
        header: t('app.actions'),
        enableSorting: false,
        cell: ({ row }) =>
          row.original.status === 'succeeded' ? (
            <Button
              size="sm"
              variant="outline"
              onClick={() =>
                void downloadExport(api, row.original).catch(() => toast({ title: t('admin.system.downloadFailed'), tone: 'danger' }))
              }
            >
              {t('admin.system.download')}
            </Button>
          ) : null,
      },
    ],
    [t, api, toast],
  );
  return (
    <ListPage
      headingLevel={2}
      title={t('admin.system.exportsTitle')}
      tableProps={{
        tableId: 'admin.exports',
        data: query.data?.items ?? [],
        columns,
        isLoading: query.isLoading,
        error: query.error,
        onRetry: () => void query.refetch(),
        ...pager,
      }}
    />
  );
}

/** Lịch sử nhập/xuất: GET /imports (+ :cancel), GET /exports (+ tải /exports/{id}/file). */
export function DataHistorySection() {
  return (
    <div className="space-y-6">
      <ImportsHistory />
      <ExportsHistory />
    </div>
  );
}
