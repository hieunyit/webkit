import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BarChart3, LineChart, PieChart, Table2, TrendingUp, Hash, Play } from 'lucide-react';
import {
  Alert,
  Badge,
  Button,
  Checkbox,
  Dialog,
  Input,
  Label,
  Select,
  cn,
} from '@hieunyit/webkit-ui';
import {
  datasetValueLabels,
  useReportsApi,
  type ChartType,
  type Dataset,
  type DatasetQuery,
  type ReportSource,
  type SourceResult,
  type WidgetLayout,
} from './types';
import { errorText } from './ReportBuilder';
import { ReportChart } from './ReportChart';

type Filter = NonNullable<DatasetQuery['filters']>[number];
type FilterSpec = Dataset['filters'][number];

const CHART_CHOICES: { value: ChartType; icon: typeof BarChart3 }[] = [
  { value: 'kpi', icon: Hash },
  { value: 'bar', icon: BarChart3 },
  { value: 'line', icon: LineChart },
  { value: 'area', icon: TrendingUp },
  { value: 'donut', icon: PieChart },
  { value: 'table', icon: Table2 },
];

const WIDTH_OPTIONS = [
  { labelKey: 'layout.quarter', w: 3 },
  { labelKey: 'layout.third', w: 4 },
  { labelKey: 'layout.half', w: 6 },
  { labelKey: 'layout.twoThirds', w: 8 },
  { labelKey: 'layout.full', w: 12 },
];

const HEIGHT_OPTIONS = [
  { labelKey: 'layout.heightS', h: 1 },
  { labelKey: 'layout.heightM', h: 2 },
  { labelKey: 'layout.heightL', h: 3 },
];

