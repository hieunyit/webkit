import React from 'react';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '../lib/cn';
import { Button } from './primitives';

export interface BulkActionBarAction {
  id: string;
  label: string;
  icon?: React.ComponentType<{ className?: string }>;
  variant?: 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger';
  /** Có lý do = nút bị vô hiệu, lý do hiện trong tooltip và cho trình đọc màn hình. */
  disabledReason?: string;
  onClick: () => void;
}

export interface BulkActionBarProps {
  /** Số mục đang chọn (0 = ẩn thanh). */
  count: number;
  /** Nhãn số lượng tuỳ biến (vd. "Đã chọn tất cả 1.234 kết quả"). */
  countLabel?: string;
  actions: BulkActionBarAction[];
  onClear: () => void;
  className?: string;
}

/**
 * Thanh thao tác hàng loạt, dính đáy vùng nhìn khi cuộn bảng dài (sticky bottom).
 * role="toolbar"; số lượng được đọc qua aria-live. Esc (trong bảng/thanh) bỏ chọn.
 */
export function BulkActionBar({ count, countLabel, actions, onClear, className }: BulkActionBarProps) {
  const { t } = useTranslation('core');
  if (count <= 0) return null;
  return (
    <div
      role="toolbar"
      aria-label={t('bulk.barLabel')}
      data-testid="wk-bulk-bar"
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.preventDefault();
          onClear();
        }
      }}
      className={cn(
        'sticky bottom-4 z-20 flex flex-wrap items-center gap-2 rounded-[var(--wk-r-3)] border border-[var(--wk-primary)] bg-[var(--wk-surface)] py-3 pl-4 pr-3 text-[length:var(--wk-text-sm)] [box-shadow:var(--wk-shadow-2)]',
        className,
      )}
    >
      <span className="mr-2 rounded-[var(--wk-r-1)] bg-[var(--wk-primary-soft)] px-2.5 py-1 font-semibold tabular-nums text-[var(--wk-primary)]" aria-live="polite" data-testid="wk-bulk-count">
        {countLabel ?? t('app.selectedCount', { count })}
      </span>
      <span className="mr-1 h-5 w-px bg-[var(--wk-border)]" aria-hidden="true" />
      {actions.map((act) => {
        const Icon = act.icon;
        return (
          <Button
            key={act.id}
            size="sm"
            variant={act.variant ?? 'ghost'}
            disabledReason={act.disabledReason}
            showDisabledReasonInline={Boolean(act.disabledReason)}
            onClick={act.onClick}
            data-bulk-action={act.id}
            className="text-[length:var(--wk-text-sm)]"
          >
            {Icon && <Icon className="h-4 w-4" aria-hidden="true" />}
            {act.label}
          </Button>
        );
      })}
      <button
        type="button"
        aria-label={t('bulk.clearSelection')}
        title={`${t('bulk.clearSelection')} (Esc)`}
        onClick={onClear}
        className="ml-auto inline-flex h-8 w-8 items-center justify-center rounded-[var(--wk-r-1)] text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)] hover:text-[var(--wk-fg)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
      >
        <X className="h-4 w-4" aria-hidden="true" />
      </button>
    </div>
  );
}
