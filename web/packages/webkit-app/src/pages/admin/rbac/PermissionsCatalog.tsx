import React, { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import type { ColumnDef } from '@tanstack/react-table';
import type { PermissionEntry } from '@hieunyit/webkit-core';
import { Badge, ListPage, Select } from '@hieunyit/webkit-ui';
import { useUrlState } from '../../../lib/urlState';
import { useLocalized, usePermissionCatalog } from './permissions';

/** Danh mục quyền (chỉ xem): lọc theo module và từ khoá, lưu trên URL. */
export function PermissionsCatalog() {
  const { t } = useTranslation('core');
  const loc = useLocalized();
  const [url, setUrl] = useUrlState({ pq: { default: '' }, pmodule: { default: '' } });
  const catalog = usePermissionCatalog();
  const modules = useMemo(() => [...new Set((catalog.data ?? []).map((p) => p.module))].sort(), [catalog.data]);
  const rows = useMemo(() => {
    const needle = url.pq.trim().toLowerCase();
    return (catalog.data ?? [])
      .filter((p) => !url.pmodule || p.module === url.pmodule)
      .filter((p) => !needle || `${p.code} ${loc(p.description)}`.toLowerCase().includes(needle))
      .map((p) => ({ ...p, id: p.code }));
  }, [catalog.data, url.pq, url.pmodule]);

  const columns = useMemo<ColumnDef<PermissionEntry & { id: string }, any>[]>(
    () => [
      {
        id: 'code',
        accessorKey: 'code',
        header: t('admin.rbac.colPermission'),
        cell: ({ getValue }) => <code className="font-mono text-[length:var(--wk-text-xs)]">{String(getValue())}</code>,
      },
      { id: 'description', accessorFn: (p) => loc(p.description), header: t('admin.colDescription') },
      { id: 'module', accessorKey: 'module', header: t('admin.rbac.colModule') },
      {
        id: 'is_global_only',
        accessorKey: 'is_global_only',
        header: t('admin.colScope'),
        cell: ({ getValue }) =>
          getValue() ? (
            <Badge variant="warning" title={t('admin.rbac.globalOnlyHint')}>
              {t('admin.rbac.globalOnly')}
            </Badge>
          ) : (
            '—'
          ),
      },
    ],
    [t],
  );

  return (
    <ListPage
      description={t('admin.rbac.permCatalogHint')}
      searchValue={url.pq}
      onSearchChange={(v) => setUrl({ pq: v }, { replace: true })}
      searchPlaceholder={t('admin.rbac.permSearch')}
      filterControls={
        <Select
          aria-label={t('admin.rbac.colModule')}
          className="w-44"
          value={url.pmodule}
          onChange={(e) => setUrl({ pmodule: e.target.value })}
        >
          <option value="">{t('admin.rbac.allModules')}</option>
          {modules.map((m) => (
            <option key={m} value={m}>
              {m}
            </option>
          ))}
        </Select>
      }
      tableProps={{
        tableId: 'admin.permissions',
        data: rows,
        columns,
        isLoading: catalog.isLoading,
        error: catalog.error,
        onRetry: () => void catalog.refetch(),
      }}
    />
  );
}
