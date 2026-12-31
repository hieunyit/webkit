import type { Table } from '@tanstack/react-table';
import { useTranslation } from 'react-i18next';
import { Button, Select } from './primitives';

export function DataTablePagination<T>({
  table,
  clientSide,
  totalItems,
  pageSize,
  effectivePageSize,
  onPageSizeChange,
  hasPrevPage,
  hasNextPage,
  onPrevPage,
  onNextPage,
}: {
  table: Table<T>;
  clientSide: boolean;
  totalItems: number | undefined;
  pageSize: number;
  effectivePageSize: number;
  onPageSizeChange: ((size: number) => void) | undefined;
  hasPrevPage: boolean;
  hasNextPage: boolean;
  onPrevPage: (() => void) | undefined;
  onNextPage: (() => void) | undefined;
}) {
  const { t } = useTranslation('core');
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-4 py-3 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
      {totalItems !== undefined && (
        <span className="mr-auto font-medium tabular-nums">{t('app.totalItems', { count: totalItems })}</span>
      )}
      {(onPageSizeChange || clientSide) && (
        <div className="ml-auto flex items-center gap-2 sm:mr-2">
          <Select
            aria-label={t('app.pageSize')}
            value={String(clientSide ? effectivePageSize : pageSize)}
            onChange={(e) => {
              const size = Number(e.target.value);
              if (clientSide) table.setPageSize(size);
              else onPageSizeChange?.(size);
            }}
            className="h-8 w-20 text-[length:var(--wk-text-xs)]"
          >
            {[20, 50, 100, 200].map((s) => (
              <option key={s} value={s}>
                {s}
              </option>
            ))}
          </Select>
          <span>{t('app.pageSize')}</span>
        </div>
      )}
      <div className="flex max-w-full flex-wrap items-center justify-end gap-2 max-sm:basis-full max-sm:[&>button]:flex-1">
        {(onPrevPage || clientSide) && (
          <Button size="md" variant="outline" disabled={clientSide ? !table.getCanPreviousPage() : !hasPrevPage} onClick={clientSide ? () => table.previousPage() : onPrevPage}>
            {t('app.previousPage')}
          </Button>
        )}
        {(onNextPage || clientSide) && (
          <Button size="md" variant="outline" disabled={clientSide ? !table.getCanNextPage() : !hasNextPage} onClick={clientSide ? () => table.nextPage() : onNextPage}>
            {t('app.nextPage')}
          </Button>
        )}
      </div>
    </div>
  );
}
