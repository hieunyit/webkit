import React, { Suspense, lazy, useState } from 'react';
import { createPortal } from 'react-dom';
import { ArrowLeft, Bookmark, Check, Download, Search, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { AuditEvent, SavedFilter } from '@hieunyit/webkit-core';
import { cn } from '../lib/cn';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CopyableValue,
  Input,
  RelativeTime,
} from '../components/primitives';
import { Dialog } from '../components/Dialog';
import { Tabs, type TabItem } from '../components/Tabs';
import { DataRegion } from '../components/DataStates';
import { DataTable, type DataTableProps } from '../components/DataTable';
import { HiddenCountNote } from '../components/HiddenCountNote';
import { useUnsavedChangesWarning } from '../components/Form';

const SavedFiltersMenu = lazy(() => import('./SavedFiltersMenu'));

export interface FilterChip {
  key: string;
  label: string;
  value: string;
  onRemove: () => void;
}

export interface ListPageProps<T extends { id: string }> {
  title?: string;
  description?: string;
  primaryAction?: React.ReactNode;
  /** Nếu có, nút chính được render (portal) vào phần tử này, ví dụ hàng tiêu đề của trang chứa. */
  primaryActionTarget?: HTMLElement | null;
  secondaryActions?: React.ReactNode;
  searchValue?: string;
  onSearchChange?: (val: string) => void;
  searchPlaceholder?: string;
  filterControls?: React.ReactNode;
  filterChips?: FilterChip[];
  onClearAllFilters?: () => void;
  savedFilters?: SavedFilter[];
  onApplySavedFilter?: (filter: SavedFilter) => void;
  /** Nếu có và đang có bộ lọc áp dụng, hiện nút "Lưu bộ lọc" (POST /me/saved-filters do trang chứa gọi). */
  onSaveFilter?: (name: string) => Promise<void> | void;
  tableProps: DataTableProps<T>;
  /** `hidden_count` của danh sách (gửi include_hidden_count=true): hiện ghi chú nhỏ dưới bảng khi > 0. */
  hiddenCount?: number | null;
}

