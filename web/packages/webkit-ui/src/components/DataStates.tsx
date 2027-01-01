import React from 'react';
import { AlertTriangle, Filter, Inbox, Lock, Plus, RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { describeError, isApiError } from '@hieunyit/webkit-core';
import { Button, CopyableValue, Skeleton } from './primitives';

const SK_WIDTHS = ['w-[70%]', 'w-[55%]', 'w-[80%]', 'w-[62%]', 'w-[48%]'];

export function LoadingState({ rows = 5 }: { rows?: number }) {
  const { t } = useTranslation('core');
  return (
    <div
      role="status"
      aria-busy="true"
      aria-label={t('app.loading')}
      data-testid="wk-loading-state"
      className="wk-frame overflow-hidden rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] [box-shadow:var(--wk-shadow-1)]"
    >
      <div className="flex items-center gap-4 border-b border-[var(--wk-border)] bg-[var(--wk-subtle)] px-4 py-2">
        <Skeleton className="h-3 w-24" />
        <Skeleton className="ml-auto h-3 w-20" />
        <Skeleton className="h-3 w-20" />
      </div>
      <div className="divide-y divide-[var(--wk-border)]">
        {Array.from({ length: rows }).map((_, i) => (
          <div key={i} className="flex items-center gap-4 px-4 py-3.5">
            <div className="flex flex-[2] items-center gap-3">
              <Skeleton className="h-7 w-7 shrink-0 rounded-full" />
              <Skeleton className={`h-3 ${SK_WIDTHS[i % SK_WIDTHS.length]}`} />
            </div>
            <div className="flex-1">
              <Skeleton className="h-3 w-3/5" />
            </div>
            <div className="flex-1">
              <Skeleton className="h-3 w-1/2" />
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

export interface EmptyStateProps {
  filtered?: boolean;
  title?: string;
  description?: string;
  createLabel?: string;
  onCreate?: () => void;
  onClearFilters?: () => void;
  /** Một dòng chữ, cho thẻ nhỏ (cột phụ của trang chi tiết). */
  compact?: boolean;
}

export function EmptyState({
  filtered = false,
  title,
  description,
  createLabel,
  onCreate,
  onClearFilters,
  compact = false,
}: EmptyStateProps) {
  const { t } = useTranslation('core');
  const Icon = filtered ? Filter : Inbox;
  if (compact) {
    return (
      <p data-testid="wk-empty-state" className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
        {title ?? (filtered ? t('app.noMatchingData') : t('app.noData'))}
      </p>
    );
  }
  return (
    <div
      data-testid="wk-empty-state"
      className="wk-frame flex min-h-[220px] sm:min-h-[280px] flex-col items-center justify-center gap-3 rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-4 py-8 text-center sm:px-6 sm:py-10 [overflow-wrap:anywhere] [box-shadow:var(--wk-shadow-1)]"
    >
      <span className="flex h-14 w-14 items-center justify-center rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-primary-soft)] text-[var(--wk-primary)]">
        <Icon className="h-[22px] w-[22px]" aria-hidden="true" />
      </span>
      <h3 className="text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]">
        {title ?? (filtered ? t('app.noMatchingData') : t('app.noData'))}
      </h3>
      {description && (
        <p className="max-w-[380px] text-[length:var(--wk-text-sm)] leading-6 text-[var(--wk-muted-fg)]">{description}</p>
      )}
      {(onClearFilters || onCreate) && (
        <div className="mt-1 flex flex-wrap items-center justify-center gap-2">
          {filtered && onClearFilters && (
            <Button variant="outline" onClick={onClearFilters}>
              {t('app.clearFilters')}
            </Button>
          )}
          {!filtered && onCreate && (
            <Button variant="primary" onClick={onCreate}>
              <Plus className="h-4 w-4" aria-hidden="true" />
              {createLabel ?? t('app.create')}
            </Button>
          )}
        </div>
      )}
    </div>
  );
}

export interface ErrorStateProps {
  error: unknown;
  title?: string;
  onRetry?: () => void;
  compact?: boolean;
}

export function ErrorState({ error, title, onRetry, compact = false }: ErrorStateProps) {
  const { t } = useTranslation('core');
  const requestId = isApiError(error) ? error.requestId : undefined;
  // O2: thông điệp chính dịch theo `code`; `detail` tiếng Anh của server chỉ là dòng phụ (lang="en").
  const described = describeError(error, (key, opts) => String(t(key, opts as never)));
  const message = described.message;

  if (compact) {
    return (
      <div role="alert" data-testid="wk-error-state" className="flex items-center gap-2 text-[length:var(--wk-text-xs)] text-[var(--wk-danger)]">
        <span aria-hidden="true">—</span>
        <span className="min-w-0 flex-1">{title ?? message}</span>
        {onRetry && <Button variant="ghost" size="sm" className="pointer-events-auto" onClick={onRetry}>{t('app.retry')}</Button>}
      </div>
    );
  }

  return (
    <div
      role="alert"
      data-testid="wk-error-state"
      className="wk-frame flex min-h-[220px] sm:min-h-[280px] flex-col items-center justify-center gap-3 rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-4 py-8 text-center sm:px-6 sm:py-10 [overflow-wrap:anywhere] [box-shadow:var(--wk-shadow-1)]"
    >
      <span className="flex h-14 w-14 items-center justify-center rounded-[var(--wk-r-3)] bg-[var(--wk-danger-soft)] text-[var(--wk-danger)]">
        <AlertTriangle className="h-[22px] w-[22px]" aria-hidden="true" />
      </span>
      <h3 className="text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]">
        {title ?? t('errors.generic')}
      </h3>
      <p className="max-w-[380px] text-[length:var(--wk-text-sm)] leading-6 text-[var(--wk-muted-fg)]">{message}</p>
      {described.detail && (
        <p
          lang="en"
          data-testid="wk-error-detail"
          title={t('errors.technicalDetail')}
          className="max-w-full rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] px-3 py-2 font-mono sm:max-w-[380px] text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]"
        >
          {described.detail}
        </p>
      )}
      {requestId && (
        <div className="flex items-center gap-1.5 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
          <CopyableValue value={requestId} full />
        </div>
      )}
      {onRetry && (
        <Button variant="primary" className="mt-1" onClick={onRetry}>
          <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
          {t('app.retry')}
        </Button>
      )}
    </div>
  );
}

export interface ForbiddenStateProps {
  requiredPermission?: string;
  scope?: string | null;
}

export function ForbiddenState({ requiredPermission, scope }: ForbiddenStateProps) {
  const { t } = useTranslation('core');
  return (
    <div
      role="alert"
      data-testid="wk-forbidden-state"
      className="wk-frame flex min-h-[220px] sm:min-h-[280px] flex-col items-center justify-center gap-3 rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-4 py-8 text-center sm:px-6 sm:py-10 [overflow-wrap:anywhere] [box-shadow:var(--wk-shadow-1)]"
    >
      <span className="flex h-11 w-11 items-center justify-center rounded-full bg-[var(--wk-subtle)] text-[var(--wk-warning)]">
        <Lock className="h-[22px] w-[22px]" aria-hidden="true" />
      </span>
      <h3 className="text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]">
        {t('errors.forbiddenTitle')}
      </h3>
      <p className="max-w-[380px] text-[length:var(--wk-text-sm)] leading-6 text-[var(--wk-muted-fg)]">
        {t('errors.forbiddenDesc')}
      </p>
      {requiredPermission && (
        <p className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-fg)]">
          {t('errors.missingPermission', { permission: requiredPermission })}
        </p>
      )}
      {scope && (
        <p className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
          {t('errors.missingScope', { scope })}
        </p>
      )}
    </div>
  );
}

export interface DataRegionProps {
  isLoading: boolean;
  error?: unknown;
  isForbidden?: boolean;
  requiredPermission?: string;
  scope?: string | null;
  isEmpty?: boolean;
  filtered?: boolean;
  onRetry?: () => void;
  onCreate?: () => void;
  createLabel?: string;
  onClearFilters?: () => void;
  /** Câu hiện khi chưa có dữ liệu, thay cho "Chưa có dữ liệu". */
  emptyTitle?: string;
  emptyDescription?: string;
  /** Trạng thái rỗng và đang tải thu gọn, cho thẻ nhỏ. */
  compact?: boolean;
  children: React.ReactNode;
}

export function DataRegion({
  isLoading,
  error,
  isForbidden,
  requiredPermission,
  scope,
  isEmpty,
  filtered,
  onRetry,
  onCreate,
  createLabel,
  onClearFilters,
  emptyTitle,
  emptyDescription,
  compact,
  children,
}: DataRegionProps) {
  if (isForbidden || (isApiError(error) && error.status === 403 && error.code === 'permission_denied')) {
    const perm =
      requiredPermission ?? (isApiError(error) ? error.problem.required_permission : undefined);
    return <ForbiddenState requiredPermission={perm} scope={scope} />;
  }
  if (isLoading) {
    return compact ? <Skeleton className="h-4 w-3/5" /> : <LoadingState />;
  }
  if (error) {
    return <ErrorState error={error} onRetry={onRetry} compact={compact} />;
  }
  if (isEmpty) {
    return (
      <EmptyState
        filtered={filtered}
        onCreate={onCreate}
        createLabel={createLabel}
        onClearFilters={onClearFilters}
        title={filtered ? undefined : emptyTitle}
        description={filtered ? undefined : emptyDescription}
        compact={compact}
      />
    );
  }
  return <>{children}</>;
}
