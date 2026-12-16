import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { collectPages, usePermission } from '@hieunyit/webkit-core';
import { Badge, Button, Card, CardContent, CardDescription, CardHeader, CardTitle, ConfirmDialog, DataRegion, ErrorState, LoadingState, PageContainer, PageHeader } from '@hieunyit/webkit-ui';
import { useReportsApi, type Report } from '../api/client';
import { ReportBuilder, errorText } from './ReportBuilder';
import { ReportChart } from './ReportChart';

// Reports page (R2): the saved reports the viewer can see (own, shared, built-in) and the selected one rendered from
// GET /reports/{id}/results. Every number is computed for the viewer: a source they may not see shows why instead.
export default function ReportsPage() {
  const { t, i18n } = useTranslation('reports');
  const api = useReportsApi();
  const qc = useQueryClient();
  const canWrite = usePermission('reports:write').allowed;
  const lang = i18n.language === 'en' ? 'en' : 'vi';
  const [selected, setSelected] = useState<string | null>(null);
  const [editing, setEditing] = useState<Report | 'new' | null>(null);
  const [deleting, setDeleting] = useState<Report | null>(null);
  const [deleteError, setDeleteError] = useState<string | null>(null);

  const list = useQuery({
    queryKey: ['reports', 'list'],
    queryFn: () => collectPages(
      (page_token) => api.GET('/reports', { query: { page_size: 200, page_token } }),
      Infinity,
    ),
  });
  const datasetCatalog = useQuery({
    queryKey: ['reports', 'datasets'],
    queryFn: () => collectPages(
      (page_token) => api.GET('/reports/datasets', { query: { page_size: 200, page_token } }),
      Infinity,
    ),
  });
  const reports = list.data?.rows ?? [];
  const datasetByID = new Map((datasetCatalog.data?.rows ?? []).map((d) => [d.id, d] as const));
  const current = reports.find((r) => r.id === selected) ?? reports[0] ?? null;
  const run = useQuery({
    queryKey: ['reports', 'run', current?.id, current?.version],
    enabled: Boolean(current) && editing === null,
    queryFn: () => api.GET('/reports/{report_id}/results', { path: { report_id: current!.id } }),
  });

  const confirmDelete = async () => {
    if (!deleting) return;
    setDeleteError(null);
    try {
      await api.DELETE('/reports/{report_id}', { path: { report_id: deleting.id }, ifMatch: `"v${deleting.version}"` });
      setDeleting(null);
      setSelected(null);
      await qc.invalidateQueries({ queryKey: ['reports'] });
    } catch (err) {
      setDeleteError(errorText(err, t));
    }
  };

  return (
    <PageContainer className="space-y-6">
      <PageHeader
        title={t('title')}
        description={t('subtitle')}
        actions={canWrite && editing === null ? <Button onClick={() => setEditing('new')}>{t('new')}</Button> : undefined}
      />

      {editing !== null ? (
        <ReportBuilder
          report={editing === 'new' ? undefined : editing}
          onDone={(id) => {
            setEditing(null);
            if (id) setSelected(id);
          }}
        />
      ) : (
        <DataRegion isLoading={list.isLoading} error={list.error} isEmpty={!reports.length} emptyTitle={t('empty')} onRetry={() => void list.refetch()}>
        <div className="grid min-w-0 gap-5 xl:grid-cols-[17rem_minmax(0,1fr)]">
          <Card className="h-fit overflow-hidden">
            <CardHeader bordered className="flex flex-row items-center justify-between gap-2">
              <CardTitle>{t('listLabel')}</CardTitle>
              <Badge>{reports.length}</Badge>
            </CardHeader>
            <CardContent className="p-2">
              <nav aria-label={t('listLabel')} className="flex gap-2 overflow-x-auto pb-1 xl:flex-col xl:overflow-visible xl:pb-0">
                {reports.map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    aria-current={current?.id === r.id ? 'true' : undefined}
                    onClick={() => setSelected(r.id)}
                    className="min-w-56 rounded-[var(--wk-r-2)] border border-transparent px-3 py-3 text-left transition-colors hover:bg-[var(--wk-subtle)] aria-[current=true]:border-[var(--wk-primary)]/30 aria-[current=true]:bg-[var(--wk-primary-soft)] xl:min-w-0"
                  >
                    <span className="block truncate text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]">{r.name}</span>
                    <span className="mt-2 flex items-center gap-2">
                      {r.is_builtin ? <Badge>{t('builtin')}</Badge> : r.is_shared ? <Badge>{t('shared')}</Badge> : <Badge>{t('private')}</Badge>}
                    </span>
                  </button>
                ))}
              </nav>
            </CardContent>
          </Card>
          {current && (
            <Card className="min-w-0 overflow-hidden">
              <CardHeader bordered className="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
                <div className="min-w-0 space-y-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <CardTitle className="text-xl">{current.name}</CardTitle>
                    {current.is_builtin ? <Badge>{t('builtin')}</Badge> : current.is_shared ? <Badge>{t('shared')}</Badge> : null}
                  </div>
                  {current.description && <CardDescription>{current.description}</CardDescription>}
                  <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('liveResults')}</p>
                </div>
                <div className="flex shrink-0 flex-wrap gap-2">
                  <Button variant="secondary" size="sm" onClick={() => void run.refetch()} disabled={run.isFetching}>
                    {run.isFetching ? t('refreshing') : t('refresh')}
                  </Button>
                  {current.is_mine && canWrite && (
                    <>
                      <Button variant="secondary" size="sm" onClick={() => setEditing(current)}>{t('edit')}</Button>
                      <Button variant="danger" size="sm" onClick={() => setDeleting(current)}>{t('delete')}</Button>
                    </>
                  )}
                </div>
              </CardHeader>
              <CardContent className="space-y-4 p-4 sm:p-5">
                {run.isLoading ? (
                  <LoadingState rows={3} />
                ) : run.error ? (
                  <ErrorState error={run.error} onRetry={() => run.refetch()} />
                ) : (
                  <div className="grid min-w-0 gap-4 2xl:grid-cols-2" data-testid="report-sources">
                    {run.data?.sources.map((s, i) => {
                      const title = s.title?.[lang] || s.dataset_id;
                      const dataset = datasetByID.get(s.dataset_id);
                      const columnLabels = Object.fromEntries(
                        [...(dataset?.dimensions ?? []), ...(dataset?.metrics ?? [])].map((field) => [field.name, field.label?.[lang] || field.name]),
                      );
                      const dimensions = s.columns?.filter((column) => column.role === 'dimension').length ?? 0;
                      const metrics = s.columns?.filter((column) => column.role === 'metric').length ?? 0;
                      return (
                        <Card key={`${current.id}-${i}`} className="min-w-0 border-[var(--wk-border)] shadow-none" aria-label={title}>
                          <CardHeader bordered className="space-y-1 px-4 py-3">
                            <CardTitle className="text-[length:var(--wk-text-sm)]">{title}</CardTitle>
                            {s.rows && (
                              <CardDescription>
                                {t('sourceSummary', { rows: s.rows.length, dimensions, metrics })}
                              </CardDescription>
                            )}
                          </CardHeader>
                          <CardContent className="min-w-0 space-y-3 p-4">
                            <ReportChart source={s} chart={run.data.chart} title={title} columnLabels={columnLabels} />
                          </CardContent>
                        </Card>
                      );
                    })}
                  </div>
                )}
              </CardContent>
            </Card>
          )}
        </div>
        </DataRegion>
      )}
      <ConfirmDialog
        open={deleting !== null}
        onClose={() => {
          setDeleting(null);
          setDeleteError(null);
        }}
        onConfirm={confirmDelete}
        title={t('deleteTitle')}
        description={t('deleteBody', { name: deleting?.name ?? '' })}
        confirmLabel={t('delete')}
        danger
        error={deleteError}
      />
    </PageContainer>
  );
}
