import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import { BarChart3, Plus, RefreshCw, Trash2, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { collectPages, errorText as coreErrorText, isApiError } from '@hieunyit/webkit-core';
import { Button, Checkbox, DataRegion, FormPage, Input, Label, Select, Switch, Textarea, cn } from '@hieunyit/webkit-ui';
import { datasetValueLabels, useReportsApi, type Dataset, type DatasetQuery, type Report, type ReportDefinition, type ReportRun } from './types';
import { ReportChart } from './ReportChart';

// Report builder: name + chart type + 1-12 sources. Each source: pick a dataset (GET /reports/datasets, already
// narrowed to what the viewer may query), then its metrics, up to two group-by dimensions and its filters. The preview
// panel runs the unsaved definition (POST /reports:preview) shortly after each edit; Save creates or updates (PATCH with If-Match). PATCH replaces
// the whole definition, so a draft keeps every query field it does not edit (time range, limit, order, row level).

import type { ChartType, ReportSource } from './types';

type Filter = NonNullable<DatasetQuery['filters']>[number];
type FilterSpec = Dataset['filters'][number];
// edited: the user changed the values, so blank ones are unfilled inputs; a blank value loaded from the server is a real one.
// UI identity must survive row removal and stay out of JSON (dirty checks and API payloads).
const rowKey = Symbol('rowKey');
type FilterDraft = Filter & { [rowKey]: number; edited?: boolean };
type Draft = {
  [rowKey]: number;
  dataset_id: string;
  title?: string;
  chart?: ChartType;
  layout?: ReportSource['layout'];
  column_widths?: ReportSource['column_widths'];
  has_previous_period?: boolean;
  metrics: string[];
  group_by: string[];
  filters: FilterDraft[];
  rest: Omit<DatasetQuery, 'metrics' | 'group_by' | 'filters'>;
};

const MAX_SOURCES = 12;
const MAX_FILTERS = 20; // the server's limit per query
const PREVIEW_DELAY_MS = 600; // live preview waits this long after the last edit
const emptyDraft = (key: number): Draft => ({ [rowKey]: key, dataset_id: '', metrics: [], group_by: [], filters: [], rest: {} });
const newFilter = (f: FilterSpec, key: number): FilterDraft => ({ [rowKey]: key, field: f.name, op: f.ops?.[0] ?? 'eq', values: [''], edited: true });

function toDraft(s: ReportDefinition['sources'][number], key: number): Draft {
  const { metrics = [], group_by = [], filters = [], ...rest } = s.query;
  return {
    [rowKey]: key,
    dataset_id: s.dataset_id,
    ...(s.title ? { title: s.title } : {}),
    ...(s.chart ? { chart: s.chart } : {}),
    ...(s.layout ? { layout: s.layout } : {}),
    ...(s.column_widths ? { column_widths: s.column_widths } : {}),
    ...(s.has_previous_period ? { has_previous_period: true } : {}),
    metrics,
    group_by,
    filters: filters.map((f, i) => ({ ...f, [rowKey]: i })),
    rest,
  };
}

function toSource(d: Draft): ReportDefinition['sources'][number] {
  const query: DatasetQuery = { ...d.rest, metrics: d.metrics, group_by: d.group_by };
  const filters = d.filters.map(({ field, op, values, edited }) => ({ field, op, values: edited ? values.filter((v) => v !== '') : values })).filter((f) => f.values.length > 0);
  if (filters.length) query.filters = filters;
  // Sorting by a metric the user just removed would be refused (removed dimensions: see group_by); no metrics = all.
  if (d.rest.order_by && d.metrics.length) query.order_by = d.rest.order_by.filter((o) => d.metrics.includes(o.field) || d.group_by.includes(o.field));
  return {
    dataset_id: d.dataset_id,
    query,
    ...(d.title?.trim() ? { title: d.title.trim() } : {}),
    ...(d.chart ? { chart: d.chart } : {}),
    ...(d.layout ? { layout: d.layout } : {}),
    ...(d.column_widths && Object.keys(d.column_widths).length > 0 ? { column_widths: d.column_widths } : {}),
    ...(d.has_previous_period ? { has_previous_period: true } : {}),
  };
}

// The API speaks English only: the UI localizes by error code and shows the JSON pointer of a field error.
export function errorText(err: unknown, t: (k: string, o?: Record<string, unknown>) => string): string {
  const e = err as { code?: string; problem?: { errors?: { pointer?: string }[] } };
  const field = e?.problem?.errors?.[0]?.pointer;
  if (e?.code === 'validation_failed' && field) return t('error.invalidField', { field });
  if (e?.code === 'etag_mismatch') return t('error.conflict');
  if (e?.code === 'permission_denied') return t('error.forbidden');
  if (isApiError(err)) return coreErrorText(err, (key, opts) => t(key, { ns: 'core', ...opts }));
  return t('error.generic');
}

const SECTION_TITLE = 'text-[length:var(--wk-text-base)] font-semibold text-[var(--wk-fg)]';
const SUB_TITLE = 'text-[length:var(--wk-text-xs)] font-medium uppercase tracking-wide text-[var(--wk-muted-fg)]';

function FilterRow({
  id,
  n,
  specs,
  valueLabels,
  filter,
  label,
  onChange,
}: {
  id: string;
  n: number;
  specs: FilterSpec[];
  valueLabels?: Record<string, string>;
  filter: FilterDraft;
  label: (x?: { vi: string; en: string }) => string;
  onChange: (next: FilterDraft | null) => void;
}) {
  const { t } = useTranslation('reports');
  const spec = specs.find((f) => f.name === filter.field);
  const set = (k: number, v: string) => onChange({ ...filter, values: filter.values.map((x, m) => (m === k ? v : x)), edited: true });
  const name = t('builder.filterValue', { n });
  return (
    <div role="group" aria-label={t('builder.filter', { n })} className="grid grid-cols-[minmax(0,1fr)_auto] gap-2 sm:grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto]">
      <Select
        id={id}
        aria-label={t('builder.filter', { n })}
        value={filter.field}
        onChange={(e) => {
          const next = specs.find((f) => f.name === e.target.value);
          onChange(next ? newFilter(next, filter[rowKey]) : null);
        }}
      >
        <option value="">{t('builder.none')}</option>
        {specs.map((f) => (
          <option key={f.name} value={f.name}>
            {label(f.label)}
          </option>
        ))}
      </Select>
      <div className="col-span-2 row-start-2 min-w-0 space-y-1 sm:col-span-1 sm:row-start-auto">
        {filter.op !== 'eq' && <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t(`op.${filter.op}`)}</div>}
        {filter.values.map((v, k) =>
          spec?.values?.length ? (
            <Select key={k} aria-label={name} value={v} onChange={(e) => set(k, e.target.value)}>
              <option value="">{t('builder.pickValue')}</option>
              {spec.values.map((x) => (
                <option key={x} value={x}>
                  {valueLabels && Object.hasOwn(valueLabels, x) ? valueLabels[x] : x}
                </option>
              ))}
            </Select>
          ) : (
            <Input key={k} aria-label={name} placeholder={t('builder.enterValue')} value={v} maxLength={200} onChange={(e) => set(k, e.target.value)} />
          ),
        )}
      </div>
      <Button variant="ghost" size="icon" aria-label={t('builder.removeFilter', { n })} title={t('builder.removeFilter', { n })} onClick={() => onChange(null)}>
        <X className="h-4 w-4" aria-hidden />
      </Button>
    </div>
  );
}

