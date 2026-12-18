import type { DashboardFilter } from './DashboardFilters';
import type { Dataset, ReportSource, SourceResult } from './types';

/** Where a result row drills down to: an app path and its search parameters. */
export type DrillTarget = { to: string; search: Record<string, string> };

type Cell = string | number | boolean | null;

/**
 * Timestamp params are the half-open window [from, to) as RFC 3339 instants: `to` is the first instant after the window
 * (end-exclusive), so no fractional second is lost and the page sends it as occurred_until.
 */
const iso = (ms: number) => new Date(ms).toISOString();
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
  // The report's own window is [start_at, end_at) in UTC; a UTC day row narrows it (intersection), never widens it.
  const winLo = result.start_at ? Date.parse(result.start_at) : NaN;
  const winHi = result.end_at ? Date.parse(result.end_at) : NaN;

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
    let lo = winLo;
    let hi = winHi;
    for (const { c, i } of dims) {
      const v = row[i];
      if (v === null || v === undefined || v === '') return undefined;
      for (const p of paramsOf(c.name)) {
        const day = DAY.test(String(v)) ? Date.parse(`${v}T00:00:00Z`) : NaN;
        if (!Number.isNaN(day) && (p === d.from_param || p === d.to_param)) {
          // A UTC day bucket [day, day + 1d), intersected with the report's window.
          lo = Number.isNaN(lo) ? day : Math.max(lo, day);
          hi = Number.isNaN(hi) ? day + DAY_MS : Math.min(hi, day + DAY_MS);
        } else search[p] = String(v);
      }
    }
    if (!Number.isNaN(lo) && !Number.isNaN(hi) && lo >= hi) return undefined; // the bucket lies outside the window
    if (d.from_param && !Number.isNaN(lo)) search[d.from_param] = iso(lo);
    if (d.to_param && !Number.isNaN(hi)) search[d.to_param] = iso(hi);
    return { to: d.path, search };
  };
}
