import React, { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import type { ColumnDef } from '@tanstack/react-table';
import { CalendarDays, X } from 'lucide-react';
import { useAuth, usePermission, type AuditEvent } from '@hieunyit/webkit-core';
import { Alert, Badge, Button, CopyableValue, Input, ListPage, RelativeTime } from '@hieunyit/webkit-ui';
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

function localDateValue(date: Date): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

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

/** Người thực hiện: tên lúc xảy ra sự kiện; tên đã bị xoá (ẩn danh hoá) thì 8 ký tự đầu của id. */
function ActorCell({ event }: { event: AuditEvent }) {
  const { t } = useTranslation('core');
  const { name, id } = event.actor;
  return <span title={id ?? undefined}>{name || (id ? `${id.slice(0, 8)}…` : t('admin.audit.system'))}</span>;
}

export function AuditSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const loc = useLocalized();
  const [url, setUrl] = useUrlState({
    action: { default: '' },
    result: { default: '', oneOf: ['', 'success', 'failed', 'denied'] },
    event: { default: '' },
    actor: { default: '' },
    from: { default: '' },
    to: { default: '' },
    page_token: PAGE_TOKEN_FIELD,
    page_size: PAGE_SIZE_FIELD,
  });
  const [exportOpen, setExportOpen] = useState(false);
  const actions = useAuditActions();

  const [actorName, setActorName] = useState('');
  // Một bộ lọc cho cả bảng lẫn file xuất. Không chọn ngày thì server lấy 7 ngày gần nhất.
  const filter = {
    action: url.action || undefined,
    result: (url.result || undefined) as AuditEvent['result'] | undefined,
    actor_id: url.actor || undefined,
    occurred_after: toIso(url.from && `${url.from}T00:00`),
    occurred_before: toIso(url.to, true),
  };

  // GET /audit-events chỉ nhận tối đa 92 ngày (thiếu "đến ngày" thì tính tới bây giờ): báo trước, không gửi để nhận lỗi.
  const tooLong =
    filter.occurred_after !== undefined &&
    (filter.occurred_before ? Date.parse(filter.occurred_before) : Date.now()) - Date.parse(filter.occurred_after) > MAX_RANGE_MS;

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

  const grouped = useMemo(() => {
    const m = new Map<string, NonNullable<typeof actions.data>>();
    for (const a of actions.data ?? []) m.set(a.module, [...(m.get(a.module) ?? []), a]);
    return [...m.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  }, [actions.data]);
  const known = (actions.data ?? []).some((a) => a.code === url.action);
  const activeDatePreset =
    url.from === daysAgo(6) && url.to === localDateValue(new Date())
      ? '7'
      : url.from === daysAgo(29) && url.to === localDateValue(new Date())
        ? '30'
        : url.from === daysAgo(89) && url.to === localDateValue(new Date())
          ? '90'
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
          <span className="flex flex-col">
            <Link
              to={'.' as never}
              search={((prev: Record<string, unknown>) => ({ ...prev, event: row.original.id })) as never}
              aria-label={`${t('admin.audit.viewDetail')}: ${row.original.action}`}
              className="text-[var(--wk-primary)] hover:underline"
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
          <fieldset className="min-w-0 rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-subtle)]/40 p-3">
            <legend className="px-1 text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">
              <span className="inline-flex items-center gap-1.5"><CalendarDays className="h-3.5 w-3.5" aria-hidden="true" />{t('admin.audit.dateRange')}</span>
            </legend>
            <div className="flex flex-wrap items-end gap-3">
              <div className="grid grid-cols-2 gap-2">
                <label htmlFor="audit-from-date" className="grid gap-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                  {t('admin.audit.from')}
                  <Input id="audit-from-date" type="date" className="w-[min(9.5rem,38vw)]" max={url.to || undefined} value={url.from} onChange={(e) => setUrl({ from: e.target.value, page_token: '' })} />
                </label>
                <label htmlFor="audit-to-date" className="grid gap-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                  {t('admin.audit.to')}
                  <Input id="audit-to-date" type="date" className="w-[min(9.5rem,38vw)]" min={url.from || undefined} value={url.to} onChange={(e) => setUrl({ to: e.target.value, page_token: '' })} />
                </label>
              </div>
              <div className="flex flex-wrap items-center gap-1" role="group" aria-label={t('admin.audit.quickRanges')}>
                {[7, 30, 90].map((days) => (
                  <Button key={days} type="button" size="sm" variant={activeDatePreset === String(days) ? 'secondary' : 'ghost'} aria-pressed={activeDatePreset === String(days)} onClick={() => setDatePreset(days)}>
                    {t(`admin.audit.last${days}Days`)}
                  </Button>
                ))}
              </div>
              {(url.from || url.to) && (
                <Button type="button" size="sm" variant="ghost" className="gap-1" onClick={() => setUrl({ from: '', to: '', page_token: '' })}>
                  <X className="h-3.5 w-3.5" aria-hidden="true" />{t('admin.audit.clearDates')}
                </Button>
              )}
            </div>
          </fieldset>
          {!url.actor && (
            <div className="w-60">
              <SubjectPicker
                kind="user"
                value=""
                aria-label={t('admin.audit.actor')}
                placeholder={t('admin.audit.actorPlaceholder')}
                onChange={(id, opt) => {
                  setActorName(opt?.label ?? '');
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
        ...(url.from || url.to
          ? [{ key: 'time', label: t('admin.colTime'), value: `${url.from || '…'} – ${url.to || '…'}`, onRemove: () => setUrl({ from: '', to: '' }) }]
          : []),
      ]}
      onClearAllFilters={() => setUrl({ action: '', result: '', actor: '', from: '', to: '' })}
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
          value: url.result,
          options: [
            { value: 'success', label: t('admin.resultSuccess') },
            { value: 'failed', label: t('admin.resultFailure') },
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
        onRowClick: (e) => setUrl({ event: e.id }),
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
