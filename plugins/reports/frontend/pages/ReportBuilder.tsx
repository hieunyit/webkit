import { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Button, Card, CardContent, CardHeader, CardTitle, Checkbox, Input, Label, Select, Textarea } from '@hieunyit/webkit-ui';
import { useReportsApi, type Dataset, type DatasetQuery, type Report, type ReportDefinition, type ReportRun } from '../api/client';
import { ReportChart } from './ReportChart';

// Report builder: name + chart type + 1-4 sources. Each source: pick a dataset (GET /reports/datasets, already
// narrowed to what the viewer may query), then its metrics, up to two group-by dimensions and one filter. Preview
// runs the unsaved definition (POST /reports:preview); Save creates or updates (PATCH with If-Match).

type Filter = NonNullable<DatasetQuery['filters']>[number];
type Draft = { dataset_id: string; metrics: string[]; group_by: string[]; filter: Filter | null };

const MAX_SOURCES = 4;
const emptyDraft = (): Draft => ({ dataset_id: '', metrics: [], group_by: [], filter: null });

function toDraft(s: ReportDefinition['sources'][number]): Draft {
  return { dataset_id: s.dataset_id, metrics: s.query.metrics ?? [], group_by: s.query.group_by ?? [], filter: s.query.filters?.[0] ?? null };
}

function toSource(d: Draft): ReportDefinition['sources'][number] {
  const query: DatasetQuery = { metrics: d.metrics, group_by: d.group_by };
  if (d.filter && d.filter.values.some((v) => v !== '')) query.filters = [{ ...d.filter, values: d.filter.values.filter((v) => v !== '') }];
  return { dataset_id: d.dataset_id, query };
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
  const [drafts, setDrafts] = useState<Draft[]>(report ? report.definition.sources.map(toDraft) : [emptyDraft()]);
  const [preview, setPreview] = useState<ReportRun | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const datasets = useQuery({
    queryKey: ['reports', 'datasets'],
    queryFn: async () => (await api.GET('/reports/datasets', { query: { page_size: 200 } })).items,
  });
  const byID = useMemo(() => new Map((datasets.data ?? []).map((d) => [d.id, d] as const)), [datasets.data]);
  const label = (x?: { vi: string; en: string }) => (x ? x[lang] : '');
  const timeRanged = drafts.some((d) => byID.get(d.dataset_id)?.time_dimension);

  const definition = (): ReportDefinition => ({
    chart,
    ...(rangeDays > 0 ? { range_days: rangeDays } : {}),
    sources: drafts.filter((d) => d.dataset_id).map(toSource),
  });
  const update = (i: number, patch: Partial<Draft>) => setDrafts((all) => all.map((d, j) => (j === i ? { ...d, ...patch } : d)));
  const pickDataset = (i: number, id: string) => {
    const ds = byID.get(id);
    update(i, { dataset_id: id, metrics: ds?.metrics.slice(0, 1).map((m) => m.name) ?? [], group_by: ds?.dimensions.slice(0, 1).map((d) => d.name) ?? [], filter: null });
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
    }
  };

  return (
    <Card data-testid="report-builder">
      <CardHeader>
        <CardTitle>{report ? t('builder.editTitle') : t('builder.newTitle')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="grid gap-3 md:grid-cols-2">
          <div className="space-y-1">
            <Label htmlFor="rep-name">{t('builder.name')}</Label>
            <Input id="rep-name" value={name} maxLength={120} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="space-y-1">
            <Label htmlFor="rep-chart">{t('builder.chart')}</Label>
            <Select id="rep-chart" value={chart} onChange={(e) => setChart(e.target.value as ReportDefinition['chart'])}>
              {(['table', 'bar', 'line'] as const).map((c) => (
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
              <Input id="rep-range" type="number" min={0} max={366} value={rangeDays} onChange={(e) => setRangeDays(Number(e.target.value) || 0)} />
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
                    {(datasets.data ?? []).map((x: Dataset) => (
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
                    {[0, 1].map((g) => (
                      <div key={g} className="space-y-1">
                        <Label htmlFor={`gb-${i}-${g}`}>{t('builder.groupBy', { n: g + 1 })}</Label>
                        <Select
                          id={`gb-${i}-${g}`}
                          value={d.group_by[g] ?? ''}
                          onChange={(e) => {
                            const next = [...d.group_by];
                            next[g] = e.target.value;
                            update(i, { group_by: next.filter(Boolean) });
                          }}
                        >
                          <option value="">{t('builder.none')}</option>
                          {ds.dimensions.map((x) => (
                            <option key={x.name} value={x.name}>
                              {label(x.label)}
                            </option>
                          ))}
                        </Select>
                      </div>
                    ))}
                  </div>
                  {ds.filters.length > 0 && (
                    <div className="space-y-1">
                      <Label htmlFor={`ff-${i}`}>{t('builder.filter')}</Label>
                      <Select
                        id={`ff-${i}`}
                        value={d.filter?.field ?? ''}
                        onChange={(e) => update(i, { filter: e.target.value ? { field: e.target.value, op: 'eq', values: [''] } : null })}
                      >
                        <option value="">{t('builder.none')}</option>
                        {ds.filters.map((f) => (
                          <option key={f.name} value={f.name}>
                            {label(f.label)}
                          </option>
                        ))}
                      </Select>
                      {d.filter &&
                        (() => {
                          const spec = ds.filters.find((f) => f.name === d.filter?.field);
                          const set = (v: string) => update(i, { filter: { ...(d.filter as Filter), values: [v] } });
                          return spec?.values?.length ? (
                            <Select aria-label={t('builder.filterValue')} value={d.filter.values[0] ?? ''} onChange={(e) => set(e.target.value)}>
                              <option value="">{t('builder.pickValue')}</option>
                              {spec.values.map((v) => (
                                <option key={v} value={v}>
                                  {v}
                                </option>
                              ))}
                            </Select>
                          ) : (
                            <Input aria-label={t('builder.filterValue')} value={d.filter.values[0] ?? ''} maxLength={200} onChange={(e) => set(e.target.value)} />
                          );
                        })()}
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
        <div className="flex flex-wrap gap-2">
          <Button variant="secondary" onClick={runPreview} disabled={busy || !drafts.some((d) => d.dataset_id)}>
            {t('builder.preview')}
          </Button>
          <Button onClick={save} disabled={busy || !name.trim() || !drafts.some((d) => d.dataset_id)}>
            {t('builder.save')}
          </Button>
          <Button variant="ghost" onClick={() => onDone()}>
            {t('builder.cancel')}
          </Button>
        </div>
        {preview && (
          <div className="grid gap-4 md:grid-cols-2" data-testid="report-preview">
            {preview.sources.map((s, i) => (
              <div key={i} className="space-y-2">
                <h3 className="text-[length:var(--wk-text-sm)] font-semibold">{label(s.title) || s.dataset_id}</h3>
                <ReportChart source={s} chart={preview.chart} title={label(s.title) || s.dataset_id} />
              </div>
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  );
}
