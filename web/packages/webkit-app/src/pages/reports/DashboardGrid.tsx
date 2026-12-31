import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  CircleAlert,
  Copy,
  FilterX,
  GripVertical,
  Maximize2,
  SlidersHorizontal,
  Trash2,
} from 'lucide-react';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Select,
  cn,
} from '@hieunyit/webkit-ui';
import type { DashboardFilter } from './DashboardFilters';
import { drillTargets } from './drill';
import { datasetValueLabels, type ChartType, type Dataset, type ReportSource, type SourceResult, type WidgetLayout } from './types';
import { ReportChart } from './ReportChart';
import { clampLayout, findNextSlot, moveWidget, packLayouts, resizeWidget, resolveLayouts } from './layoutUtils';
import './dashboard.css';

const WIDTH_PRESETS = [
  { labelKey: 'layout.quarter', w: 3 },
  { labelKey: 'layout.third', w: 4 },
  { labelKey: 'layout.half', w: 6 },
  { labelKey: 'layout.twoThirds', w: 8 },
  { labelKey: 'layout.full', w: 12 },
];

const HEIGHT_PRESETS = [
  { labelKey: 'layout.heightS', h: 1 },
  { labelKey: 'layout.heightM', h: 2 },
  { labelKey: 'layout.heightL', h: 3 },
];

/** Label of a filter field as some dataset of the catalog declares it (the field name when none does). */
function filterLabel(datasetByID: Map<string, Dataset>, field: string, lang: 'vi' | 'en'): string {
  for (const d of datasetByID.values()) {
    const f = d.filters.find((x) => x.name === field);
    if (f?.label?.[lang]) return f.label[lang];
  }
  return field;
}

const CHART_OPTIONS: ChartType[] = ['kpi', 'bar', 'line', 'area', 'donut', 'table'];

