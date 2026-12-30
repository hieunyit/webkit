import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import type { ColumnDef } from '@tanstack/react-table';
import { CalendarDays, ChevronLeft, ChevronRight } from 'lucide-react';
import { useAuth, usePermission, type AuditEvent } from '@hieunyit/webkit-core';
import { Alert, Badge, Button, CopyableValue, ListPage, RelativeTime, Select } from '@hieunyit/webkit-ui';
import { ExportDialog } from '../../../dataio/ExportDialog';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '../../../lib/urlState';
import { SubjectPicker } from '../../../lib/SubjectPicker';
import { enumLabel } from '../../../lib/enumLabel';
import { toIso } from '../../../lib/formDates';
import { useLocalized } from '../rbac/permissions';

function useAuditActions(enabled = true) {
  const { api } = useAuth();
  return useQuery({
    enabled,
    queryKey: ['admin', 'audit-actions'],
    staleTime: 5 * 60_000,
    queryFn: async () => {
      const all: Array<{ code: string; label: { vi: string; en: string }; module: string }> = [];
      let token: string | undefined;
      for (let i = 0; i < 20; i++) {
        const res = await api.GET('/audit-actions', { query: { page_size: 200, page_token: token } });
        all.push(...res.items);
        token = res.next_page_token || undefined;
        if (!token) break;
      }
      return all;
    },
  });
}

/** Tên dễ đọc của mã hành động audit, theo ngôn ngữ đang dùng; chưa tải xong hoặc không có quyền thì undefined. */
export function useAuditActionLabel(enabled: boolean): (action: string) => string | undefined {
  const loc = useLocalized();
  const canRead = usePermission('audit:read');
  const { data } = useAuditActions(enabled && canRead.allowed);
  const labels = useMemo(() => new Map((data ?? []).map((a) => [a.code, loc(a.label)])), [data, loc]);
  return (action) => labels.get(action) || undefined;
}

export function ResultBadge({ result }: { result: string }) {
  const { t } = useTranslation('core');
  return (
    <Badge variant={result === 'success' ? 'success' : 'danger'} dot>
      {result === 'success' ? t('admin.resultSuccess') : result === 'denied' ? t('admin.resultDenied') : t('admin.resultFailure')}
    </Badge>
  );
}

/** Danh sách audit: filter (action, result) nằm trên URL; mỗi dòng/hành động dẫn tới chi tiết `?event=<id>`. */
const MAX_RANGE_MS = 92 * 86_400_000;
const UUID_RE = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i;

function dateFromValue(value: string): Date | undefined {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!match) return undefined;
  const date = new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]));
  return Number.isNaN(date.getTime()) || localDateValue(date) !== value ? undefined : date;
}