function PreviewSkeleton({ label }: { label: string }) {
  return (
    <div role="status" aria-label={label} aria-busy="true" className="h-56 animate-pulse rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-4">
      <div className="h-3.5 w-1/3 rounded bg-[var(--wk-subtle)]" />
      <div className="mt-6 flex h-32 items-end gap-3">
        {[60, 85, 40, 70, 30].map((h) => (
          <div key={h} className="flex-1 rounded-t bg-[var(--wk-subtle)]" style={{ height: `${h}%` }} />
        ))}
      </div>
    </div>
  );
}

// One preview card: title row with the chart's view switch, like a dashboard widget.
function PreviewCard({ title, children }: { title: string; children: (toolbar: HTMLElement | null) => ReactNode }) {
  const [toolbar, setToolbar] = useState<HTMLElement | null>(null);
  return (
    <div className="min-w-0 rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)]">
      <div className="flex min-h-[44px] items-center justify-between gap-2 border-b border-[var(--wk-border)] px-3 py-2">
        <h4 className="min-w-0 truncate text-[length:var(--wk-text-sm)] font-semibold">{title}</h4>
        <div ref={setToolbar} className="shrink-0 empty:hidden" />
      </div>
      <div className="p-3">{children(toolbar)}</div>
    </div>
  );
}

