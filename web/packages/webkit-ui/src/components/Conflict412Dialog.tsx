import React from 'react';
import { AlertTriangle, RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from './primitives';
import { Dialog } from './Dialog';

// Hộp so sánh khi ghi gặp 412 (If-Match cũ). Tách file riêng để `useConflict412` (Form.tsx) nạp lười:
// mã của hộp chỉ tải khi thật sự có xung đột, không nằm trong bundle ban đầu.

function show(v: unknown): string {
  if (v === undefined || v === null || v === '') return '—';
  if (Array.isArray(v)) return v.map(show).join(', ');
  if (typeof v === 'object') return JSON.stringify(v);
  return String(v);
}

export interface Conflict412BannerProps {
  localValues: Record<string, unknown>;
  serverValues: Record<string, unknown>;
  fieldLabels?: Record<string, string>;
  onReloadLatest: () => void;
}

export function Conflict412Banner({
  localValues,
  serverValues,
  fieldLabels,
  onReloadLatest,
}: Conflict412BannerProps) {
  const { t } = useTranslation('core');
  const keys = Array.from(new Set([...Object.keys(localValues), ...Object.keys(serverValues)]));
  const diffKeys = keys.filter(
    (k) => JSON.stringify(localValues[k]) !== JSON.stringify(serverValues[k]),
  );
  const rows = diffKeys.length > 0 ? diffKeys : keys;

  return (
    <div
      role="alert"
      className="flex flex-col gap-3 rounded-[var(--wk-r-2)] bg-[var(--wk-danger-soft)] px-4 py-3 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]"
    >
      <div className="flex items-start gap-3">
        <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-[var(--wk-danger)]" aria-hidden="true" />
        <div>
          <strong>{t('errors.conflict412Title')}</strong> {t('errors.conflict412Desc')}
        </div>
      </div>

      <div className="overflow-x-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)]">
        <table className="w-full border-separate border-spacing-0 text-left text-[length:var(--wk-text-sm)]">
          <thead>
            <tr>
              <th scope="col" className="border-b border-[var(--wk-border)] bg-[var(--wk-subtle)] px-3 py-2 text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-muted-fg)]">
                {t('errors.field')}
              </th>
              <th scope="col" className="border-b border-[var(--wk-border)] bg-[var(--wk-subtle)] px-3 py-2 text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-muted-fg)]">
                {t('errors.yourValue')}
              </th>
              <th scope="col" className="border-b border-[var(--wk-border)] bg-[var(--wk-subtle)] px-3 py-2 text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-muted-fg)]">
                {t('errors.serverValue')}
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map((k, idx) => (
              <tr key={k}>
                <th
                  scope="row"
                  className={`px-3 py-2.5 font-normal text-[var(--wk-muted-fg)] ${idx < rows.length - 1 ? 'border-b border-[var(--wk-border)]' : ''}`}
                >
                  {fieldLabels?.[k] ?? k}
                </th>
                <td className={`px-3 py-2.5 ${idx < rows.length - 1 ? 'border-b border-[var(--wk-border)]' : ''}`}>
                  {show(localValues[k])}
                </td>
                <td className={`px-3 py-2.5 font-semibold ${idx < rows.length - 1 ? 'border-b border-[var(--wk-border)]' : ''}`}>
                  {show(serverValues[k])}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <Button size="sm" variant="primary" className="h-8 px-3" onClick={onReloadLatest}>
          <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
          {t('errors.reloadLatest')}
        </Button>
        <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
          {t('errors.conflict412KeepNote')}
        </span>
      </div>
    </div>
  );
}

export interface Conflict412DialogProps {
  open: boolean;
  onClose: () => void;
  localValues: Record<string, unknown>;
  serverValues: Record<string, unknown>;
  fieldLabels?: Record<string, string>;
  onReloadLatest: () => void;
  /** Tiêu đề dialog (mặc định: tiêu đề 412). */
  title?: string;
  /** Nội dung form hiển thị dưới hộp xung đột. */
  children?: React.ReactNode;
  /** Thay footer mặc định (chỉ nút Huỷ; nút "Tải bản mới nhất" nằm ở hộp xung đột). */
  footer?: React.ReactNode;
}

export function Conflict412Dialog({
  open,
  onClose,
  localValues,
  serverValues,
  fieldLabels,
  onReloadLatest,
  title,
  children,
  footer,
}: Conflict412DialogProps) {
  const { t } = useTranslation('core');

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title ?? t('errors.conflict412Title')}
      maxWidthClass="max-w-[600px]"
      footer={
        footer ?? (
          <Button variant="outline" onClick={onClose}>
            {t('app.cancel')}
          </Button>
        )
      }
    >
      <div className="space-y-4">
        <Conflict412Banner
          localValues={localValues}
          serverValues={serverValues}
          fieldLabels={fieldLabels}
          onReloadLatest={onReloadLatest}
        />
        {children}
      </div>
    </Dialog>
  );
}
