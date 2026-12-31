import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { ArrowDown, ArrowUp, ArrowUpDown, BarChart3, Inbox, List, Search, ShieldAlert, Table2 } from 'lucide-react';
import {
  Badge,
  cn,
  Input,
  Select,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@hieunyit/webkit-ui';
import type { DrillTarget } from './drill';
import type { ChartType, SourceResult } from './types';

type Cell = string | number | boolean | null;

const DEFAULT_W = 600; // drawing width before the chart is measured (and in tests, without layout)
const H = 240;

/**
 * Rendered width of an element (ResizeObserver). The plot draws in real pixels so its 12px labels stay 12px on a
 * phone instead of being scaled down with a fixed viewBox.
 */
function useWidth<T extends Element>(): [React.RefObject<T>, number | undefined] {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState<number>();
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(([entry]) => {
      const w = Math.round(entry?.contentRect.width ?? 0);
      if (w > 0) setWidth(w);
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, width];
}
const PAD = { top: 12, right: 12, bottom: 40, left: 48 };
const SERIES_COLORS = [
  'var(--wk-primary)',
  'var(--wk-success)',
  'var(--wk-warning)',
  'var(--wk-env-dev)',
  'var(--wk-danger)',
  'var(--wk-muted-fg)',
];

function nice(v: number): number {
  const p = 10 ** Math.floor(Math.log10(v));
  const n = v / p;
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10) * p;
}

function safeNum(v: Cell | undefined): number {
  const n = typeof v === 'number' ? v : Number(v ?? 0);
  return Number.isFinite(n) ? n : 0;
}

/** Round axis ticks covering every value and the zero line (negative sums go below it). */
function axis(values: number[]): number[] {
  const finite = values.filter(Number.isFinite);
  const min = Math.min(0, ...finite);
  const max = Math.max(0, ...finite);
  const step = nice((max - min || 1) / 4);
  const from = Math.floor(min / step);
  const to = Math.max(from + 1, Math.ceil(max / step));
  return Array.from({ length: to - from + 1 }, (_, i) => Number(((from + i) * step).toPrecision(12)) + 0);
}

type Delta = { previous: number; pct: number | null };

/** Total of one metric in a result: the single row without dimensions, the sum of the buckets otherwise. */
function metricTotal(columns: NonNullable<SourceResult['columns']>, rows: Cell[][] | undefined, metric: string): number {
  const idx = columns.findIndex((c) => c.name === metric);
  if (idx < 0) return 0;
  return (rows ?? []).reduce((acc, r) => acc + safeNum(r[idx]), 0);
}

/** Change of a metric against the previous period (has_previous_period), or null without a comparison. */
function periodDelta(source: SourceResult, metric: string | undefined): Delta | null {
  const prev = source.previous;
  if (!prev || !metric) return null;
  const current = metricTotal(source.columns ?? [], source.rows as Cell[][] | undefined, metric);
  const previous = metricTotal(prev.columns, prev.rows as Cell[][], metric);
  return { previous, pct: previous === 0 ? null : ((current - previous) / Math.abs(previous)) * 100 };
}

/** "▲ 12% vs previous period (38)": green up, red down, muted when flat or nothing to compare with. */
function DeltaNote({ delta, fmt }: { delta: Delta; fmt: Intl.NumberFormat }) {
  const { t, i18n } = useTranslation('reports');
  const pctFmt = useMemo(() => new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 1, signDisplay: 'exceptZero' }), [i18n.language]);
  const up = delta.pct !== null && delta.pct > 0;
  const down = delta.pct !== null && delta.pct < 0;
  const Icon = up ? ArrowUp : down ? ArrowDown : null;
  return (
    <div
      data-testid="report-delta"
      className={cn(
        'inline-flex flex-wrap items-center gap-1 text-[length:var(--wk-text-xs)]',
        up ? 'text-[var(--wk-success)]' : down ? 'text-[var(--wk-danger)]' : 'text-[var(--wk-muted-fg)]',
      )}
    >
      {Icon && <Icon className="h-3 w-3" aria-hidden="true" />}
      {delta.pct === null ? (
        <span>{t('chart.previousValue', { value: fmt.format(delta.previous) })}</span>
      ) : (
        <span>
          {t('chart.vsPrevious', { pct: pctFmt.format(delta.pct), value: fmt.format(delta.previous) })}
        </span>
      )}
    </div>
  );
}