export function WidgetEditorDialog({
  open,
  mode,
  initialSource,
  defaultLayout,
  datasets,
  datasetsLoading,
  rangeDays,
  onClose,
  onSave,
}: {
  open: boolean;
  mode: 'add' | 'edit';
  initialSource?: ReportSource;
  defaultLayout: WidgetLayout;
  datasets: Dataset[];
  datasetsLoading: boolean;
  rangeDays: number;
  onClose: () => void;
  onSave: (source: ReportSource) => void;
}) {
  const { t, i18n } = useTranslation('reports');
  const api = useReportsApi();
  const lang = i18n.language === 'en' ? 'en' : 'vi';
  const label = useCallback((x?: { vi: string; en: string }) => (x ? x[lang] : ''), [lang]);

  const [moduleFilter, setModuleFilter] = useState<string>('all');
  const [datasetId, setDatasetId] = useState<string>(initialSource?.dataset_id ?? '');
  const [title, setTitle] = useState<string>(initialSource?.title ?? '');
  const [chart, setChart] = useState<ChartType>(initialSource?.chart ?? 'bar');
  const [widthCols, setWidthCols] = useState<number>(initialSource?.layout?.w ?? defaultLayout.w);
  const [heightRows, setHeightRows] = useState<number>(initialSource?.layout?.h ?? defaultLayout.h);
  const [metrics, setMetrics] = useState<string[]>(initialSource?.query.metrics ?? []);
  const [groupBy, setGroupBy] = useState<string[]>(initialSource?.query.group_by ?? []);
  const [filters, setFilters] = useState<Filter[]>(initialSource?.query.filters ?? []);
  const [limit, setLimit] = useState<number>(initialSource?.query.limit ?? 50);
  const [comparePrevious, setComparePrevious] = useState<boolean>(initialSource?.has_previous_period ?? false);

  const [previewResult, setPreviewResult] = useState<SourceResult | null>(null);
  const [previewErr, setPreviewErr] = useState<string | null>(null);
  const [previewing, setPreviewing] = useState(false);

  // Sync state whenever modal opens for a different panel or new panel
  useEffect(() => {
    if (!open) return;
    setModuleFilter('all');
    setDatasetId(initialSource?.dataset_id ?? datasets[0]?.id ?? '');
    setTitle(initialSource?.title ?? '');
    setChart(initialSource?.chart ?? 'bar');
    setWidthCols(initialSource?.layout?.w ?? defaultLayout.w);
    setHeightRows(initialSource?.layout?.h ?? defaultLayout.h);
    const firstDs = datasets.find((d) => d.id === initialSource?.dataset_id) ?? datasets[0];
    setMetrics(initialSource?.query.metrics ?? firstDs?.metrics.slice(0, 1).map((m) => m.name) ?? []);
    setGroupBy(initialSource?.query.group_by ?? firstDs?.dimensions.slice(0, 1).map((d) => d.name) ?? []);
    setFilters(initialSource?.query.filters ?? []);
    setLimit(initialSource?.query.limit ?? 50);
    setComparePrevious(initialSource?.has_previous_period ?? false);
    setPreviewResult(null);
    setPreviewErr(null);
  }, [open, initialSource, defaultLayout.w, defaultLayout.h, datasets]);

  const modules = useMemo(() => {
    const set = new Set<string>();
    for (const d of datasets) set.add(d.module || 'core');
    return ['all', ...Array.from(set).sort()];
  }, [datasets]);

  const filteredDatasets = useMemo(
    () => (moduleFilter === 'all' ? datasets : datasets.filter((d) => (d.module || 'core') === moduleFilter)),
    [datasets, moduleFilter],
  );

  const selectedDataset = useMemo(() => datasets.find((d) => d.id === datasetId), [datasets, datasetId]);

  function handleDatasetChange(nextId: string) {
    setDatasetId(nextId);
    const ds = datasets.find((d) => d.id === nextId);
    setMetrics(ds?.metrics.slice(0, 1).map((m) => m.name) ?? []);
    setGroupBy(ds?.dimensions.slice(0, 1).map((d) => d.name) ?? []);
    setFilters([]);
    setComparePrevious(false);
    setPreviewResult(null);
  }

  function buildSource(): ReportSource {
    const cleanFilters = filters.filter((f) => f.values.some((v) => v !== '')).map((f) => ({
      ...f,
      values: f.values.filter((v) => v !== ''),
    }));
    const preservedRest = initialSource?.query ?? {};
    const query: DatasetQuery = {
      ...(preservedRest.start_at ? { start_at: preservedRest.start_at } : {}),
      ...(preservedRest.end_at ? { end_at: preservedRest.end_at } : {}),
      ...(preservedRest.order_by
        ? {
            order_by: preservedRest.order_by.filter(
              (o) => metrics.includes(o.field) || groupBy.includes(o.field),
            ),
          }
        : {}),
      metrics,
      group_by: groupBy,
      ...(cleanFilters.length > 0 ? { filters: cleanFilters } : {}),
      ...(limit > 0 ? { limit } : {}),
    };
    const baseLayout = initialSource?.layout ?? defaultLayout;
    const clampedW = Math.max(2, Math.min(12, widthCols));
    const clampedCol = Math.min(baseLayout.col, 13 - clampedW);
    return {
      dataset_id: datasetId,
      query,
      ...(title.trim() ? { title: title.trim() } : {}),
      chart,
      layout: { ...baseLayout, col: clampedCol, w: clampedW, h: heightRows },
      ...(initialSource?.column_widths ? { column_widths: initialSource.column_widths } : {}),
      // Only a time-ranged dataset has a previous period; the server refuses the flag on others.
      ...(comparePrevious && selectedDataset?.time_dimension ? { has_previous_period: true } : {}),
    };
  }

  async function runPreview() {
    if (!datasetId) return;
    setPreviewing(true);
    setPreviewErr(null);
    try {
      const src = buildSource();
      const res = await api.POST('/reports:preview', {
        body: {
          definition: {
            chart,
            ...(rangeDays > 0 ? { range_days: rangeDays } : {}),
            sources: [src],
          },
        },
      });
      setPreviewResult(res.sources[0] ?? null);
    } catch (err) {
      setPreviewErr(errorText(err, t));
    } finally {
      setPreviewing(false);
    }
  }

  const columnLabels = useMemo(
    () =>
      Object.fromEntries(
        [...(selectedDataset?.dimensions ?? []), ...(selectedDataset?.metrics ?? [])].map((f) => [
          f.name,
          label(f.label) || f.name,
        ]),
      ),
    [selectedDataset, label],
  );

  const previewTitle = title.trim() || label(selectedDataset?.title) || datasetId;

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={mode === 'add' ? t('panelDialog.addTitle') : t('panelDialog.editTitle')}
      description={t('panelDialog.description')}
      size="xl"
      onSubmit={(e) => {
        e.preventDefault();
        if (!datasetId || metrics.length === 0) return;
        onSave(buildSource());
      }}
      footer={
        <>
          <Button type="button" variant="secondary" onClick={() => void runPreview()} disabled={!datasetId || previewing}>
            <Play className="h-3.5 w-3.5" aria-hidden="true" />
            {previewing ? t('refreshing') : t('builder.preview')}
          </Button>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('builder.cancel')}
          </Button>
          <Button type="submit" disabled={!datasetId || metrics.length === 0}>
            {mode === 'add' ? t('panelDialog.addSubmit') : t('panelDialog.saveSubmit')}
          </Button>
        </>
      }
    >
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12" data-testid="widget-editor-dialog">
        <div className="space-y-4 lg:col-span-7">
          <div className="space-y-2">
            <Label>{t('panelDialog.sourcePlugin')}</Label>
            <div className="flex flex-wrap gap-1.5">
              {modules.map((mod) => (
                <button
                  key={mod}
                  type="button"
                  onClick={() => setModuleFilter(mod)}
                  className={cn(
                    'rounded-[var(--wk-r-1)] border px-2.5 py-1 text-[length:var(--wk-text-xs)] font-medium transition-colors',
                    moduleFilter === mod
                      ? 'border-[var(--wk-primary)] bg-[var(--wk-primary-soft)] text-[var(--wk-primary)]'
                      : 'border-[var(--wk-border)] bg-[var(--wk-surface)] text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)]',
                  )}
                >
                  {mod === 'all' ? t('panelDialog.allPlugins') : mod}
                </button>
              ))}
            </div>
          </div>

          <div className="space-y-1">
            <Label htmlFor="panel-ds">{t('builder.dataset')}</Label>
            <Select
              id="panel-ds"
              value={datasetId}
              disabled={datasetsLoading}
              onChange={(e) => handleDatasetChange(e.target.value)}
            >
              <option value="">{t('builder.pickDataset')}</option>
              {filteredDatasets.map((d) => (
                <option key={d.id} value={d.id}>
                  [{d.module}] {label(d.title)} ({d.id})
                </option>
              ))}
            </Select>
            {selectedDataset?.description && (
              <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                {label(selectedDataset.description)}
              </p>
            )}
          </div>

          <div className="space-y-1">
            <Label htmlFor="panel-title">{t('builder.widgetTitle')}</Label>
            <Input
              id="panel-title"
              value={title}
              maxLength={120}
              placeholder={label(selectedDataset?.title) || ''}
              onChange={(e) => setTitle(e.target.value)}
            />
          </div>

          <div className="space-y-1.5">
            <Label>{t('builder.widgetChart')}</Label>
            <div className="grid grid-cols-3 gap-2 sm:grid-cols-6">
              {CHART_CHOICES.map(({ value, icon: Icon }) => {
                const active = chart === value;
                return (
                  <button
                    key={value}
                    type="button"
                    onClick={() => {
                      setChart(value);
                      if (value === 'kpi') setHeightRows(1);
                      else if (heightRows < 2) setHeightRows(2);
                    }}
                    className={cn(
                      'flex flex-col items-center gap-1 rounded-[var(--wk-r-2)] border p-2 text-[length:var(--wk-text-xs)] font-medium transition-colors',
                      active
                        ? 'border-[var(--wk-primary)] bg-[var(--wk-primary-soft)] text-[var(--wk-primary)]'
                        : 'border-[var(--wk-border)] bg-[var(--wk-surface)] text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)] hover:text-[var(--wk-fg)]',
                    )}
                  >
                    <Icon className="h-4 w-4" aria-hidden="true" />
                    <span className="truncate">{t(`chart.${value}`)}</span>
                  </button>
                );
              })}
            </div>
          </div>

          {selectedDataset?.time_dimension && (
            <label className="flex items-start gap-2 text-[length:var(--wk-text-sm)]">
              <Checkbox className="mt-0.5" checked={comparePrevious} onChange={(e) => setComparePrevious(e.target.checked)} />
              <span>
                {t('builder.comparePrevious')}
                <span className="block text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('builder.comparePreviousHint')}</span>
              </span>
            </label>
          )}

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label>{t('panelDialog.panelWidth')}</Label>
              <div className="flex flex-wrap gap-1">
                {WIDTH_OPTIONS.map((opt) => (
                  <button
                    key={opt.w}
                    type="button"
                    onClick={() => setWidthCols(opt.w)}
                    className={cn(
                      'rounded-[var(--wk-r-1)] border px-2 py-1 text-[length:var(--wk-text-xs)] font-medium',
                      widthCols === opt.w
                        ? 'border-[var(--wk-primary)] bg-[var(--wk-primary)] text-[var(--wk-primary-fg)]'
                        : 'border-[var(--wk-border)] bg-[var(--wk-surface)] text-[var(--wk-muted-fg)]',
                    )}
                  >
                    {t(opt.labelKey)}
                  </button>
                ))}
              </div>
            </div>
            <div className="space-y-1">
              <Label>{t('panelDialog.panelHeight')}</Label>
              <div className="flex flex-wrap gap-1">
                {HEIGHT_OPTIONS.map((opt) => (
                  <button
                    key={opt.h}
                    type="button"
                    onClick={() => setHeightRows(opt.h)}
                    className={cn(
                      'rounded-[var(--wk-r-1)] border px-2.5 py-1 text-[length:var(--wk-text-xs)] font-medium',
                      heightRows === opt.h
                        ? 'border-[var(--wk-primary)] bg-[var(--wk-primary)] text-[var(--wk-primary-fg)]'
                        : 'border-[var(--wk-border)] bg-[var(--wk-surface)] text-[var(--wk-muted-fg)]',
                    )}
                  >
                    {t(opt.labelKey)}
                  </button>
                ))}
              </div>
            </div>
          </div>

          {selectedDataset && (
            <div className="grid grid-cols-1 gap-4 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] p-3 sm:grid-cols-3">
              <div className="space-y-1.5">
                <div className="text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-fg)]">
                  {t('builder.metrics')}
                </div>
                {selectedDataset.metrics.map((m) => (
                  <label key={m.name} className="flex items-center gap-2 text-[length:var(--wk-text-xs)]">
                    <Checkbox
                      checked={metrics.includes(m.name)}
                      onChange={(e) =>
                        setMetrics((prev) =>
                          e.target.checked ? [...prev, m.name] : prev.filter((x) => x !== m.name),
                        )
                      }
                    />
                    <span>{label(m.label)}</span>
                  </label>
                ))}
              </div>

              <div className="space-y-2">
                {[0, 1].map((slot) => {
                  const other = groupBy[slot === 0 ? 1 : 0];
                  return (
                    <div key={slot} className="space-y-1">
                      <Label htmlFor={`panel-gb-${slot}`} className="text-[length:var(--wk-text-xs)]">
                        {t('builder.groupBy', { n: slot + 1 })}
                      </Label>
                      <Select
                        id={`panel-gb-${slot}`}
                        value={groupBy[slot] ?? ''}
                        onChange={(e) => {
                          const next = [...groupBy];
                          next[slot] = e.target.value;
                          setGroupBy([...new Set(next.filter(Boolean))]);
                        }}
                        className="h-8 text-[length:var(--wk-text-xs)]"
                      >
                        <option value="">{t('builder.none')}</option>
                        {selectedDataset.dimensions.map((d) => (
                          <option key={d.name} value={d.name} disabled={Boolean(other && other === d.name)}>
                            {label(d.label)}
                          </option>
                        ))}
                      </Select>
                    </div>
                  );
                })}
              </div>

              <div className="space-y-2">
                <Label htmlFor="panel-limit" className="text-[length:var(--wk-text-xs)]">
                  {t('panelDialog.maxRows')}
                </Label>
                <Input
                  id="panel-limit"
                  type="number"
                  min={1}
                  max={selectedDataset.max_rows || 500}
                  value={limit}
                  onChange={(e) => setLimit(Number(e.target.value) || 50)}
                  className="h-8 text-[length:var(--wk-text-xs)]"
                />
                {selectedDataset.filters.length > 0 && (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      const firstSpec = selectedDataset.filters[0] as FilterSpec;
                      setFilters((prev) => [
                        ...prev,
                        { field: firstSpec.name, op: firstSpec.ops?.[0] ?? 'eq', values: [''] },
                      ]);
                    }}
                  >
                    {t('builder.addFilter')}
                  </Button>
                )}
              </div>
            </div>
          )}

          {selectedDataset && filters.length > 0 && (
            <div className="space-y-2">
              {filters.map((f, idx) => {
                const spec = selectedDataset.filters.find((sf) => sf.name === f.field);
                return (
                  <div key={idx} className="grid grid-cols-1 gap-2 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] p-2 sm:grid-cols-3">
                    <Select
                      aria-label={t('builder.filter', { n: idx + 1 })}
                      value={f.field}
                      onChange={(e) => {
                        const nextSpec = selectedDataset.filters.find((sf) => sf.name === e.target.value);
                        if (!nextSpec) {
                          setFilters((prev) => prev.filter((_, j) => j !== idx));
                        } else {
                          setFilters((prev) =>
                            prev.map((x, j) =>
                              j === idx ? { field: nextSpec.name, op: nextSpec.ops?.[0] ?? 'eq', values: [''] } : x,
                            ),
                          );
                        }
                      }}
                      className="h-8 text-[length:var(--wk-text-xs)]"
                    >
                      <option value="">{t('builder.none')}</option>
                      {selectedDataset.filters.map((sf) => (
                        <option key={sf.name} value={sf.name}>
                          {label(sf.label)}
                        </option>
                      ))}
                    </Select>

                    {spec?.values?.length ? (
                      <Select
                        aria-label={t('builder.filterValue', { n: idx + 1 })}
                        value={f.values[0] ?? ''}
                        onChange={(e) =>
                          setFilters((prev) =>
                            prev.map((x, j) => (j === idx ? { ...x, values: [e.target.value] } : x)),
                          )
                        }
                        className="h-8 text-[length:var(--wk-text-xs)] sm:col-span-2"
                      >
                        <option value="">{t('builder.pickValue')}</option>
                        {spec.values.map((v) => (
                          <option key={v} value={v}>
                            {v}
                          </option>
                        ))}
                      </Select>
                    ) : (
                      <Input
                        aria-label={t('builder.filterValue', { n: idx + 1 })}
                        value={f.values[0] ?? ''}
                        onChange={(e) =>
                          setFilters((prev) =>
                            prev.map((x, j) => (j === idx ? { ...x, values: [e.target.value] } : x)),
                          )
                        }
                        className="h-8 text-[length:var(--wk-text-xs)] sm:col-span-2"
                      />
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </div>

        <div className="flex flex-col rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] p-4 lg:col-span-5">
          <div className="mb-3 flex items-center justify-between gap-2">
            <span className="text-[length:var(--wk-text-xs)] font-semibold uppercase tracking-wide text-[var(--wk-muted-fg)]">
              {t('builder.preview')}
            </span>
            {selectedDataset && <Badge variant="default">{selectedDataset.module}</Badge>}
          </div>

          {previewErr && <Alert variant="danger" className="mb-3">{previewErr}</Alert>}

          {previewResult ? (
            <div className="flex flex-1 flex-col rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-4">
              <div className="mb-2 text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]">
                {previewTitle}
              </div>
              <ReportChart
                source={previewResult}
                chart={chart}
                title={previewTitle}
                columnLabels={columnLabels}
                valueLabels={datasetValueLabels(selectedDataset, lang)}
              />
            </div>
          ) : (
            <div className="flex flex-1 items-center justify-center rounded-[var(--wk-r-2)] border border-dashed border-[var(--wk-border)] p-6 text-center text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
              {t('panelDialog.previewHint')}
            </div>
          )}
        </div>
      </div>
    </Dialog>
  );
}
