import { useMemo, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { collectPages } from '@hieunyit/webkit-core';
import { Button, Checkbox, DataRegion, FormPage, Input, Label, Select, Textarea } from '@hieunyit/webkit-ui';
import { useReportsApi, type Dataset, type DatasetQuery, type Report, type ReportDefinition, type ReportRun } from '../api/client';
import { ReportChart } from './ReportChart';

// Report builder: name + chart type + 1-4 sources. Each source: pick a dataset (GET /reports/datasets, already
// narrowed to what the viewer may query), then its metrics, up to two group-by dimensions and its filters. Preview
// runs the unsaved definition (POST /reports:preview); Save creates or updates (PATCH with If-Match). PATCH replaces
// the whole definition, so a draft keeps every query field it does not edit (time range, limit, order, row level).

import type { ChartType, ReportSource } from '../api/client';

type Filter = NonNullable<DatasetQuery['filters']>[number];
type FilterSpec = Dataset['filters'][number];
// edited: the user changed the values, so blank ones are unfilled inputs; a blank value loaded from the server is a real one.
type FilterDraft = Filter & { edited?: boolean };
type Draft = {
  dataset_id: string;
  title?: string;
  chart?: ChartType;
  layout?: ReportSource['layout'];
  column_widths?: ReportSource['column_widths'];
  metrics: string[];
  group_by: string[];
  filters: FilterDraft[];
  rest: Omit<DatasetQuery, 'metrics' | 'group_by' | 'filters'>;
};

const MAX_SOURCES = 12;
const MAX_FILTERS = 20; // the server's limit per query
const emptyDraft = (): Draft => ({ dataset_id: '', metrics: [], group_by: [], filters: [], rest: {} });
const newFilter = (f: FilterSpec): FilterDraft => ({ field: f.name, op: f.ops?.[0] ?? 'eq', values: [''], edited: true });

function toDraft(s: ReportDefinition['sources'][number]): Draft {
  const { metrics = [], group_by = [], filters = [], ...rest } = s.query;
  return {
    dataset_id: s.dataset_id,
    ...(s.title ? { title: s.title } : {}),
    ...(s.chart ? { chart: s.chart } : {}),
    ...(s.layout ? { layout: s.layout } : {}),
    ...(s.column_widths ? { column_widths: s.column_widths } : {}),
    metrics,
    group_by,
    filters,
    rest,
  };
}

function toSource(d: Draft): ReportDefinition['sources'][number] {
  const query: DatasetQuery = { ...d.rest, metrics: d.metrics, group_by: d.group_by };
  const filters = d.filters.map(({ edited, ...f }) => (edited ? { ...f, values: f.values.filter((v) => v !== '') } : f)).filter((f) => f.values.length > 0);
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
  };
}

// The API speaks English only: the UI localizes by error code and shows the JSON pointer of a field error.
export function errorText(err: unknown, t: (k: string, o?: Record<string, unknown>) => string): string {
  const e = err as { code?: string; problem?: { errors?: { pointer?: string }[] } };
  const field = e?.problem?.errors?.[0]?.pointer;
  if (e?.code === 'validation_failed' && field) return t('error.invalidField', { field });
  if (e?.code === 'etag_mismatch') return t('error.conflict');
  if (e?.code === 'permission_denied') return t('error.forbidden');
  return t('error.generic');
}

function FilterRow({
  id,
  n,
  specs,
  filter,
  label,
  onChange,
}: {
  id: string;
  n: number;
  specs: FilterSpec[];
  filter: FilterDraft;
  label: (x?: { vi: string; en: string }) => string;
  onChange: (next: FilterDraft | null) => void;
}) {
  const { t } = useTranslation('reports');
  const spec = specs.find((f) => f.name === filter.field);
  const set = (k: number, v: string) => onChange({ ...filter, values: filter.values.map((x, m) => (m === k ? v : x)), edited: true });
  const name = t('builder.filterValue', { n });
  return (
    <div role="group" aria-label={t('builder.filter', { n })} className="space-y-1">
      <Label htmlFor={id}>{t('builder.filter', { n })}</Label>
      <Select
        id={id}
        value={filter.field}
        onChange={(e) => {
          const next = specs.find((f) => f.name === e.target.value);
          onChange(next ? newFilter(next) : null);
        }}
      >
        <option value="">{t('builder.none')}</option>
        {specs.map((f) => (
          <option key={f.name} value={f.name}>
            {label(f.label)}
          </option>
        ))}
      </Select>
      {filter.op !== 'eq' && <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t(`op.${filter.op}`)}</div>}
      {filter.values.map((v, k) =>
        spec?.values?.length ? (
          <Select key={k} aria-label={name} value={v} onChange={(e) => set(k, e.target.value)}>
            <option value="">{t('builder.pickValue')}</option>
            {spec.values.map((x) => (
              <option key={x} value={x}>
                {x}
              </option>
            ))}
          </Select>
        ) : (
          <Input key={k} aria-label={name} value={v} maxLength={200} onChange={(e) => set(k, e.target.value)} />
        ),
      )}
    </div>
  );
}

