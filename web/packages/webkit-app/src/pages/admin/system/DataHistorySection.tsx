import React, { useState } from 'react';
import { PagerBar } from '../../../lib/PagerBar';
import { useLocalPagination } from '../../../lib/urlState';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth, type ExportJob, type ImportSession } from '@hieunyit/webkit-core';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  DataRegion,
  RelativeTime,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  useToast,
} from '@hieunyit/webkit-ui';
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
  const items = query.data?.items ?? [];
  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('admin.system.importsTitle')}</CardTitle>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={items.length === 0} onRetry={() => void query.refetch()}>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('admin.colKind')}</TableHead>
                <TableHead>{t('admin.system.mode')}</TableHead>
                <TableHead>{t('admin.colStatus')}</TableHead>
                <TableHead>{t('admin.system.importSummary')}</TableHead>
                <TableHead>{t('admin.colCreated')}</TableHead>
                <TableHead>
                  <span className="sr-only">{t('app.actions')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((i) => (
                <TableRow key={i.id}>
                  <TableCell>{i.kind}</TableCell>
                  <TableCell>{i.mode}</TableCell>
                  <TableCell>
                    <Badge variant={tone(i.status)} dot>
                      {i.status}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    {i.summary ? t('admin.system.importSummaryValue', i.summary) : '-'}
                  </TableCell>
                  <TableCell>
                    <RelativeTime value={i.created_at} />
                  </TableCell>
                  <TableCell>
                    {(i.status === 'validating' || i.status === 'ready') && (
                      <Button size="sm" variant="danger" onClick={() => setTarget(i)}>
                        {t('admin.system.cancelImport')}
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DataRegion>
        <PagerBar pager={pager} />
      </CardContent>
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
    </Card>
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
  const items = query.data?.items ?? [];
  const download = (e: ExportJob) =>
    void downloadExport(api, e).catch(() => toast({ title: t('admin.system.downloadFailed'), tone: 'danger' }));
  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('admin.system.exportsTitle')}</CardTitle>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={items.length === 0} onRetry={() => void query.refetch()}>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('admin.colKind')}</TableHead>
                <TableHead>{t('admin.system.format')}</TableHead>
                <TableHead>{t('admin.colStatus')}</TableHead>
                <TableHead>{t('admin.system.rows')}</TableHead>
                <TableHead>{t('admin.colCreated')}</TableHead>
                <TableHead>{t('admin.system.expiresAt')}</TableHead>
                <TableHead>
                  <span className="sr-only">{t('app.actions')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((e) => (
                <TableRow key={e.id}>
                  <TableCell>{e.kind}</TableCell>
                  <TableCell>{e.format}</TableCell>
                  <TableCell>
                    <Badge variant={tone(e.status)} dot>
                      {e.status}
                    </Badge>
                  </TableCell>
                  <TableCell>{e.row_count ?? '-'}</TableCell>
                  <TableCell>
                    <RelativeTime value={e.created_at} />
                  </TableCell>
                  <TableCell>
                    <RelativeTime value={e.expires_at} />
                  </TableCell>
                  <TableCell>
                    {e.status === 'succeeded' && (
                      <Button size="sm" variant="outline" onClick={() => download(e)}>
                        {t('admin.system.download')}
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DataRegion>
        <PagerBar pager={pager} />
      </CardContent>
    </Card>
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
