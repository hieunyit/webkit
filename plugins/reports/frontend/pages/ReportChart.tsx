import { useId, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Select, Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@hieunyit/webkit-ui';
import type { SourceResult } from '../api/client';
import { downloadReportCsv } from './reportCsv';

// A small SVG chart (no chart library: the page stays a few KB). One series per chart: the first dimension on the
// x axis and the first metric on the y axis, in the theme's primary color (single hue, the title names the series,
// so no legend). Hover/focus on a mark shows its value; a table view of the same rows is one click away. Results
// with no dimension are shown as numbers (stat tiles), more than one dimension as a table.

type Chart = 'table' | 'bar' | 'line';
type Cell = string | number | boolean | null;

const W = 600;
const H = 240;
const PAD = { top: 12, right: 12, bottom: 40, left: 48 };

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
  return Array.from({ length: to - from + 1 }, (_, i) => Number(((from + i) * step).toPrecision(12)) + 0); // + 0: no "-0"
}

export function ReportChart({
  source,
  chart,
  title,
  columnLabels = {},
}: {
  source: SourceResult;
  chart: Chart;
  title: string;
  columnLabels?: Record<string, string>;
}) {
  const { t, i18n } = useTranslation('reports');
  // Another chart type starts with its own default view (the component stays mounted in the builder preview).
  const [asTable, setAsTable] = useState(chart === 'table');
  const [prevChart, setPrevChart] = useState(chart);
  if (prevChart !== chart) {
    setPrevChart(chart);
    setAsTable(chart === 'table');
  }
  const fmt = useMemo(() => new Intl.NumberFormat(i18n.language), [i18n.language]);
  const fmtAxis = useMemo(
    () => new Intl.NumberFormat(i18n.language, { notation: 'compact', maximumSignificantDigits: 3 }),
    [i18n.language],
  );
  const columns = source.columns ?? [];
  const rows = (source.rows ?? []) as Cell[][];
  const dims = columns.filter((c) => c.role === 'dimension');
  const metrics = columns.filter((c) => c.role === 'metric');
  const [selectedMetric, setSelectedMetric] = useState('');
  const metric = metrics.find((m) => m.name === selectedMetric) ?? metrics[0];
  const metricIndex = metric ? columns.findIndex((c) => c.name === metric.name) : -1;
  const metricLabel = metric ? columnLabels[metric.name] || metric.name : '';
  const show = (v: Cell) => (typeof v === 'number' ? (Number.isFinite(v) ? fmt.format(v) : '—') : v === null || v === '' ? '—' : String(v));

  if (source.error) {
    const key = `error.${source.error.code}`;
    return (
      <p role="status" className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]" data-testid="source-error">
        {t(key, { permission: source.error.required_permission ?? '' })}
      </p>
    );
  }
  if (rows.length === 0) {
    return <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('chart.empty')}</p>;
  }
  if (dims.length === 0) {
    return (
      <div className="space-y-3">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex flex-wrap gap-6">
            {metrics.map((m, i) => (
              <div key={m.name}>
                <div className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{columnLabels[m.name] || m.name}</div>
                <div className="font-mono text-2xl font-semibold text-[var(--wk-fg)]">{show(rows[0]?.[columns.findIndex((c) => c.name === m.name)] ?? null)}</div>
              </div>
            ))}
          </div>
          <Button variant="secondary" size="sm" onClick={() => downloadReportCsv(source, title, columnLabels)}>
            {t('chart.exportCsv')}
          </Button>
        </div>
      </div>
    );
  }
  const chartable = chart !== 'table' && dims.length === 1 && metrics.length > 0 && metricIndex >= 0;
  const table = (
    <Table data-testid="report-table">
      <TableHeader>
        <TableRow>
          {columns.map((c) => (
            <TableHead key={c.name} className={c.role === 'metric' ? 'text-right' : undefined}>
              {columnLabels[c.name] || c.name}
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((r, i) => (
          <TableRow key={i}>
            {r.map((v, j) => (
              <TableCell key={j} className={columns[j]?.role === 'metric' ? 'text-right font-mono' : undefined}>
                {show(v)}
              </TableCell>
            ))}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
  return (
    <div className="space-y-2">
      {chartable && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            {metrics.length > 1 && (
              <Select aria-label={t('chart.metric')} value={metric?.name} onChange={(e) => setSelectedMetric(e.target.value)}>
                {metrics.map((m) => (
                  <option key={m.name} value={m.name}>{columnLabels[m.name] || m.name}</option>
                ))}
              </Select>
            )}
            <Button variant="ghost" size="sm" onClick={() => setAsTable((v) => !v)}>
              {asTable ? t('chart.showChart') : t('chart.showTable')}
            </Button>
          </div>
          <Button variant="secondary" size="sm" onClick={() => downloadReportCsv(source, title, columnLabels)}>
            {t('chart.exportCsv')}
          </Button>
        </div>
      )}
      {chartable && !asTable ? (
        <Plot
          chart={chart}
          title={`${title} · ${metricLabel}`}
          labels={rows.map((r) => show(r[0] ?? null))}
          values={rows.map((r) => safeNum(r[metricIndex]))}
          show={(v) => fmt.format(v)}
          showAxis={(v) => fmtAxis.format(v)}
        />
      ) : (
        table
      )}
      {!chartable && rows.length > 0 && (
        <div className="flex justify-end">
          <Button variant="secondary" size="sm" onClick={() => downloadReportCsv(source, title, columnLabels)}>
            {t('chart.exportCsv')}
          </Button>
        </div>
      )}
      {!chartable && chart !== 'table' && <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('chart.oneDimension')}</p>}
      {source.is_truncated && <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('chart.truncated')}</p>}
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
}: {
  chart: 'bar' | 'line';
  title: string;
  labels: string[];
  values: number[];
  show: (v: number) => string;
  showAxis: (v: number) => string;
}) {
  const id = useId();
  const [hover, setHover] = useState<number | null>(null);
  const iw = W - PAD.left - PAD.right;
  const ih = H - PAD.top - PAD.bottom;
  const step = iw / Math.max(1, labels.length);
  const ticks = axis(values);
  const lo = ticks[0] as number;
  const hi = ticks[ticks.length - 1] as number;
  const span = hi - lo || 1;
  const y = (v: number) => PAD.top + ((hi - v) / span) * ih;
  const x = (i: number) => PAD.left + step * i + step / 2;
  const every = Math.max(1, Math.ceil(labels.length / 10)); // at most ~10 x labels
  const barW = Math.max(2, Math.min(48, step - 2)); // 2px surface gap between neighbours
  const r = Math.min(4, barW / 2);

  return (
    <div className="relative">
      <svg viewBox={`0 0 ${W} ${H}`} className="h-auto w-full" role="graphics-document" aria-labelledby={`${id}-t`} data-testid={`report-${chart}`}>
        <title id={`${id}-t`}>{title}</title>
        {ticks.map((v) => (
          <g key={v}>
            <line x1={PAD.left} x2={W - PAD.right} y1={y(v)} y2={y(v)} stroke={v === 0 && lo < 0 ? 'var(--wk-muted-fg)' : 'var(--wk-border)'} strokeWidth={1} />
            <text x={PAD.left - 6} y={y(v)} dy="0.32em" textAnchor="end" fontSize={12} fill="var(--wk-muted-fg)">
              {showAxis(v)}
            </text>
          </g>
        ))}
        {labels.map((l, i) =>
          i % every === 0 ? (
            <text key={i} x={x(i)} y={H - PAD.bottom + 16} textAnchor="middle" fontSize={12} fill="var(--wk-muted-fg)">
              <title>{l}</title>
              {l.length > 12 ? `${l.slice(0, 11)}…` : l}
            </text>
          ) : null,
        )}
        {chart === 'line' && (
          <polyline
            fill="none"
            stroke="var(--wk-primary)"
            strokeWidth={2}
            strokeLinejoin="round"
            points={values.map((v, i) => `${x(i)},${y(v)}`).join(' ')}
          />
        )}
        {values.map((v, i) => {
          const label = `${labels[i]}: ${show(v)}`;
          const common = {
            tabIndex: 0,
            role: 'graphics-symbol',
            'aria-label': label,
            onMouseEnter: () => setHover(i),
            onMouseLeave: () => setHover(null),
            onFocus: () => setHover(i),
            onBlur: () => setHover(null),
          };
          if (chart === 'line') {
            return (
              <g key={i} {...common}>
                <rect x={x(i) - step / 2} y={PAD.top} width={step} height={ih} fill="transparent" />
                <circle cx={x(i)} cy={y(v)} r={hover === i ? 5 : 4} fill="var(--wk-primary)" stroke="var(--wk-surface)" strokeWidth={2} />
              </g>
            );
          }
          const end = y(v);
          const base = y(0);
          const bx = x(i) - barW / 2;
          const rr = Math.min(r, Math.abs(base - end)) * (v < 0 ? -1 : 1); // rounded at the value end, up or down
          const rx = Math.abs(rr);
          const d = end === base ? '' : `M${bx},${base} V${end + rr} Q${bx},${end} ${bx + rx},${end} H${bx + barW - rx} Q${bx + barW},${end} ${bx + barW},${end + rr} V${base} Z`;
          return (
            <g key={i} {...common}>
              <rect x={x(i) - step / 2} y={PAD.top} width={step} height={ih} fill="transparent" />
              {d && <path d={d} fill="var(--wk-primary)" opacity={hover === null || hover === i ? 1 : 0.6} />}
              {labels.length <= 12 && (
                <text x={x(i)} y={v >= 0 ? Math.max(PAD.top + 12, end - 8) : Math.min(PAD.top + ih - 2, end + 16)} textAnchor="middle" fontSize={12} fontWeight={600} fill="var(--wk-fg)">
                  {show(v)}
                </text>
              )}
            </g>
          );
        })}
        {chart === 'line' && hover !== null && (
          <line x1={x(hover)} x2={x(hover)} y1={PAD.top} y2={PAD.top + ih} stroke="var(--wk-muted-fg)" strokeWidth={1} strokeDasharray="3 3" pointerEvents="none" />
        )}
      </svg>
      {hover !== null && (
        <div
          role="tooltip"
          className="pointer-events-none absolute rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-2 py-1 text-[length:var(--wk-text-xs)] text-[var(--wk-fg)] shadow-sm"
          style={{ left: `${(x(hover) / W) * 100}%`, top: 0, transform: 'translateX(-50%)' }}
        >
          <span className="text-[var(--wk-muted-fg)]">{labels[hover]}</span> <span className="font-mono font-semibold">{show(values[hover] ?? 0)}</span>
        </div>
      )}
    </div>
  );
}