export function ReportBuilder({ report, onDone }: { report?: Report; onDone: (id?: string) => void }) {
  const { t, i18n } = useTranslation('reports');
  const api = useReportsApi();
  const qc = useQueryClient();
  const lang = i18n.language === 'en' ? 'en' : 'vi';
  const [name, setName] = useState(report?.name ?? '');
  const [description, setDescription] = useState(report?.description ?? '');
  const [shared, setShared] = useState(report?.is_shared ?? false);
  const [chart, setChart] = useState<ReportDefinition['chart']>(report?.definition.chart ?? 'bar');
  const [rangeDays, setRangeDays] = useState<number>(report?.definition.range_days ?? 0);
  const initialDrafts = report ? report.definition.sources.map(toDraft) : [emptyDraft()];
  const [drafts, setDrafts] = useState<Draft[]>(initialDrafts);
  const initialValues = useRef({
    name: report?.name ?? '',
    description: report?.description ?? '',
    shared: report?.is_shared ?? false,
    chart: report?.definition.chart ?? 'bar',
    rangeDays: report?.definition.range_days ?? 0,
    drafts: initialDrafts,
  });
  const [preview, setPreview] = useState<ReportRun | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [saving, setSaving] = useState(false);

  const datasets = useQuery({
    queryKey: ['reports', 'datasets'],
    queryFn: () => collectPages(
      (page_token) => api.GET('/reports/datasets', { query: { page_size: 200, page_token } }),
      Infinity,
    ),
  });
  const datasetRows = datasets.data?.rows ?? [];
  const byID = useMemo(() => new Map(datasetRows.map((d) => [d.id, d] as const)), [datasetRows]);
  const label = (x?: { vi: string; en: string }) => (x ? x[lang] : '');
  const timeRanged = drafts.some((d) => byID.get(d.dataset_id)?.time_dimension);
  const isDirty = JSON.stringify({ name, description, shared, chart, rangeDays, drafts }) !== JSON.stringify(initialValues.current);

  const definition = (): ReportDefinition => ({
    chart,
    ...(rangeDays > 0 ? { range_days: rangeDays } : {}),
    sources: drafts.filter((d) => d.dataset_id).map(toSource),
  });
  const update = (i: number, patch: Partial<Draft>) => setDrafts((all) => all.map((d, j) => (j === i ? { ...d, ...patch } : d)));
  const pickDataset = (i: number, id: string) => {
    const ds = byID.get(id);
    update(i, { dataset_id: id, metrics: ds?.metrics.slice(0, 1).map((m) => m.name) ?? [], group_by: ds?.dimensions.slice(0, 1).map((d) => d.name) ?? [], filters: [], rest: {} });
  };

  const runPreview = async () => {
    setError(null);
    setBusy(true);
    try {
      setPreview(await api.POST('/reports:preview', { body: { definition: definition() } }));
    } catch (err) {
      setError(errorText(err, t));
    } finally {
      setBusy(false);
    }
  };
  const save = async () => {
    setError(null);
    setBusy(true);
    setSaving(true);
    try {
      const body = { name, description, is_shared: shared, definition: definition() };
      const saved = report
        ? await api.PATCH('/reports/{report_id}', { path: { report_id: report.id }, body, ifMatch: `"v${report.version}"` })
        : await api.POST('/reports', { body });
      await qc.invalidateQueries({ queryKey: ['reports'] });
      onDone(saved.id);
    } catch (err) {
      setError(errorText(err, t));
    } finally {
      setBusy(false);
      setSaving(false);
    }
  };

  return (
    <div data-testid="report-builder">
      <FormPage
        title={report ? t('builder.editTitle') : t('builder.newTitle')}
        headingLevel={2}
        isDirty={isDirty}
        isSubmitting={saving}
        submitLabel={t('builder.save')}
        submitDisabled={busy || !name.trim() || !drafts.some((d) => d.dataset_id)}
        onCancel={() => onDone()}
        onSubmit={(event) => {
          event.preventDefault();
          if (!busy && name.trim() && drafts.some((d) => d.dataset_id)) void save();
        }}
        footerStart={(
          <Button variant="secondary" onClick={runPreview} disabled={busy || !drafts.some((d) => d.dataset_id)}>
            {t('builder.preview')}
          </Button>
        )}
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
        <div className="grid gap-3 md:grid-cols-2">
          <div className="space-y-1">
            <Label htmlFor="rep-name">{t('builder.name')}</Label>
            <Input id="rep-name" value={name} maxLength={120} onChange={(e) => setName(e.target.value)} />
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
          {timeRanged && (
            <div className="space-y-1">
              <Label htmlFor="rep-range">{t('builder.rangeDays')}</Label>
              <Select id="rep-range" value={String(rangeDays)} onChange={(e) => setRangeDays(Number(e.target.value) || 0)}>
                <option value="0">{t('dashboard.rangeDefault')}</option>
                {[7, 30, 90, 365].map((days) => (
                  <option key={days} value={String(days)}>{t('dashboard.rangeDaysOption', { days })}</option>
                ))}
              </Select>
              <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('builder.rangeDaysHint')}</p>
            </div>
          )}
          <label className="flex items-center gap-2 text-[length:var(--wk-text-sm)]">
            <Checkbox checked={shared} onChange={(e) => setShared(e.target.checked)} />
            {t('builder.shared')}
          </label>
        </div>

        {drafts.map((d, i) => {
          const ds = byID.get(d.dataset_id);
          return (
            <fieldset key={i} className="space-y-3 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] p-3" data-testid={`source-${i}`}>
              <legend className="px-1 text-[length:var(--wk-text-sm)] font-semibold">{t('builder.source', { n: i + 1 })}</legend>
              <div className="flex items-end gap-2">
                <div className="flex-1 space-y-1">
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
                {drafts.length > 1 && (
                  <Button variant="ghost" onClick={() => setDrafts((all) => all.filter((_, j) => j !== i))}>
                    {t('builder.removeSource')}
                  </Button>
                )}
              </div>
              {ds && (
                <div className="grid gap-3 md:grid-cols-2">
                  <div className="space-y-1">
                    <Label htmlFor={`wt-${i}`}>{t('builder.widgetTitle')}</Label>
                    <Input
                      id={`wt-${i}`}
                      value={d.title ?? ''}
                      maxLength={120}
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
                </div>
              )}
              {ds && (
                <div className="grid gap-3 md:grid-cols-3">
                  <div role="group" aria-label={t('builder.metrics')} className="space-y-1">
                    <div className="text-[length:var(--wk-text-sm)] font-medium">{t('builder.metrics')}</div>
                    {ds.metrics.map((m) => (
                      <label key={m.name} className="flex items-center gap-2 text-[length:var(--wk-text-sm)]">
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
                  <div className="space-y-1">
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
                      {d.filters.map((f, k) => (
                        <FilterRow
                          key={k}
                          id={`ff-${i}-${k}`}
                          n={k + 1}
                          specs={ds.filters}
                          filter={f}
                          label={label}
                          onChange={(next) => update(i, { filters: next ? d.filters.map((x, m) => (m === k ? next : x)) : d.filters.filter((_, m) => m !== k) })}
                        />
                      ))}
                      {d.filters.length < MAX_FILTERS && (
                        <Button variant="ghost" size="sm" onClick={() => update(i, { filters: [...d.filters, newFilter(ds.filters[0] as FilterSpec)] })}>
                          {t('builder.addFilter')}
                        </Button>
                      )}
                    </div>
                  )}
                </div>
              )}
            </fieldset>
          );
        })}
        {drafts.length < MAX_SOURCES && (
          <Button variant="secondary" onClick={() => setDrafts((all) => [...all, emptyDraft()])}>
            {t('builder.addSource')}
          </Button>
        )}

        {error && (
          <p role="alert" className="text-[length:var(--wk-text-sm)] text-[var(--wk-danger)]">
            {error}
          </p>
        )}
        {preview && (
          <div className="grid gap-4 md:grid-cols-2" data-testid="report-preview">
            {preview.sources.map((s, i) => {
              const dataset = byID.get(s.dataset_id);
              const columnLabels = Object.fromEntries(
                [...(dataset?.dimensions ?? []), ...(dataset?.metrics ?? [])].map((field) => [field.name, label(field.label) || field.name]),
              );
              const srcDraft = drafts.filter((d) => d.dataset_id)[i];
              const title = srcDraft?.title || label(s.title) || s.dataset_id;
              return (
                <div key={`${s.dataset_id}-${i}`} className="space-y-2">
                  <h3 className="text-[length:var(--wk-text-sm)] font-semibold">{title}</h3>
                  <ReportChart source={s} chart={(srcDraft?.chart ?? preview.chart) as ChartType} title={title} columnLabels={columnLabels} />
                </div>
              );
            })}
          </div>
        )}
      </FormPage>
    </div>
  );
}