export function ListPage<T extends { id: string }>({
  title,
  description,
  primaryAction,
  primaryActionTarget,
  secondaryActions,
  searchValue,
  onSearchChange,
  searchPlaceholder,
  filterControls,
  filterChips = [],
  onClearAllFilters,
  savedFilters = [],
  onApplySavedFilter,
  onSaveFilter,
  tableProps,
  hiddenCount,
}: ListPageProps<T>) {
  const { t } = useTranslation('core');
  const [saveOpen, setSaveOpen] = useState(false);
  const [saveName, setSaveName] = useState('');
  const [saving, setSaving] = useState(false);
  const headerShown = Boolean(title || primaryActionTarget || secondaryActions);
  // Nút "Xuất CSV" nằm ở header trang như mockup; khi không có header thì để ở toolbar bảng.
  const exportInHeader = headerShown && Boolean(tableProps.onExportCsv);
  const exportButton = exportInHeader ? (
    <Button variant="outline" onClick={() => void tableProps.onExportCsv?.()}>
      <Download className="h-4 w-4" aria-hidden="true" />
      {t('app.exportCsv')}
    </Button>
  ) : null;

  const toolbarLeft =
    onSearchChange || filterControls || filterChips.length > 0 ? (
      <>
        {onSearchChange && (
          <div className="relative w-full max-w-[280px] sm:w-[260px]">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[var(--wk-muted-fg)]"
              aria-hidden="true"
            />
            <Input
              data-wk-page-search="true"
              value={searchValue ?? ''}
              onChange={(e) => onSearchChange(e.target.value)}
              placeholder={searchPlaceholder ?? t('app.search')}
              className="pl-9"
            />
          </div>
        )}
        {filterChips.map((chip) => (
          <span
            key={chip.key}
            className="inline-flex h-7 items-center gap-1 rounded-[14px] border border-[var(--wk-border)] bg-[var(--wk-surface)] pl-3 pr-2 text-[length:var(--wk-text-xs)] text-[var(--wk-fg)]"
          >
            <span className="text-[var(--wk-muted-fg)]">{chip.label}</span>
            <span>{chip.value}</span>
            <button
              type="button"
              aria-label={t('app.removeFilter', { label: chip.label })}
              onClick={chip.onRemove}
              className="ml-0.5 inline-flex text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </span>
        ))}
        {filterControls}
        {filterChips.length > 0 && onClearAllFilters && (
          <button
            type="button"
            onClick={onClearAllFilters}
            className="text-[length:var(--wk-text-xs)] text-[var(--wk-primary)] hover:underline"
          >
            {t('app.clearFilters')}
          </button>
        )}
        {onSaveFilter && filterChips.length > 0 && (
          <Button variant="ghost" size="sm" onClick={() => setSaveOpen(true)}>
            <Bookmark className="h-3.5 w-3.5" aria-hidden="true" />
            {t('app.saveFilter')}
          </Button>
        )}
      </>
    ) : undefined;

  const toolbarRight =
    savedFilters.length > 0 && onApplySavedFilter ? (
      <Suspense
        fallback={
          <Button variant="outline" size="sm" disabled>
            <Bookmark className="h-3.5 w-3.5" aria-hidden="true" />
            {t('app.savedFilters')}
          </Button>
        }
      >
        <SavedFiltersMenu filters={savedFilters} onApply={onApplySavedFilter} />
      </Suspense>
    ) : undefined;

  return (
    <div className="space-y-4">
      {primaryActionTarget && (primaryAction || exportButton)
        ? createPortal(
            <>
              {exportButton}
              {primaryAction}
            </>,
            primaryActionTarget,
          )
        : null}
      {(title || (primaryAction && !primaryActionTarget) || secondaryActions) && (
        <div className="flex flex-wrap items-end justify-between gap-4">
          {title && (
            <div className="flex flex-col gap-1">
              <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
                {title}
              </h1>
              {description && (
                <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{description}</p>
              )}
            </div>
          )}
          <div className="ml-auto flex flex-wrap items-center gap-3">
            {secondaryActions}
            {!primaryActionTarget && exportButton}
            {!primaryActionTarget && primaryAction}
          </div>
        </div>
      )}

      <DataTable
        {...tableProps}
        onExportCsv={exportInHeader ? undefined : tableProps.onExportCsv}
        toolbarLeft={toolbarLeft}
        toolbarRight={toolbarRight}
        filtered={tableProps.filtered ?? filterChips.length > 0}
      />
      <HiddenCountNote count={hiddenCount} />
      {onSaveFilter && (
        <Dialog open={saveOpen} onClose={() => setSaveOpen(false)} title={t('app.saveFilterTitle')} maxWidthClass="max-w-[420px]">
          <form
            className="space-y-4"
            onSubmit={(e) => {
              e.preventDefault();
              const name = saveName.trim();
              if (!name) return;
              setSaving(true);
              void Promise.resolve(onSaveFilter(name))
                .then(() => {
                  setSaveOpen(false);
                  setSaveName('');
                })
                .finally(() => setSaving(false));
            }}
          >
            <label className="flex flex-col gap-1.5 text-[length:var(--wk-text-sm)] font-medium">
              {t('app.filterName')}
              <Input autoFocus maxLength={100} value={saveName} onChange={(e) => setSaveName(e.target.value)} />
            </label>
            <div className="flex justify-end gap-3 border-t border-[var(--wk-border)] pt-4">
              <Button variant="outline" onClick={() => setSaveOpen(false)} disabled={saving}>
                {t('app.cancel')}
              </Button>
              <Button type="submit" disabled={saving || !saveName.trim()}>
                {t('app.save')}
              </Button>
            </div>
          </form>
        </Dialog>
      )}
    </div>
  );
}

export interface DetailPageProps {
  title: string;
  subtitle?: string;
  copyableId?: string;
  avatar?: React.ReactNode;
  statusBadge?: React.ReactNode;
  banner?: React.ReactNode;
  actions?: React.ReactNode;
  aside?: React.ReactNode;
  tabs: TabItem[];
  history?: {
    events: AuditEvent[];
    isLoading?: boolean;
    error?: unknown;
    onRetry?: () => void;
  };
  activeTab?: string;
  onTabChange?: (id: string) => void;
}

export function DetailPage({
  title,
  subtitle,
  copyableId,
  avatar,
  statusBadge,
  banner,
  actions,
  aside,
  tabs,
  history,
  activeTab,
  onTabChange,
}: DetailPageProps) {
  const { t } = useTranslation('core');

  const allTabs: TabItem[] = history
    ? [
        ...tabs,
        {
          id: '__history',
          label: t('admin.historyTab'),
          badge: history.events.length,
          content: (
            <DataRegion
              isLoading={Boolean(history.isLoading)}
              error={history.error}
              isEmpty={history.events.length === 0}
              onRetry={history.onRetry}
            >
              <div className="divide-y divide-[var(--wk-border)] rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] [box-shadow:var(--wk-shadow-1)]">
                {history.events.map((ev) => (
                  <div key={ev.id} className="flex flex-wrap items-start justify-between gap-2 px-4 py-3">
                    <div className="space-y-1">
                      <div className="flex items-center gap-2">
                        <Badge variant={ev.result === 'success' ? 'success' : 'danger'} dot>
                          {ev.action}
                        </Badge>
                        <span className="text-[length:var(--wk-text-sm)] font-medium">
                          {ev.actor.name || ev.actor.id || 'system'}
                        </span>
                      </div>
                      {ev.request_id && <CopyableValue value={ev.request_id} />}
                    </div>
                    <RelativeTime value={ev.occurred_at} className="text-[length:var(--wk-text-xs)]" />
                  </div>
                ))}
              </div>
            </DataRegion>
          ),
        },
      ]
    : tabs;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-4">
        {avatar}
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
              {title}
            </h1>
            {statusBadge}
          </div>
          {(subtitle || copyableId) && (
            <div className="flex flex-wrap items-center gap-2 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
              {subtitle && <span>{subtitle}</span>}
              {subtitle && copyableId && <span aria-hidden="true">·</span>}
              {copyableId && <CopyableValue value={copyableId} />}
            </div>
          )}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
      </div>

      {banner}

      {aside ? (
        <div className="flex flex-col items-start gap-6 lg:flex-row">
          <div className="min-w-0 flex-1 w-full">
            <Tabs tabs={allTabs} activeId={activeTab} onChange={onTabChange} />
          </div>
          <aside className="flex w-full shrink-0 flex-col gap-4 lg:w-[320px]">{aside}</aside>
        </div>
      ) : (
        <Tabs tabs={allTabs} activeId={activeTab} onChange={onTabChange} />
      )}
    </div>
  );
}

