import type { ReportSource, WidgetLayout } from '../api/client';

export const GRID_COLS = 12;
export const MIN_W = 2;
export const MIN_H = 1;
export const MAX_H = 8;

export function clampLayout(raw: WidgetLayout): WidgetLayout {
  const w = Math.max(MIN_W, Math.min(GRID_COLS, Math.round(raw.w)));
  const h = Math.max(MIN_H, Math.min(MAX_H, Math.round(raw.h)));
  const col = Math.max(1, Math.min(GRID_COLS - w + 1, Math.round(raw.col)));
  const row = Math.max(1, Math.min(100, Math.round(raw.row)));
  return { col, row, w, h };
}

function collides(a: WidgetLayout, b: WidgetLayout): boolean {
  if (a.col + a.w <= b.col || b.col + b.w <= a.col) return false;
  if (a.row + a.h <= b.row || b.row + b.h <= a.row) return false;
  return true;
}

/**
 * Computes default 12-column grid positions for sources missing explicit `layout`
 * and compacts/resolves any overlapping positions deterministically.
 */
export function resolveLayouts(sources: ReportSource[]): WidgetLayout[] {
  const result: WidgetLayout[] = new Array(sources.length);
  let cursorCol = 1;
  let cursorRow = 1;
  let rowMaxH = 1;

  for (let i = 0; i < sources.length; i++) {
    const src = sources[i]!;
    if (src.layout) {
      result[i] = clampLayout(src.layout);
      continue;
    }
    const isKpi = src.chart === 'kpi' || (src.query.group_by?.length ?? 0) === 0;
    const defaultW = sources.length === 1 ? 12 : isKpi ? 3 : 6;
    const defaultH = isKpi ? 1 : 2;
    if (cursorCol + defaultW - 1 > GRID_COLS) {
      cursorCol = 1;
      cursorRow += rowMaxH;
      rowMaxH = 1;
    }
    result[i] = { col: cursorCol, row: cursorRow, w: defaultW, h: defaultH };
    cursorCol += defaultW;
    rowMaxH = Math.max(rowMaxH, defaultH);
  }

  return packLayouts(result);
}

/**
 * Resolves overlaps while keeping `pinnedIndex` (if given) at its desired slot.
 */
export function packLayouts(layouts: WidgetLayout[], pinnedIndex = -1): WidgetLayout[] {
  const placed = layouts.map((l) => clampLayout(l));
  const order = layouts.map((_, i) => i).sort((a, b) => {
    if (a === pinnedIndex) return -1;
    if (b === pinnedIndex) return 1;
    const la = placed[a]!;
    const lb = placed[b]!;
    return la.row !== lb.row ? la.row - lb.row : la.col - lb.col;
  });

  const committed: WidgetLayout[] = [];
  for (const idx of order) {
    let cur = { ...placed[idx]! };
    if (idx === pinnedIndex) {
      cur = clampLayout(cur);
    } else if (committed.some((other) => collides(cur, other))) {
      // Scan forward row-by-row from col 1 so displaced widgets never leave an orphan gap on their left.
      let placedSlot: WidgetLayout | null = null;
      for (let r = cur.row; r <= 100 && !placedSlot; r++) {
        for (let c = 1; c <= GRID_COLS - cur.w + 1; c++) {
          const candidate = { ...cur, row: r, col: c };
          if (!committed.some((other) => collides(candidate, other))) {
            placedSlot = candidate;
            break;
          }
        }
      }
      if (placedSlot) cur = placedSlot;
    }
    placed[idx] = cur;
    committed.push(cur);
  }

  // Pull items upward greedily without overlapping pinned or earlier items (clean compact feel).
  const byRow = layouts.map((_, i) => i).sort((a, b) => {
    const la = placed[a]!;
    const lb = placed[b]!;
    return la.row !== lb.row ? la.row - lb.row : la.col - lb.col;
  });
  for (const idx of byRow) {
    if (idx === pinnedIndex) continue;
    let cur = { ...placed[idx]! };
    while (cur.row > 1) {
      const candidate = { ...cur, row: cur.row - 1 };
      const hits = placed.some((other, j) => j !== idx && collides(candidate, other));
      if (hits) break;
      cur = candidate;
    }
    placed[idx] = cur;
  }

  return placed;
}

/** Swaps or moves widget `fromIndex` onto target widget `toIndex` or explicit target coords. */
export function moveWidget(
  layouts: WidgetLayout[],
  fromIndex: number,
  target: { col: number; row: number },
): WidgetLayout[] {
  const next = layouts.map((l) => ({ ...l }));
  const item = next[fromIndex];
  if (!item) return layouts;
  next[fromIndex] = clampLayout({ ...item, col: target.col, row: target.row });
  return packLayouts(next, fromIndex);
}

/** Swaps two widgets cleanly (preserves sizes while exchanging top-left slots). */
export function swapWidgets(layouts: WidgetLayout[], a: number, b: number): WidgetLayout[] {
  if (a === b || !layouts[a] || !layouts[b]) return layouts;
  const next = layouts.map((l) => ({ ...l }));
  const la = next[a]!;
  const lb = next[b]!;
  next[a] = clampLayout({ ...la, col: lb.col, row: lb.row });
  next[b] = clampLayout({ ...lb, col: la.col, row: la.row });
  return packLayouts(next, a);
}

export function resizeWidget(
  layouts: WidgetLayout[],
  index: number,
  size: { w: number; h: number },
): WidgetLayout[] {
  const next = layouts.map((l) => ({ ...l }));
  const item = next[index];
  if (!item) return layouts;
  next[index] = clampLayout({ ...item, w: size.w, h: size.h });
  return packLayouts(next, index);
}

/** Finds the first collision-free slot (row, col) for a newly added or duplicated panel. */
export function findNextSlot(layouts: WidgetLayout[], w = 6, h = 2): WidgetLayout {
  const clampedW = Math.max(MIN_W, Math.min(GRID_COLS, w));
  const clampedH = Math.max(MIN_H, Math.min(MAX_H, h));
  for (let r = 1; r <= 100; r++) {
    for (let c = 1; c <= GRID_COLS - clampedW + 1; c++) {
      const candidate: WidgetLayout = { col: c, row: r, w: clampedW, h: clampedH };
      if (!layouts.some((other) => collides(candidate, other))) {
        return candidate;
      }
    }
  }
  return { col: 1, row: 1, w: clampedW, h: clampedH };
}
