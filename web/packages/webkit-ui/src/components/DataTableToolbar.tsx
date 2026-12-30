import React from 'react';
import type { ColumnOrderState, Table, Updater } from '@tanstack/react-table';
import { AlignJustify, Columns, Download, Pin, PinOff } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button, Checkbox } from './primitives';
import { SELECT_COL, headerText } from './dataTableLayout';
import type { useColumnMenu, useTableDensity } from './useTableView';

export function DataTableToolbar<T>({
  table,
  toolbarLeft,
  toolbarRight,
  showExport,
  onExport,
  columnMenu,
  densityState,
  enableSelection,
  setColumnOrder,
  resetLayout,
}: {
  table: Table<T>;
  toolbarLeft: React.ReactNode;
  toolbarRight: React.ReactNode;
  showExport: boolean;
  onExport: () => void;
  columnMenu: ReturnType<typeof useColumnMenu>;
  densityState: ReturnType<typeof useTableDensity>;
  enableSelection: boolean;
  setColumnOrder: (order: Updater<ColumnOrderState>) => void;
  resetLayout: () => void;
}) {
  const { t } = useTranslation('core');
  const { showColumnMenu, setShowColumnMenu, columnMenuRef, columnButtonRef } = columnMenu;
  const { compactDensity, toggleDensity } = densityState;

  const moveColumn = (colId: string, dir: -1 | 1) => {
    const current = table.getAllLeafColumns().map((c) => c.id).filter((id) => id !== SELECT_COL);
    const idx = current.indexOf(colId);
    if (idx < 0) return;
    const target = idx + dir;
    if (target < 0 || target >= current.length) return;
    const copy = [...current];
    const [removed] = copy.splice(idx, 1);
    copy.splice(target, 0, removed!);
    setColumnOrder(enableSelection ? [SELECT_COL, ...copy] : copy);
  };

  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex flex-wrap items-center gap-2 max-sm:w-full">{toolbarLeft}</div>

      <div className="relative ml-auto flex items-center gap-2">
        {toolbarRight}
        {showExport && (
          <Button variant="outline" size="md" onClick={onExport}>
            <Download className="h-4 w-4" aria-hidden="true" />
            {t('app.exportCsv')}
          </Button>
        )}
        <Button
          ref={columnButtonRef}
          variant="outline"
          size="icon"
          aria-label={t('app.columns')}
          aria-haspopup="true"
          aria-expanded={showColumnMenu}
          title={t('app.columns')}
          onClick={() => setShowColumnMenu((v) => !v)}
        >
          <Columns className="h-4 w-4" aria-hidden="true" />
        </Button>
        <Button
          variant="outline"
          size="icon"
          aria-label={t('settings.density')}
          aria-pressed={compactDensity}
          title={compactDensity ? t('settings.densityComfortable') : t('settings.densityCompact')}
          onClick={toggleDensity}
        >
          <AlignJustify className="h-4 w-4" aria-hidden="true" />
        </Button>

        {showColumnMenu && (
          <DataTableColumnMenu
            table={table}
            menuRef={columnMenuRef}
            resetLayout={resetLayout}
            moveColumn={moveColumn}
          />
        )}
      </div>
    </div>
  );
}

function DataTableColumnMenu<T>({
  table,
  menuRef,
  resetLayout,
  moveColumn,
}: {
  table: Table<T>;
  menuRef: React.RefObject<HTMLDivElement>;
  resetLayout: () => void;
  moveColumn: (colId: string, dir: -1 | 1) => void;
}) {
  const { t } = useTranslation('core');
  return (
    <div
      ref={menuRef}
      data-testid="wk-column-menu"
      className="wk-anim-pop absolute right-0 top-10 z-30 w-64 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-3 [box-shadow:var(--wk-shadow-2)]"
      role="group"
      aria-label={t('app.columns')}
    >
      <div className="mb-2 flex items-center justify-between">
        <span className="text-[length:var(--wk-text-xs)] font-semibold">{t('app.columns')}</span>
        <button
          type="button"
          className="text-[length:var(--wk-text-xs)] text-[var(--wk-primary)] hover:underline"
          onClick={resetLayout}
        >
          {t('app.resetColumns')}
        </button>
      </div>
      <div className="max-h-60 space-y-1.5 overflow-y-auto">
        {table
          .getAllLeafColumns()
          .filter((c) => c.getCanHide())
          .map((col) => {
            const isPinned = col.getIsPinned();
            return (
              <div key={col.id} className="flex items-center justify-between gap-2 text-[length:var(--wk-text-xs)]">
                <label className="flex items-center gap-2">
                  <Checkbox
                    checked={col.getIsVisible()}
                    onChange={col.getToggleVisibilityHandler()}
                  />
                  <span>{headerText(col)}</span>
                </label>
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    aria-label={t('app.moveColumnLeft', { column: headerText(col) })}
                    onClick={() => moveColumn(col.id, -1)}
                    className="inline-flex h-6 w-6 items-center justify-center text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
                  >
                    ↑
                  </button>
                  <button
                    type="button"
                    aria-label={t('app.moveColumnRight', { column: headerText(col) })}
                    onClick={() => moveColumn(col.id, 1)}
                    className="inline-flex h-6 w-6 items-center justify-center text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
                  >
                    ↓
                  </button>
                  <button
                    type="button"
                    aria-label={t(isPinned ? 'app.unpinColumn' : 'app.pinColumn', { column: headerText(col) })}
                    onClick={() => col.pin(isPinned ? false : 'left')}
                    className="inline-flex h-6 w-6 items-center justify-center text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
                  >
                    {isPinned ? <PinOff className="h-3.5 w-3.5" /> : <Pin className="h-3.5 w-3.5" />}
                  </button>
                </div>
              </div>
            );
          })}
      </div>
    </div>
  );
}