export interface FormDialogProps {
  open: boolean;
  onClose: () => void;
  title: string;
  description?: string;
  footerHint?: React.ReactNode;
  isSubmitting?: boolean;
  isDirty?: boolean;
  submitLabel?: string;
  onSubmit: (e: React.FormEvent<HTMLFormElement>) => void;
  children: React.ReactNode;
}

export function FormDialog({
  open,
  onClose,
  title,
  description,
  footerHint,
  isSubmitting = false,
  isDirty = false,
  submitLabel,
  onSubmit,
  children,
}: FormDialogProps) {
  const { t } = useTranslation('core');
  useUnsavedChangesWarning(open && isDirty);

  return (
    <Dialog open={open} onClose={onClose} title={title} description={description} maxWidthClass="max-w-[600px]">
      <form onSubmit={onSubmit} className="space-y-4" noValidate>
        {children}
        <div className="flex items-center justify-end gap-3 border-t border-[var(--wk-border)] pt-4">
          {footerHint && (
            <span className="mr-auto text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{footerHint}</span>
          )}
          <Button variant="outline" onClick={onClose} disabled={isSubmitting}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" disabled={isSubmitting}>
            {isSubmitting ? t('app.saving') : (submitLabel ?? t('app.save'))}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

export interface FormPageProps {
  title: string;
  description?: string;
  isSubmitting?: boolean;
  isDirty?: boolean;
  submitLabel?: string;
  onCancel?: () => void;
  onSubmit: (e: React.FormEvent<HTMLFormElement>) => void;
  children: React.ReactNode;
}

export function FormPage({
  title,
  description,
  isSubmitting = false,
  isDirty = false,
  submitLabel,
  onCancel,
  onSubmit,
  children,
}: FormPageProps) {
  const { t } = useTranslation('core');
  useUnsavedChangesWarning(isDirty);

  return (
    <div className="mx-auto max-w-3xl space-y-4">
      <div>
        <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
          {title}
        </h1>
        {description && (
          <p className="mt-1 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{description}</p>
        )}
      </div>
      <Card>
        <CardContent className="p-5">
          <form onSubmit={onSubmit} className="space-y-4" noValidate>
            {children}
            <div className="flex items-center justify-end gap-3 border-t border-[var(--wk-border)] pt-4">
              {onCancel && (
                <Button variant="outline" onClick={onCancel} disabled={isSubmitting}>
                  {t('app.cancel')}
                </Button>
              )}
              <Button type="submit" disabled={isSubmitting}>
                {isSubmitting ? t('app.saving') : (submitLabel ?? t('app.save'))}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}

export interface WizardStep {
  id: string;
  title: string;
  description?: string;
  canProceed?: boolean;
  /** true: không bọc nội dung trong Card (nội dung tự có thẻ riêng). */
  bare?: boolean;
  /** Nhãn nút tiếp tục thay cho "Tiếp theo". */
  nextLabel?: string;
  /** Phần phụ cạnh nút tiếp tục (vd. checkbox bỏ qua lỗi). */
  footerExtra?: React.ReactNode;
  content: React.ReactNode;
}

export interface WizardProps {
  title: string;
  description?: string;
  headerAction?: React.ReactNode;
  steps: WizardStep[];
  onFinish: () => void | Promise<void>;
  onCancel?: () => void;
  isFinishing?: boolean;
}

export function Wizard({
  title,
  description,
  headerAction,
  steps,
  onFinish,
  onCancel,
  isFinishing = false,
}: WizardProps) {
  const { t } = useTranslation('core');
  const [stepIdx, setStepIdx] = useState(0);
  const current = steps[stepIdx];
  const isLast = stepIdx === steps.length - 1;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="space-y-1">
          <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
            {title}
          </h1>
          {description && (
            <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{description}</p>
          )}
        </div>
        {headerAction}
      </div>

      <ol
        aria-label="Progress"
        className="flex items-center rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-5 py-4 [box-shadow:var(--wk-shadow-1)]"
      >
        {steps.map((step, idx) => {
          const done = idx < stepIdx;
          const active = idx === stepIdx;
          const isFinal = idx === steps.length - 1;
          return (
            <li
              key={step.id}
              aria-current={active ? 'step' : undefined}
              className="flex flex-1 items-center gap-3"
            >
              <span
                className={cn(
                  'inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-full text-[length:var(--wk-text-xs)]',
                  done && 'bg-[var(--wk-primary)] text-[var(--wk-primary-fg)]',
                  active && 'border-2 border-[var(--wk-primary)] font-bold text-[var(--wk-primary)]',
                  !done && !active && 'border border-[var(--wk-border)] text-[var(--wk-muted-fg)]',
                )}
              >
                {done ? <Check className="h-3.5 w-3.5" strokeWidth={2.5} /> : idx + 1}
              </span>
              <span
                className={cn(
                  'whitespace-nowrap text-[length:var(--wk-text-sm)]',
                  active
                    ? 'font-semibold text-[var(--wk-fg)]'
                    : done
                      ? 'text-[var(--wk-fg)]'
                      : 'text-[var(--wk-muted-fg)]',
                )}
              >
                {step.title}
              </span>
              {!isFinal && (
                <span
                  aria-hidden="true"
                  className={cn(
                    'mx-2 h-0.5 flex-1 rounded-full',
                    done ? 'bg-[var(--wk-primary)]' : 'bg-[var(--wk-border)]',
                  )}
                />
              )}
            </li>
          );
        })}
      </ol>

      {current && current.bare && (
        <div className="space-y-4">
          {current.description && (
            <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{current.description}</p>
          )}
          {current.content}
        </div>
      )}
      {current && !current.bare && (
        <Card>
          <CardContent className="space-y-3 p-5">
            {current.description && (
              <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{current.description}</p>
            )}
            {current.content}
          </CardContent>
        </Card>
      )}

      <div className="flex items-center justify-between border-t border-[var(--wk-border)] pt-3">
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            disabled={stepIdx === 0 || isFinishing}
            onClick={() => setStepIdx((i) => Math.max(0, i - 1))}
          >
            <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
            {t('app.back')}
          </Button>
          {onCancel && (
            <Button variant="ghost" onClick={onCancel} disabled={isFinishing}>
              {t('app.cancel')}
            </Button>
          )}
        </div>
        <div className="flex items-center gap-3">
          {current?.footerExtra}
          {isLast ? (
            <Button
              variant="primary"
              disabled={isFinishing || current?.canProceed === false}
              onClick={() => void onFinish()}
            >
              {isFinishing ? t('app.saving') : t('app.finish')}
            </Button>
          ) : (
            <Button
              variant="primary"
              disabled={current?.canProceed === false}
              onClick={() => setStepIdx((i) => Math.min(steps.length - 1, i + 1))}
            >
              {current?.nextLabel ?? t('app.next')}
            </Button>
          )}
        </div>
      </div>
    </div>
  );
}

export interface SettingsNavItem {
  id: string;
  label: string;
  to?: string;
  icon?: React.ReactNode;
  onClick?: () => void;
  active?: boolean;
}

export function SettingsLayout({
  title,
  navItems,
  children,
}: {
  title: string;
  navItems: SettingsNavItem[];
  children: React.ReactNode;
}) {
  return (
    <div className="space-y-4">
      <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
        {title}
      </h1>
      <div className="grid grid-cols-1 items-start gap-8 md:grid-cols-[200px_1fr]">
        <nav aria-label={title} className="flex flex-col gap-0.5">
          {navItems.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={item.onClick}
              aria-current={item.active ? 'page' : undefined}
              className={cn(
                'flex h-8 items-center gap-3 rounded-[var(--wk-r-1)] px-2 text-left text-[length:var(--wk-text-sm)] transition-colors',
                item.active
                  ? 'bg-[var(--wk-primary-soft)] font-semibold text-[var(--wk-primary)]'
                  : 'text-[var(--wk-fg)] hover:bg-[var(--wk-subtle)]',
              )}
            >
              {item.icon && (
                <span className={cn('flex shrink-0', item.active ? 'text-[var(--wk-primary)]' : 'text-[var(--wk-muted-fg)]')}>
                  {item.icon}
                </span>
              )}
              <span>{item.label}</span>
            </button>
          ))}
        </nav>
        <div className="min-w-0 max-w-[880px]">{children}</div>
      </div>
    </div>
  );
}