function AuditDatePicker({
  id, label, locale, previousMonth, nextMonth, chooseDate, value, min, max, open, onOpenChange, onChange,
}: {
  id: string; label: string; value: string; locale: string; previousMonth: string; nextMonth: string; chooseDate: string; min?: string; max?: string; open: boolean; onOpenChange: (open: boolean) => void; onChange: (value: string) => void;
}) {
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const [month, setMonth] = useState(() => {
    const date = dateFromValue(value) ?? dateFromValue(min ?? '') ?? dateFromValue(max ?? '') ?? new Date();
    return new Date(date.getFullYear(), date.getMonth(), 1);
  });
  const isVi = locale.startsWith('vi');
  const dateFormat = useMemo(() => new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short', year: 'numeric' }), [locale]);
  const monthLabel = new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric' }).format(month);
  const dayOffset = (month.getDay() - (isVi ? 1 : 0) + 7) % 7;
  const firstCell = new Date(month.getFullYear(), month.getMonth(), 1 - dayOffset);
  const dates = Array.from({ length: 42 }, (_, i) => new Date(firstCell.getFullYear(), firstCell.getMonth(), firstCell.getDate() + i));
  const weekdayBase = new Date(2024, 0, isVi ? 1 : 7);
  const weekdays = Array.from({ length: 7 }, (_, i) => new Intl.DateTimeFormat(locale, { weekday: 'short' }).format(new Date(weekdayBase.getFullYear(), weekdayBase.getMonth(), weekdayBase.getDate() + i)));
  const selected = dateFromValue(value);
  useEffect(() => {
    if (!open) return;
    const close = (event: PointerEvent) => {
      if (event.target instanceof Node && !root.current?.contains(event.target)) onOpenChange(false);
    };
    document.addEventListener('pointerdown', close);
    return () => {
      document.removeEventListener('pointerdown', close);
    };
  }, [open, onOpenChange]);
  return (
    <div ref={root} onKeyDown={(event) => { if (open && event.key === 'Escape') { event.stopPropagation(); onOpenChange(false); trigger.current?.focus(); } }} className="relative min-w-0 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
      <button ref={trigger} id={id} type="button" aria-labelledby={`${id}-label ${id}-value`} aria-haspopup="dialog" aria-expanded={open} aria-controls={`${id}-calendar`} onClick={() => { const activeDate = dateFromValue(value) ?? dateFromValue(min ?? '') ?? dateFromValue(max ?? '') ?? new Date(); setMonth(new Date(activeDate.getFullYear(), activeDate.getMonth(), 1)); onOpenChange(!open); }} className="inline-flex h-8 w-auto min-w-40 max-w-full items-center justify-start gap-1.5 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-2 text-[length:var(--wk-text-xs)] text-[var(--wk-fg)] hover:bg-[var(--wk-subtle)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]">
        <CalendarDays className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
        <span id={`${id}-label`} className="shrink-0 text-[var(--wk-muted-fg)]">{label}</span>
        <span id={`${id}-value`} className="truncate tabular-nums">{selected ? value : chooseDate}</span>
      </button>
      {open && (
        <div id={`${id}-calendar`} role="dialog" aria-label={label} className="wk-anim-pop absolute left-0 top-full z-30 mt-1 w-72 max-w-[calc(100vw-3rem)] rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-3 text-[var(--wk-fg)] shadow-[var(--wk-shadow-md)]">
          <div className="mb-2 flex items-center justify-between">
            <Button type="button" size="sm" variant="ghost" aria-label={previousMonth} onClick={() => setMonth((d) => new Date(d.getFullYear(), d.getMonth() - 1, 1))}><ChevronLeft className="h-4 w-4" aria-hidden="true" /></Button>
            <span className="text-sm font-medium" aria-live="polite">{monthLabel}</span>
            <Button type="button" size="sm" variant="ghost" aria-label={nextMonth} onClick={() => setMonth((d) => new Date(d.getFullYear(), d.getMonth() + 1, 1))}><ChevronRight className="h-4 w-4" aria-hidden="true" /></Button>
          </div>
          <div role="group" aria-label={monthLabel} className="grid grid-cols-7 gap-1">
            {weekdays.map((day, i) => <span key={`${day}-${i}`} className="py-1 text-center text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{day}</span>)}
            {dates.map((date) => {
              const iso = localDateValue(date);
              const disabled = Boolean((min && iso < min) || (max && iso > max));
              const inMonth = date.getMonth() === month.getMonth();
              const isSelected = iso === value;
              return <button key={iso} type="button" aria-label={dateFormat.format(date)} aria-pressed={isSelected} disabled={disabled} onClick={() => { onChange(iso); onOpenChange(false); trigger.current?.focus(); }} className={`h-8 rounded-[var(--wk-r-2)] text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)] disabled:cursor-not-allowed disabled:opacity-35 ${isSelected ? 'bg-[var(--wk-primary)] text-[var(--wk-primary-fg)]' : inMonth ? 'hover:bg-[var(--wk-subtle)]' : 'text-[var(--wk-muted-fg)]'}`}>{date.getDate()}</button>;
            })}
          </div>
        </div>
      )}
    </div>
  );
}

function localDateValue(date: Date): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

/**
 * from/to are local dates (YYYY-MM-DD, from the pickers and old links) or exact RFC 3339 instants (a dashboard drill-down
 * passes its UTC window [from, to)). The upper bound is always sent end-exclusive (occurred_until): a date is the next
 * local midnight; an instant `to` is the exclusive bound itself, except old links ending in .999999Z (they were
 * inclusive) which mean one microsecond later.
 */
const INSTANT = /^\d{4}-\d{2}-\d{2}T[\d:.]+(Z|[+-]\d{2}:\d{2})$/;
const isInstant = (v: string) => INSTANT.test(v) && !Number.isNaN(Date.parse(v));
const exclusiveEnd = (v: string): string | undefined => {
  if (!v) return undefined;
  if (!isInstant(v)) {
    const d = dateFromValue(v);
    return d ? new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1).toISOString() : undefined;
  }
  return /\.999999Z$/.test(v) ? new Date(Date.parse(v) + 1).toISOString() : v;
};
const pickerDate = (v: string) => (isInstant(v) ? localDateValue(new Date(v)) : v);
const instantLabel = (v: string) => (isInstant(v) ? `${new Date(v).toISOString().slice(0, 16).replace('T', ' ')} UTC` : v);

function daysAgo(days: number): string {
  const date = new Date();
  date.setDate(date.getDate() - days);
  return localDateValue(date);
}

/** Đối tượng của sự kiện: tên nếu có, không thì loại và 8 ký tự đầu của id (đủ id ở tooltip và trang chi tiết). */
function TargetCell({ event }: { event: AuditEvent }) {
  const { t } = useTranslation('core');
  const target = event.target;
  if (!target) return <span className="text-[var(--wk-muted-fg)]">—</span>;
  const name = target.name && !UUID_RE.test(target.name) ? target.name : undefined;
  return (
    <span title={target.id ?? undefined}>
      {name && <span className="mr-1.5">{name}</span>}
      <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
        {enumLabel(t, 'subjectType', target.type)}
        {!name && target.id ? ` ${String(target.id).slice(0, 8)}…` : ''}
      </span>
    </span>
  );
}

/**
 * Tên người thực hiện. Sự kiện có thể thiếu tên (đăng nhập thất bại, tên đã ẩn danh hoá): khi đó dùng tên đối tượng nếu
 * chính họ là đối tượng, rồi email, cuối cùng mới tới loại chủ thể kèm 8 ký tự đầu của id.
 */
export function actorLabel(event: AuditEvent, t: Parameters<typeof enumLabel>[0]): string {
  const { name, id, email, type } = event.actor;
  if (name) return name;
  if (!id) return String(t('admin.audit.system'));
  const self = event.target?.id === id ? event.target.name : undefined;
  return (self && !UUID_RE.test(self) ? self : undefined) || email || `${enumLabel(t, 'subjectType', type)} ${id.slice(0, 8)}…`;
}

function ActorCell({ event }: { event: AuditEvent }) {
  const { t } = useTranslation('core');
  return <span title={event.actor.id ?? undefined}>{actorLabel(event, t)}</span>;
}

export function AuditSection() {
  const { t, i18n } = useTranslation('core');
  const { api } = useAuth();
  const loc = useLocalized();
  const [url, setUrl] = useUrlState({
    action: { default: '' },
    // module: set by a dashboard drill-down (audit events of one module); shown as a removable chip.
    module: { default: '' },
    // failed: old links (the filter used that name before the API settled on failure).
    result: { default: '', oneOf: ['', 'success', 'failure', 'denied', 'failed'] },
    event: { default: '' },
    actor: { default: '' },
    from: { default: '' },
    to: { default: '' },
    page_token: PAGE_TOKEN_FIELD,
    page_size: PAGE_SIZE_FIELD,
  });
  const [exportOpen, setExportOpen] = useState(false);
  const [openDatePicker, setOpenDatePicker] = useState<'from' | 'to' | null>(null);
  const actions = useAuditActions();

  const [pickedActor, setPickedActor] = useState<{ id: string; label: string }>();
  const actorName = pickedActor?.id === url.actor ? pickedActor.label : undefined;
  // Một bộ lọc cho cả bảng lẫn file xuất. Không chọn ngày thì server lấy 7 ngày gần nhất.
  const filter = {
    action: url.action || undefined,
    module: url.module || undefined,
    result: ((url.result === 'failed' ? 'failure' : url.result) || undefined) as AuditEvent['result'] | undefined,
    actor_id: url.actor || undefined,
    occurred_after: isInstant(url.from) ? url.from : toIso(url.from && `${url.from}T00:00`),
    occurred_until: exclusiveEnd(url.to),
  };

  // GET /audit-events chỉ nhận tối đa 92 ngày (thiếu "đến ngày" thì tính tới bây giờ): báo trước, không gửi để nhận lỗi.
  const tooLong =
    filter.occurred_after !== undefined &&
    (filter.occurred_until ? Date.parse(filter.occurred_until) : Date.now()) - Date.parse(filter.occurred_after) > MAX_RANGE_MS;

  const query = useQuery({
    enabled: !tooLong,
    queryKey: ['admin', 'audit-events', filter, url.page_token, url.page_size],
    queryFn: () =>
      api.GET('/audit-events', {
        query: {
          ...filter,
          order_by: '-occurred_at',
          page_token: url.page_token || undefined,
          page_size: Number(url.page_size),
        },
      }),
  });
  const pager = useUrlPagination(url.page_token, setUrl, query.data?.next_page_token);

  const actionData = actions.data;
  const grouped = useMemo(() => {
    const m = new Map<string, NonNullable<typeof actionData>>();
    for (const a of actionData ?? []) m.set(a.module, [...(m.get(a.module) ?? []), a]);
    return [...m.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  }, [actionData]);
  const known = (actions.data ?? []).some((a) => a.code === url.action);
  const activeDatePreset =
    url.from === daysAgo(6) && url.to === localDateValue(new Date())
      ? '7'
      : url.from === daysAgo(29) && url.to === localDateValue(new Date())
        ? '30'
        : url.from === daysAgo(89) && url.to === localDateValue(new Date())
          ? '90'
          : url.from || url.to
            ? 'custom'
            : '';

  const setDatePreset = (days: number) => {
    const end = new Date();
    const start = new Date(end);
    start.setDate(start.getDate() - (days - 1));
    setUrl({ from: localDateValue(start), to: localDateValue(end), page_token: '' });
  };

  const labels = useMemo(() => new Map((actions.data ?? []).map((a) => [a.code, loc(a.label)])), [actions.data, loc]);

  const columns = useMemo<ColumnDef<AuditEvent, any>[]>(
    () => [
      { id: 'occurred_at', accessorKey: 'occurred_at', header: t('admin.colTime'), meta: { nowrap: true, hideOnMobile: true }, cell: ({ getValue }) => <RelativeTime value={getValue()} /> },
      { id: 'actor_name', accessorFn: (e) => e.actor.name, header: t('admin.colActor'), meta: { hideOnMobile: true }, cell: ({ row }) => <ActorCell event={row.original} /> },
      {
        id: 'action',
        accessorKey: 'action',
        header: t('admin.colAction'),
        cell: ({ row }) => (
          <span className="flex flex-col [overflow-wrap:anywhere]">
            <Link
              to={'.' as never}
              search={((prev: Record<string, unknown>) => ({ ...prev, event: row.original.id })) as never}
              aria-label={`${t('admin.audit.viewDetail')}: ${row.original.action}`}
              className="font-medium text-[var(--wk-fg)] hover:text-[var(--wk-primary)] hover:underline"
              onClick={(e) => e.stopPropagation()}
            >
              {labels.get(row.original.action) || row.original.action}
            </Link>
            {labels.get(row.original.action) && (
              <span className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] max-md:hidden">{row.original.action}</span>
            )}
            {/* Điện thoại: người làm và thời gian nằm dưới hành động, để cột kết quả không trôi ra ngoài màn hình. */}
            <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] md:hidden">
              <ActorCell event={row.original} /> · <RelativeTime value={row.original.occurred_at} />
            </span>
          </span>
        ),
      },
      {
        id: 'target',
        accessorFn: (e) => e.target?.name ?? e.target?.id,
        header: t('admin.audit.target'),
        meta: { hideOnMobile: true },
        cell: ({ row: { original: e } }) => <TargetCell event={e} />,
      },
      { id: 'result', accessorKey: 'result', header: t('admin.colResult'), meta: { nowrap: true }, cell: ({ getValue }) => <ResultBadge result={String(getValue())} /> },
      {
        id: 'request_id',
        accessorKey: 'request_id',
        header: t('app.requestId'),
        meta: { nowrap: true, defaultHidden: true },
        cell: ({ getValue }) => (getValue() ? <CopyableValue value={String(getValue())} /> : '—'),
      },
    ],
    [t, labels],
  );

  return (
    <>
    {tooLong && (
      <Alert variant="warning" role="alert" className="mb-4">
        {t('admin.audit.rangeTooLong')}
      </Alert>
    )}
    <ListPage
      filterControls={
        <>
          <div role="group" aria-label={t('admin.audit.dateRange')} className="inline-flex w-full min-w-0 flex-wrap items-center gap-1.5 sm:w-fit sm:max-w-full sm:flex-row sm:flex-wrap sm:items-center">
            <AuditDatePicker id="audit-from-date" label={t('admin.audit.from')} value={pickerDate(url.from)} locale={i18n.language} previousMonth={t('admin.audit.previousMonth')} nextMonth={t('admin.audit.nextMonth')} chooseDate={t('admin.audit.chooseDate')} max={pickerDate(url.to) || undefined} open={openDatePicker === 'from'} onOpenChange={(open) => setOpenDatePicker(open ? 'from' : null)} onChange={(from) => setUrl({ from, page_token: '' })} />
            <AuditDatePicker id="audit-to-date" label={t('admin.audit.to')} value={pickerDate(url.to)} locale={i18n.language} previousMonth={t('admin.audit.previousMonth')} nextMonth={t('admin.audit.nextMonth')} chooseDate={t('admin.audit.chooseDate')} min={pickerDate(url.from) || undefined} open={openDatePicker === 'to'} onOpenChange={(open) => setOpenDatePicker(open ? 'to' : null)} onChange={(to) => setUrl({ to, page_token: '' })} />
            {/* Same control as the dashboard time range (reports): one list, the first entry is "all time". */}
            <Select
              aria-label={t('admin.audit.quickRanges')}
              value={activeDatePreset}
              onChange={(event) => {
                const value = event.target.value;
                if (value === '') setUrl({ from: '', to: '', page_token: '' });
                else if (value !== 'custom') setDatePreset(Number(value));
              }}
              className="h-8 w-36 text-[length:var(--wk-text-xs)]"
            >
              <option value="">{t('admin.audit.allTime')}</option>
              {[7, 30, 90].map((days) => (
                <option key={days} value={String(days)}>
                  {t('admin.audit.rangeDaysOption', { days })}
                </option>
              ))}
              {activeDatePreset === 'custom' && (
                <option value="custom" disabled>
                  {t('admin.audit.customRange')}
                </option>
              )}
            </Select>
          </div>
          {!url.actor && (
            <div className="w-60 max-w-full">
              <SubjectPicker
                kind="user"
                value=""
                aria-label={t('admin.audit.actor')}
                placeholder={t('admin.audit.actorPlaceholder')}
                onChange={(id, opt) => {
                  setPickedActor(opt ? { id, label: opt.label } : undefined);
                  setUrl({ actor: id });
                }}
              />
            </div>
          )}
        </>
      }
      filterChips={[
        ...(url.actor
          ? [
              {
                key: 'actor',
                label: t('admin.audit.actor'),
                value: actorName || query.data?.items.find((e) => e.actor.id === url.actor)?.actor.name || url.actor,
                onRemove: () => setUrl({ actor: '' }),
              },
            ]
          : []),
        ...(url.module ? [{ key: 'module', label: t('admin.audit.module'), value: url.module, onRemove: () => setUrl({ module: '', page_token: '' }) }] : []),
        ...(url.from || url.to
          ? [{ key: 'time', label: t('admin.colTime'), value: `${instantLabel(url.from) || '…'} – ${instantLabel(url.to) || '…'}`, onRemove: () => setUrl({ from: '', to: '' }) }]
          : []),
      ]}
      onClearAllFilters={() => setUrl({ action: '', module: '', result: '', actor: '', from: '', to: '' })}
      filters={[
        {
          key: 'action',
          label: t('admin.audit.actionFilter'),
          value: url.action,
          valueLabel: url.action && !known ? url.action : undefined,
          options: grouped.flatMap(([module, items]) =>
            items.map((a) => ({ value: a.code, label: `${loc(a.label) || a.code} (${a.code})`, group: module })),
          ),
          onChange: (v) => setUrl({ action: v }),
        },
        {
          key: 'result',
          label: t('admin.colResult'),
          value: url.result === 'failed' ? 'failure' : url.result,
          options: [
            { value: 'success', label: t('admin.resultSuccess') },
            { value: 'failure', label: t('admin.resultFailure') },
            { value: 'denied', label: t('admin.resultDenied') },
          ],
          onChange: (v) => setUrl({ result: v }),
        },
      ]}
      tableProps={{
        tableId: 'admin.audit',
        data: tooLong ? [] : (query.data?.items ?? []),
        columns,
        isLoading: query.isLoading,
        error: query.error,
        onRetry: () => void query.refetch(),
        onRowClick: (e) => setUrl({ event: e.id, page_token: url.page_token }),
        ...pagerProps(pager),
        ...pageSizeProps(url.page_size, setUrl),
        onExportCsv: tooLong ? undefined : () => setExportOpen(true),
      }}
    />
      <ExportDialog
        open={exportOpen}
        onClose={() => setExportOpen(false)}
        kind="core.audit_events"
        filter={filter}
        title={t('admin.audit.exportTitle')}
      />
    </>
  );
}
