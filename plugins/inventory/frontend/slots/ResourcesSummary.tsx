import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth } from '@hieunyit/webkit-core';
import { Card, CardContent, CardDescription, CardHeader, CardTitle, DataRegion, EnvBadge } from '@hieunyit/webkit-ui';

/** Số tài nguyên đang dùng theo môi trường, trong các khách hàng người xem được đọc (dataset inventory.resources). */
export default function ResourcesSummary() {
  const { t } = useTranslation('inventory');
  const { api } = useAuth();
  const query = useQuery({
    queryKey: ['inventory', 'resources-summary'],
    staleTime: 60_000,
    queryFn: () =>
      api.POST('/datasets/{dataset_id}:query', {
        path: { dataset_id: 'inventory.resources' },
        body: { group_by: ['env'], filters: [{ field: 'status', op: 'eq', values: ['active'] }] },
      }),
    select: (r) => r.rows.map(([env, count]) => ({ env: String(env ?? ''), count: Number(count) })).sort((a, b) => b.count - a.count),
  });
  const rows = query.data ?? [];

  return (
    <Card data-testid="inventory-summary-widget">
      <CardHeader>
        <CardTitle>{t('resources.summaryTitle')}</CardTitle>
        <CardDescription>{t('resources.summarySubtitle')}</CardDescription>
      </CardHeader>
      <CardContent>
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={false} onRetry={() => void query.refetch()}>
          {rows.length === 0 && <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('resources.summaryEmpty')}</p>}
          <ul className="flex flex-wrap items-center gap-3">
            {rows.map(({ env, count }) => (
              <li key={env} className="flex items-center gap-1.5">
                {env ? <EnvBadge env={env} /> : <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('resources.summaryNoEnv')}</span>}
                <span className="font-mono text-[length:var(--wk-text-sm)] font-semibold">{count}</span>
              </li>
            ))}
          </ul>
        </DataRegion>
      </CardContent>
    </Card>
  );
}