export function ReportChart({
  source,
  chart,
  title,
  columnLabels = {},
  valueLabels = {},
  columnWidths = {},
  editableWidths = false,
  onColumnWidthsChange,
  toolbarTarget,
  drill,
}: {
  source: SourceResult;
  chart: ChartType;
  title: string;
  columnLabels?: Record<string, string>;
  /** Display labels of dimension values, by column name then value (see datasetValueLabels). */
  valueLabels?: Record<string, Record<string, string>>;
  columnWidths?: Record<string, number>;
  editableWidths?: boolean;
  onColumnWidthsChange?: (next: Record<string, number>) => void;
  /** Where to render the view switch (a widget's header); without it the switch sits above the chart. */
  toolbarTarget?: HTMLElement | null;
  /** The records behind a row (see drillTargets): bars, slices, list items and table rows open them. */
  drill?: (rowIndex: number) => DrillTarget | undefined;
}) {
  const { t, i18n } = useTranslation('reports');
  const navigate = useNavigate();
  const canOpen = (i: number) => Boolean(drill?.(i));
  const open = (i: number) => {
    const target = drill?.(i);
    if (target) void navigate({ to: target.to as any, search: target.search as any });
  };
  const openLabel = (label: string) => t('chart.openRecords', { label });
  const [view, setView] = useState<'chart' | 'table' | 'list'>(chart === 'table' ? 'table' : 'chart');
  const [prevChart, setPrevChart] = useState(chart);
  if (prevChart !== chart) {
    setPrevChart(chart);
    setView(chart === 'table' ? 'table' : 'chart');
  }

  const fmt = useMemo(() => new Intl.NumberFormat(i18n.language), [i18n.language]);
  const fmtAxis = useMemo(
    () => new Intl.NumberFormat(i18n.language, { notation: 'compact', maximumSignificantDigits: 3 }),
    [i18n.language],
  );

  const columns = source.columns ?? [];
  // Dimension values are shown with their label ("Hoạt động", not active) in every view: chart, list, table, KPI.
  const rows = ((source.rows ?? []) as Cell[][]).map((r) =>
    r.map((v, i) => {
      const col = columns[i];
      return col?.role === 'dimension' && typeof v === 'string' ? (valueLabels[col.name]?.[v] ?? v) : v;
    }),
  );
  const dims = columns.filter((c) => c.role === 'dimension');
  const metrics = columns.filter((c) => c.role === 'metric');
  const [selectedMetric, setSelectedMetric] = useState('');
  const metric = metrics.find((m) => m.name === selectedMetric) ?? metrics[0];
  const metricIndex = metric ? columns.findIndex((c) => c.name === metric.name) : -1;
  const metricLabel = metric ? columnLabels[metric.name] || metric.name : '';

  const show = (v: Cell) =>
    typeof v === 'number' ? (Number.isFinite(v) ? fmt.format(v) : '—') : v === null || v === '' ? '—' : String(v);

  if (source.error) {
    const key = `error.${source.error.code}`;
    return (
      <EmptyNote icon={<ShieldAlert className="h-5 w-5" aria-hidden="true" />} testId="source-error">
        {t(key, { permission: source.error.required_permission ?? '' })}
      </EmptyNote>
    );
  }
  if (rows.length === 0) {
    return <EmptyNote icon={<Inbox className="h-5 w-5" aria-hidden="true" />}>{t('chart.empty')}</EmptyNote>;
  }

  // KPI Card Mode: either explicit `chart === 'kpi'` or zero dimensions (scalar metrics)
  if (chart === 'kpi' || dims.length === 0) {
    return (
      <KpiTile
        columns={columns}
        rows={rows}
        dims={dims}
        metrics={metrics}
        columnLabels={columnLabels}
        show={show}
        fmt={fmt}
        delta={periodDelta(source, metrics[0]?.name)}
        canOpen={canOpen}
        onOpen={open}
        openLabel={openLabel}
      />
    );
  }
  const delta = periodDelta(source, metric?.name);

  const chartable = chart !== 'table' && dims.length === 1 && metrics.length > 0 && metricIndex >= 0;

  const viewIcons = { chart: BarChart3, table: Table2, list: List } as const;
  // One view at a time: an icon switch (named for screen readers) shows which one is on.
  const viewSwitch = (
    <div role="group" aria-label={t('chart.view')} className="inline-flex shrink-0 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] p-0.5">
      {(chartable ? (['chart', 'table', 'list'] as const) : (['table', 'list'] as const)).map((v) => {
        const Icon = viewIcons[v];
        const on = view === v || (!chartable && v === 'table' && view === 'chart');
        return (
          <button
            key={v}
            type="button"
            aria-pressed={on}
            aria-label={t(`chart.view_${v}`)}
            title={t(`chart.view_${v}`)}
            onClick={() => setView(v)}
            className={cn(
              'inline-flex h-8 w-9 items-center justify-center rounded-[calc(var(--wk-r-2)-2px)] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]',
              on ? 'bg-[var(--wk-surface)] text-[var(--wk-fg)] shadow-sm' : 'text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]',
            )}
          >
            <Icon className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        );
      })}
    </div>
  );
  const metricPicker = chartable && metrics.length > 1 && (
    <Select aria-label={t('chart.metric')} value={metric?.name} onChange={(e) => setSelectedMetric(e.target.value)} className="h-8 w-auto text-[length:var(--wk-text-xs)]">
      {metrics.map((m) => (
        <option key={m.name} value={m.name}>
          {columnLabels[m.name] || m.name}
        </option>
      ))}
    </Select>
  );

  return (
    <div className="flex min-h-0 flex-1 flex-col space-y-2">
      {toolbarTarget && createPortal(viewSwitch, toolbarTarget)}
      {(metricPicker || !toolbarTarget) && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          {metricPicker || <span />}
          {!toolbarTarget && viewSwitch}
        </div>
      )}
      {delta && metric && (
        <div className="flex flex-wrap items-baseline gap-x-2 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
          <span>
            {t('chart.total', { metric: metricLabel })}{' '}
            <span className="font-semibold tabular-nums text-[var(--wk-fg)]">
              {fmt.format(metricTotal(columns, source.rows as Cell[][] | undefined, metric.name))}
            </span>
          </span>
          <DeltaNote delta={delta} fmt={fmt} />
        </div>
      )}

      {view === 'list' ? (
        <ul className="divide-y divide-[var(--wk-border)] overflow-auto text-[length:var(--wk-text-sm)]" data-testid="report-list-view">
          {rows.map((row, rowIndex) => (
            <li key={rowIndex} className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 py-2.5">
              {canOpen(rowIndex) ? (
                <button type="button" onClick={() => open(rowIndex)} aria-label={openLabel(show(row[0] ?? null))} className={DRILL_TEXT}>
                  {show(row[0] ?? null)}
                </button>
              ) : (
                <span className="font-medium text-[var(--wk-fg)]">{show(row[0] ?? null)}</span>
              )}
              <span className="flex flex-wrap gap-x-3 gap-y-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                {columns.slice(1).map((column, index) => (
                  <span key={column.name}>{columnLabels[column.name] || column.name}: {show(row[index + 1] ?? null)}</span>
                ))}
              </span>
            </li>
          ))}
        </ul>
      ) : chartable && view === 'chart' ? (
        chart === 'donut' ? (
          <DonutPlot
            title={`${title} · ${metricLabel}`}
            labels={rows.map((r) => show(r[0] ?? null))}
            values={rows.map((r) => Math.max(0, safeNum(r[metricIndex])))}
            show={(v) => fmt.format(v)}
            canOpen={canOpen}
            onOpen={open}
            openLabel={openLabel}
          />
        ) : (
          <Plot
            chart={chart}
            title={`${title} · ${metricLabel}`}
            labels={rows.map((r) => show(r[0] ?? null))}
            values={rows.map((r) => safeNum(r[metricIndex]))}
            show={(v) => fmt.format(v)}
            showAxis={(v) => fmtAxis.format(v)}
            canOpen={canOpen}
            onOpen={open}
            openLabel={openLabel}
          />
        )
      ) : (
        <ResizableReportTable
          columns={columns}
          rows={rows}
          columnLabels={columnLabels}
          columnWidths={columnWidths}
          editableWidths={editableWidths}
          onColumnWidthsChange={onColumnWidthsChange}
          show={show}
          canOpen={canOpen}
          onOpen={open}
          openLabel={openLabel}
        />
      )}

      {!chartable && chart !== 'table' && (
        <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('chart.oneDimension')}</p>
      )}
      {source.is_truncated && (
        <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('chart.truncated')}</p>
      )}
    </div>
  );
}

