import React, { useCallback, useMemo, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import type { ColumnDef } from '@tanstack/react-table';
import { Badge, ListPage, PLUGIN_STATES, PluginStateBadge } from '@hieunyit/webkit-ui';
import { useUrlState } from '../../../lib/urlState';
import { pick, usePlugins, type PluginInfo } from './api';
import { PluginToggle } from './PluginToggle';

/** Nhãn + giải thích trạng thái (failed/tripped kèm lý do `state_reason`). */
export function useStateText() {
  const { t } = useTranslation('core');
  // Ổn định theo `t`: nó là phụ thuộc của `columns` bên dưới (xem chú thích ở đó).
  return useCallback(
    (p: Pick<PluginInfo, 'state' | 'state_reason'>) => ({
      label: t(`plugins.state.${p.state}`, { defaultValue: p.state }),
      reason: p.state_reason ? t(`plugins.reason.${p.state_reason}`, { defaultValue: p.state_reason }) : undefined,
    }),
    [t],
  );
}

function IdChips({ ids, empty }: { ids: string[]; empty: string }) {
  if (ids.length === 0) return <span className="text-[var(--wk-muted-fg)]">{empty}</span>;
  return (
    <span className="flex flex-wrap gap-1">
      {ids.map((id) => (
        <Badge key={id} className="font-mono">
          {id}
        </Badge>
      ))}
    </span>
  );
}

/** System › Plugin: danh sách plugin (ListPage), lọc theo trạng thái, bật/tắt tại chỗ, bấm dòng mở chi tiết. */
export default function PluginsSection({ onOpen }: { onOpen: (id: string) => void }) {
  const { t, i18n } = useTranslation('core');
  const stateText = useStateText();
  const [url, setUrl] = useUrlState({ pq: { default: '' }, pstate: { default: '' } });
  const q = usePlugins();
  const lang = i18n.language;
  // onOpen của trang cha là arrow mới mỗi lần render: giữ qua ref để `columns` không đổi danh tính.
  const onOpenRef = useRef(onOpen);
  onOpenRef.current = onOpen;

  const rows = useMemo(() => {
    const needle = url.pq.trim().toLowerCase();
    return (q.data ?? [])
      .filter((p) => !url.pstate || p.state === url.pstate)
      .filter((p) => !needle || `${p.id} ${pick(p.name, lang)} ${pick(p.description, lang)}`.toLowerCase().includes(needle));
  }, [q.data, url.pq, url.pstate, lang]);

  // `columns` PHẢI giữ nguyên danh tính giữa các lần render: flexRender coi mỗi `cell` là một component, cell mới =
  // React gắn lại PluginToggle → hộp xác nhận đang mở (và lỗi 409 trả về sau hộp xác thực lại, vốn làm AuthContext
  // render lại cả trang) biến mất. P6: deps chỉ còn t/lang.
  const columns = useMemo<ColumnDef<PluginInfo, any>[]>(
    () => [
      {
        id: 'name',
        header: t('plugins.col.name'),
        accessorFn: (p) => pick(p.name, lang) || p.id,
        cell: ({ row }) => (
          <div className="min-w-0 [overflow-wrap:anywhere]">
            <button
              type="button"
              className="text-left font-semibold text-[var(--wk-primary)] hover:underline"
              onClick={(e) => {
                e.stopPropagation();
                onOpenRef.current(row.original.id);
              }}
            >
              {pick(row.original.name, lang) || row.original.id}
            </button>
            <div className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{row.original.id}</div>
            <div className="mt-1 space-y-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] md:hidden">
              <p>{pick(row.original.description, lang)}</p>
              <p>{t('plugins.col.version')} · {row.original.plugin_version || row.original.version_installed || '—'}</p>
              {row.original.requires.length > 0 && <p>{t('plugins.col.requires')} · {row.original.requires.join(', ')}</p>}
              {row.original.required_by.length > 0 && <p>{t('plugins.col.usedBy')} · {row.original.required_by.join(', ')}</p>}
            </div>
          </div>
        ),
      },
      {
        id: 'description',
        meta: { hideOnMobile: true },
        header: t('plugins.col.description'),
        accessorFn: (p) => pick(p.description, lang),
        cell: ({ getValue }) => {
          const desc = String(getValue() || '');
          return desc ? (
            <span className="text-[var(--wk-fg)]">{desc}</span>
          ) : (
            <span className="text-[var(--wk-muted-fg)]">{t('plugins.none')}</span>
          );
        },
      },
      {
        id: 'version',
        meta: { hideOnMobile: true },
        header: t('plugins.col.version'),
        accessorFn: (p) => p.plugin_version || p.version_installed,
        cell: ({ getValue }) => <span className="font-mono text-[length:var(--wk-text-xs)]">{String(getValue() || '—')}</span>,
      },
      {
        id: 'state',
        header: t('plugins.col.state'),
        accessorKey: 'state',
        cell: ({ row }) => {
          const s = stateText(row.original);
          return <PluginStateBadge state={row.original.state} label={s.label} title={s.reason} />;
        },
      },
      {
        id: 'requires',
        meta: { hideOnMobile: true },
        header: t('plugins.col.requires'),
        accessorFn: (p) => p.requires.join(', '),
        cell: ({ row }) => <IdChips ids={row.original.requires} empty={t('plugins.none')} />,
      },
      {
        id: 'required_by',
        meta: { hideOnMobile: true },
        header: t('plugins.col.usedBy'),
        accessorFn: (p) => p.required_by.join(', '),
        cell: ({ row }) => <IdChips ids={row.original.required_by} empty={t('plugins.none')} />,
      },
      {
        id: 'toggle',
        header: t('plugins.col.toggle'),
        enableSorting: false,
        cell: ({ row }) => <PluginToggle plugin={row.original} />,
      },
    ],
    [t, lang, stateText],
  );

  return (
    <ListPage
      headingLevel={2}
      description={t('plugins.listHint')}
      searchValue={url.pq}
      onSearchChange={(v) => setUrl({ pq: v }, { replace: true })}
      searchPlaceholder={t('plugins.search')}
      filters={[
        {
          key: 'state',
          label: t('plugins.col.state'),
          value: url.pstate,
          options: PLUGIN_STATES.map((s) => ({ value: s, label: t(`plugins.state.${s}`) })),
          onChange: (v) => setUrl({ pstate: v }),
        },
      ]}
      tableProps={{
        tableId: 'admin.plugins',
        data: rows,
        columns,
        isLoading: q.isLoading,
        error: q.error,
        onRetry: () => void q.refetch(),
        onRowClick: (p) => onOpenRef.current(p.id),
        getRowLabel: (p) => p.id,
      }}
    />
  );
}
