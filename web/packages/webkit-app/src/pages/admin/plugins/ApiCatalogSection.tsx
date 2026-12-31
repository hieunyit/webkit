import React, { useCallback, useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import type { ColumnDef } from '@tanstack/react-table';
import { useAuth } from '@hieunyit/webkit-core';
import { Badge, ListPage } from '@hieunyit/webkit-ui';
import { useUrlState } from '../../../lib/urlState';
import { isPluginEnabled, useEnabledPlugins } from '../../../shell/plugins';

export interface ApiCatalogRow {
  id: string;
  method: string;
  path: string;
  permission: string;
  /** id plugin (`x-plugin` trong spec gộp) hoặc '' cho lõi. */
  plugin: string;
  deprecated: boolean;
  sunset?: string;
  summary: string;
  summaryEn?: string;
}

const METHODS = ['get', 'post', 'put', 'patch', 'delete'] as const;

/** Spec OpenAPI đã gộp (lõi + plugin) → danh sách endpoint. Đường dẫn gắn tiền tố server (vd. /api/v1). */
export function catalogFromSpec(spec: unknown): ApiCatalogRow[] {
  const doc = (spec ?? {}) as { servers?: Array<{ url?: string }>; paths?: Record<string, Record<string, unknown>> };
  const base = (doc.servers?.[0]?.url ?? '').replace(/\/$/, '');
  const rows: ApiCatalogRow[] = [];
  for (const [path, item] of Object.entries(doc.paths ?? {})) {
    for (const m of METHODS) {
      const op = item?.[m] as Record<string, unknown> | undefined;
      if (!op) continue;
      const perm = op['x-permission'];
      rows.push({
        id: `${m.toUpperCase()} ${path}`,
        method: m.toUpperCase(),
        path: path.startsWith('/api/') ? path : `${base}${path}`,
        permission: Array.isArray(perm) ? perm.join(' + ') : typeof perm === 'string' ? perm : '',
        plugin: typeof op['x-plugin'] === 'string' ? (op['x-plugin'] as string) : '',
        deprecated: op.deprecated === true,
        sunset: typeof op['x-sunset'] === 'string' ? (op['x-sunset'] as string) : undefined,
        summary: typeof op.summary === 'string' ? op.summary : '',
        summaryEn: typeof op['x-summary-en'] === 'string' ? (op['x-summary-en'] as string) : undefined,
      });
    }
  }
  return rows.sort((a, b) => a.path.localeCompare(b.path) || a.method.localeCompare(b.method));
}

const METHOD_TONE: Record<string, 'primary' | 'success' | 'warning' | 'danger' | 'default'> = {
  GET: 'primary',
  POST: 'success',
  PUT: 'warning',
  PATCH: 'warning',
  DELETE: 'danger',
};

/**
 * Danh mục API (chỉ xem, kiểu "API管理" của Gin-Vue-Admin): method, path, quyền, plugin, ngừng hỗ trợ — lấy từ
 * GET /api/openapi.json (spec gộp; operation của plugin mang `x-plugin`). Lọc theo method/plugin/ngừng hỗ trợ.
 */
export default function ApiCatalogSection() {
  const { t, i18n } = useTranslation('core');
  const { api } = useAuth();
  const enabled = useEnabledPlugins();
  const isEn = i18n.language?.startsWith('en');
  const [url, setUrl] = useUrlState({ aq: { default: '' }, amethod: { default: '' }, aplugin: { default: '' }, adep: { default: '' } });
  const q = useQuery({
    queryKey: ['admin', 'api-catalog'],
    staleTime: 5 * 60_000,
    queryFn: async () => {
      const origin = typeof window !== 'undefined' ? window.location.origin : '';
      const res = await api.requestRaw<unknown>(`${origin}/api/openapi.json`);
      return catalogFromSpec(res.data);
    },
  });
  const all = useMemo(() => q.data ?? [], [q.data]);
  const summaryOf = useCallback(
    (r: ApiCatalogRow) => (isEn ? r.summaryEn || r.summary : r.summary || r.summaryEn || ''),
    [isEn],
  );
  const plugins = useMemo(() => [...new Set(all.map((r) => r.plugin).filter(Boolean))].sort(), [all]);
  const rows = useMemo(() => {
    const needle = url.aq.trim().toLowerCase();
    return all.filter(
      (r) =>
        (!url.amethod || r.method === url.amethod) &&
        (!url.aplugin || (url.aplugin === 'core' ? !r.plugin : r.plugin === url.aplugin)) &&
        (!url.adep || r.deprecated) &&
        (!needle || `${r.path} ${r.permission} ${isEn ? r.summaryEn || r.summary : r.summary || r.summaryEn || ''}`.toLowerCase().includes(needle)),
    );
  }, [all, url.aq, url.amethod, url.aplugin, url.adep, isEn]);

  const columns = useMemo<ColumnDef<ApiCatalogRow, any>[]>(
    () => [
      {
        id: 'method',
        accessorKey: 'method',
        header: t('plugins.api.method'),
        cell: ({ getValue }) => <Badge variant={METHOD_TONE[String(getValue())] ?? 'default'}>{String(getValue())}</Badge>,
      },
      {
        id: 'path',
        accessorKey: 'path',
        header: t('plugins.api.path'),
        cell: ({ row }) => {
          const summary = summaryOf(row.original);
          return (
            <div className="min-w-0 space-y-1 [overflow-wrap:anywhere]">
              <code className="text-[length:var(--wk-text-xs)]">{row.original.path}</code>
              {summary && (
                <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{summary}</div>
              )}
              {row.original.plugin && isPluginEnabled(enabled, row.original.plugin) === false && (
                <Badge variant="warning">{t('plugins.api.pluginOff')}</Badge>
              )}
              <div className="flex flex-wrap items-center gap-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] md:hidden">
                <span>{t('plugins.api.plugin')} · {row.original.plugin || t('plugins.api.core')}</span>
                {row.original.deprecated && (
                  <Badge variant="danger">{t('plugins.api.deprecated')}</Badge>
                )}
                {row.original.deprecated && row.original.sunset && (
                  <span>{t('plugins.api.sunset', { date: row.original.sunset })}</span>
                )}
                {row.original.permission && (
                  <code className="basis-full">{t('plugins.api.permission')} · {row.original.permission}</code>
                )}
              </div>
            </div>
          );
        },
      },
      {
        id: 'permission',
        meta: { hideOnMobile: true },
        accessorKey: 'permission',
        header: t('plugins.api.permission'),
        cell: ({ getValue }) => <code className="text-[length:var(--wk-text-xs)] [overflow-wrap:anywhere]">{String(getValue() || '—')}</code>,
      },
      {
        id: 'plugin',
        meta: { hideOnMobile: true },
        accessorKey: 'plugin',
        header: t('plugins.api.plugin'),
        cell: ({ row }) =>
          row.original.plugin ? (
            <span className="flex flex-wrap items-center gap-1">
              <Badge className="font-mono">{row.original.plugin}</Badge>
            </span>
          ) : (
            <span className="text-[var(--wk-muted-fg)]">{t('plugins.api.core')}</span>
          ),
      },
      {
        id: 'deprecated',
        meta: { hideOnMobile: true },
        accessorKey: 'deprecated',
        header: t('plugins.api.deprecated'),
        cell: ({ row }) =>
          row.original.deprecated ? (
            <Badge variant="danger" title={row.original.sunset ? t('plugins.api.sunset', { date: row.original.sunset }) : undefined}>
              {t('plugins.api.yes')}
            </Badge>
          ) : (
            '—'
          ),
      },
    ],
    [t, enabled, summaryOf],
  );

  return (
    <ListPage
      headingLevel={2}
      description={t('plugins.api.hint')}
      searchValue={url.aq}
      onSearchChange={(v) => setUrl({ aq: v }, { replace: true })}
      searchPlaceholder={t('plugins.api.search')}
      filters={[
        {
          key: 'method',
          label: t('plugins.api.method'),
          value: url.amethod,
          options: METHODS.map((m) => ({ value: m.toUpperCase(), label: m.toUpperCase() })),
          onChange: (v) => setUrl({ amethod: v }),
        },
        {
          key: 'plugin',
          label: t('plugins.api.plugin'),
          value: url.aplugin,
          options: [{ value: 'core', label: t('plugins.api.core') }, ...plugins.map((p) => ({ value: p, label: p }))],
          onChange: (v) => setUrl({ aplugin: v }),
        },
        {
          key: 'deprecated',
          label: t('plugins.api.deprecated'),
          value: url.adep,
          options: [{ value: '1', label: t('plugins.api.onlyDeprecated') }],
          onChange: (v) => setUrl({ adep: v }),
        },
      ]}
      tableProps={{
        tableId: 'admin.api-catalog',
        data: rows,
        columns,
        isLoading: q.isLoading,
        error: q.error,
        onRetry: () => void q.refetch(),
        filtered: Boolean(url.aq || url.amethod || url.aplugin || url.adep),
      }}
    />
  );
}
