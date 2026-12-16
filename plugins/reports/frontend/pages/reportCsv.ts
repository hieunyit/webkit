import type { SourceResult } from '../api/client';
import { downloadBlob } from '@hieunyit/webkit-ui';

type Cell = string | number | boolean | null;

/** Serialize only the aggregate rows returned by the viewer-authorized dataset query. */
export function serializeReportCsv(source: SourceResult, labels: Record<string, string> = {}): string {
  const columns = source.columns ?? [];
  const rows = (source.rows ?? []) as Cell[][];
  const encode = (value: unknown) => {
    const raw = value == null
      ? ''
      : typeof value === 'string'
        ? value
        : typeof value === 'object'
          ? JSON.stringify(value) ?? String(value)
          : String(value);
    // Spreadsheet formula injection: make dangerous leading characters literal before RFC 4180 quoting.
    const safe = typeof value === 'string' && /^\s*[=+@\-\t\r]/.test(raw) ? `'${raw}` : raw;
    return `"${safe.replace(/"/g, '""')}"`;
  };
  const header = columns.map((column) => encode(labels[column.name] || column.name));
  const records = rows.map((row) => columns.map((_, index) => encode(row[index])).join(','));
  return `\uFEFF${[header.join(','), ...records].join('\r\n')}`;
}

export function downloadReportCsv(source: SourceResult, title: string, labels: Record<string, string> = {}): void {
  const csv = serializeReportCsv(source, labels);
  const filename = title.normalize('NFKD').replace(/[\u0300-\u036f]/g, '').replace(/[^A-Za-z0-9._-]+/g, '_').replace(/^_+|_+$/g, '') || 'report';
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' });
  downloadBlob(blob, `${filename}.csv`);
}
