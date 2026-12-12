import React, { useEffect, useRef } from 'react';
import {
  useForm,
  type DefaultValues,
  type FieldValues,
  type Path,
  type Resolver,
  type UseFormReturn,
  type UseFormSetError,
} from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import type { ZodType } from 'zod';
import { AlertTriangle, RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  generateIdempotencyKey,
  isApiError,
  type ApiProblem,
} from '@hieunyit/webkit-core';
import { Alert, Button } from './primitives';
import { Dialog } from './Dialog';

export function jsonPointerToFieldPath(pointer: string): string {
  return pointer
    .replace(/^\//, '')
    .split('/')
    .map((seg) => seg.replace(/~1/g, '/').replace(/~0/g, '~'))
    .join('.');
}

export function applyProblemErrorsToForm<TFieldValues extends FieldValues>(
  error: unknown,
  setError: UseFormSetError<TFieldValues>,
  knownFields?: string[],
): string[] {
  const unmapped: string[] = [];
  if (!isApiError(error)) {
    if (error instanceof Error) unmapped.push(error.message);
    return unmapped;
  }

  const problem: ApiProblem = error.problem;
  if (!problem.errors || problem.errors.length === 0) {
    unmapped.push(problem.detail || problem.title || problem.code);
    return unmapped;
  }

  const knownSet = knownFields ? new Set(knownFields) : null;
  for (const fieldErr of problem.errors) {
    if (fieldErr.pointer) {
      const path = jsonPointerToFieldPath(fieldErr.pointer);
      if (path && (!knownSet || knownSet.has(path))) {
        setError(path as Path<TFieldValues>, {
          type: fieldErr.code || 'server',
          message: fieldErr.message,
        });
        continue;
      }
    }
    unmapped.push(
      fieldErr.parameter
        ? `${fieldErr.parameter}: ${fieldErr.message}`
        : fieldErr.message,
    );
  }
  return unmapped;
}

export function useWebkitForm<TFieldValues extends FieldValues>(
  schema: ZodType<TFieldValues, any>,
  options?: {
    defaultValues?: NoInfer<DefaultValues<TFieldValues>>;
  },
): UseFormReturn<TFieldValues> {
  return useForm<TFieldValues>({
    resolver: zodResolver(schema as ZodType<TFieldValues, FieldValues>) as unknown as Resolver<TFieldValues>,
    defaultValues: options?.defaultValues,
  });
}

export function useIdempotencyKey(resetTrigger?: unknown): {
  key: string;
  rotate: () => string;
} {
  const keyRef = useRef<string>(generateIdempotencyKey());
  const prevTrigger = useRef<unknown>(resetTrigger);
  if (prevTrigger.current !== resetTrigger) {
    prevTrigger.current = resetTrigger;
    keyRef.current = generateIdempotencyKey();
  }
  return {
    key: keyRef.current,
    rotate: () => {
      keyRef.current = generateIdempotencyKey();
      return keyRef.current;
    },
  };
}

export function useUnsavedChangesWarning(isDirty: boolean): void {
  useEffect(() => {
    if (!isDirty || typeof window === 'undefined') return;
    const handler = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', handler);
    return () => window.removeEventListener('beforeunload', handler);
  }, [isDirty]);
}

export function FormErrorSummary({ errors }: { errors: string[] }) {
  if (errors.length === 0) return null;
  return (
    <Alert variant="danger" data-testid="wk-form-error-summary">
      {errors.length === 1 ? (
        <span>{errors[0]}</span>
      ) : (
        <ul className="list-disc space-y-1 pl-4">
          {errors.map((msg, idx) => (
            <li key={idx}>{msg}</li>
          ))}
        </ul>
      )}
    </Alert>
  );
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
                  {String(localValues[k] ?? '—')}
                </td>
                <td className={`px-3 py-2.5 font-semibold ${idx < rows.length - 1 ? 'border-b border-[var(--wk-border)]' : ''}`}>
                  {String(serverValues[k] ?? '—')}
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
          {t('errors.conflict412KeepNote', 'Giá trị bạn đã nhập vẫn giữ trong ô để chép lại.')}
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
