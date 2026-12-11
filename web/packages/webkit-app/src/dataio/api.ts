import type { ExportJob, ImportRow, ImportSession, WebkitApiClient } from '@hieuny/webkit-core';

export type ImportStatus = ImportSession['status'];
export type ExportStatus = ExportJob['status'];

const IMPORT_SETTLED = new Set<ImportStatus>(['ready', 'succeeded', 'failed', 'cancelled', 'expired']);
const EXPORT_SETTLED = new Set<ExportStatus>(['succeeded', 'failed', 'cancelled', 'expired']);

export interface PollOptions<T> {
  signal?: AbortSignal;
  delaysMs?: number[];
  onUpdate?: (v: T) => void;
}

async function poll<T extends { status: string }>(
  fetchOnce: (signal?: AbortSignal) => Promise<T>,
  settled: Set<string>,
  opts?: PollOptions<T>,
): Promise<T> {
  const delays = opts?.delaysMs ?? [800, 1500, 3000, 6000];
  let attempt = 0;
  for (;;) {
    if (opts?.signal?.aborted) throw new Error('aborted');
    const item = await fetchOnce(opts?.signal);
    opts?.onUpdate?.(item);
    if (settled.has(item.status)) return item;
    await new Promise((r) => setTimeout(r, delays[Math.min(attempt++, delays.length - 1)]));
  }
}

/** Dòng tiêu đề chuẩn của loại nhập (GET /import-kinds/{kind}/template). */
export async function fetchTemplateFields(api: WebkitApiClient, kind: string): Promise<string[]> {
  const text = await api.GET('/import-kinds/{kind}/template', { path: { kind }, accept: 'text/csv' });
  const first = String(text).replace(/^\uFEFF/, '').split(/\r?\n/)[0] ?? '';
  return first
    .split(',')
    .map((s) => s.trim().replace(/^"|"$/g, ''))
    .filter(Boolean);
}

export async function uploadImport(
  api: WebkitApiClient,
  args: { csv: string; filename: string; kind: string; mode: 'create_only' | 'upsert'; scope?: string | null; params?: Record<string, unknown> },
): Promise<ImportSession> {
  const fd = new FormData();
  fd.append('file', new Blob([args.csv], { type: 'text/csv' }), args.filename);
  fd.append('kind', args.kind);
  fd.append('mode', args.mode);
  if (args.scope) fd.append('scope', args.scope);
  if (args.params) fd.append('params', JSON.stringify(args.params));
  return api.POST('/imports', { body: fd });
}

export const waitImport = (api: WebkitApiClient, id: string, opts?: PollOptions<ImportSession>) =>
  poll<ImportSession>(
    (signal) => api.GET('/imports/{import_id}', { path: { import_id: id }, background: true, signal }),
    IMPORT_SETTLED,
    opts,
  );

/** Chạy ghi dữ liệu: gửi If-Match theo ETag của getImport gần nhất (client tự gắn từ cache). */
export async function commitImport(api: WebkitApiClient, id: string, skipErrors: boolean): Promise<ImportSession> {
  return api.POST('/imports/{import_id}:commit', { path: { import_id: id }, body: { skip_errors: skipErrors } });
}

export async function listImportRows(
  api: WebkitApiClient,
  id: string,
  status?: ImportRow['status'],
  pageSize = 20,
): Promise<ImportRow[]> {
  const res = await api.GET('/imports/{import_id}/rows', { path: { import_id: id }, query: { status, page_size: pageSize } });
  return res.items ?? [];
}

export async function createExport(
  api: WebkitApiClient,
  args: { kind: string; format: 'csv' | 'json'; filter?: Record<string, unknown> },
): Promise<ExportJob> {
  return api.POST('/exports', { body: args });
}

export const waitExport = (api: WebkitApiClient, id: string, opts?: PollOptions<ExportJob>) =>
  poll<ExportJob>(
    (signal) => api.GET('/exports/{export_id}', { path: { export_id: id }, background: true, signal }),
    EXPORT_SETTLED,
    opts,
  );

/** Lưu Blob xuống máy qua thẻ <a download>. */
export function saveBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

export async function downloadExport(api: WebkitApiClient, job: ExportJob): Promise<void> {
  const accept = job.format === 'json' ? 'application/json' : 'text/csv';
  const { blob, filename } = await api.downloadBlob(`/exports/${job.id}/file`, accept);
  saveBlob(blob, filename ?? `${job.kind}-${job.id}.${job.format}`);
}
