import type { Table } from '@tanstack/react-table';
import { SELECT_COL } from './dataTableLayout';

/** Downloads the visible columns of the loaded (client-side: filtered and sorted) rows as CSV. */
export function exportTableCsv<T>(table: Table<T>, tableId: string, clientSide: boolean) {
  const exportColumns = table.getVisibleLeafColumns().filter((column) => column.id !== SELECT_COL);
  const exportRows = clientSide ? table.getPrePaginationRowModel().rows : table.getCoreRowModel().rows;
  const encode = (value: unknown) => {
    const raw = value == null
      ? ''
      : typeof value === 'string'
        ? value
        : typeof value === 'object'
          ? JSON.stringify(value)
          : String(value);
    const safe = typeof value === 'string' && /^\s*[=+@-]/.test(raw) ? `'${raw}` : raw;
    return `"${safe.replace(/"/g, '""')}"`;
  };
  const header = exportColumns.map((column) => encode(typeof column.columnDef.header === 'string' ? column.columnDef.header : column.id));
  const records = exportRows.map((row) => exportColumns.map((column) => encode(row.getValue(column.id))).join(','));
  const csv = `\uFEFF${[header.join(','), ...records].join('\r\n')}`;
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `${tableId.replace(/[^A-Za-z0-9._-]/g, '_') || 'table'}.csv`;
  document.body.append(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
