import React, { useCallback, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@hieunyit/webkit-core';
import { Button } from './primitives';
import type { UploadFieldProps, UploadFn } from './UploadField';

type Status = 'uploading' | 'done' | 'error' | 'cancelled';

interface Item {
  id: string;
  file: File;
  status: Status;
  percent: number;
  error?: string;
  /** Giữ nguyên khi thử lại: server trả kết quả cũ thay vì lưu hai lần (Idempotency-Key). */
  key: string;
  controller?: AbortController;
}

function newKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') return crypto.randomUUID();
  return `${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

export default function UploadFieldImpl<T>({
  label,
  hint,
  accept,
  maxBytes,
  multiple = false,
  disabled = false,
  upload,
  onUploaded,
  className,
}: UploadFieldProps<T>) {
  const { t } = useTranslation('core');
  const inputId = useId();
  const hintId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const [items, setItems] = useState<Item[]>([]);
  const [dragging, setDragging] = useState(false);
  const [announce, setAnnounce] = useState('');

  const patch = useCallback((id: string, p: Partial<Item>) => {
    setItems((prev) => prev.map((x) => (x.id === id ? { ...x, ...p } : x)));
  }, []);

  const run = useCallback(
    async (item: Item, fn: UploadFn<T>) => {
      const controller = new AbortController();
      patch(item.id, { status: 'uploading', percent: 0, error: undefined, controller });
      setAnnounce(t('upload.started', { name: item.file.name }));
      try {
        const res = await fn(item.file, {
          signal: controller.signal,
          idempotencyKey: item.key,
          onProgress: (p) => patch(item.id, { percent: p.percent }),
        });
        patch(item.id, { status: 'done', percent: 100, controller: undefined });
        setAnnounce(t('upload.done', { name: item.file.name }));
        onUploaded?.(res, item.file);
      } catch (err) {
        if (controller.signal.aborted) {
          patch(item.id, { status: 'cancelled', controller: undefined });
          setAnnounce(t('upload.cancelled', { name: item.file.name }));
          return;
        }
        const msg = errorText(err);
        patch(item.id, { status: 'error', error: msg, controller: undefined });
        setAnnounce(t('upload.failed', { name: item.file.name, error: msg }));
      }
    },
    [onUploaded, patch, t],
  );

  const addFiles = useCallback(
    (files: FileList | File[] | null) => {
      if (!files || disabled) return;
      const list = Array.from(files).slice(0, multiple ? undefined : 1);
      const next: Item[] = list.map((file) => ({ id: newKey(), key: newKey(), file, status: 'uploading', percent: 0 }));
      setItems((prev) => (multiple ? [...prev, ...next] : next));
      for (const it of next) {
        if (maxBytes && it.file.size > maxBytes) {
          const msg = t('upload.tooLarge', { max: formatBytes(maxBytes) });
          // Báo lỗi ngay, không gửi file quá cỡ lên server.
          setTimeout(() => patch(it.id, { status: 'error', error: msg }), 0);
          setAnnounce(t('upload.failed', { name: it.file.name, error: msg }));
          continue;
        }
        void run(it, upload);
      }
    },
    [disabled, maxBytes, multiple, patch, run, t, upload],
  );

  return (
    <div className={className} data-testid="wk-upload-field">
      <div
        className={`rounded-[var(--wk-r-2)] border-2 border-dashed px-4 py-6 text-center transition-colors ${
          dragging ? 'border-[var(--wk-primary)] bg-[var(--wk-subtle)]' : 'border-[var(--wk-border)]'
        } ${disabled ? 'opacity-60' : ''}`}
        onDragOver={(e) => {
          e.preventDefault();
          if (!disabled) setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDragging(false);
          addFiles(e.dataTransfer.files);
        }}
        data-testid="wk-dropzone"
      >
        <label htmlFor={inputId} className="block cursor-pointer text-[length:var(--wk-text-sm)] font-medium">
          {label ?? t('upload.label')}
        </label>
        <p id={hintId} className="mt-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
          {hint ?? t('upload.hint')}
          {maxBytes ? ` ${t('upload.max', { max: formatBytes(maxBytes) })}` : ''}
        </p>
        <input
          ref={inputRef}
          id={inputId}
          type="file"
          className="mx-auto mt-3 block text-[length:var(--wk-text-sm)]"
          accept={accept}
          multiple={multiple}
          disabled={disabled}
          aria-describedby={hintId}
          onChange={(e) => {
            addFiles(e.target.files);
            e.target.value = '';
          }}
        />
      </div>
      {items.length > 0 && (
        <ul className="mt-3 space-y-2" aria-label={t('upload.listLabel')}>
          {items.map((it) => (
            <li key={it.id} className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] p-2" data-status={it.status}>
              <div className="flex items-center justify-between gap-2 text-[length:var(--wk-text-sm)]">
                <span className="min-w-0 truncate" title={it.file.name}>
                  {it.file.name} <span className="text-[var(--wk-muted-fg)]">({formatBytes(it.file.size)})</span>
                </span>
                <span className="flex shrink-0 gap-1">
                  {it.status === 'uploading' && (
                    <Button size="sm" variant="ghost" onClick={() => it.controller?.abort()} aria-label={t('upload.cancelFile', { name: it.file.name })}>
                      {t('upload.cancel')}
                    </Button>
                  )}
                  {(it.status === 'error' || it.status === 'cancelled') && !(maxBytes && it.file.size > maxBytes) && (
                    <Button size="sm" variant="secondary" onClick={() => void run(it, upload)} aria-label={t('upload.retryFile', { name: it.file.name })}>
                      {t('upload.retry')}
                    </Button>
                  )}
                  {it.status !== 'uploading' && (
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => setItems((prev) => prev.filter((x) => x.id !== it.id))}
                      aria-label={t('upload.removeFile', { name: it.file.name })}
                    >
                      ×
                    </Button>
                  )}
                </span>
              </div>
              {it.status === 'uploading' && (
                <progress
                  className="mt-1 h-1.5 w-full"
                  max={100}
                  value={it.percent}
                  aria-label={t('upload.progress', { name: it.file.name })}
                />
              )}
              {it.status === 'error' && (
                <p role="alert" className="mt-1 text-[length:var(--wk-text-xs)] text-[var(--wk-danger)]">
                  {it.error}
                </p>
              )}
              {it.status === 'cancelled' && (
                <p className="mt-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('upload.cancelledShort')}</p>
              )}
            </li>
          ))}
        </ul>
      )}
      <p className="sr-only" aria-live="polite">
        {announce}
      </p>
    </div>
  );
}