type PreviewResult = { def: ReportDefinition; run: ReportRun };

export function ReportBuilder({ report, onDone }: { report?: Report; onDone: (id?: string) => void }) {
  const { t, i18n } = useTranslation('reports');
  const api = useReportsApi();
  const qc = useQueryClient();
  const lang = i18n.language === 'en' ? 'en' : 'vi';
  const [name, setName] = useState(report?.name ?? '');
  const [description, setDescription] = useState(report?.description ?? '');
  const [shared, setShared] = useState(report?.is_shared ?? false);
  const [chart, setChart] = useState<ReportDefinition['chart']>(report?.definition.chart ?? 'bar');
  const nextKey = useRef(-1); // Existing rows start at zero. New rows count down.
  const [drafts, setDrafts] = useState<Draft[]>(() => report ? report.definition.sources.map(toDraft) : [emptyDraft(0)]);
  const initialValues = useRef({
    name: report?.name ?? '',
    description: report?.description ?? '',
    shared: report?.is_shared ?? false,
    chart: report?.definition.chart ?? 'bar',
    drafts,
  });
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const datasets = useQuery({
    queryKey: ['reports', 'datasets'],
    queryFn: () => collectPages(
      (page_token) => api.GET('/reports/datasets', { query: { page_size: 200, page_token } }),
      Infinity,
    ),
  });
  const datasetRows = useMemo(() => datasets.data?.rows ?? [], [datasets.data]);
  const byID = useMemo(() => new Map(datasetRows.map((d) => [d.id, d] as const)), [datasetRows]);
  const label = (x?: { vi: string; en: string }) => (x ? x[lang] : '');
  const isDirty = JSON.stringify({ name, description, shared, chart, drafts }) !== JSON.stringify(initialValues.current);

  const definition = (): ReportDefinition => ({
    chart,
    ...(report?.definition.range_days ? { range_days: report.definition.range_days } : {}),
    sources: drafts.filter((d) => d.dataset_id).map(toSource),
  });
  const update = (i: number, patch: Partial<Draft>) => setDrafts((all) => all.map((d, j) => (j === i ? { ...d, ...patch } : d)));
  const pickDataset = (i: number, id: string) => {
    const ds = byID.get(id);
    update(i, { dataset_id: id, has_previous_period: undefined, metrics: ds?.metrics.slice(0, 1).map((m) => m.name) ?? [], group_by: ds?.dimensions.slice(0, 1).map((d) => d.name) ?? [], filters: [], rest: {} });
  };

  // Live preview: the unsaved definition runs (POST /reports:preview) a moment after the last edit; the previous
  // result stays on screen, dimmed, while the next one loads. The refresh button runs the current definition now.
  const defKey = JSON.stringify(definition());
  const hasSource = drafts.some((d) => d.dataset_id);
  const [previewKey, setPreviewKey] = useState<string | null>(null);
  useEffect(() => {
    if (!hasSource) return;
    const timer = setTimeout(() => setPreviewKey(defKey), PREVIEW_DELAY_MS);
    return () => clearTimeout(timer);
  }, [defKey, hasSource]);
  const preview = useQuery({
    queryKey: ['reports', 'builder-preview', previewKey],
    queryFn: async (): Promise<PreviewResult> => {
      const def = JSON.parse(previewKey as string) as ReportDefinition;
      return { def, run: await api.POST('/reports:preview', { body: { definition: def } }) };
    },
    enabled: hasSource && previewKey !== null,
    placeholderData: keepPreviousData,
    staleTime: 60_000,
    retry: false,
  });
  const runPreview = () => {
    if (previewKey === defKey) void preview.refetch();
    else setPreviewKey(defKey);
  };
  const previewPending = hasSource && (previewKey !== defKey || preview.isFetching);

  const save = async () => {
    setError(null);
    setSaving(true);
    try {
      const body = { name, description, is_shared: shared, definition: definition() };
      const saved = report
        ? await api.PATCH('/reports/{report_id}', { path: { report_id: report.id }, body, ifMatch: `"v${report.version}"` })
        : await api.POST('/reports', { body });
      await qc.invalidateQueries({ queryKey: ['reports'], predicate: (q) => q.queryKey[1] !== 'builder-preview' });
      onDone(saved.id);
    } catch (err) {
      setError(errorText(err, t));
    } finally {
      setSaving(false);
    }
  };
  const canSave = !saving && Boolean(name.trim()) && hasSource;

  const previewRef = useRef<HTMLElement>(null);
  const previewPanel = (
    <section ref={previewRef} tabIndex={-1} aria-labelledby="rep-preview-title" className="scroll-mt-20 space-y-3 xl:sticky xl:top-20 xl:self-start">
      <div className="flex items-center justify-between gap-2">
        <div className="min-w-0">
          <h3 id="rep-preview-title" className={SECTION_TITLE}>
            {t('builder.preview')}
          </h3>
          <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]" aria-live="polite">
            {!hasSource ? t('builder.previewIdle') : previewPending ? t('builder.previewUpdating') : t('builder.previewLive')}
          </p>
        </div>
        <Button
          variant="outline"
          size="icon"
          aria-label={t('builder.refreshPreview')}
          title={t('builder.refreshPreview')}
          disabled={!hasSource || preview.isFetching}
          onClick={runPreview}
        >
          <RefreshCw className={cn('h-4 w-4', preview.isFetching && 'animate-spin motion-reduce:animate-none')} aria-hidden />
        </Button>
      </div>
      {!hasSource ? (
        <div className="flex flex-col items-center gap-2 rounded-[var(--wk-r-3)] border border-dashed border-[var(--wk-border)] bg-[var(--wk-bg)] px-4 py-10 text-center text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
          <BarChart3 className="h-6 w-6" aria-hidden />
          {t('builder.previewEmpty')}
        </div>
      ) : preview.error && !preview.isFetching ? (
        <p role="alert" className="rounded-[var(--wk-r-2)] border border-[var(--wk-border)] p-3 text-[length:var(--wk-text-sm)] text-[var(--wk-danger)]">
          {errorText(preview.error, t)}
        </p>
      ) : !preview.data ? (
        <PreviewSkeleton label={t('builder.previewUpdating')} />
      ) : (
        <div
          data-testid="report-preview"
          aria-busy={previewPending || undefined}
          className={cn('grid gap-3 transition-opacity md:grid-cols-2 xl:grid-cols-1', previewPending && 'opacity-60')}
        >
          {preview.data.run.sources.map((s, i) => {
            const dataset = byID.get(s.dataset_id);
            const columnLabels = Object.fromEntries(
              [...(dataset?.dimensions ?? []), ...(dataset?.metrics ?? [])].map((field) => [field.name, label(field.label) || field.name]),
            );
            const src = preview.data.def.sources[i];
            const title = src?.title || label(s.title) || s.dataset_id;
            return (
              <PreviewCard key={`${s.dataset_id}-${i}`} title={title}>
                {(toolbar) => (
                  <ReportChart
                    source={s}
                    chart={(src?.chart ?? preview.data.run.chart) as ChartType}
                    title={title}
                    columnLabels={columnLabels}
                    valueLabels={datasetValueLabels(dataset, lang)}
                    toolbarTarget={toolbar}
                  />
                )}
              </PreviewCard>
            );
          })}
        </div>
      )}
    </section>
  );

  return (
    <div data-testid="report-builder">
      <FormPage
        title={report ? t('builder.editTitle') : t('builder.newTitle')}
        headingLevel={2}
        isDirty={isDirty}
        isSubmitting={saving}
        submitLabel={t('builder.save')}
        submitDisabled={!canSave}
        stickyFooter
        onCancel={() => onDone()}
        onSubmit={(event) => {
          event.preventDefault();
          if (canSave) void save();
        }}
        footerStart={
          <>
            <Button
              variant="outline"
              className="xl:hidden"
              onClick={() => {
                previewRef.current?.focus({ preventScroll: true });
                previewRef.current?.scrollIntoView({ block: 'start' });
              }}
            >
              {t('builder.preview')}
            </Button>
            {error && <p role="alert" className="text-[length:var(--wk-text-sm)] text-[var(--wk-danger)]">{error}</p>}
          </>
        }
      >
        <DataRegion
          compact
          isLoading={datasets.isLoading}
          error={datasets.error}
          isEmpty={!datasets.isLoading && !datasets.error && datasetRows.length === 0}
          emptyTitle={t('builder.noDatasets')}
          onRetry={() => void datasets.refetch()}
        >
          <></>
        </DataRegion>
        <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,26rem)]">
          <div className="min-w-0 space-y-6">
            <section aria-labelledby="rep-general" className="space-y-3">
              <h3 id="rep-general" className={SECTION_TITLE}>
                {t('builder.general')}
              </h3>
              <div className="grid gap-3 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
                <div className="space-y-1">
                  <Label htmlFor="rep-name">{t('builder.name')}</Label>
                  <Input id="rep-name" value={name} maxLength={120} placeholder={t('builder.namePlaceholder')} onChange={(e) => setName(e.target.value)} />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="rep-chart">{t('builder.chart')}</Label>
                  <Select id="rep-chart" value={chart} onChange={(e) => setChart(e.target.value as ReportDefinition['chart'])}>
                    {(['table', 'bar', 'line', 'area', 'donut', 'kpi'] as const).map((c) => (
                      <option key={c} value={c}>
                        {t(`chart.${c}`)}
                      </option>
                    ))}
                  </Select>
                </div>
                <div className="space-y-1 md:col-span-2">
                  <Label htmlFor="rep-desc">{t('builder.description')}</Label>
                  <Textarea id="rep-desc" value={description} maxLength={500} rows={2} onChange={(e) => setDescription(e.target.value)} />
                </div>
                <div className="flex items-start gap-3 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] p-3 md:col-span-2">
                  <Switch id="rep-shared" aria-describedby="rep-shared-hint" checked={shared} onCheckedChange={setShared} aria-label={t('builder.shared')} />
                  <div className="min-w-0">
                    <Label htmlFor="rep-shared">{t('builder.shared')}</Label>
                    <p id="rep-shared-hint" className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('builder.sharedHint')}</p>
                  </div>
                </div>
              </div>
            </section>

            <section aria-labelledby="rep-sources" className="space-y-3">
              <div className="flex items-baseline justify-between gap-2">
                <div className="min-w-0">
                  <h3 id="rep-sources" className={SECTION_TITLE}>
                    {t('builder.sources')}
                  </h3>
                  <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('builder.sourcesHint')}</p>
                </div>
                <span className="shrink-0 text-[length:var(--wk-text-xs)] tabular-nums text-[var(--wk-muted-fg)]">
                  {drafts.length}/{MAX_SOURCES}
                </span>
              </div>
              {drafts.map((d, i) => {
                const ds = byID.get(d.dataset_id);
                const valueLabels = datasetValueLabels(ds, lang);
                const heading = t('builder.source', { n: i + 1 });
                return (
                  <div
                    key={d[rowKey]}
                    role="group"
                    aria-label={heading}
                    data-testid={`source-${i}`}
                    className="rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)]"
                  >
                    <div className="flex items-center gap-2 border-b border-[var(--wk-border)] px-3 py-2">
                      <span
                        aria-hidden
                        className="grid h-6 w-6 shrink-0 place-items-center rounded-full bg-[var(--wk-subtle)] text-[length:var(--wk-text-xs)] font-semibold tabular-nums"
                      >
                        {i + 1}
                      </span>
                      <span className="min-w-0 flex-1 truncate text-[length:var(--wk-text-sm)] font-medium">
                        {d.title?.trim() || (ds ? label(ds.title) : heading)}
                      </span>
                      {drafts.length > 1 && (
                        <Button
                          variant="ghost"
                          size="icon"
                          aria-label={t('builder.removeSource', { n: i + 1 })}
                          title={t('builder.removeSource', { n: i + 1 })}
                          onClick={() => setDrafts((all) => all.filter((_, j) => j !== i))}
                        >
                          <Trash2 className="h-4 w-4" aria-hidden />
                        </Button>
                      )}
                    </div>
                    <div className="space-y-4 p-3">
                      <div className="grid gap-3 md:grid-cols-2">
                        <div className="space-y-1 md:col-span-2">
                          <Label htmlFor={`ds-${i}`}>{t('builder.dataset')}</Label>
                          <Select id={`ds-${i}`} value={d.dataset_id} onChange={(e) => pickDataset(i, e.target.value)}>
                            <option value="">{t('builder.pickDataset')}</option>
                            {datasetRows.map((x: Dataset) => (
                              <option key={x.id} value={x.id}>
                                {label(x.title)}
                              </option>
                            ))}
                          </Select>
                        </div>
                        {ds && (
                          <>
                            <div className="space-y-1">
                              <Label htmlFor={`wt-${i}`}>{t('builder.widgetTitle')}</Label>
                              <Input
                                id={`wt-${i}`}
                                value={d.title ?? ''}
                                maxLength={120}
                                placeholder={label(ds.title)}
                                onChange={(e) => update(i, { title: e.target.value || undefined })}
                              />
                            </div>
                            <div className="space-y-1">
                              <Label htmlFor={`wc-${i}`}>{t('builder.widgetChart')}</Label>
                              <Select
                                id={`wc-${i}`}
                                value={d.chart ?? ''}
                                onChange={(e) => update(i, { chart: (e.target.value || undefined) as ChartType | undefined })}
                              >
                                <option value="">{t('builder.inheritChart')}</option>
                                {(['kpi', 'bar', 'line', 'area', 'donut', 'table'] as const).map((c) => (
                                  <option key={c} value={c}>
                                    {t(`chart.${c}`)}
                                  </option>
                                ))}
                              </Select>
                            </div>
                            {ds.time_dimension && (
                              <label className="flex items-start gap-2 text-[length:var(--wk-text-sm)] md:col-span-2">
                                <Checkbox
                                  className="mt-0.5"
                                  checked={Boolean(d.has_previous_period)}
                                  onChange={(e) => update(i, { has_previous_period: e.target.checked || undefined })}
                                />
                                <span>
                                  {t('builder.comparePrevious')}
                                  <span className="block text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('builder.comparePreviousHint')}</span>
                                </span>
                              </label>
                            )}
                          </>
                        )}
                      </div>
                      {ds && (
                        <>
                          <div role="group" aria-label={t('builder.metrics')} className="space-y-2">
                            <div className={SUB_TITLE}>{t('builder.metrics')}</div>
                            <div className="flex flex-wrap gap-2">
                              {ds.metrics.map((m) => (
                                <label
                                  key={m.name}
                                  className="flex cursor-pointer items-center gap-2 rounded-full border border-[var(--wk-border)] px-3 py-1 text-[length:var(--wk-text-sm)] transition-colors hover:bg-[var(--wk-subtle)] has-[:checked]:border-[var(--wk-primary)] has-[:checked]:bg-[color-mix(in_srgb,var(--wk-primary)_8%,transparent)] has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-[var(--wk-focus)]"
                                >
                                  <Checkbox
                                    checked={d.metrics.includes(m.name)}
                                    onChange={(e) =>
                                      update(i, { metrics: e.target.checked ? [...d.metrics, m.name] : d.metrics.filter((x) => x !== m.name) })
                                    }
                                  />
                                  {label(m.label)}
                                </label>
                              ))}
                            </div>
                          </div>
                          <div className="grid gap-3 sm:grid-cols-2">
                            {[0, 1].map((g) => {
                              const other = d.group_by[g === 0 ? 1 : 0];
                              return (
                                <div key={g} className="space-y-1">
                                  <Label htmlFor={`gb-${i}-${g}`}>{t('builder.groupBy', { n: g + 1 })}</Label>
                                  <Select
                                    id={`gb-${i}-${g}`}
                                    value={d.group_by[g] ?? ''}
                                    onChange={(e) => {
                                      const next = [...d.group_by];
                                      next[g] = e.target.value;
                                      const dedup = [...new Set(next.filter(Boolean))];
                                      const gone = d.group_by.filter((x) => !dedup.includes(x));
                                      const rest = d.rest.order_by ? { ...d.rest, order_by: d.rest.order_by.filter((o) => !gone.includes(o.field)) } : d.rest;
                                      update(i, { group_by: dedup, rest });
                                    }}
                                  >
                                    <option value="">{t('builder.none')}</option>
                                    {ds.dimensions.map((x) => (
                                      <option key={x.name} value={x.name} disabled={Boolean(other && other === x.name)}>
                                        {label(x.label)}
                                      </option>
                                    ))}
                                  </Select>
                                </div>
                              );
                            })}
                          </div>
                          {ds.filters.length > 0 && (
                            <div className="space-y-2">
                              <div className={SUB_TITLE}>{t('builder.filters')}</div>
                              {d.filters.map((f, k) => (
                                <FilterRow
                                  key={f[rowKey]}
                                  id={`ff-${i}-${k}`}
                                  n={k + 1}
                                  specs={ds.filters}
                                  valueLabels={valueLabels[f.field]}
                                  filter={f}
                                  label={label}
                                  onChange={(next) => update(i, { filters: next ? d.filters.map((x, m) => (m === k ? next : x)) : d.filters.filter((_, m) => m !== k) })}
                                />
                              ))}
                              {d.filters.length < MAX_FILTERS && (
                                <Button variant="ghost" size="sm" onClick={() => update(i, { filters: [...d.filters, newFilter(ds.filters[0] as FilterSpec, nextKey.current--)] })}>
                                  <Plus className="h-4 w-4" aria-hidden />
                                  {t('builder.addFilter')}
                                </Button>
                              )}
                            </div>
                          )}
                        </>
                      )}
                    </div>
                  </div>
                );
              })}
              {drafts.length < MAX_SOURCES && (
                <button
                  type="button"
                  onClick={() => {
                    const draft = emptyDraft(nextKey.current--);
                    setDrafts((all) => [...all, draft]);
                  }}
                  className="flex w-full items-center justify-center gap-2 rounded-[var(--wk-r-3)] border border-dashed border-[var(--wk-border)] px-3 py-3 text-[length:var(--wk-text-sm)] font-medium text-[var(--wk-muted-fg)] transition-colors hover:border-[var(--wk-primary)] hover:text-[var(--wk-primary)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
                >
                  <Plus className="h-4 w-4" aria-hidden />
                  {t('builder.addSource')}
                </button>
              )}
            </section>
          </div>
          {previewPanel}
        </div>
      </FormPage>
    </div>
  );
}
