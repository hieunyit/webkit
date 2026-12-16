import { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Check, Copy, LayoutGrid, RefreshCw, Save, Undo2 } from 'lucide-react';
import { collectPages, usePermission } from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  DataRegion,
  ErrorState,
  LoadingState,
  PageContainer,
  PageHeader,
  Select,
  UnsavedChangesGuard,
  cn,
} from '@hieunyit/webkit-ui';
import { useReportsApi, type Report, type ReportSource } from '../api/client';
import { DashboardGrid } from './DashboardGrid';
import { ReportBuilder, errorText } from './ReportBuilder';

// Reports & Dashboards studio (R2): lists saved/built-in dashboards and renders an interactive 12-column grid
// where owners can select widgets, drag to reorder, resize grid tiles and table column widths, and persist layout.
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

  const [rangeDays, setRangeDays] = useState<number>(0);
  const [editLayout, setEditLayout] = useState(false);
  const [selectedWidget, setSelectedWidget] = useState<number | null>(null);
  const [draftSources, setDraftSources] = useState<ReportSource[] | null>(null);
  const [layoutError, setLayoutError] = useState<string | null>(null);
  const [layoutSaved, setLayoutSaved] = useState(false);
  const [savingLayout, setSavingLayout] = useState(false);
  const [duplicating, setDuplicating] = useState(false);

  const list = useQuery({
    queryKey: ['reports', 'list'],
    queryFn: () =>
      collectPages(
        (page_token) => api.GET('/reports', { query: { page_size: 200, page_token } }),
        Infinity,
      ),
  });

  const datasetCatalog = useQuery({
    queryKey: ['reports', 'datasets'],
    queryFn: () =>
      collectPages(
        (page_token) => api.GET('/reports/datasets', { query: { page_size: 200, page_token } }),
        Infinity,
      ),
  });

  const reports = list.data?.rows ?? [];
  const datasetByID = useMemo(
    () => new Map((datasetCatalog.data?.rows ?? []).map((d) => [d.id, d] as const)),
    [datasetCatalog.data?.rows],
  );
  const current = reports.find((r) => r.id === selected) ?? reports[0] ?? null;

  const run = useQuery({
    queryKey: ['reports', 'run', current?.id, current?.version, rangeDays],
    enabled: Boolean(current) && editing === null,
    queryFn: () =>
      api.GET('/reports/{report_id}/results', {
        path: { report_id: current!.id },
        query: rangeDays > 0 ? { range_days: rangeDays } : undefined,
      }),
  });

  const activeSources = draftSources ?? current?.definition.sources ?? [];
  const layoutDirty =
    draftSources !== null &&
    JSON.stringify(draftSources) !== JSON.stringify(current?.definition.sources ?? []);

  const switchDashboard = (id: string) => {
    setSelected(id);
    setEditLayout(false);
    setSelectedWidget(null);
    setDraftSources(null);
    setLayoutError(null);
    setLayoutSaved(false);
  };

  const toggleEditLayout = () => {
    if (!current || !current.is_mine || !canWrite) return;
    if (editLayout) {
      setEditLayout(false);
      setSelectedWidget(null);
      setDraftSources(null);
    } else {
      setDraftSources(current.definition.sources.map((s) => ({ ...s })));
      setSelectedWidget(0);
      setEditLayout(true);
      setLayoutSaved(false);
      setLayoutError(null);
    }
  };

  const saveLayout = async () => {
    if (!current || !draftSources) return;
    setSavingLayout(true);
    setLayoutError(null);
    setLayoutSaved(false);
    try {
      await api.PATCH('/reports/{report_id}', {
        path: { report_id: current.id },
        ifMatch: `"v${current.version}"`,
        body: {
          definition: {
            ...current.definition,
            sources: draftSources,
          },
        },
      });
      await qc.invalidateQueries({ queryKey: ['reports'] });
      setDraftSources(null);
      setEditLayout(false);
      setSelectedWidget(null);
      setLayoutSaved(true);
    } catch (err) {
      setLayoutError(errorText(err, t));
    } finally {
      setSavingLayout(false);
    }
  };

  const duplicateDashboard = async () => {
    if (!current || !canWrite) return;
    setDuplicating(true);
    setLayoutError(null);
    try {
      const cloned = await api.POST('/reports', {
        body: {
          name: `${current.name}${t('dashboard.copySuffix')}`.slice(0, 120),
          description: current.description,
          is_shared: false,
          definition: current.definition,
        },
      });
      await qc.invalidateQueries({ queryKey: ['reports'] });
      setSelected(cloned.id);
      setDraftSources(cloned.definition.sources.map((s) => ({ ...s })));
      setSelectedWidget(0);
      setEditLayout(true);
    } catch (err) {
      setLayoutError(errorText(err, t));
    } finally {
      setDuplicating(false);
    }
  };

  const confirmDelete = async () => {
    if (!deleting) return;
    setDeleteError(null);
    try {
      await api.DELETE('/reports/{report_id}', {
        path: { report_id: deleting.id },
        ifMatch: `"v${deleting.version}"`,
      });
      setDeleting(null);
      setSelected(null);
      setEditLayout(false);
      setDraftSources(null);
      await qc.invalidateQueries({ queryKey: ['reports'] });
    } catch (err) {
      setDeleteError(errorText(err, t));
    }
  };

  return (
    <PageContainer className="space-y-5">
      <UnsavedChangesGuard when={layoutDirty && !savingLayout} />
      <PageHeader
        title={t('title')}
        description={t('subtitle')}
        actions={
          canWrite && editing === null ? (
            <Button onClick={() => setEditing('new')}>{t('new')}</Button>
          ) : undefined
        }
      />

      {editing !== null ? (
        <ReportBuilder
          report={editing === 'new' ? undefined : editing}
          onDone={(id) => {
            setEditing(null);
            setEditLayout(false);
            setDraftSources(null);
            setSelectedWidget(null);
            if (id) setSelected(id);
          }}
        />
      ) : (
        <DataRegion
          isLoading={list.isLoading}
          error={list.error}
          isEmpty={!reports.length}
          emptyTitle={t('empty')}
          onRetry={() => void list.refetch()}
        >
          <div className="space-y-5">
            <Card className="overflow-hidden">
              <CardContent className="p-2">
                <nav
                  aria-label={t('listLabel')}
                  className="flex items-center gap-2 overflow-x-auto [scrollbar-width:thin]"
                >
                  {reports.map((r) => {
                    const active = current?.id === r.id;
                    return (
                      <button
                        key={r.id}
                        type="button"
                        disabled={layoutDirty && !active}
                        aria-current={active ? 'true' : undefined}
                        onClick={() => switchDashboard(r.id)}
                        className={cn(
                          'flex shrink-0 items-center gap-2 rounded-[var(--wk-r-2)] border px-3 py-2 text-left transition-colors disabled:pointer-events-none disabled:opacity-45',
                          active
                            ? 'border-[var(--wk-primary)]/40 bg-[var(--wk-primary-soft)] text-[var(--wk-primary)]'
                            : 'border-transparent text-[var(--wk-fg)] hover:bg-[var(--wk-subtle)]',
                        )}
                      >
                        <span className="max-w-xs truncate text-[length:var(--wk-text-sm)] font-semibold">
                          {r.name}
                        </span>
                        <Badge variant={r.is_builtin ? 'primary' : 'default'}>
                          {r.is_builtin ? t('builtin') : r.is_shared ? t('shared') : t('private')}
                        </Badge>
                      </button>
                    );
                  })}
                </nav>
              </CardContent>
            </Card>

            {current && (
              <Card className="min-w-0 overflow-hidden">
                <CardHeader
                  bordered
                  className="flex flex-col gap-4 xl:flex-row xl:items-start xl:justify-between"
                >
                  <div className="min-w-0 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <CardTitle className="text-xl">{current.name}</CardTitle>
                      {current.is_builtin ? (
                        <Badge variant="primary">{t('builtin')}</Badge>
                      ) : current.is_shared ? (
                        <Badge>{t('shared')}</Badge>
                      ) : (
                        <Badge>{t('private')}</Badge>
                      )}
                    </div>
                    {current.description && <CardDescription>{current.description}</CardDescription>}
                    <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                      {editLayout ? t('dashboard.readonlyHint') : t('liveResults')}
                    </p>
                  </div>

                  <div className="flex shrink-0 flex-wrap items-center gap-2">
                    <Select
                      aria-label={t('builder.rangeDays')}
                      value={String(rangeDays)}
                      onChange={(e) => setRangeDays(Number(e.target.value) || 0)}
                      className="h-8 w-36 text-[length:var(--wk-text-xs)]"
                    >
                      <option value="0">{t('dashboard.rangeDefault')}</option>
                      {[7, 30, 90, 365].map((days) => (
                        <option key={days} value={String(days)}>
                          {t('dashboard.rangeDaysOption', { days })}
                        </option>
                      ))}
                    </Select>

                    <Button
                      variant="secondary"
                      size="sm"
                      onClick={() => void run.refetch()}
                      disabled={run.isFetching}
                    >
                      <RefreshCw className={cn('h-3.5 w-3.5', run.isFetching && 'animate-spin')} aria-hidden="true" />
                      {run.isFetching ? t('refreshing') : t('refresh')}
                    </Button>

                    {canWrite && !current.is_mine && (
                      <Button
                        variant="secondary"
                        size="sm"
                        disabled={duplicating}
                        onClick={() => void duplicateDashboard()}
                      >
                        <Copy className="h-3.5 w-3.5" aria-hidden="true" />
                        {t('dashboard.duplicate')}
                      </Button>
                    )}

                    {current.is_mine && canWrite && (
                      <>
                        {layoutDirty && (
                          <>
                            <Button
                              variant="outline"
                              size="sm"
                              onClick={() => {
                                setDraftSources(current.definition.sources.map((s) => ({ ...s })));
                                setLayoutError(null);
                              }}
                            >
                              <Undo2 className="h-3.5 w-3.5" aria-hidden="true" />
                              {t('dashboard.discardLayout')}
                            </Button>
                            <Button
                              size="sm"
                              disabled={savingLayout}
                              onClick={() => void saveLayout()}
                            >
                              <Save className="h-3.5 w-3.5" aria-hidden="true" />
                              {savingLayout ? t('dashboard.savingLayout') : t('dashboard.saveLayout')}
                            </Button>
                          </>
                        )}

                        <Button
                          variant={editLayout ? 'primary' : 'secondary'}
                          size="sm"
                          onClick={toggleEditLayout}
                        >
                          <LayoutGrid className="h-3.5 w-3.5" aria-hidden="true" />
                          {editLayout ? t('dashboard.doneLayout') : t('dashboard.editLayout')}
                        </Button>

                        <Button
                          variant="secondary"
                          size="sm"
                          onClick={() => setEditing(current)}
                        >
                          {t('edit')}
                        </Button>
                        <Button
                          variant="danger"
                          size="sm"
                          onClick={() => setDeleting(current)}
                        >
                          {t('delete')}
                        </Button>
                      </>
                    )}
                  </div>
                </CardHeader>

                <CardContent className="space-y-4 p-4 sm:p-5">
                  {layoutSaved && (
                    <Alert variant="success" className="flex items-center gap-2">
                      <Check className="h-4 w-4 shrink-0" aria-hidden="true" />
                      <span>{t('dashboard.layoutSaved')}</span>
                    </Alert>
                  )}
                  {layoutError && <Alert variant="danger">{layoutError}</Alert>}

                  {run.isLoading ? (
                    <LoadingState rows={3} />
                  ) : run.error ? (
                    <ErrorState error={run.error} onRetry={() => run.refetch()} />
                  ) : (
                    <DashboardGrid
                      reportId={current.id}
                      sources={activeSources}
                      results={run.data?.sources ?? []}
                      defaultChart={run.data?.chart ?? current.definition.chart}
                      datasetByID={datasetByID}
                      lang={lang}
                      editMode={editLayout}
                      selectedIdx={selectedWidget}
                      onSelect={setSelectedWidget}
                      onChangeSources={setDraftSources}
                      onEditSource={() => setEditing(current)}
                    />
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
