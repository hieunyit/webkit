import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { usePermission } from '@hieunyit/webkit-core';
import { Badge, Button, Card, CardContent, CardDescription, CardHeader, CardTitle, ConfirmDialog, EmptyState, ErrorState, LoadingState } from '@hieunyit/webkit-ui';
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
    queryFn: async () => (await api.GET('/reports', { query: { page_size: 200 } })).items,
  });
  const current = list.data?.find((r) => r.id === selected) ?? list.data?.[0] ?? null;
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
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h1 className="text-xl font-semibold">{t('title')}</h1>
          <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('subtitle')}</p>
        </div>
        {canWrite && editing === null && <Button onClick={() => setEditing('new')}>{t('new')}</Button>}
      </div>

      {editing !== null ? (
        <ReportBuilder
          report={editing === 'new' ? undefined : editing}
          onDone={(id) => {
            setEditing(null);
            if (id) setSelected(id);
          }}
        />
      ) : list.isLoading ? (
        <LoadingState />
      ) : list.error ? (
        <ErrorState error={list.error} onRetry={() => list.refetch()} />
      ) : !list.data?.length ? (
        <EmptyState title={t('empty')} />
      ) : (
        <div className="grid gap-4 lg:grid-cols-[16rem_1fr]">
          <nav aria-label={t('listLabel')} className="space-y-1">
            {list.data.map((r) => (
              <button
                key={r.id}
                type="button"
                aria-current={current?.id === r.id ? 'true' : undefined}
                onClick={() => setSelected(r.id)}
                className="flex w-full items-center justify-between gap-2 rounded-[var(--wk-r-2)] px-3 py-2 text-left text-[length:var(--wk-text-sm)] hover:bg-[var(--wk-subtle)] aria-[current=true]:bg-[var(--wk-primary-soft)]"
              >
                <span className="truncate">{r.name}</span>
                {r.is_builtin ? <Badge>{t('builtin')}</Badge> : r.is_shared ? <Badge>{t('shared')}</Badge> : null}
              </button>
            ))}
          </nav>
          {current && (
            <Card>
              <CardHeader className="flex flex-row flex-wrap items-start justify-between gap-2">
                <div>
                  <CardTitle>{current.name}</CardTitle>
                  {current.description && <CardDescription>{current.description}</CardDescription>}
                </div>
                {current.is_mine && canWrite && (
                  <div className="flex gap-2">
                    <Button variant="secondary" size="sm" onClick={() => setEditing(current)}>
                      {t('edit')}
                    </Button>
                    <Button variant="danger" size="sm" onClick={() => setDeleting(current)}>
                      {t('delete')}
                    </Button>
                  </div>
                )}
              </CardHeader>
              <CardContent>
                {run.isLoading ? (
                  <LoadingState rows={3} />
                ) : run.error ? (
                  <ErrorState error={run.error} onRetry={() => run.refetch()} />
                ) : (
                  <div className="grid gap-6 md:grid-cols-2" data-testid="report-sources">
                    {run.data?.sources.map((s, i) => {
                      const title = s.title?.[lang] || s.dataset_id;
                      return (
                        <section key={`${current.id}-${i}`} className="space-y-2" aria-label={title}>
                          <h2 className="text-[length:var(--wk-text-sm)] font-semibold">{title}</h2>
                          <ReportChart source={s} chart={run.data.chart} title={title} />
                        </section>
                      );
                    })}
                  </div>
                )}
              </CardContent>
            </Card>
          )}
        </div>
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
    </div>
  );
}