export function DashboardGrid({
  reportId,
  sources,
  results,
  defaultChart,
  loadingResults,
  allowDrill,
  datasetByID,
  lang,
  editMode,
  selectedIdx,
  onSelect,
  onChangeSources,
  onEditSource,
  filters = [],
}: {
  reportId: string;
  sources: ReportSource[];
  /** Per rendered source; undefined while that source's figures are still loading. */
  results: (SourceResult | undefined)[];
  defaultChart: ChartType;
  loadingResults: boolean;
  allowDrill: boolean;
  datasetByID: Map<string, Dataset>;
  lang: 'vi' | 'en';
  editMode: boolean;
  selectedIdx: number | null;
  onSelect: (index: number | null) => void;
  onChangeSources: (next: ReportSource[]) => void;
  onEditSource?: (index: number) => void;
  /** The dashboard filters applied to the run (a drill-down keeps them). */
  filters?: DashboardFilter[];
}) {
  const { t } = useTranslation('reports');
  const gridRef = useRef<HTMLDivElement>(null);
  // Each widget's header holds its view switch (rendered there by ReportChart). One stable ref callback per widget,
  // so React does not detach and re-attach it on every render.
  const [toolbarEls, setToolbarEls] = useState<Record<number, HTMLElement | null>>({});
  const toolbarRefs = useRef(new Map<number, (el: HTMLElement | null) => void>());
  const toolbarRef = (i: number) => {
    let ref = toolbarRefs.current.get(i);
    if (!ref) {
      ref = (el) => setToolbarEls((prev) => (prev[i] === el ? prev : { ...prev, [i]: el }));
      toolbarRefs.current.set(i, ref);
    }
    return ref;
  };
  const [dragPreview, setDragPreview] = useState<{ index: number; target: WidgetLayout } | null>(null);
  const [resizingInfo, setResizingInfo] = useState<{ index: number; w: number; h: number } | null>(null);

  const layouts = resolveLayouts(sources);
  // Render DOM in visual (row, col) order so mobile stack and keyboard Tab follow the 2D grid.
  const orderedIndices = sources
    .map((_, i) => i)
    .sort((a, b) => {
      const la = layouts[a]!;
      const lb = layouts[b]!;
      return la.row !== lb.row ? la.row - lb.row : la.col - lb.col;
    });

  // Pair consecutive KPI cards at tablet widths without opening gaps or reordering focus.
  const pairedKpis = new Set<number>();
  for (let position = 0; position < orderedIndices.length - 1; position++) {
    const first = orderedIndices[position]!;
    const second = orderedIndices[position + 1]!;
    if ((sources[first]?.chart ?? defaultChart) === 'kpi' && (sources[second]?.chart ?? defaultChart) === 'kpi') {
      pairedKpis.add(first);
      pairedKpis.add(second);
      position++;
    }
  }

  function commitLayouts(nextLayouts: WidgetLayout[]) {
    onChangeSources(
      sources.map((src, i) => ({
        ...src,
        layout: nextLayouts[i],
      })),
    );
  }

  function updateWidget(index: number, patch: Partial<ReportSource>) {
    onChangeSources(
      sources.map((src, i) => (i === index ? { ...src, ...patch, layout: src.layout ?? layouts[i] } : src)),
    );
  }

  function duplicateWidget(index: number) {
    if (sources.length >= 12) return;
    const src = sources[index];
    if (!src) return;
    const curLayout = layouts[index]!;
    const slot = findNextSlot(layouts, curLayout.w, curLayout.h);
    const cloned: ReportSource = {
      ...src,
      ...(src.title ? { title: `${src.title}${t('dashboard.copySuffix')}`.slice(0, 120) } : {}),
      layout: slot,
    };
    const next = [...sources, cloned];
    onChangeSources(next);
    onSelect(next.length - 1);
  }

  function removeWidget(index: number) {
    if (sources.length <= 1) return;
    const filtered = sources.filter((_, i) => i !== index);
    onChangeSources(filtered);
    onSelect(null);
  }

  /** Pure pointer drag from the header handle: works cleanly over empty grid slots and cards without HTML5 DnD glitches. */
  function startPointerDrag(e: React.PointerEvent<HTMLElement>, index: number) {
    if (!editMode || e.button !== 0 || !window.matchMedia('(min-width: 1024px)').matches) return;
    e.preventDefault();
    e.stopPropagation();

    const gridEl = gridRef.current;
    if (!gridEl) return;
    const baseLayouts = layouts.map((l) => ({ ...l }));
    const cur = baseLayouts[index]!;
    const rect = gridEl.getBoundingClientRect();
    const colWidth = Math.max(40, rect.width / 12);
    const rowStep = 172;
    onSelect(index);

    const calcTarget = (clientX: number, clientY: number): WidgetLayout => {
      const relX = clientX - rect.left;
      const relY = clientY - rect.top;
      const rawCol = Math.floor(relX / colWidth) + 1 - Math.floor(cur.w / 2);
      const rawRow = Math.floor(relY / rowStep) + 1;
      return clampLayout({ col: rawCol, row: rawRow, w: cur.w, h: cur.h });
    };

    let latestTarget = cur;
    setDragPreview({ index, target: cur });

    const onMove = (ev: PointerEvent) => {
      latestTarget = calcTarget(ev.clientX, ev.clientY);
      setDragPreview({ index, target: latestTarget });
    };

    const onUp = (ev: PointerEvent) => {
      window.removeEventListener('pointercancel', onUp);
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      setDragPreview(null);
      if (ev.type === 'pointerup' && (latestTarget.col !== cur.col || latestTarget.row !== cur.row)) {
        const moved = baseLayouts.map((l, i) => (i === index ? latestTarget : l));
        commitLayouts(packLayouts(moved, index));
      }
    };

    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    window.addEventListener('pointercancel', onUp);
  }

  function startPointerResize(e: React.PointerEvent<HTMLButtonElement>, index: number) {
    e.preventDefault();
    e.stopPropagation();
    const baseLayouts = layouts.map((l) => ({ ...l }));
    const curLayout = baseLayouts[index]!;
    const gridEl = gridRef.current;
    const colWidth = gridEl ? Math.max(48, gridEl.getBoundingClientRect().width / 12) : 80;
    const startX = e.clientX;
    const startY = e.clientY;
    onSelect(index);

    const onMove = (ev: PointerEvent) => {
      const dxCols = Math.round((ev.clientX - startX) / colWidth);
      const dyRows = Math.round((ev.clientY - startY) / 164);
      const next = clampLayout({
        ...curLayout,
        w: curLayout.w + dxCols,
        h: curLayout.h + dyRows,
      });
      setResizingInfo({ index, w: next.w, h: next.h });
      commitLayouts(resizeWidget(baseLayouts, index, { w: next.w, h: next.h }));
    };

    const onUp = () => {
      window.removeEventListener('pointercancel', onUp);
      setResizingInfo(null);
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
    };

    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    window.addEventListener('pointercancel', onUp);
  }

  const selectedLayout = selectedIdx !== null ? layouts[selectedIdx] : undefined;
  const selectedSource = selectedIdx !== null ? sources[selectedIdx] : undefined;

  return (
    <div className="space-y-4">
      {editMode && selectedIdx !== null && selectedSource && selectedLayout && (
        <div
          data-testid="widget-inspector-bar"
          className="flex flex-wrap items-center justify-between gap-3 rounded-[var(--wk-r-2)] border border-[var(--wk-primary)]/40 bg-[var(--wk-primary-soft)] px-4 py-2.5"
        >
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant="primary">
              {t('layout.selectedWidget', { n: selectedIdx + 1 })}
            </Badge>
            <span className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
              col {selectedLayout.col} · row {selectedLayout.row} · {selectedLayout.w}×{selectedLayout.h}
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <div className="flex items-center rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-0.5">
              <Button
                variant="ghost"
                size="icon"
                className="h-7 w-7"
                title={t('layout.moveLeft')}
                aria-label={t('layout.moveLeft')}
                onClick={() =>
                  commitLayouts(moveWidget(layouts, selectedIdx, { col: selectedLayout.col - 1, row: selectedLayout.row }))
                }
              >
                <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                className="h-7 w-7"
                title={t('layout.moveUp')}
                aria-label={t('layout.moveUp')}
                onClick={() =>
                  commitLayouts(moveWidget(layouts, selectedIdx, { col: selectedLayout.col, row: Math.max(1, selectedLayout.row - 1) }))
                }
              >
                <ArrowUp className="h-3.5 w-3.5" aria-hidden="true" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                className="h-7 w-7"
                title={t('layout.moveDown')}
                aria-label={t('layout.moveDown')}
                onClick={() =>
                  commitLayouts(moveWidget(layouts, selectedIdx, { col: selectedLayout.col, row: selectedLayout.row + 1 }))
                }
              >
                <ArrowDown className="h-3.5 w-3.5" aria-hidden="true" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                className="h-7 w-7"
                title={t('layout.moveRight')}
                aria-label={t('layout.moveRight')}
                onClick={() =>
                  commitLayouts(moveWidget(layouts, selectedIdx, { col: selectedLayout.col + 1, row: selectedLayout.row }))
                }
              >
                <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
              </Button>
            </div>

            <div className="flex flex-wrap items-center gap-1 rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-0.5">
              {WIDTH_PRESETS.map((preset) => (
                <button
                  key={preset.w}
                  type="button"
                  onClick={() => commitLayouts(resizeWidget(layouts, selectedIdx, { w: preset.w, h: selectedLayout.h }))}
                  className={cn(
                    'rounded px-2 py-1 text-[length:var(--wk-text-xs)] font-medium transition-colors',
                    selectedLayout.w === preset.w
                      ? 'bg-[var(--wk-primary)] text-[var(--wk-primary-fg)]'
                      : 'text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)] hover:text-[var(--wk-fg)]',
                  )}
                >
                  {t(preset.labelKey)}
                </button>
              ))}
            </div>

            <div className="flex flex-wrap items-center gap-1 rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-0.5">
              {HEIGHT_PRESETS.map((preset) => (
                <button
                  key={preset.h}
                  type="button"
                  onClick={() => commitLayouts(resizeWidget(layouts, selectedIdx, { w: selectedLayout.w, h: preset.h }))}
                  className={cn(
                    'rounded px-2 py-1 text-[length:var(--wk-text-xs)] font-medium transition-colors',
                    selectedLayout.h === preset.h
                      ? 'bg-[var(--wk-primary)] text-[var(--wk-primary-fg)]'
                      : 'text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)] hover:text-[var(--wk-fg)]',
                  )}
                >
                  {t(preset.labelKey)}
                </button>
              ))}
            </div>

            <Select
              aria-label={t('builder.chart')}
              value={selectedSource.chart ?? defaultChart}
              onChange={(e) => updateWidget(selectedIdx, { chart: e.target.value as ChartType })}
              className="h-8 w-36 text-[length:var(--wk-text-xs)]"
            >
              {CHART_OPTIONS.map((c) => (
                <option key={c} value={c}>
                  {t(`chart.${c}`)}
                </option>
              ))}
            </Select>

            {onEditSource && (
              <Button size="sm" variant="secondary" onClick={() => onEditSource(selectedIdx)}>
                <SlidersHorizontal className="h-3.5 w-3.5" aria-hidden="true" />
                {t('layout.configureSource')}
              </Button>
            )}

            {sources.length < 12 && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => duplicateWidget(selectedIdx)}
                title={t('layout.duplicateWidget')}
              >
                <Copy className="h-3.5 w-3.5" aria-hidden="true" />
              </Button>
            )}

            {sources.length > 1 && (
              <Button
                size="sm"
                variant="danger"
                onClick={() => removeWidget(selectedIdx)}
                title={t('builder.removeSource', { n: (selectedIdx ?? 0) + 1 })}
              >
                <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
              </Button>
            )}
          </div>
        </div>
      )}

      <div
        ref={gridRef}
        className="reports-dashboard-grid relative grid min-w-0 grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-12"
        data-testid="report-sources"
      >
        {dragPreview && (
          <div
            aria-hidden="true"
            style={
              {
                '--rg-col': dragPreview.target.col,
                '--rg-row': dragPreview.target.row,
                '--rg-w': dragPreview.target.w,
                '--rg-h': dragPreview.target.h,
              } as React.CSSProperties
            }
            className="reports-dashboard-item pointer-events-none z-10 min-h-[140px] rounded-[var(--wk-r-3)] border-2 border-dashed border-[var(--wk-primary)] bg-[var(--wk-primary-soft)]/70"
          />
        )}

        {orderedIndices.map((i) => {
          const src = sources[i]!;
          const loadedResult = results[i];
          const result = loadedResult ?? { dataset_id: src.dataset_id };
          const pending = !loadedResult && loadingResults;
          const layout = layouts[i]!;
          const dataset = datasetByID.get(src.dataset_id);
          const widgetTitle = src.title || result.title?.[lang] || dataset?.title?.[lang] || src.dataset_id;
          const widgetChart = (src.chart ?? defaultChart) as ChartType;
          const columnLabels = Object.fromEntries(
            [...(dataset?.dimensions ?? []), ...(dataset?.metrics ?? [])].map((field) => [
              field.name,
              field.label?.[lang] || field.name,
            ]),
          );
          // Dashboard filters this widget's dataset does not have: say so, the figures are not narrowed.
          const ignored = (result.ignored_filters ?? [])
            .map((f) => filterLabel(datasetByID, f, lang))
            .join(', ');
          const isSelected = editMode && selectedIdx === i;
          const isDraggingThis = dragPreview?.index === i;

          return (
            <Card
              key={`${reportId}-${i}-${src.dataset_id}`}
              data-testid={`dashboard-widget-${i}`}
              aria-label={widgetTitle}
              aria-busy={pending || undefined}
              style={
                {
                  '--rg-col': layout.col,
                  '--rg-row': layout.row,
                  '--rg-w': layout.w,
                  '--rg-h': layout.h,
                } as React.CSSProperties
              }
              onClick={() => editMode && onSelect(i)}
              className={cn(
                'reports-dashboard-item relative flex min-w-0 flex-col overflow-hidden transition-shadow',
                !pairedKpis.has(i) && 'md:max-lg:col-span-2',
                editMode && 'cursor-pointer hover:border-[var(--wk-primary)]/60',
                isSelected && 'ring-2 ring-[var(--wk-primary)]',
                isDraggingThis && 'opacity-65 shadow-lg',
              )}
            >
              <CardHeader
                bordered
                className="reports-dashboard-header min-h-[52px] flex-row flex-wrap items-center justify-between gap-2 px-4 py-2.5"
              >
                <div
                  onPointerDown={editMode ? (e) => startPointerDrag(e, i) : undefined}
                  className={cn(
                    'reports-dashboard-title flex min-w-0 flex-1 items-center gap-2',
                    editMode && 'lg:cursor-grab lg:select-none lg:active:cursor-grabbing',
                  )}
                >
                  {editMode && (
                    <GripVertical className="hidden h-4 w-4 shrink-0 text-[var(--wk-primary)] lg:block" aria-hidden="true" />
                  )}
                  <CardTitle className="min-w-0 text-[length:var(--wk-text-sm)] leading-snug [overflow-wrap:anywhere]" title={widgetTitle}>
                    {widgetTitle}
                  </CardTitle>
                  {dataset?.dimensions?.some((d) => d.type === 'date' && result.columns?.some((c) => c.name === d.name)) && (
                    <Badge variant="default" className="shrink-0 text-[10px]" title={t('dashboard.utcDay')} aria-label={t('dashboard.utcDay')}>
                      UTC
                    </Badge>
                  )}
                  {ignored && (
                    <span
                      role="img"
                      data-testid="filter-ignored"
                      aria-label={t('dashboard.filterIgnored', { fields: ignored })}
                      title={t('dashboard.filterIgnored', { fields: ignored })}
                      className="shrink-0 text-[var(--wk-muted-fg)]"
                    >
                      <FilterX className="h-3.5 w-3.5" aria-hidden="true" />
                    </span>
                  )}
                </div>
                <div ref={toolbarRef(i)} className="flex shrink-0 items-center empty:hidden" onClick={(e) => e.stopPropagation()} />

                {editMode && (
                  <div className="flex shrink-0 items-center gap-1" onClick={(e) => e.stopPropagation()}>
                    <Badge variant="default" className="font-mono text-[11px]">
                      {resizingInfo?.index === i
                        ? `${resizingInfo.w}×${resizingInfo.h}`
                        : `${layout.w}×${layout.h}`}
                    </Badge>
                    {onEditSource && (
                      <Button
                        size="icon"
                        variant="ghost"
                        className="h-7 w-7"
                        aria-label={t('layout.configureSource')}
                        title={t('layout.configureSource')}
                        onClick={() => onEditSource(i)}
                      >
                        <SlidersHorizontal className="h-3.5 w-3.5" aria-hidden="true" />
                      </Button>
                    )}
                    {sources.length > 1 && (
                      <Button
                        size="icon"
                        variant="ghost"
                        className="h-7 w-7 text-[var(--wk-danger)] hover:bg-[var(--wk-danger-soft)]"
                        aria-label={t('builder.removeSource', { n: i + 1 })}
                        title={t('builder.removeSource', { n: i + 1 })}
                        onClick={() => removeWidget(i)}
                      >
                        <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                      </Button>
                    )}
                  </div>
                )}
              </CardHeader>

              <CardContent className="flex min-h-0 flex-1 flex-col p-4">
                {pending ? (
                  <div aria-hidden="true" className="space-y-3 motion-safe:animate-pulse">
                    <div className={cn('rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)]', widgetChart === 'kpi' ? 'h-9 w-24' : 'h-44 w-full')} />
                    <div className="h-3 w-1/3 rounded bg-[var(--wk-subtle)]" />
                  </div>
                ) : !loadedResult ? (
                  <p className="flex min-h-20 items-center justify-center gap-2 text-center text-[length:var(--wk-text-sm)] text-[var(--wk-warning)]">
                    <CircleAlert className="h-4 w-4 shrink-0" aria-hidden="true" />
                    {t('dashboard.sourceUnavailable')}
                  </p>
                ) : (
                  <ReportChart
                    source={result}
                    chart={widgetChart}
                    title={widgetTitle}
                    columnLabels={columnLabels}
                    valueLabels={datasetValueLabels(dataset, lang)}
                    columnWidths={src.column_widths}
                    editableWidths={editMode}
                    onColumnWidthsChange={(nextWidths) => updateWidget(i, { column_widths: nextWidths })}
                    toolbarTarget={toolbarEls[i]}
                    drill={editMode || !allowDrill ? undefined : drillTargets(dataset, src, result, filters)}
                  />
                )}
              </CardContent>

              {editMode && (
                <button
                  type="button"
                  aria-label={t('layout.resizeWidget', { title: widgetTitle })}
                  title={t('layout.resizeWidget', { title: widgetTitle })}
                  onPointerDown={(e) => startPointerResize(e, i)}
                  className="absolute right-1 bottom-1 hidden h-6 w-6 lg:flex cursor-nwse-resize items-center justify-center rounded text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)] hover:text-[var(--wk-primary)]"
                >
                  <Maximize2 className="h-3.5 w-3.5 rotate-90" aria-hidden="true" />
                </button>
              )}
            </Card>
          );
        })}
      </div>
    </div>
  );
}
