import React, { useCallback, useContext, useEffect, useId, useRef, useState } from 'react';
import { I18nContext, useTranslation } from 'react-i18next';
import { errorText } from '@hieunyit/webkit-core';
import { Button } from './primitives';
import type { UploadFieldProps, UploadFn } from './UploadField';
import { uploadMessages } from './uploadField.i18n';

const registered = new WeakSet<object>();
/** Thêm namespace `upload` (chuỗi của chunk này) vào instance i18n, một lần. */
function ensureMessages(i18n: {
  store?: object;
  addResourceBundle: (lng: string, ns: string, res: object, deep?: boolean, overwrite?: boolean) => unknown;
}) {
  const key = i18n.store ?? i18n;
  if (registered.has(key)) return;
  registered.add(key);
  for (const [lng, msgs] of Object.entries(uploadMessages)) i18n.addResourceBundle(lng, 'upload', msgs, true, false);
}

type Status = 'uploading' | 'done' | 'error' | 'cancelled';

interface Item {
  id: string;
  file: File;
  status: Status;
  percent: number;
  error?: string;
  /** Giữ nguyên khi thử lại: server trả kết quả cũ thay vì lưu hai lần (Idempotency-Key). */
  key: string;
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
  // Đăng ký bundle `upload` trước khi useTranslation('upload') gắn vào instance i18n.
  const i18nCtx = useContext(I18nContext);
  if (i18nCtx?.i18n) ensureMessages(i18nCtx.i18n);
  const { t, i18n } = useTranslation('upload');
  ensureMessages(i18n);
  const inputId = useId();
  const hintId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const controllersRef = useRef<Map<string, AbortController>>(new Map());
  const [items, setItems] = useState<Item[]>([]);
  const [dragging, setDragging] = useState(false);
  const [announce, setAnnounce] = useState('');

  // Huỷ mọi upload còn đang chạy khi unmount (tránh rò rỉ yêu cầu và cập nhật state sau khi tháo).
  useEffect(() => {
    const controllers = controllersRef.current;
    return () => {
      for (const ac of controllers.values()) ac.abort();
      controllers.clear();
    };
  }, []);

  const patch = useCallback((id: string, p: Partial<Item>) => {
    setItems((prev) => prev.map((x) => (x.id === id ? { ...x, ...p } : x)));
  }, []);

  const run = useCallback(
    async (item: Item, fn: UploadFn<T>) => {
      // Chặn nhấn đúp "Thử lại" khi mục này đang tải lên.
      if (controllersRef.current.has(item.id)) return;
      const controller = new AbortController();
      controllersRef.current.set(item.id, controller);
      patch(item.id, { status: 'uploading', percent: 0, error: undefined });
      setAnnounce(t('started', { name: item.file.name }));
      try {
        const res = await fn(item.file, {
          signal: controller.signal,
          idempotencyKey: item.key,
          onProgress: (p) => patch(item.id, { percent: p.percent }),
        });
        if (controller.signal.aborted) return;
        patch(item.id, { status: 'done', percent: 100 });
        setAnnounce(t('done', { name: item.file.name }));
        onUploaded?.(res, item.file);
      } catch (err) {
        if (controller.signal.aborted) {
          patch(item.id, { status: 'cancelled' });
          setAnnounce(t('cancelled', { name: item.file.name }));
          return;
        }
        const msg = errorText(err);
        patch(item.id, { status: 'error', error: msg });
        setAnnounce(t('failed', { name: item.file.name, error: msg }));
      } finally {
        if (controllersRef.current.get(item.id) === controller) {
          controllersRef.current.delete(item.id);
        }
      }
    },
    [onUploaded, patch, t],
  );

