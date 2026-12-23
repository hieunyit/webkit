import { useEffect, useMemo, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Copy, Eye, EyeOff, LayoutGrid, Maximize2, Minimize2, MoreHorizontal, Pencil, Plus, RefreshCw, Save, Trash2, Undo2 } from 'lucide-react';
import { collectPages, useAuth, usePermission } from '@hieunyit/webkit-core';
import {
  Alert,
  Button,
  ConfirmDialog,
  DataRegion,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  ErrorState,
  PageContainer,
  PageHeader,
  Select,
  UnsavedChangesGuard,
  cn,
  useToast,
} from '@hieunyit/webkit-ui';
import { reportText, useReportsApi, type Report, type ReportSource, type SourceResult } from './types';
import { DashboardGrid } from './DashboardGrid';
import { ReportBuilder, errorText } from './ReportBuilder';
import { WidgetEditorDialog } from './WidgetEditorDialog';
import { DashboardFilters, dashboardFilterOptions, type DashboardFilter } from './DashboardFilters';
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
  const [dashFilters, setDashFilters] = useState<DashboardFilter[]>([]);
  const [editLayout, setEditLayout] = useState(false);
  const [selectedWidget, setSelectedWidget] = useState<number | null>(null);
  const [draftSources, setDraftSources] = useState<ReportSource[] | null>(null);
  const [panelDialog, setPanelDialog] = useState<{ mode: 'add' } | { mode: 'edit'; index: number } | null>(null);
  const [layoutError, setLayoutError] = useState<string | null>(null);
  const [savingLayout, setSavingLayout] = useState(false);
  const [duplicating, setDuplicating] = useState(false);
  const [autoRefresh, setAutoRefresh] = useAutoRefresh();
  const wallboard = useWallboard();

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
  const datasets = useMemo(() => datasetCatalog.data?.rows ?? [], [datasetCatalog.data]);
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
  const filterOptions = useMemo(() => dashboardFilterOptions(activeSources, datasetByID, lang), [activeSources, datasetByID, lang]);
  // Only fields some widget can still take (a widget removed while editing may take its field with it).
  const appliedFilters = dashFilters.filter((f) => filterOptions.some((o) => o.name === f.field));
  const filterParam = appliedFilters.flatMap((f) => f.values.map((v) => `${f.field}:${v}`));

  const run = useQuery({
    queryKey: ['reports', 'run', current?.id, current?.version, effectiveRangeDays, filterParam],
    enabled: Boolean(current) && editing === null,
    // Auto-refresh only while the dashboard is just being watched (not while its layout is edited), and only when the
    // tab is visible: React Query pauses the interval in background tabs.
    refetchInterval: autoRefresh > 0 && !editLayout ? autoRefresh * 1000 : false,
    // Another range or version of the same dashboard: keep the figures on screen until the new ones arrive.
    placeholderData: (prev, prevQuery) => (prevQuery?.queryKey[2] === current?.id ? prev : undefined),
    queryFn: () =>
      api.GET('/reports/{report_id}/results', {
        path: { report_id: current!.id },
        query: {
          ...(effectiveRangeDays > 0 ? { range_days: effectiveRangeDays } : {}),
          ...(filterParam.length ? { filter: filterParam } : {}),
        },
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
    queryKey: ['reports', 'preview-draft', current?.id, current?.version, effectiveRangeDays, draftQueryKey, filterParam],
    enabled: needsPreview,
    placeholderData: (prev, prevQuery) => (prevQuery?.queryKey[2] === current?.id ? prev : undefined),
    queryFn: () =>
      api.POST('/reports:preview', {
        body: {
          definition: {
            ...current!.definition,
            ...(effectiveRangeDays > 0 ? { range_days: effectiveRangeDays } : {}),
            sources: draftSources!,
          },
          ...(appliedFilters.length ? { filters: appliedFilters } : {}),
        },
      }),
  });
  const activeRun = needsPreview ? previewRun : run;
  // Results are matched to the rendered sources by identity (dataset + query), never by position: while the draft
  // preview loads, a widget the saved run cannot answer stays loading instead of showing another widget's figures.
  const gridResults = useMemo(() => {
    const byKey = new Map<string, SourceResult>();
    const collect = (from: ReportSource[] | undefined, got: SourceResult[] | undefined) =>
      from?.forEach((s, i) => {
        const r = got?.[i];
        const k = sourceKey(s);
        if (r && !byKey.has(k)) byKey.set(k, r);
      });
    if (needsPreview && !previewRun.isPlaceholderData) collect(draftSources ?? undefined, previewRun.data?.sources);
    collect(current?.definition.sources, run.data?.sources);
    return activeSources.map((s) => byKey.get(sourceKey(s)));
  }, [needsPreview, previewRun.isPlaceholderData, previewRun.data, draftSources, current, run.data, activeSources]);
  const timeFmt = useMemo(() => new Intl.DateTimeFormat(lang, { hour: '2-digit', minute: '2-digit' }), [lang]);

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
    setDashFilters([]);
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
          <div className="space-y-4">
            {/* Dashboard switcher: underline tabs, like the rest of the app. Built-ins carry no badge; a user's own
                dashboards say whether they are shared. */}
            <div className="flex items-end gap-2 [box-shadow:inset_0_-1px_0_var(--wk-border)]">
              <nav aria-label={t('listLabel')} className="flex min-w-0 flex-1 gap-1 overflow-x-auto [scrollbar-width:thin]">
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
                        'inline-flex shrink-0 items-center gap-2 whitespace-nowrap border-b-2 px-3 py-2 text-[length:var(--wk-text-sm)] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--wk-focus)] disabled:pointer-events-none disabled:opacity-45',
                        active
                          ? 'border-[var(--wk-primary)] font-semibold text-[var(--wk-fg)]'
                          : 'border-transparent text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]',
                      )}
                    >
                      <span className="max-w-xs truncate">{textOf(r).name}</span>
                      {!r.is_builtin && (
                        <span className="text-[length:var(--wk-text-xs)] font-normal text-[var(--wk-muted-fg)]">
                          {r.is_shared ? t('shared') : t('private')}
                        </span>
                      )}
                    </button>
                  );
                })}
              </nav>
              {hiddenReports.length > 0 && (
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button variant="ghost" size="sm" className="mb-1 shrink-0 text-[var(--wk-muted-fg)]">
                      <EyeOff className="h-3.5 w-3.5" aria-hidden="true" />
                      {t('dashboard.hiddenCount', { count: hiddenReports.length })}
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" className="w-64">
                    <DropdownMenuLabel>{t('dashboard.restore')}</DropdownMenuLabel>
                    {hiddenReports.map((report) => (
                      <DropdownMenuItem key={report.id} onSelect={() => void setDashboardHidden(report, false)}>
                        <Eye className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
                        <span className="truncate">{textOf(report).name}</span>
                      </DropdownMenuItem>
                    ))}
                  </DropdownMenuContent>
                </DropdownMenu>
              )}
            </div>
            {!visibleReports.length && hiddenReports.length > 0 && (
              <p className="py-5 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('dashboard.allHidden')}</p>
            )}

            {current && (
              <section
                ref={wallboard.ref}
                aria-label={textOf(current).name}
                data-wallboard={wallboard.active || undefined}
                className="min-w-0 space-y-4 data-[wallboard]:overflow-auto data-[wallboard]:bg-[var(--wk-bg)] data-[wallboard]:p-6"
              >
                {wallboard.active && <h2 className="text-[length:var(--wk-text-xl)] font-semibold">{textOf(current).name}</h2>}
                <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
                  <div className="min-w-0 space-y-0.5">
                    {textOf(current).description && (
                      <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]">{textOf(current).description}</p>
                    )}
                    <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                      {editLayout ? t('dashboard.readonlyHint') : t('liveResults')}
                      {!editLayout && activeRun.dataUpdatedAt > 0 && (
                        <> · {t('dashboard.updatedAt', { time: timeFmt.format(activeRun.dataUpdatedAt) })}</>
                      )}
                    </p>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    {hasTimeDimension && (
                      <Select
                        aria-label={t('builder.rangeDays')}
                        value={String(rangeDays)}
                        onChange={(e) => setRangeDays(Number(e.target.value) || 0)}
                        className="h-8 w-auto text-[length:var(--wk-text-xs)]"
                      >
                        <option value="0">{t('dashboard.rangeDefault')}</option>
                        {[7, 30, 90, 365].map((days) => (
                          <option key={days} value={String(days)}>
                            {t('dashboard.rangeDaysOption', { days })}
                          </option>
                        ))}
                      </Select>
                    )}

                    <Select
                      aria-label={t('dashboard.autoRefresh')}
                      title={t('dashboard.autoRefresh')}
                      value={String(autoRefresh)}
                      disabled={editLayout}
                      onChange={(e) => setAutoRefresh(Number(e.target.value) || 0)}
                      className="h-8 w-auto text-[length:var(--wk-text-xs)]"
                    >
                      <option value="0">{t('dashboard.autoRefreshOff')}</option>
                      {AUTO_REFRESH_SECONDS.map((sec) => (
                        <option key={sec} value={String(sec)}>
                          {t('dashboard.autoRefreshEvery', { minutes: sec / 60 })}
                        </option>
                      ))}
                    </Select>

                    <Button
                      variant="outline"
                      size="icon"
                      className="h-8 w-8"
                      aria-label={activeRun.isFetching ? t('refreshing') : t('refresh')}
                      title={t('refresh')}
                      onClick={() => void activeRun.refetch()}
                      disabled={activeRun.isFetching}
                    >
                      <RefreshCw className={cn('h-3.5 w-3.5', activeRun.isFetching && 'animate-spin')} aria-hidden="true" />
                    </Button>

                    {wallboard.supported && !editLayout && (
                      <Button
                        variant="outline"
                        size="icon"
                        className="h-8 w-8"
                        aria-label={wallboard.active ? t('dashboard.exitWallboard') : t('dashboard.wallboard')}
                        title={wallboard.active ? t('dashboard.exitWallboard') : t('dashboard.wallboard')}
                        aria-pressed={wallboard.active}
                        onClick={() => void wallboard.toggle()}
                      >
                        {wallboard.active ? <Minimize2 className="h-3.5 w-3.5" aria-hidden="true" /> : <Maximize2 className="h-3.5 w-3.5" aria-hidden="true" />}
                      </Button>
                    )}

                    {canWrite && editLayout && layoutDirty && (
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
                        <Button size="sm" disabled={savingLayout} onClick={() => void saveLayout()}>
                          <Save className="h-3.5 w-3.5" aria-hidden="true" />
                          {savingLayout
                            ? t('dashboard.savingLayout')
                            : current.is_mine
                              ? t('dashboard.saveLayout')
                              : t('dashboard.saveAsCopy')}
                        </Button>
                      </>
                    )}

                    {canWrite && editLayout && (
                      <Button variant="secondary" size="sm" disabled={activeSources.length >= 12} onClick={openAddPanel}>
                        <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                        {t('dashboard.addPanel')}
                      </Button>
                    )}

                    {canWrite && !wallboard.active && (
                      <Button variant={editLayout ? 'primary' : 'outline'} size="sm" onClick={toggleEditLayout}>
                        <LayoutGrid className="h-3.5 w-3.5" aria-hidden="true" />
                        {editLayout ? t('dashboard.doneLayout') : t('dashboard.editLayout')}
                      </Button>
                    )}

                    {(current.is_builtin || canWrite) && !wallboard.active && (
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                          <Button variant="outline" size="icon" className="h-8 w-8" aria-label={t('dashboard.more')} title={t('dashboard.more')}>
                            <MoreHorizontal className="h-4 w-4" aria-hidden="true" />
                          </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end" className="w-60">
                          {current.is_mine && canWrite && (
                            <DropdownMenuItem onSelect={() => setEditing(current)}>
                              <Pencil className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
                              {t('edit')}
                            </DropdownMenuItem>
                          )}
                          {!current.is_mine && canWrite && (
                            <DropdownMenuItem disabled={duplicating} onSelect={() => void duplicateDashboard()}>
                              <Copy className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
                              {t('dashboard.duplicate')}
                            </DropdownMenuItem>
                          )}
                          {current.is_builtin && (
                            <DropdownMenuItem onSelect={() => void setDashboardHidden(current, true)}>
                              <EyeOff className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
                              {t('dashboard.hide')}
                            </DropdownMenuItem>
                          )}
                          {canWrite && (current.is_mine || (current.is_builtin && canManageBuiltins)) && (
                            <>
                              <DropdownMenuSeparator />
                              <DropdownMenuItem
                                className="text-[var(--wk-danger)] data-[highlighted]:bg-[var(--wk-danger-soft)]"
                                onSelect={() => setDeleting(current)}
                              >
                                <Trash2 className="h-4 w-4" aria-hidden="true" />
                                {t('delete')}
                              </DropdownMenuItem>
                            </>
                          )}
                        </DropdownMenuContent>
                      </DropdownMenu>
                    )}
                  </div>
                </div>

                <DashboardFilters options={filterOptions} value={appliedFilters} onChange={setDashFilters} />

                {editLayout && !current.is_mine && <Alert variant="info">{t('dashboard.saveAsCopyHint')}</Alert>}
                {layoutError && <Alert variant="danger">{layoutError}</Alert>}

                {activeRun.isLoading && !(needsPreview && run.data) ? (
                  <DashboardSkeleton count={activeSources.length} label={t('refreshing')} />
                ) : activeRun.error ? (
                  <ErrorState error={activeRun.error} onRetry={() => activeRun.refetch()} />
                ) : (
                  // While another range or a refresh loads, the previous figures stay (dimmed) instead of a blank page.
                  <div
                    aria-busy={activeRun.isPlaceholderData || undefined}
                    className={cn('transition-opacity duration-200', activeRun.isPlaceholderData && 'opacity-60')}
                  >
                    <DashboardGrid
                      reportId={current.id}
                      sources={activeSources}
                      results={gridResults}
                      defaultChart={
                        needsPreview
                          ? (previewRun.data?.chart ?? run.data?.chart ?? current.definition.chart)
                          : (run.data?.chart ?? current.definition.chart)
                      }
                      datasetByID={datasetByID}
                      lang={lang}
                      filters={appliedFilters}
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
                  </div>
                )}
              </section>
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

const AUTO_REFRESH_SECONDS = [60, 300, 900] as const;
const AUTO_REFRESH_KEY = 'wk.reports.autoRefresh';

/** The auto-refresh interval in seconds (0 = off), kept in this browser across visits. */
function useAutoRefresh(): [number, (sec: number) => void] {
  const [sec, setSec] = useState(() => {
    try {
      const v = Number(window.localStorage.getItem(AUTO_REFRESH_KEY));
      return (AUTO_REFRESH_SECONDS as readonly number[]).includes(v) ? v : 0;
    } catch {
      return 0;
    }
  });
  const set = (next: number) => {
    setSec(next);
    try {
      if (next > 0) window.localStorage.setItem(AUTO_REFRESH_KEY, String(next));
      else window.localStorage.removeItem(AUTO_REFRESH_KEY);
    } catch {
      // Storage disabled (private mode): the choice lasts for this visit only.
    }
  };
  return [sec, set];
}

/** Wallboard mode: the dashboard section alone in browser full screen (Esc leaves). */
function useWallboard() {
  const ref = useRef<HTMLElement>(null);
  const [active, setActive] = useState(false);
  const supported = typeof document !== 'undefined' && Boolean(document.fullscreenEnabled);
  useEffect(() => {
    if (!supported) return;
    const sync = () => setActive(document.fullscreenElement !== null && document.fullscreenElement === ref.current);
    document.addEventListener('fullscreenchange', sync);
    return () => document.removeEventListener('fullscreenchange', sync);
  }, [supported]);
  const toggle = async () => {
    try {
      if (document.fullscreenElement) await document.exitFullscreen();
      else await ref.current?.requestFullscreen();
    } catch {
      // Refused by the browser (no user gesture, iframe policy): stay as is.
    }
  };
  return { ref, active, supported, toggle };
}

function sourceKey(s: ReportSource): string {
  return JSON.stringify({ dataset_id: s.dataset_id, query: s.query });
}

/** First load of a dashboard: card placeholders in the grid's shape instead of a spinner. */
function DashboardSkeleton({ count, label }: { count: number; label: string }) {
  return (
    <div role="status" aria-label={label} aria-busy="true" className="grid grid-cols-1 gap-4 md:grid-cols-2">
      {Array.from({ length: Math.max(1, Math.min(count, 4)) }, (_, i) => (
        <div key={i} className="h-64 animate-pulse rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-4">
          <div className="h-3.5 w-1/3 rounded bg-[var(--wk-subtle)]" />
          <div className="mt-6 flex h-40 items-end gap-3">
            {[60, 85, 40, 70, 30].map((h) => (
              <div key={h} className="flex-1 rounded-t bg-[var(--wk-subtle)]" style={{ height: `${h}%` }} />
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}
