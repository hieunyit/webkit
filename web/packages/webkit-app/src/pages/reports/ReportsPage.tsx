import { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Copy, Eye, EyeOff, LayoutGrid, Plus, RefreshCw, Save, Undo2 } from 'lucide-react';
import { collectPages, useAuth, usePermission } from '@hieunyit/webkit-core';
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
  useToast,
} from '@hieunyit/webkit-ui';
import { reportText, useReportsApi, type Report, type ReportSource } from './types';
import { DashboardGrid } from './DashboardGrid';
import { ReportBuilder, errorText } from './ReportBuilder';
import { WidgetEditorDialog } from './WidgetEditorDialog';
import { findNextSlot, resolveLayouts } from './layoutUtils';

// Reports & Dashboards studio (R2): lists saved/built-in dashboards and renders an interactive 12-column grid
// where authorized users can add/configure panels from any plugin dataset, drag-and-drop or resize cards, and save.
export default function ReportsPage() {
  const { t, i18n } = useTranslation('reports');
  const textOf = (r: Report) => reportText(r, t, (k) => i18n.exists(k, { ns: 'reports' }));
  const api = useReportsApi();
  const { preferences, updatePreferences } = useAuth();
  const { toast } = useToast();
  const qc = useQueryClient();
  const canWrite = usePermission('reports:write').allowed;
  const canManageBuiltins = usePermission('reports:manage').allowed;
  const lang = i18n.language === 'en' ? 'en' : 'vi';

  const [selected, setSelected] = useState<string | null>(null);
  const [editing, setEditing] = useState<Report | 'new' | null>(null);
  const [deleting, setDeleting] = useState<Report | null>(null);
  const [deleteError, setDeleteError] = useState<string | null>(null);

  const [rangeDays, setRangeDays] = useState<number>(0);
  const [editLayout, setEditLayout] = useState(false);
  const [selectedWidget, setSelectedWidget] = useState<number | null>(null);
  const [draftSources, setDraftSources] = useState<ReportSource[] | null>(null);
  const [panelDialog, setPanelDialog] = useState<{ mode: 'add' } | { mode: 'edit'; index: number } | null>(null);
  const [layoutError, setLayoutError] = useState<string | null>(null);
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
  const hiddenIDs = preferences?.hidden_reports ?? [];
  const visibleReports = reports.filter((report) => !hiddenIDs.includes(report.id));
  const hiddenReports = reports.filter((report) => hiddenIDs.includes(report.id));
  const datasets = datasetCatalog.data?.rows ?? [];
  const datasetByID = useMemo(
    () => new Map(datasets.map((d) => [d.id, d] as const)),
    [datasets],
  );
  const current = visibleReports.find((r) => r.id === selected) ?? visibleReports[0] ?? null;
  const activeSources = useMemo(
    () => draftSources ?? current?.definition.sources ?? [],
    [draftSources, current?.definition.sources],
  );
  const hasTimeDimension = activeSources.some((source) => datasetByID.get(source.dataset_id)?.time_dimension);
  const effectiveRangeDays = hasTimeDimension ? rangeDays : 0;

  const run = useQuery({
    queryKey: ['reports', 'run', current?.id, current?.version, effectiveRangeDays],
    enabled: Boolean(current) && editing === null,
    queryFn: () =>
      api.GET('/reports/{report_id}/results', {
        path: { report_id: current!.id },
        query: effectiveRangeDays > 0 ? { range_days: effectiveRangeDays } : undefined,
      }),
  });

  const draftQueryKey = useMemo(() => {
    if (!draftSources) return null;
    return JSON.stringify(draftSources.map((s) => ({ dataset_id: s.dataset_id, query: s.query })));
  }, [draftSources]);

  const savedQueryKey = useMemo(() => {
    if (!current) return '';
    return JSON.stringify(
      current.definition.sources.map((s) => ({ dataset_id: s.dataset_id, query: s.query })),
    );
  }, [current]);

  const needsPreview = Boolean(
    current &&
      editing === null &&
      draftSources &&
      draftQueryKey !== null &&
      draftQueryKey !== savedQueryKey &&
      draftSources.length > 0,
  );

  const previewRun = useQuery({
    queryKey: ['reports', 'preview-draft', current?.id, current?.version, effectiveRangeDays, draftQueryKey],
    enabled: needsPreview,
    queryFn: () =>
      api.POST('/reports:preview', {
        body: {
          definition: {
            ...current!.definition,
            ...(effectiveRangeDays > 0 ? { range_days: effectiveRangeDays } : {}),
            sources: draftSources!,
          },
        },
      }),
  });

  const nextSlotDefault = useMemo(
    () => findNextSlot(resolveLayouts(activeSources), 6, 2),
    [activeSources],
  );

  const layoutDirty =
    draftSources !== null &&
    JSON.stringify(draftSources) !== JSON.stringify(current?.definition.sources ?? []);

  const switchDashboard = (id: string) => {
    setSelected(id);
    setRangeDays(0);
    setEditLayout(false);
    setSelectedWidget(null);
    setDraftSources(null);
    setPanelDialog(null);
    setLayoutError(null);
  };

  const toggleEditLayout = () => {
    if (!current || !canWrite) return;
    if (editLayout) {
      setEditLayout(false);
      setSelectedWidget(null);
      setDraftSources(null);
      setPanelDialog(null);
    } else {
      setDraftSources(current.definition.sources.map((s) => ({ ...s })));
      setSelectedWidget(current.definition.sources.length ? 0 : null);
      setEditLayout(true);
      setLayoutError(null);
    }
  };

  const openAddPanel = () => {
    if (!current || !canWrite) return;
    if (!draftSources) {
      setDraftSources(current.definition.sources.map((s) => ({ ...s })));
    }
    setEditLayout(true);
    setLayoutError(null);
    setPanelDialog({ mode: 'add' });
  };

  const handleSavePanel = (savedSource: ReportSource) => {
    if (!current || !panelDialog) return;
    const base = draftSources ?? current.definition.sources.map((s) => ({ ...s }));
    if (panelDialog.mode === 'add') {
      const next = [...base, savedSource];
      setDraftSources(next);
      setSelectedWidget(next.length - 1);
      setEditLayout(true);
    } else {
      const idx = panelDialog.index;
      setDraftSources(base.map((item, i) => (i === idx ? savedSource : item)));
      setSelectedWidget(idx);
    }
    setPanelDialog(null);
  };

  const saveLayout = async () => {
    if (!current || !draftSources) return;
    setSavingLayout(true);
    setLayoutError(null);
    try {
      if (current.is_mine) {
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
      } else {
        const created = await api.POST('/reports', {
          body: {
            name: `${textOf(current).name}${t('dashboard.copySuffix')}`.slice(0, 120),
            description: textOf(current).description,
            is_shared: false,
            definition: {
              ...current.definition,
              sources: draftSources,
            },
          },
        });
        setSelected(created.id);
      }
      await qc.invalidateQueries({ queryKey: ['reports'] });
      setDraftSources(null);
      setEditLayout(false);
      setSelectedWidget(null);
      setPanelDialog(null);
      toast({ title: t('dashboard.layoutSaved'), tone: 'success' });
    } catch (err) {
      setLayoutError(errorText(err, t));
    } finally {
      setSavingLayout(false);
    }
  };

  const setDashboardHidden = async (report: Report, hidden: boolean) => {
    const next = new Set(hiddenIDs);
    if (hidden) next.add(report.id); else next.delete(report.id);
    try {
      await updatePreferences({ hidden_reports: [...next] });
      if (hidden && selected === report.id) setSelected(null);
      toast({ title: t(hidden ? 'dashboard.hidden' : 'dashboard.restored'), tone: 'success' });
    } catch (err) {
      toast({ title: errorText(err, t), tone: 'danger' });
    }
  };

  const duplicateDashboard = async () => {
    if (!current || !canWrite) return;
    setDuplicating(true);
    setLayoutError(null);
    try {
      const cloned = await api.POST('/reports', {
        body: {
          name: `${textOf(current).name}${t('dashboard.copySuffix')}`.slice(0, 120),
          description: textOf(current).description,
          is_shared: false,
          definition: { ...current.definition, sources: activeSources },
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
    <PageContainer className="col-span-full min-w-0">
      <section className="space-y-5" aria-label={t('dashboard.homeTitle')}>
      <UnsavedChangesGuard when={layoutDirty && !savingLayout} />
      <PageHeader
        title={t('dashboard.homeTitle')}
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
                  {visibleReports.map((r) => {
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
                          {textOf(r).name}
                        </span>
                        <Badge variant={r.is_builtin ? 'primary' : 'default'}>
                          {r.is_builtin ? t('builtin') : r.is_shared ? t('shared') : t('private')}
                        </Badge>
                      </button>
                    );
                  })}
                </nav>
                {hiddenReports.length > 0 && (
                  <details className="border-t border-[var(--wk-border)] px-3 py-2">
                    <summary className="cursor-pointer text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('dashboard.hiddenCount', { count: hiddenReports.length })}</summary>
                    <ul className="mt-2 flex flex-wrap gap-2">
                      {hiddenReports.map((report) => <li key={report.id} className="flex items-center gap-2 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] px-2 py-1 text-sm"><span>{textOf(report).name}</span><Button size="sm" variant="ghost" onClick={() => void setDashboardHidden(report, false)}><Eye className="mr-1 h-3.5 w-3.5" aria-hidden="true" />{t('dashboard.restore')}</Button></li>)}
                    </ul>
                  </details>
                )}
                {!visibleReports.length && hiddenReports.length > 0 && <p className="px-4 py-5 text-sm text-[var(--wk-muted-fg)]">{t('dashboard.allHidden')}</p>}
              </CardContent>
            </Card>

            {current && (
              <Card className="min-w-0 overflow-hidden">
                <CardHeader
                  bordered
                  className="flex flex-col gap-4 lg:flex-row lg:items-start lg:justify-between"
                >
                  <div className="min-w-[260px] flex-1 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <CardTitle className="text-xl">{textOf(current).name}</CardTitle>
                      {current.is_builtin ? (
                        <Badge variant="primary">{t('builtin')}</Badge>
                      ) : current.is_shared ? (
                        <Badge>{t('shared')}</Badge>
                      ) : (
                        <Badge>{t('private')}</Badge>
                      )}
                    </div>
                    {textOf(current).description && <CardDescription>{textOf(current).description}</CardDescription>}
                    <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                      {editLayout ? t('dashboard.readonlyHint') : t('liveResults')}
                    </p>
                  </div>

                  <div className="flex flex-wrap items-center gap-2 lg:max-w-[60%] lg:justify-end">
                    {current.is_builtin && (
                      <Button variant="outline" size="sm" onClick={() => void setDashboardHidden(current, true)}>
                        <EyeOff className="h-3.5 w-3.5" aria-hidden="true" />{t('dashboard.hide')}
                      </Button>
                    )}
                    {hasTimeDimension && (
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
                    )}

                    <Button
                      variant="secondary"
                      size="sm"
                      onClick={() => void (needsPreview ? previewRun.refetch() : run.refetch())}
                      disabled={needsPreview ? previewRun.isFetching : run.isFetching}
                    >
                      <RefreshCw
                        className={cn('h-3.5 w-3.5', (needsPreview ? previewRun.isFetching : run.isFetching) && 'animate-spin')}
                        aria-hidden="true"
                      />
                      {(needsPreview ? previewRun.isFetching : run.isFetching) ? t('refreshing') : t('refresh')}
                    </Button>

                    {canWrite && (
                      <>
                        {editLayout && layoutDirty && (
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
                              {savingLayout
                                ? t('dashboard.savingLayout')
                                : current.is_mine
                                  ? t('dashboard.saveLayout')
                                  : t('dashboard.saveAsCopy')}
                            </Button>
                          </>
                        )}

                        {editLayout && (
                          <Button
                            variant="secondary"
                            size="sm"
                            disabled={activeSources.length >= 12}
                            onClick={openAddPanel}
                          >
                            <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                            {t('dashboard.addPanel')}
                          </Button>
                        )}

                        <Button
                          variant={editLayout ? 'primary' : 'secondary'}
                          size="sm"
                          onClick={toggleEditLayout}
                        >
                          <LayoutGrid className="h-3.5 w-3.5" aria-hidden="true" />
                          {editLayout ? t('dashboard.doneLayout') : t('dashboard.editLayout')}
                        </Button>

                        {!current.is_mine && editLayout && (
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
                      </>
                    )}

                    {current.is_mine && canWrite && editLayout && (
                      <>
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
                    {current.is_builtin && canWrite && canManageBuiltins && editLayout && (
                      <Button variant="danger" size="sm" onClick={() => setDeleting(current)}>
                        {t('delete')}
                      </Button>
                    )}
                  </div>
                </CardHeader>

                <CardContent className="space-y-4 p-4 sm:p-5">
                  {editLayout && !current.is_mine && (
                    <Alert variant="info">{t('dashboard.saveAsCopyHint')}</Alert>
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
                      results={needsPreview ? (previewRun.data?.sources ?? run.data?.sources ?? []) : (run.data?.sources ?? [])}
                      defaultChart={
                        needsPreview
                          ? (previewRun.data?.chart ?? run.data?.chart ?? current.definition.chart)
                          : (run.data?.chart ?? current.definition.chart)
                      }
                      datasetByID={datasetByID}
                      lang={lang}
                      editMode={editLayout}
                      selectedIdx={selectedWidget}
                      onSelect={setSelectedWidget}
                      onChangeSources={setDraftSources}
                      onEditSource={(idx) => {
                        if (!draftSources) {
                          setDraftSources(current.definition.sources.map((s) => ({ ...s })));
                        }
                        setPanelDialog({ mode: 'edit', index: idx });
                      }}
                    />
                  )}
                </CardContent>
              </Card>
            )}
          </div>
        </DataRegion>
      )}

      {panelDialog && current && (
        <WidgetEditorDialog
          key={panelDialog.mode === 'add' ? `add-${activeSources.length}` : `edit-${panelDialog.index}`}
          open
          mode={panelDialog.mode}
          initialSource={panelDialog.mode === 'edit' ? activeSources[panelDialog.index] : undefined}
          defaultLayout={
            panelDialog.mode === 'edit'
              ? (activeSources[panelDialog.index]?.layout ?? nextSlotDefault)
              : nextSlotDefault
          }
          datasets={datasets}
          datasetsLoading={datasetCatalog.isLoading}
          rangeDays={effectiveRangeDays}
          onClose={() => setPanelDialog(null)}
          onSave={handleSavePanel}
        />
      )}

      <ConfirmDialog
        open={deleting !== null}
        onClose={() => {
          setDeleting(null);
          setDeleteError(null);
        }}
        onConfirm={confirmDelete}
        title={t('deleteTitle')}
        description={deleting?.is_builtin ? t('deleteBuiltinBody', { name: deleting.name }) : t('deleteBody', { name: deleting?.name ?? '' })}
        confirmLabel={t('delete')}
        danger
        error={deleteError}
      />
      </section>
    </PageContainer>
  );
}