function KpiTile({
  columns,
  rows,
  dims,
  metrics,
  columnLabels,
  show,
  fmt,
  delta,
  canOpen,
  onOpen,
  openLabel,
}: {
  columns: NonNullable<SourceResult['columns']>;
  rows: Cell[][];
  dims: NonNullable<SourceResult['columns']>;
  metrics: NonNullable<SourceResult['columns']>;
  columnLabels: Record<string, string>;
  show: (v: Cell) => string;
  fmt: Intl.NumberFormat;
  delta: Delta | null;
} & DrillProps) {
  const firstMetric = metrics[0];
  const metricIdx = firstMetric ? columns.findIndex((c) => c.name === firstMetric.name) : -1;

  // When grouped by 1 dimension, aggregate total across buckets & expose top breakdown pills.
  const totalVal =
    dims.length === 0
      ? rows[0]?.[metricIdx] ?? 0
      : rows.reduce((acc, r) => acc + safeNum(r[metricIdx]), 0);

  const breakdown =
    dims.length === 1 && metricIdx >= 0
      ? rows
          .map((r, index) => ({ r, index }))
          .sort((a, b) => safeNum(b.r[metricIdx]) - safeNum(a.r[metricIdx]))
          .slice(0, 3)
          .map(({ r, index }) => ({ index, label: show(r[0] ?? null), val: show(r[metricIdx] ?? 0) }))
      : [];

  return (
    <div className="flex h-full flex-col justify-between gap-3" data-testid="report-kpi">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0 space-y-1">
          {metrics.length > 1 && dims.length === 0 ? (
            <div className="flex flex-wrap gap-5">
              {metrics.map((m) => (
                <div key={m.name}>
                  <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                    {columnLabels[m.name] || m.name}
                  </div>
                  <div className="text-2xl font-semibold tracking-tight tabular-nums text-[var(--wk-fg)] [overflow-wrap:anywhere]">
                    {show(rows[0]?.[columns.findIndex((c) => c.name === m.name)] ?? null)}
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <>
              <div className="text-4xl font-semibold tracking-tight tabular-nums text-[var(--wk-fg)] [overflow-wrap:anywhere]">
                {typeof totalVal === 'number' ? fmt.format(totalVal) : show(totalVal)}
              </div>
              {firstMetric && (
                <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                  {columnLabels[firstMetric.name] || firstMetric.name}
                </div>
              )}
              {delta && <DeltaNote delta={delta} fmt={fmt} />}
            </>
          )}
        </div>
      </div>

      {breakdown.length > 0 && (
        <div className="flex min-h-[52px] flex-wrap content-start items-start gap-1.5 border-t border-[var(--wk-border)] pt-2">
          {breakdown.map((b) => {
            const badge = (
              <Badge variant="default" className="font-mono font-normal">
                <span className="text-[var(--wk-muted-fg)]">{b.label}:</span> {b.val}
              </Badge>
            );
            return canOpen(b.index) ? (
              <button
                key={b.label}
                type="button"
                onClick={() => onOpen(b.index)}
                aria-label={openLabel(`${b.label}: ${b.val}`)}
                className="rounded-full hover:opacity-80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
              >
                {badge}
              </button>
            ) : (
              <span key={b.label}>{badge}</span>
            );
          })}
        </div>
      )}
    </div>
  );
}

function ResizableReportTable({
  columns,
  rows,
  columnLabels,
  columnWidths,
  editableWidths,
  onColumnWidthsChange,
  show,
  canOpen,
  onOpen,
  openLabel,
}: {
  columns: NonNullable<SourceResult['columns']>;
  rows: Cell[][];
  columnLabels: Record<string, string>;
  columnWidths: Record<string, number>;
  editableWidths: boolean;
  onColumnWidthsChange?: (next: Record<string, number>) => void;
  show: (v: Cell) => string;
} & DrillProps) {
  const { t } = useTranslation('reports');
  const [filter, setFilter] = useState('');
  const [sortCol, setSortCol] = useState<number | null>(null);
  const [sortDesc, setSortDesc] = useState(false);
  const dragRef = useRef<{ col: string; startX: number; startW: number } | null>(null);

  const visibleRows = useMemo(() => {
    const q = filter.trim().toLowerCase();
    // Each row keeps its index in the result (sorting and filtering reorder them; drill-down needs the original row).
    const indexed = rows.map((r, index) => Object.assign([...r], { index }));
    const base = !q
      ? indexed
      : indexed.filter((r) => r.some((cell) => String(cell ?? '').toLowerCase().includes(q)));

    if (sortCol === null) return base;
    return [...base].sort((a, b) => {
      const av = a[sortCol];
      const bv = b[sortCol];
      let cmp = 0;
      if (typeof av === 'number' && typeof bv === 'number') {
        cmp = av - bv;
      } else {
        cmp = String(av ?? '').localeCompare(String(bv ?? ''), undefined, { numeric: true });
      }
      return sortDesc ? -cmp : cmp;
    });
  }, [filter, rows, sortCol, sortDesc]);

  function startColResize(e: React.PointerEvent<HTMLDivElement>, colName: string) {
    if (!onColumnWidthsChange) return;
    e.preventDefault();
    e.stopPropagation();
    const th = e.currentTarget.parentElement;
    const startW = columnWidths[colName] ?? (th ? th.getBoundingClientRect().width : 140);
    dragRef.current = { col: colName, startX: e.clientX, startW };
    const handleMove = (ev: PointerEvent) => {
      if (!dragRef.current) return;
      const w = Math.max(60, Math.min(900, Math.round(dragRef.current.startW + (ev.clientX - dragRef.current.startX))));
      onColumnWidthsChange({ ...columnWidths, [dragRef.current.col]: w });
    };
    const handleUp = () => {
      dragRef.current = null;
      window.removeEventListener('pointermove', handleMove);
      window.removeEventListener('pointerup', handleUp);
    };
    window.addEventListener('pointermove', handleMove);
    window.addEventListener('pointerup', handleUp);
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col space-y-2">
      {rows.length > 5 && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          {rows.length > 5 ? (
            <div className="relative min-w-[160px] flex-1 sm:max-w-xs">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--wk-muted-fg)]" aria-hidden="true" />
              <Input
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
                placeholder={t('table.filterPlaceholder')}
                aria-label={t('table.filterPlaceholder')}
                className="h-8 pl-8 text-[length:var(--wk-text-xs)]"
              />
            </div>
          ) : (
            <span />
          )}
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)]">
        <Table
          data-testid="report-table"
          style={Object.keys(columnWidths).length > 0 ? { tableLayout: 'fixed' } : undefined}
        >
          <TableHeader>
            <TableRow>
              {columns.map((c, colIdx) => {
                const width = columnWidths[c.name];
                const isSorted = sortCol === colIdx;
                return (
                  <TableHead
                    key={c.name}
                    style={width ? { width: `${width}px`, minWidth: '60px' } : undefined}
                    className={`group relative select-none ${c.role === 'metric' ? 'text-right' : ''}`}
                  >
                    <button
                      type="button"
                      onClick={() => {
                        if (sortCol === colIdx) {
                          setSortDesc((d) => !d);
                        } else {
                          setSortCol(colIdx);
                          setSortDesc(c.role === 'metric');
                        }
                      }}
                      className={`inline-flex max-w-full items-center gap-1 hover:text-[var(--wk-fg)] ${c.role === 'metric' ? 'flex-row-reverse' : ''}`}
                    >
                      <span className="truncate">{columnLabels[c.name] || c.name}</span>
                      {isSorted ? (
                        sortDesc ? (
                          <ArrowDown className="h-3 w-3 shrink-0" aria-hidden="true" />
                        ) : (
                          <ArrowUp className="h-3 w-3 shrink-0" aria-hidden="true" />
                        )
                      ) : (
                        <ArrowUpDown className="h-3 w-3 shrink-0 opacity-40" aria-hidden="true" />
                      )}
                    </button>
                    {editableWidths && onColumnWidthsChange && (
                      <div
                        role="separator"
                        aria-orientation="vertical"
                        aria-label={t('table.resizeColumn', { column: columnLabels[c.name] || c.name })}
                        onPointerDown={(e) => startColResize(e, c.name)}
                        className="absolute right-0 top-1 bottom-1 flex w-2.5 cursor-col-resize items-center justify-center rounded hover:bg-[var(--wk-primary)]/20"
                      >
                        <span className="h-3.5 w-px bg-[var(--wk-border)] group-hover:bg-[var(--wk-primary)]" />
                      </div>
                    )}
                  </TableHead>
                );
              })}
            </TableRow>
          </TableHeader>
          <TableBody>
            {visibleRows.map((r, i) => (
              <TableRow key={i}>
                {r.map((v, j) => {
                  const text = show(v);
                  const drillable = j === columns.findIndex((c) => c.role === 'dimension') && canOpen(r.index);
                  const hasWidth = Boolean(columnWidths[columns[j]?.name ?? '']);
                  return (
                    <TableCell
                      key={j}
                      title={hasWidth ? text : undefined}
                      className={
                        (columns[j]?.role === 'metric' ? 'text-right font-mono tabular-nums' : '') +
                        (hasWidth ? ' truncate' : '')
                      }
                    >
                      {drillable ? (
                        <button type="button" onClick={() => onOpen(r.index)} aria-label={openLabel(text)} className={DRILL_TEXT}>
                          {text}
                        </button>
                      ) : (
                        text
                      )}
                    </TableCell>
                  );
                })}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  );
}

function DonutPlot({
  title,
  labels,
  values,
  show,
  canOpen,
  onOpen,
  openLabel,
}: {
  title: string;
  labels: string[];
  values: number[];
  show: (v: number) => string;
} & DrillProps) {
  const id = useId();
  const [hover, setHover] = useState<number | null>(null);
  const total = values.reduce((a, b) => a + b, 0);

  if (total <= 0) {
    return (
      <div className="py-6 text-center text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
        {title}
      </div>
    );
  }

  const cx = 90;
  const cy = 90;
  const radius = 64;
  const circumference = 2 * Math.PI * radius;
  let acc = 0;

  return (
    <div className="flex flex-wrap items-center justify-center gap-4" data-testid="report-donut">
      <div className="relative shrink-0">
        <svg width={180} height={180} viewBox="0 0 180 180" role="graphics-document" aria-labelledby={`${id}-donut`}>
          <title id={`${id}-donut`}>{title}</title>
          {values.map((v, i) => {
            const frac = v / total;
            const dash = frac * circumference;
            const offset = -(acc * circumference);
            acc += frac;
            const color = SERIES_COLORS[i % SERIES_COLORS.length]!;
            const active = hover === null || hover === i;
            return (
              <circle
                key={i}
                cx={cx}
                cy={cy}
                r={radius}
                fill="none"
                stroke={color}
                strokeWidth={hover === i ? 26 : 22}
                strokeDasharray={`${dash} ${circumference}`}
                strokeDashoffset={offset}
                transform={`rotate(-90 ${cx} ${cy})`}
                opacity={active ? 1 : 0.45}
                tabIndex={0}
                {...drillMark(i, `${labels[i]}: ${show(v)}`, { canOpen, onOpen, openLabel })}
                onMouseEnter={() => setHover(i)}
                onMouseLeave={() => setHover(null)}
                onFocus={() => setHover(i)}
                onBlur={() => setHover(null)}
              />
            );
          })}
          <text x={cx} y={cy - 4} textAnchor="middle" fontSize={18} fontWeight={700} fill="var(--wk-fg)">
            {hover !== null ? show(values[hover] ?? 0) : show(total)}
          </text>
          <text x={cx} y={cy + 14} textAnchor="middle" fontSize={11} fill="var(--wk-muted-fg)">
            {hover !== null ? (labels[hover] ?? '').slice(0, 14) : `${Math.round(total > 0 ? 100 : 0)}%`}
          </text>
        </svg>
      </div>

      <ul className="min-w-[160px] flex-1 space-y-1.5 text-[length:var(--wk-text-xs)]">
        {labels.slice(0, 8).map((lbl, i) => {
          const val = values[i] ?? 0;
          const pct = Math.round((val / total) * 100);
          return (
            <li
              key={i}
              onMouseEnter={() => setHover(i)}
              onMouseLeave={() => setHover(null)}
              className="flex items-center justify-between gap-2 rounded-[var(--wk-r-1)] px-2 py-1 hover:bg-[var(--wk-subtle)]"
            >
              <span className="flex min-w-0 items-center gap-2">
                <span
                  className="h-2.5 w-2.5 shrink-0 rounded-full"
                  style={{ backgroundColor: SERIES_COLORS[i % SERIES_COLORS.length] }}
                  aria-hidden="true"
                />
                {canOpen(i) ? (
                  <button type="button" onClick={() => onOpen(i)} aria-label={openLabel(lbl)} className={cn('truncate', DRILL_TEXT)}>
                    {lbl}
                  </button>
                ) : (
                  <span className="truncate font-medium text-[var(--wk-fg)]">{lbl}</span>
                )}
              </span>
              <span className="shrink-0 font-mono tabular-nums text-[var(--wk-muted-fg)]">
                {show(val)} ({pct}%)
              </span>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

function Plot({
  chart,
  title,
  labels,
  values,
  show,
  showAxis,
  canOpen,
  onOpen,
  openLabel,
}: {
  chart: 'bar' | 'line' | 'area';
  title: string;
  labels: string[];
  values: number[];
  show: (v: number) => string;
  showAxis: (v: number) => string;
} & DrillProps) {
  const id = useId();
  const [hover, setHover] = useState<number | null>(null);
  const [box, measured] = useWidth<HTMLDivElement>();
  const W = Math.max(280, measured ?? DEFAULT_W);
  const iw = W - PAD.left - PAD.right;
  // Leave a separate strip for bar values at either end of the scale.
  const plotTop = PAD.top + (chart === 'bar' ? 12 : 0);
  const ih = H - plotTop - PAD.bottom - (chart === 'bar' ? 14 : 0);
  const step = iw / Math.max(1, labels.length);
  const ticks = axis(values);
  const lo = ticks[0] as number;
  const hi = ticks[ticks.length - 1] as number;
  const span = hi - lo || 1;
  const y = (v: number) => plotTop + ((hi - v) / span) * ih;
  const x = (i: number) => PAD.left + step * i + step / 2;
  // At most one x label per ~48px (and 10 in all), so labels do not overlap on a narrow screen; each is cut to the
  // room it has (about 7px a character at 12px), the full text stays in its tooltip and in the bar's label.
  const every = Math.max(1, Math.ceil(labels.length / Math.max(2, Math.min(10, Math.floor(iw / 48)))));
  const maxChars = Math.max(4, Math.min(16, Math.floor((step * every) / 7)));
  const barW = Math.max(2, Math.min(48, step - 2));
  const r = Math.min(4, barW / 2);

  const linePts = values.map((v, i) => `${x(i)},${y(v)}`).join(' ');
  const firstX = x(0);
  const lastX = x(Math.max(0, values.length - 1));
  const baselineY = y(Math.max(lo, 0));
  const areaPath =
    values.length > 0 ? `M${firstX},${baselineY} L${linePts.replace(/ /g, ' L')} L${lastX},${baselineY} Z` : '';

  return (
    <div ref={box} className="relative flex min-h-[160px] flex-1 items-center justify-center">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="xMidYMid meet"
        className="h-auto max-h-[340px] w-full"
        role="graphics-document"
        aria-labelledby={`${id}-t`}
        data-testid={`report-${chart}`}
      >
        <title id={`${id}-t`}>{title}</title>
        {ticks.map((v) => (
          <g key={v}>
            <line
              x1={PAD.left}
              x2={W - PAD.right}
              y1={y(v)}
              y2={y(v)}
              stroke={v === 0 && lo < 0 ? 'var(--wk-muted-fg)' : 'var(--wk-border)'}
              strokeWidth={1}
            />
            <text x={PAD.left - 6} y={y(v)} dy="0.32em" textAnchor="end" fontSize={12} fill="var(--wk-muted-fg)">
              {showAxis(v)}
            </text>
          </g>
        ))}
        {labels.map((l, i) =>
          i % every === 0 ? (
            <text key={i} x={x(i)} y={H - PAD.bottom + 16} textAnchor="middle" fontSize={12} fill="var(--wk-muted-fg)">
              <title>{l}</title>
              {l.length > maxChars ? `${l.slice(0, maxChars - 1)}…` : l}
            </text>
          ) : null,
        )}
        {chart === 'area' && areaPath && (
          <path d={areaPath} fill="var(--wk-primary)" opacity={0.14} />
        )}
        {(chart === 'line' || chart === 'area') && (
          <polyline
            fill="none"
            stroke="var(--wk-primary)"
            strokeWidth={2.5}
            strokeLinejoin="round"
            points={linePts}
          />
        )}
        {values.map((v, i) => {
          const label = `${labels[i]}: ${show(v)}`;
          const common = {
            tabIndex: 0,
            ...drillMark(i, label, { canOpen, onOpen, openLabel }),
            onMouseEnter: () => setHover(i),
            onMouseLeave: () => setHover(null),
            onFocus: () => setHover(i),
            onBlur: () => setHover(null),
          };
          if (chart === 'line' || chart === 'area') {
            return (
              <g key={i} {...common}>
                <rect x={x(i) - step / 2} y={PAD.top} width={step} height={ih} fill="transparent" />
                <circle
                  cx={x(i)}
                  cy={y(v)}
                  r={hover === i ? 5 : 4}
                  fill="var(--wk-primary)"
                  stroke="var(--wk-surface)"
                  strokeWidth={2}
                />
              </g>
            );
          }
          const end = y(v);
          const base = y(0);
          const bx = x(i) - barW / 2;
          const rr = Math.min(r, Math.abs(base - end)) * (v < 0 ? -1 : 1);
          const rx = Math.abs(rr);
          const d =
            end === base
              ? ''
              : `M${bx},${base} V${end + rr} Q${bx},${end} ${bx + rx},${end} H${bx + barW - rx} Q${bx + barW},${end} ${bx + barW},${end + rr} V${base} Z`;
          return (
            <g key={i} {...common}>
              <rect x={x(i) - step / 2} y={plotTop} width={step} height={ih} fill="transparent" />
              {d && <path d={d} fill="var(--wk-primary)" opacity={hover === null || hover === i ? 1 : 0.6} />}
              {labels.length <= 12 && step >= 28 && (
                <text
                  x={x(i)}
                  y={v >= 0 ? end - 8 : end + 14}
                  textAnchor="middle"
                  fontSize={12}
                  fontWeight={600}
                  fill="var(--wk-fg)"
                >
                  {show(v)}
                </text>
              )}
            </g>
          );
        })}
        {(chart === 'line' || chart === 'area') && hover !== null && (
          <line
            x1={x(hover)}
            x2={x(hover)}
            y1={PAD.top}
            y2={PAD.top + ih}
            stroke="var(--wk-muted-fg)"
            strokeWidth={1}
            strokeDasharray="3 3"
            pointerEvents="none"
          />
        )}
      </svg>
      {hover !== null && (
        <div
          role="tooltip"
          className="pointer-events-none absolute rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-2 py-1 text-[length:var(--wk-text-xs)] text-[var(--wk-fg)] shadow-sm"
          style={{
            left: `${Math.max(12, Math.min(88, (x(hover) / W) * 100))}%`,
            top: 0,
            transform: 'translateX(-50%)',
          }}
        >
          <span className="text-[var(--wk-muted-fg)]">{labels[hover]}</span>{' '}
          <span className="font-mono font-semibold">{show(values[hover] ?? 0)}</span>
        </div>
      )}
    </div>
  );
}

type DrillProps = { canOpen: (i: number) => boolean; onOpen: (i: number) => void; openLabel: (label: string) => string };

/** A dimension value that opens its records: reads as a link. */
const DRILL_TEXT =
  'font-medium text-[var(--wk-primary)] underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)] rounded-sm text-left';

/** Role, name and handlers of a chart mark (bar, point, slice): a link to its records when drillable, else a symbol. */
function drillMark(i: number, label: string, { canOpen, onOpen, openLabel }: DrillProps) {
  if (!canOpen(i)) return { role: 'graphics-symbol', 'aria-label': label };
  return {
    role: 'link',
    'aria-label': openLabel(label),
    style: { cursor: 'pointer' },
    onClick: () => onOpen(i),
    onKeyDown: (e: React.KeyboardEvent) => {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        onOpen(i);
      }
    },
  };
}

/** Centered note for a widget without data (empty result, no permission): reads as a state, not as a stray line. */
function EmptyNote({ icon, children, testId }: { icon: React.ReactNode; children: React.ReactNode; testId?: string }) {
  return (
    <div role="status" data-testid={testId} className="flex min-h-[120px] flex-1 flex-col items-center justify-center gap-2 px-4 py-6 text-center text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
      <span className="flex h-9 w-9 items-center justify-center rounded-full bg-[var(--wk-subtle)]">{icon}</span>
      <span className="max-w-[260px]">{children}</span>
    </div>
  );
}
