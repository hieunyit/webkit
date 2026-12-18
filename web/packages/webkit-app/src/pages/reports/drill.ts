import type { DashboardFilter } from './DashboardFilters';
import type { Dataset, ReportSource, SourceResult } from './types';

/** Where a result row drills down to: an app path and its search parameters. */
export type DrillTarget = { to: string; search: Record<string, string> };

type Cell = string | number | boolean | null;

/**
 * Timestamp params are the exact UTC bucket [from, to): `from` is the first instant of the bucket and `to` its last
 * microsecond, because the audit filter's upper bound is inclusive (events are stored with microsecond precision).
 */
const startParam = (ms: number) => new Date(ms).toISOString();
const endParam = (endExclusiveMs: number) => new Date(endExclusiveMs - 1).toISOString().replace('Z', '999Z');
const DAY_MS = 86_400_000;
const DAY = /^\d{4}-\d{2}-\d{2}$/;

/**
 * Builds, for one result, the drill-down of each row (Dataset.drill_down): the page listing the records the row counts.
 * A row is drillable only when the page can show exactly those records: every dimension of the row and every filter of
 * the query (the source's own and the dashboard's) must map to a page parameter, with a single value. Otherwise the
 * function returns undefined for that row rather than a link to a wider list.
 */
export function drillTargets(
  dataset: Dataset | undefined,
  source: Pick<ReportSource, 'query'> | undefined,
  result: SourceResult,
  dashboardFilters: DashboardFilter[] = [],
): ((rowIndex: number) => DrillTarget | undefined) | undefined {
  const d = dataset?.drill_down;
  if (!d || result.error) return undefined;
  const paramsOf = (dimension: string) => d.params.filter((p) => p.dimension === dimension).map((p) => p.param);

  const base: Record<string, string> = { ...(d.query ?? {}) };
  // The window is [start_at, end_at) in UTC: pass its exact instants, not days (the page filters local days).
  if (result.start_at && d.from_param) base[d.from_param] = startParam(Date.parse(result.start_at));
  if (result.end_at && d.to_param) base[d.to_param] = endParam(Date.parse(result.end_at));

  const ignored = new Set(result.ignored_filters ?? []);
  const filters = [
    ...(source?.query?.filters ?? []).map((f) => ({ field: f.field, op: f.op, values: f.values })),
    ...dashboardFilters.filter((f) => !ignored.has(f.field)).map((f) => ({ field: f.field, op: 'eq', values: f.values })),
  ];
  const filtered: Record<string, string> = {};
  for (const f of filters) {
    const params = paramsOf(f.field);
    const single = f.values.length === 1 && (f.op === 'eq' || f.op === 'in');
    if (params.length === 0 || !single) return undefined;
    const v = String(f.values[0]);
    // Two filters on one field with different values match nothing: no page lists that.
    if (f.field in filtered && filtered[f.field] !== v) return undefined;
    filtered[f.field] = v;
    for (const p of params) base[p] = v;
  }

  const columns = result.columns ?? [];
  const dims = columns.map((c, i) => ({ c, i })).filter(({ c }) => c.role === 'dimension');
  if (dims.some(({ c }) => paramsOf(c.name).length === 0)) return undefined;
  const rows = (result.rows ?? []) as Cell[][];

  return (rowIndex) => {
    const row = rows[rowIndex];
    if (!row) return undefined;
    const search = { ...base };
    for (const { c, i } of dims) {
      const v = row[i];
      if (v === null || v === undefined || v === '') return undefined;
      for (const p of paramsOf(c.name)) {
        const day = DAY.test(String(v)) ? Date.parse(`${v}T00:00:00Z`) : NaN;
        // A UTC day bucket: its exact range, whichever of from/to the page parameter is.
        if (!Number.isNaN(day) && p === d.from_param) search[p] = startParam(day);
        else if (!Number.isNaN(day) && p === d.to_param) search[p] = endParam(day + DAY_MS);
        else search[p] = String(v);
      }
    }
    return { to: d.path, search };
  };
}
