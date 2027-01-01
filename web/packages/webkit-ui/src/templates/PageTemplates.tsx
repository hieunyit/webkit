import React, { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import { ArrowLeft, Bookmark, Check, Download, Search, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { AuditEvent, SavedFilter } from '@hieunyit/webkit-core';
import { cn } from '../lib/cn';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  CopyableValue,
  Input,
  RelativeTime,
  Select,
} from '../components/primitives';
import { Dialog, type DialogSize } from '../components/Dialog';
import { Tabs, type TabItem } from '../components/Tabs';
import { DataRegion, LoadingState } from '../components/DataStates';
import type { DataTableProps } from '../components/DataTable';
import { HiddenCountNote } from '../components/HiddenCountNote';
import type { Conflict412Guard } from '../components/Form';
import { UnsavedChangesGuard } from '../components/NavigationGuard';
import { useDiscardChangesGuard } from '../components/DiscardGuard';
import { PageHeader } from './LayoutPrimitives';

const SavedFiltersMenu = lazy(() => import('./SavedFiltersMenu'));
const LazyDataTable = lazy(async () => ({
  default: (await import('../components/DataTable')).DataTable as React.ComponentType<DataTableProps<any>>,
}));

export interface FilterChip {
  key: string;
  label: string;
  value: string;
  onRemove: () => void;
}

export interface ListFilterOption {
  value: string;
  label: string;
  /** Nhóm (optgroup) của lựa chọn, vd. module của action audit. */
  group?: string;
}

/**
 * Bộ lọc dạng chọn một giá trị theo mẫu chip duy nhất của ListPage: khi chưa áp dụng hiện nút "+ <nhãn>" (select
 * dạng chip), khi đã áp dụng hiện chip "<nhãn> <giá trị> ×". Không bao giờ hiện cùng lúc dropdown và chip.
 */
export interface ListFilter {
  key: string;
  label: string;
  /** '' = chưa áp dụng. */
  value: string;
  options: ListFilterOption[];
  onChange: (value: string) => void;
  /** Nhãn của giá trị hiện tại khi không có trong options (vd. mã action cũ). Mặc định: nhãn option hoặc chính value. */
  valueLabel?: string;
}

export interface ListPageProps<T extends { id: string }> {
  title?: string;
  description?: string;
  /** Cấp tiêu đề: 1 cho trang độc lập (mặc định), 2 khi ListPage là một mục trong HubPage/trang khác. */
  headingLevel?: 1 | 2;
  primaryAction?: React.ReactNode;
  secondaryActions?: React.ReactNode;
  searchValue?: string;
  onSearchChange?: (val: string) => void;
  /** Delay server-backed search callbacks while keeping the input responsive. */
  searchDebounceMs?: number;
  searchPlaceholder?: string;
  /** Ô lọc tự do (vd. ô nhập id); bộ lọc chọn-giá-trị dùng `filters`. */
  filterControls?: React.ReactNode;
  /** Bật xử lý tìm kiếm/sắp xếp/phân trang tại client khi data đã chứa toàn bộ tập kết quả. */
  clientSide?: boolean;
  /** Bộ lọc chọn một giá trị, hiển thị theo mẫu chip (xem ListFilter). */
  filters?: ListFilter[];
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

/** Nút "+ <nhãn>" dạng chip để thêm một bộ lọc (select gốc: bàn phím và trình đọc màn hình dùng được ngay). */
function AddFilterSelect({ filter }: { filter: ListFilter }) {
  const groups = new Map<string, ListFilterOption[]>();
  for (const o of filter.options) groups.set(o.group ?? '', [...(groups.get(o.group ?? '') ?? []), o]);
  const render = (o: ListFilterOption) => (
    <option key={o.value} value={o.value}>
      {o.label}
    </option>
  );
  return (
    <Select
      aria-label={filter.label}
      title={filter.label}
      data-testid={`wk-add-filter-${filter.key}`}
      value=""
      onChange={(e) => filter.onChange(e.target.value)}
      className="h-8 w-auto max-w-56 rounded-[var(--wk-r-2)] border-dashed py-0 pl-3 pr-7 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]"
    >
      <option value="">+ {filter.label}</option>
      {[...groups.entries()].map(([g, opts]) =>
        g ? (
          <optgroup key={g} label={g}>
            {opts.map(render)}
          </optgroup>
        ) : (
          opts.map(render)
        ),
      )}
    </Select>
  );
}

export function ListPage<T extends { id: string }>({
  title,
  description,
  headingLevel = 1,
  primaryAction,
  secondaryActions,
  searchValue,
  onSearchChange,
  searchDebounceMs = 0,
  searchPlaceholder,
  filterControls,
  clientSide = false,
  filters = [],
  filterChips: extraChips = [],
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
  const [searchDraft, setSearchDraft] = useState(searchValue ?? '');
  const searchTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(() => {
    if (searchTimer.current) clearTimeout(searchTimer.current);
    searchTimer.current = null;
    setSearchDraft(searchValue ?? '');
  }, [searchValue]);
  useEffect(
    () => () => {
      if (searchTimer.current) clearTimeout(searchTimer.current);
    },
    [],
  );
  const handleSearchChange = (value: string) => {
    if (searchDebounceMs <= 0) {
      onSearchChange?.(value);
      return;
    }
    setSearchDraft(value);
    if (searchTimer.current) clearTimeout(searchTimer.current);
    searchTimer.current = setTimeout(() => {
      searchTimer.current = null;
      onSearchChange?.(value);
    }, searchDebounceMs);
  };
  const headerShown = Boolean(title || primaryAction || secondaryActions);
  // Nút "Xuất CSV" nằm ở header trang như mockup; khi không có header thì để ở toolbar bảng.
  const exportInHeader = headerShown && Boolean(tableProps.onExportCsv);
  const exportButton = exportInHeader ? (
    <Button variant="outline" onClick={() => void tableProps.onExportCsv?.()}>
      <Download className="h-4 w-4" aria-hidden="true" />
      {t('app.exportCsv')}
    </Button>
  ) : null;

  // Một mẫu lọc duy nhất: bộ lọc đã áp dụng -> chip; chưa áp dụng -> nút "+ nhãn" (select dạng chip).
  const activeFilters = filters.filter((f) => f.value !== '');
  const idleFilters = filters.filter((f) => f.value === '' && f.options.length > 0);
  const filterChips: FilterChip[] = [
    ...activeFilters.map((f) => ({
      key: f.key,
      label: f.label,
      value: f.valueLabel ?? f.options.find((o) => o.value === f.value)?.label ?? f.value,
      onRemove: () => f.onChange(''),
    })),
    ...extraChips,
  ];
  const hasSearch = Boolean(searchValue?.trim());
  const filtered = tableProps.filtered ?? (filterChips.length > 0 || hasSearch);
  const withSearchReset = (reset?: () => void) =>
    reset && (() => {
      // A pending keystroke must not reapply a search after clearing filters.
      if (searchTimer.current) clearTimeout(searchTimer.current);
      searchTimer.current = null;
      setSearchDraft('');
      reset();
    });
  const clearAll = withSearchReset(onClearAllFilters ?? (
    activeFilters.length > 0 || (hasSearch && onSearchChange)
      ? () => {
          activeFilters.forEach((f) => f.onChange(''));
          if (hasSearch) onSearchChange?.('');
        }
      : undefined
  ));

  const toolbarLeft =
    onSearchChange || filterControls || filterChips.length > 0 || idleFilters.length > 0 ? (
      <>
        {onSearchChange && (
          <div className="relative w-full sm:w-[260px]">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[var(--wk-muted-fg)]"
              aria-hidden="true"
            />
            <Input
              data-wk-page-search="true"
              aria-label={searchPlaceholder ?? t('app.search')}
              value={searchDebounceMs > 0 ? searchDraft : searchValue ?? ''}
              onChange={(e) => handleSearchChange(e.target.value)}
              placeholder={searchPlaceholder ?? t('app.search')}
              className="pl-9"
            />
          </div>
        )}
        {filterControls}
        {filterChips.map((chip) => (
          <span
            key={chip.key}
            data-testid={`wk-filter-chip-${chip.key}`}
            className="inline-flex min-h-8 max-w-full items-center gap-1 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] pl-3 pr-2 text-[length:var(--wk-text-xs)] text-[var(--wk-fg)]"
          >
            <span className="text-[var(--wk-muted-fg)]">{chip.label}</span>
            <span className="[overflow-wrap:anywhere]">{chip.value}</span>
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
        {idleFilters.map((f) => (
          <AddFilterSelect key={f.key} filter={f} />
        ))}
        {filterChips.length > 0 && clearAll && (
          <button
            type="button"
            onClick={clearAll}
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

  const headerActions = (
    <div className="flex max-w-full flex-wrap items-center gap-2 max-sm:[&>button]:flex-1">
      {secondaryActions}
      {exportButton}
      {primaryAction}
    </div>
  );
  return (
    <div className="space-y-5">
      {headerShown && (
        title ? (
          <PageHeader title={title} description={description} headingLevel={headingLevel} actions={headerActions} />
        ) : (
          <div className="flex flex-wrap items-end justify-between gap-4">
            <div />
            <div className="ml-auto flex flex-wrap items-center gap-3">{headerActions}</div>
          </div>
        )
      )}
      {!title && description && (
        <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{description}</p>
      )}

      <Suspense fallback={<LoadingState rows={3} />}>
        <LazyDataTable
          {...tableProps}
          clientSide={clientSide}
          searchValue={clientSide ? searchValue : undefined}
          onExportCsv={exportInHeader ? undefined : tableProps.onExportCsv}
          toolbarLeft={toolbarLeft}
          toolbarRight={toolbarRight}
          filtered={filtered}
          onClearFilters={withSearchReset(tableProps.onClearFilters) ?? clearAll}
        />
      </Suspense>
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

export interface HubTab extends TabItem {
  /** Thao tác chính của tab (vd. "Mời người dùng"): hiện bên phải header hub khi tab này đang mở. */
  actions?: React.ReactNode;
}

export interface HubPageProps {
  title: string;
  description?: string;
  /** Thao tác chung cho mọi tab, đặt sau thao tác của tab đang mở. */
  actions?: React.ReactNode;
  tabs: HubTab[];
  activeTab: string;
  onTabChange: (id: string) => void;
  /**
   * Trang chi tiết đang mở (vd. `?user=<id>`): thay cả header lẫn thanh tab. Trang chi tiết tự vẽ DetailPage với nút
   * quay lại và h1 là tên object; tên object lên breadcrumb qua useBreadcrumbTail của app.
   */
  detail?: React.ReactNode;
}

/**
 * Trang hub quản trị: h1 + mô tả, thao tác chính ở bên phải header, thanh tab cuộn ngang khi hẹp (không gãy dòng),
 * và một kiểu mở chi tiết thống nhất (`detail`).
 */
export function HubPage({ title, description, actions, tabs, activeTab, onTabChange, detail }: HubPageProps) {
  const current = tabs.find((tab) => tab.id === activeTab) ?? tabs[0];
  if (detail) return <div className="space-y-4">{detail}</div>;
  const headerActions = current?.actions || actions ? (
    <div className="flex max-w-full flex-wrap items-center gap-2" data-testid="wk-hub-actions">
      {current?.actions}
      {actions}
    </div>
  ) : null;
  return (
    <div className="space-y-5">
      <PageHeader title={title} description={description} actions={headerActions} />
      <Tabs tabs={tabs} activeId={current?.id} onChange={onTabChange} />
    </div>
  );
}

export interface DetailPageProps {
  title: string;
  /** Nút quay lại (về danh sách/hub) luôn hiện phía trên tiêu đề, kể cả khi dữ liệu đã tải xong. */
  onBack?: () => void;
  /** Nhãn nút quay lại (mặc định "Quay lại"). */
  backLabel?: string;
  subtitle?: string;
  copyableId?: string;
  avatar?: React.ReactNode;
  statusBadge?: React.ReactNode;
  banner?: React.ReactNode;
  actions?: React.ReactNode;
  aside?: React.ReactNode;
  /** Các tab nội dung; bỏ trống thì render `children` (trang chi tiết một khối, vd. sự kiện audit). */
  tabs?: TabItem[];
  children?: React.ReactNode;
  history?: {
    events: AuditEvent[];
    isLoading?: boolean;
    error?: unknown;
    onRetry?: () => void;
    /** Tên dễ đọc của mã hành động (vd. từ GET /audit-actions); không có thì hiện mã. */
    actionLabel?: (action: string) => string | undefined;
  };
  activeTab?: string;
  onTabChange?: (id: string) => void;
}

/** Nút "← Quay lại" dùng chung cho DetailPage và trạng thái đang tải/lỗi của trang chi tiết. */
export function BackButton({ onClick, label }: { onClick: () => void; label?: string }) {
  const { t } = useTranslation('core');
  return (
    <Button variant="ghost" size="sm" className="-ml-2" onClick={onClick}>
      <ArrowLeft className="h-4 w-4" aria-hidden="true" />
      {label ?? t('app.back')}
    </Button>
  );
}

/** Trang chi tiết khi đang tải hoặc lỗi: vẫn giữ nút quay lại ở cùng vị trí như DetailPage. */
export function DetailPageFallback({
  onBack,
  backLabel,
  isLoading,
  error,
  onRetry,
}: {
  onBack: () => void;
  backLabel?: string;
  isLoading: boolean;
  error?: unknown;
  onRetry?: () => void;
}) {
  return (
    <div className="space-y-4">
      <BackButton onClick={onBack} label={backLabel} />
      <DataRegion isLoading={isLoading} error={error} isEmpty={false} onRetry={onRetry}>
        {null}
      </DataRegion>
    </div>
  );
}

export function DetailPage({
  title,
  onBack,
  backLabel,
  subtitle,
  copyableId,
  avatar,
  statusBadge,
  banner,
  actions,
  aside,
  tabs = [],
  children,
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
              <div className="wk-frame divide-y divide-[var(--wk-border)] rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] [box-shadow:var(--wk-shadow-1)]">
                {history.events.map((ev) => (
                  <div key={ev.id} className="flex flex-wrap items-start justify-between gap-2 px-4 py-3">
                    <div className="space-y-1">
                      <div className="flex flex-wrap items-center gap-2 [overflow-wrap:anywhere]">
                        <Badge variant={ev.result === 'success' ? 'success' : 'danger'} dot>
                          {history.actionLabel?.(ev.action) ?? ev.action}
                        </Badge>
                        <span title={ev.actor.id ?? undefined} className="text-[length:var(--wk-text-sm)] font-medium">
                          {ev.actor.name || (ev.actor.id ? `${ev.actor.id.slice(0, 8)}…` : '') || t('admin.audit.system', { defaultValue: 'system' })}
                        </span>
                      </div>
                      {ev.request_id && <CopyableValue value={ev.request_id} iconOnly />}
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

  const body =
    allTabs.length > 0 ? <Tabs tabs={allTabs} activeId={activeTab} onChange={onTabChange} /> : <div className="space-y-6">{children}</div>;
  return (
    <div className="space-y-4">
      {onBack && <BackButton onClick={onBack} label={backLabel} />}
      {/* Dưới 640px các nút xuống hàng riêng: cùng hàng thì tên bị ép còn vài ký tự và nút đè lên email. */}
      <div className="flex flex-col gap-4 rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-4 [box-shadow:var(--wk-shadow-1)] sm:flex-row sm:items-center sm:p-5">
        <div className="flex min-w-0 flex-1 items-center gap-4">
        {avatar}
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h1 className="min-w-0 [overflow-wrap:anywhere] text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
              {title}
            </h1>
            {statusBadge}
          </div>
          {(subtitle || copyableId) && (
            <div className="flex flex-wrap items-center gap-2 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
              {subtitle && <span className="[overflow-wrap:anywhere]">{subtitle}</span>}
              {subtitle && copyableId && <span aria-hidden="true" className="max-sm:hidden">·</span>}
              {copyableId && <CopyableValue value={copyableId} iconOnly label={t('app.copyId')} />}
            </div>
          )}
        </div>
        </div>
        {actions && <div className="flex max-w-full flex-wrap items-center gap-2 max-sm:[&>button]:flex-1">{actions}</div>}
      </div>

      {banner}

      {aside ? (
        <div className="flex flex-col items-start gap-6 lg:flex-row">
          <div className="min-w-0 flex-1 w-full">{body}</div>
          <aside className="flex w-full shrink-0 flex-col gap-4 lg:w-[320px]">{aside}</aside>
        </div>
      ) : (
        body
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
  /** Bộ xử lý 412 từ `useConflict412`: hộp so sánh tự vẽ khi lần ghi gặp If-Match cũ. */
  conflict?: Conflict412Guard;
  /** Khoá nút gửi (vd. ô bắt buộc còn trống) — Enter cũng không gửi được vì nút submit bị khoá. */
  submitDisabled?: boolean;
  /** Kích thước hộp thoại theo preset chuẩn. */
  size?: DialogSize;
  /** Độ rộng tối đa (mặc định 600px). */
  maxWidthClass?: string;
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
  conflict,
  submitDisabled = false,
  size = 'md',
  maxWidthClass,
  children,
}: FormDialogProps) {
  const { t } = useTranslation('core');
  // O4: X / Huỷ / Esc / click nền khi đang nhập dở thì hỏi "Bỏ thay đổi?" trước khi đóng.
  const discard = useDiscardChangesGuard(open && isDirty && !isSubmitting, onClose);

  return (
    <Dialog open={open} onClose={discard.requestClose} title={title} description={description} size={size} maxWidthClass={maxWidthClass}>
      {/* Đang gửi thì không chặn: lần ghi thành công có thể điều hướng ngay sau đó. */}
      <UnsavedChangesGuard when={open && isDirty && !isSubmitting} />
      {discard.element}
      {conflict?.dialog}
      <form
        onSubmit={(e) => {
          // Hộp thoại nằm trong portal nhưng sự kiện React vẫn nổi bọt lên form cha (vd. nút mở hộp nằm trong form khác).
          e.stopPropagation();
          onSubmit(e);
        }}
        className="space-y-4"
        noValidate
      >
        {children}
        <div className="flex items-center justify-end gap-3 border-t border-[var(--wk-border)] pt-4">
          {footerHint && (
            <span className="mr-auto text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{footerHint}</span>
          )}
          <Button variant="outline" onClick={discard.requestClose} disabled={isSubmitting}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" disabled={isSubmitting || submitDisabled} aria-busy={isSubmitting || undefined}>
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
  /**
   * 1 (mặc định): trang form độc lập, tiêu đề h1 phía trên thẻ, căn giữa.
   * 2: form là một mục trong HubPage — tiêu đề h2 ở đầu thẻ, tràn đủ chiều rộng như các tab khác.
   */
  headingLevel?: 1 | 2;
  isSubmitting?: boolean;
  isDirty?: boolean;
  submitLabel?: string;
  /** Khoá nút lưu (vd. chưa có thay đổi). */
  submitDisabled?: boolean;
  onCancel?: () => void;
  onSubmit: (e: React.FormEvent<HTMLFormElement>) => void;
  /** Bộ xử lý 412 từ `useConflict412`: hộp so sánh tự vẽ khi lần ghi gặp If-Match cũ. */
  conflict?: Conflict412Guard;
  /** Thông báo đầu thẻ (cảnh báo cấu hình, lỗi tổng, đã lưu) — nằm ngoài <form>. */
  banner?: React.ReactNode;
  /** Thao tác phụ ở bên trái chân form (vd. "Gửi email thử", "Xem trước"). */
  footerStart?: React.ReactNode;
  /** Giữ thao tác trong tầm nhìn trên màn hình nhỏ khi form dài. */
  stickyFooter?: boolean;
  children: React.ReactNode;
}

export function FormPage({
  title,
  description,
  headingLevel = 1,
  isSubmitting = false,
  isDirty = false,
  submitLabel,
  submitDisabled = false,
  onCancel,
  onSubmit,
  conflict,
  banner,
  footerStart,
  stickyFooter = false,
  children,
}: FormPageProps) {
  const { t } = useTranslation('core');
  const embedded = headingLevel === 2;
  const closeForm = useCallback(() => onCancel?.(), [onCancel]);
  const discard = useDiscardChangesGuard(Boolean(onCancel && isDirty && !isSubmitting), closeForm);

  const heading = embedded ? (
    <CardHeader bordered>
      <CardTitle>{title}</CardTitle>
      {description && <CardDescription>{description}</CardDescription>}
    </CardHeader>
  ) : (
    <PageHeader title={title} description={description} />
  );

  return (
    <div className={embedded ? 'w-full space-y-3' : 'mx-auto w-full max-w-3xl space-y-3'}>
      <UnsavedChangesGuard when={isDirty && !isSubmitting} />
      {discard.element}
      {conflict?.dialog}
      {!embedded && heading}
      <Card>
        {embedded && heading}
        <CardContent className="space-y-5 p-5 sm:p-6">
          {banner}
          <form onSubmit={onSubmit} className="space-y-5" noValidate>
            {children}
            <div className={cn(
              'flex flex-wrap items-center justify-end gap-3 border-t border-[var(--wk-border)] pt-4',
              stickyFooter && 'max-xl:sticky max-xl:bottom-0 max-xl:z-10 max-xl:-mx-5 max-xl:border-t max-xl:bg-[var(--wk-surface)] max-xl:px-5 max-xl:pt-3 max-xl:pb-[max(0.75rem,env(safe-area-inset-bottom))] max-xl:shadow-[0_-6px_18px_rgba(16,24,40,0.06)] dark:max-xl:shadow-[0_-6px_18px_rgba(0,0,0,0.2)]',
            )}>
              {footerStart && <div className="mr-auto flex flex-wrap items-center gap-2">{footerStart}</div>}
              {onCancel && (
                <Button variant="outline" onClick={discard.requestClose} disabled={isSubmitting}>
                  {t('app.cancel')}
                </Button>
              )}
              <Button type="submit" disabled={isSubmitting || submitDisabled} aria-busy={isSubmitting || undefined}>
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
  /** Bỏ trống khi Wizard nằm trong Dialog đã có tiêu đề (tránh 2 tiêu đề). */
  title?: string;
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
      {(title || description || headerAction) && (
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div className="space-y-1">
            {title && (
              <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
                {title}
              </h1>
            )}
            {description && (
              <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{description}</p>
            )}
          </div>
          {headerAction}
        </div>
      )}

      <ol
        aria-label={t('app.wizardProgress')}
        className="flex items-center rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-3 py-3 [box-shadow:var(--wk-shadow-1)] sm:px-5 sm:py-4"
      >
        {steps.map((step, idx) => {
          const done = idx < stepIdx;
          const active = idx === stepIdx;
          const isFinal = idx === steps.length - 1;
          return (
            <li
              key={step.id}
              aria-current={active ? 'step' : undefined}
              // O4: ở 375px chỉ bước hiện tại hiện tên (bước khác còn số + tên cho trình đọc màn hình), không tràn ngang.
              className={cn('flex min-w-0 items-center gap-2 sm:gap-3', active ? 'flex-[3] sm:flex-1' : isFinal ? 'flex-none sm:flex-1' : 'flex-1')}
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
                  'min-w-0 truncate text-[length:var(--wk-text-sm)]',
                  !active && 'sr-only sm:not-sr-only sm:whitespace-nowrap',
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
                    'mx-1 h-0.5 min-w-3 flex-1 rounded-full sm:mx-2',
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

      <div className="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--wk-border)] pt-3">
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
        <div className="flex flex-wrap items-center gap-3">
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
        <div className="min-w-0 w-full">{children}</div>
      </div>
    </div>
  );
}
