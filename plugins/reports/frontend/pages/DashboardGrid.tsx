import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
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
  CardDescription,
  CardHeader,
  CardTitle,
  Select,
  cn,
} from '@hieunyit/webkit-ui';
import type { ChartType, Dataset, ReportSource, SourceResult, WidgetLayout } from '../api/client';
import { ReportChart } from './ReportChart';
import { clampLayout, moveWidget, resizeWidget, resolveLayouts, swapWidgets } from './layoutUtils';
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

const CHART_OPTIONS: ChartType[] = ['kpi', 'bar', 'line', 'area', 'donut', 'table'];

export function DashboardGrid({
  reportId,
  sources,
  results,
  defaultChart,
  datasetByID,
  lang,
  editMode,
  selectedIdx,
  onSelect,
  onChangeSources,
  onEditSource,
}: {
  reportId: string;
  sources: ReportSource[];
  results: SourceResult[];
  defaultChart: ChartType;
  datasetByID: Map<string, Dataset>;
  lang: 'vi' | 'en';
  editMode: boolean;
  selectedIdx: number | null;
  onSelect: (index: number | null) => void;
  onChangeSources: (next: ReportSource[]) => void;
  onEditSource?: (index: number) => void;
}) {
  const { t } = useTranslation('reports');
  const gridRef = useRef<HTMLDivElement>(null);
  const [draggingIdx, setDraggingIdx] = useState<number | null>(null);
  const [dropTargetIdx, setDropTargetIdx] = useState<number | null>(null);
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

  function removeWidget(index: number) {
    if (sources.length <= 1) return;
    const filtered = sources.filter((_, i) => i !== index);
    onChangeSources(filtered);
    onSelect(null);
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
      setResizingInfo(null);
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
    };

    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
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

            <div className="flex items-center gap-1 rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-0.5">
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

            <div className="flex items-center gap-1 rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-0.5">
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

            {sources.length > 1 && (
              <Button
                size="sm"
                variant="danger"
                onClick={() => removeWidget(selectedIdx)}
                title={t('builder.removeSource')}
              >
                <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
              </Button>
            )}
          </div>
        </div>
      )}

      <div
        ref={gridRef}
        className="reports-dashboard-grid grid min-w-0 grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-12"
        data-testid="report-sources"
      >
        {orderedIndices.map((i) => {
          const src = sources[i]!;
          const result = results[i] ?? { dataset_id: src.dataset_id };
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
          const dimensions = result.columns?.filter((c) => c.role === 'dimension').length ?? 0;
          const metrics = result.columns?.filter((c) => c.role === 'metric').length ?? 0;
          const isSelected = editMode && selectedIdx === i;
          const isDropTarget = editMode && dropTargetIdx === i && draggingIdx !== i;

          return (
            <Card
              key={`${reportId}-${i}-${src.dataset_id}`}
              data-testid={`dashboard-widget-${i}`}
              aria-label={widgetTitle}
              draggable={editMode}
              style={
                {
                  '--rg-col': layout.col,
                  '--rg-row': layout.row,
                  '--rg-w': layout.w,
                  '--rg-h': layout.h,
                } as React.CSSProperties
              }
              onClick={() => editMode && onSelect(i)}
              onDragStart={(e) => {
                if (!editMode) return;
                setDraggingIdx(i);
                onSelect(i);
                e.dataTransfer.effectAllowed = 'move';
                e.dataTransfer.setData('text/plain', String(i));
              }}
              onDragOver={(e) => {
                if (!editMode || draggingIdx === null) return;
                e.preventDefault();
                setDropTargetIdx(i);
              }}
              onDragLeave={() => {
                if (dropTargetIdx === i) setDropTargetIdx(null);
              }}
              onDrop={(e) => {
                if (!editMode || draggingIdx === null) return;
                e.preventDefault();
                if (draggingIdx !== i) {
                  commitLayouts(swapWidgets(layouts, draggingIdx, i));
                  onSelect(i);
                }
                setDraggingIdx(null);
                setDropTargetIdx(null);
              }}
              onDragEnd={() => {
                setDraggingIdx(null);
                setDropTargetIdx(null);
              }}
              className={cn(
                'reports-dashboard-item relative flex min-w-0 flex-col overflow-hidden transition-shadow',
                widgetChart === 'kpi' ? 'md:col-span-1' : 'md:col-span-2',
                editMode && 'cursor-pointer hover:border-[var(--wk-primary)]/60',
                isSelected && 'ring-2 ring-[var(--wk-primary)]',
                isDropTarget && 'border-dashed border-2 border-[var(--wk-primary)] bg-[var(--wk-primary-soft)]/40',
              )}
            >
              <CardHeader
                bordered
                className={cn(
                  'flex flex-row items-center justify-between gap-2 px-4 py-3',
                  editMode && 'cursor-grab active:cursor-grabbing',
                )}
              >
                <div className="flex min-w-0 items-center gap-2">
                  {editMode && (
                    <GripVertical className="h-4 w-4 shrink-0 text-[var(--wk-muted-fg)]" aria-hidden="true" />
                  )}
                  <div className="min-w-0">
                    <CardTitle className="truncate text-[length:var(--wk-text-sm)]">{widgetTitle}</CardTitle>
                    {result.rows && widgetChart !== 'kpi' && (
                      <CardDescription className="truncate text-[length:var(--wk-text-xs)]">
                        {t('sourceSummary', { rows: result.rows.length, dimensions, metrics })}
                      </CardDescription>
                    )}
                  </div>
                </div>

                {editMode && (
                  <div className="flex shrink-0 items-center gap-1" onClick={(e) => e.stopPropagation()}>
                    <Badge variant="default" className="font-mono text-[11px]">
                      {resizingInfo?.index === i
                        ? `${resizingInfo.w}×${resizingInfo.h}`
                        : `${layout.w}×${layout.h}`}
                    </Badge>
                  </div>
                )}
              </CardHeader>

              <CardContent className="flex min-h-0 flex-1 flex-col p-4">
                <ReportChart
                  source={result}
                  chart={widgetChart}
                  title={widgetTitle}
                  columnLabels={columnLabels}
                  columnWidths={src.column_widths}
                  editableWidths={editMode}
                  onColumnWidthsChange={(nextWidths) => updateWidget(i, { column_widths: nextWidths })}
                />
              </CardContent>

              {editMode && (
                <button
                  type="button"
                  aria-label={t('layout.resizeWidget', { title: widgetTitle })}
                  title={t('layout.resizeWidget', { title: widgetTitle })}
                  onPointerDown={(e) => startPointerResize(e, i)}
                  className="absolute right-1 bottom-1 flex h-6 w-6 cursor-nwse-resize items-center justify-center rounded text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)] hover:text-[var(--wk-primary)]"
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