  const addFiles = useCallback(
    (files: FileList | File[] | null) => {
      if (!files || disabled) return;
      const list = Array.from(files).slice(0, multiple ? undefined : 1);
      if (list.length === 0) return;
      // Chế độ một file: huỷ ngay các upload trước đó bị thay thế.
      if (!multiple) {
        for (const ac of controllersRef.current.values()) ac.abort();
        controllersRef.current.clear();
      }
      const next: Item[] = list.map((file) => {
        if (maxBytes && file.size > maxBytes) {
          const msg = t('tooLarge', { max: formatBytes(maxBytes) });
          return { id: newKey(), key: newKey(), file, status: 'error' as const, percent: 0, error: msg };
        }
        return { id: newKey(), key: newKey(), file, status: 'uploading' as const, percent: 0 };
      });
      setItems((prev) => (multiple ? [...prev, ...next] : next));
      for (const it of next) {
        if (it.status === 'error') {
          setAnnounce(t('failed', { name: it.file.name, error: it.error ?? '' }));
          continue;
        }
        void run(it, upload);
      }
    },
    [disabled, maxBytes, multiple, run, t, upload],
  );

  return (
    <div className={className} data-testid="wk-upload-field">
      <div
        className={`rounded-[var(--wk-r-2)] border-2 border-dashed px-4 py-6 text-center transition-colors ${
          dragging ? 'border-[var(--wk-primary)] bg-[var(--wk-subtle)]' : 'border-[var(--wk-border)]'
        } ${disabled ? 'bg-[var(--wk-subtle)]' : ''}`}
        onDragOver={(e) => {
          e.preventDefault();
          if (!disabled) setDragging(true);
        }}
        onDragLeave={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
            setDragging(false);
          }
        }}
        onDrop={(e) => {
          e.preventDefault();
          setDragging(false);
          addFiles(e.dataTransfer.files);
        }}
        data-testid="wk-dropzone"
      >
        <label htmlFor={inputId} className={`block text-[length:var(--wk-text-sm)] font-medium ${disabled ? 'cursor-not-allowed text-[var(--wk-muted-fg)]' : 'cursor-pointer'}`}>
          {label ?? t('label')}
        </label>
        <p id={hintId} className="mt-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
          {hint ?? t('hint')}
          {maxBytes ? ` ${t('max', { max: formatBytes(maxBytes) })}` : ''}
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
        <ul className="mt-3 space-y-2" aria-label={t('listLabel')}>
          {items.map((it) => (
            <li key={it.id} className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] p-2" data-status={it.status}>
              <div className="flex items-center justify-between gap-2 text-[length:var(--wk-text-sm)]">
                <span className="min-w-0 truncate" title={it.file.name}>
                  {it.file.name} <span className="text-[var(--wk-muted-fg)]">({formatBytes(it.file.size)})</span>
                </span>
                <span className="flex shrink-0 gap-1">
                  {it.status === 'uploading' && (
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => controllersRef.current.get(it.id)?.abort()}
                      aria-label={t('cancelFile', { name: it.file.name })}
                    >
                      {t('cancel')}
                    </Button>
                  )}
                  {(it.status === 'error' || it.status === 'cancelled') && !(maxBytes && it.file.size > maxBytes) && (
                    <Button size="sm" variant="secondary" onClick={() => void run(it, upload)} aria-label={t('retryFile', { name: it.file.name })}>
                      {t('retry')}
                    </Button>
                  )}
                  {it.status !== 'uploading' && (
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => setItems((prev) => prev.filter((x) => x.id !== it.id))}
                      aria-label={t('removeFile', { name: it.file.name })}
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
                  aria-label={t('progress', { name: it.file.name })}
                />
              )}
              {it.status === 'done' && (
                <p className="mt-1 text-[length:var(--wk-text-xs)] text-[var(--wk-success)]">{t('doneShort')}</p>
              )}
              {it.status === 'error' && (
                <p role="alert" className="mt-1 text-[length:var(--wk-text-xs)] text-[var(--wk-danger)]">
                  {it.error}
                </p>
              )}
              {it.status === 'cancelled' && (
                <p className="mt-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('cancelledShort')}</p>
              )}
            </li>
          ))}
        </ul>
      )}
      <p className="sr-only" aria-live="polite" aria-atomic="true">
        {announce}
      </p>
    </div>
  );
}
