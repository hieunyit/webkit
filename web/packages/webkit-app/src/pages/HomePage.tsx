import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { Slot, useAuth, usePermission } from '@hieunyit/webkit-core';
import { Card, CardContent, CardHeader, CardTitle, DataRegion, PageContainer, PageHeader, RelativeTime } from '@hieunyit/webkit-ui';
import { RequireBundle } from '../i18n/lazyBundles';
import { NOTIFICATION_COUNT_KEY } from '../shell/notificationKeys';

type Row = (string | number | boolean | null)[];
const ReportsHome = React.lazy(() => import('./reports/ReportsHome'));

/** Tổng của cột cuối (chỉ số count) trên các dòng có giá trị chiều đầu tiên nằm trong `keys` (bỏ trống = mọi dòng). */
function sum(rows: Row[], ...keys: string[]): number {
  return rows.reduce((n, r) => (keys.length === 0 || keys.includes(String(r[0])) ? n + Number(r[r.length - 1] ?? 0) : n), 0);
}

/** Số liệu đã gộp của lõi (POST /datasets/{id}:query). Chỉ gọi khi người xem có quyền của dataset. */
function useDataset(id: string, groupBy: string, enabled: boolean, days?: number) {
  const { api } = useAuth();
  return useQuery({
    queryKey: ['home', id],
    enabled,
    staleTime: 60_000,
    queryFn: () => {
      const start = new Date();
      start.setUTCHours(0, 0, 0, 0);
      start.setUTCDate(start.getUTCDate() - ((days ?? 1) - 1));
      return api.POST('/datasets/{dataset_id}:query', {
        path: { dataset_id: id },
        body: { group_by: [groupBy], ...(days ? { start_at: start.toISOString() } : {}) },
      });
    },
    select: (r) => r.rows as Row[],
  });
}

interface StatProps {
  label: string;
  to: string;
  search?: Record<string, string>;
  query: { data?: Row[]; isLoading: boolean; error: unknown; refetch: () => unknown };
  value: (rows: Row[]) => number;
  detail: (rows: Row[]) => string;
  attention?: boolean;
}

function Stat({ label, to, search, query, value, detail, attention = false }: StatProps) {
  const count = value(query.data ?? []);
  const needsAttention = attention && count > 0;
  return (
    <Card className={`relative p-4 focus-within:ring-2 focus-within:ring-[var(--wk-focus)] hover:border-[var(--wk-primary)] ${needsAttention ? 'border-l-4 border-l-[var(--wk-warning)]' : ''}`}>
      <Link
        to={to as never}
        search={(search ?? {}) as never}
        className="relative z-0 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)] after:absolute after:inset-0 focus-visible:outline-none"
      >
        {label}
      </Link>
      <div className="relative z-10 pointer-events-none">
      <DataRegion
        compact
        isLoading={query.isLoading && !query.data}
        error={query.data ? undefined : query.error}
        isEmpty={false}
        onRetry={() => void query.refetch()}
      >
        <>
          <p className={`text-[length:var(--wk-text-xl)] font-semibold tabular-nums ${needsAttention ? 'text-[var(--wk-warning)]' : 'text-[var(--wk-fg)]'}`}>{count.toLocaleString()}</p>
          <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{detail(query.data ?? [])}</p>
        </>
      </DataRegion>
      </div>
    </Card>
  );
}

function JobQueuePanel({ query }: { query: StatProps['query'] }) {
  const { t } = useTranslation('core');
  const states = ['failed', 'queued', 'running', 'succeeded', 'cancelled', 'expired'];
  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('home.jobQueue')}</CardTitle>
      </CardHeader>
      <CardContent>
        <DataRegion compact isLoading={query.isLoading && !query.data} error={query.data ? undefined : query.error} isEmpty={false} onRetry={() => void query.refetch()}>
          <ul className="divide-y divide-[var(--wk-border)]">
            {states.map((state) => (
              <li key={state}>
                <Link
                  to={'/admin/system' as never}
                  search={{ tab: 'jobs', jstatus: state } as never}
                  className="flex items-center justify-between gap-3 py-2 text-[length:var(--wk-text-sm)] hover:text-[var(--wk-primary)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
                >
                  <span>{t(`home.jobStates.${state}`)}</span>
                  <span className={`font-semibold tabular-nums ${state === 'failed' && sum(query.data ?? [], state) > 0 ? 'text-[var(--wk-danger)]' : 'text-[var(--wk-fg)]'}`}>
                    {sum(query.data ?? [], state).toLocaleString()}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </DataRegion>
      </CardContent>
    </Card>
  );
}

function RecentActivity() {
  const { t, i18n } = useTranslation('core');
  const { api } = useAuth();
  const events = useQuery({
    queryKey: ['home', 'recent-activity'],
    staleTime: 30_000,
    queryFn: () => api.GET('/audit-events', { query: { order_by: '-occurred_at', page_size: 6 } }),
  });
  const actions = useQuery({
    queryKey: ['home', 'audit-actions'],
    staleTime: 5 * 60_000,
    queryFn: () => api.GET('/audit-actions', { query: { page_size: 200 } }),
    select: (r) => new Map(r.items.map((a) => [a.code, a.label])),
  });
  const label = (code: string) => actions.data?.get(code)?.[i18n.language.startsWith('en') ? 'en' : 'vi'] || code;
  const items = events.data?.items ?? [];
  return (
    <Card>
      <CardHeader bordered className="flex-row items-center justify-between">
        <CardTitle>{t('home.recent')}</CardTitle>
        <Link to={'/admin/security' as never} className="text-[length:var(--wk-text-sm)] text-[var(--wk-primary)] hover:underline">
          {t('home.viewAll')}
        </Link>
      </CardHeader>
      <CardContent>
        <DataRegion
          isLoading={events.isLoading}
          error={events.error}
          isEmpty={items.length === 0}
          emptyTitle={t('home.noRecent')}
          onRetry={() => void events.refetch()}
        >
          <ul className="divide-y divide-[var(--wk-border)] text-[length:var(--wk-text-sm)]">
            {items.map((e) => (
              <li key={e.id} className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5 py-2.5">
                <span className="min-w-0">
                  <span className="font-semibold">{e.actor.name || t('home.system')}</span>{' · '}
                  <Link to={'/admin/security' as never} search={{ event: e.id } as never} className="hover:underline">
                    {label(e.action)}
                  </Link>
                </span>
                <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                  <RelativeTime value={e.occurred_at} />
                </span>
              </li>
            ))}
          </ul>
        </DataRegion>
      </CardContent>
    </Card>
  );
}

function Home() {
  const { t } = useTranslation('core');
  const { user, api, meta } = useAuth();
  const users = usePermission('user:manage').allowed;
  const audit = usePermission('audit:read').allowed;
  const system = usePermission('system:manage').allowed;

  const usersBy = useDataset('core.users_by_status', 'status', users);
  const logins = useDataset('core.logins_daily', 'result', audit, 7);
  const jobs = useDataset('core.jobs', 'state', system);
  const inboxEnabled = meta?.features?.inbox !== false;
  const unread = useQuery({
    queryKey: NOTIFICATION_COUNT_KEY, // cùng khoá với chấm chưa đọc trên thanh trên cùng
    queryFn: () => api.GET('/me/notifications:count', { background: true, skipErrorHooks: true }),
    enabled: inboxEnabled,
    select: (r): Row[] => [['unread', r.unread_count]],
  });

  return (
    <PageContainer className="space-y-6">
      <PageHeader
        title={user ? t('home.greeting', { name: user.name || user.email }) : t('nav.home')}
        description={t('home.description')}
      />

      <section aria-label={t('home.summary')} className="space-y-3">
        <h2 className="text-[length:var(--wk-text-lg)] font-semibold">{t('home.summary')}</h2>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        {users && (
          <Stat
            label={t('home.usersAttention')}
            to="/admin/iam"
            query={usersBy}
            value={(r) => sum(r, 'locked', 'invited')}
            attention
            detail={(r) =>
              [
                t('home.usersActive', { count: sum(r, 'active') }),
                sum(r, 'locked') > 0 && t('home.usersLocked', { count: sum(r, 'locked') }),
                sum(r, 'invited') > 0 && t('home.usersInvited', { count: sum(r, 'invited') }),
              ]
                .filter(Boolean)
                .join(' · ')
            }
          />
        )}
        {audit && (
          <Stat
            label={t('home.signInsFailed')}
            to="/admin/security"
            query={logins}
            value={(r) => sum(r, 'failure')}
            attention
            detail={(r) => t('home.signInsSuccess', { count: sum(r, 'success') })}
          />
        )}
        {inboxEnabled && <Stat label={t('home.unread')} to="/inbox" query={unread} value={(r) => sum(r)} detail={() => t('home.openInbox')} />}
        </div>
      </section>

      {system && (
        <section aria-label={t('home.jobQueue')} className="space-y-3">
          <h2 className="text-[length:var(--wk-text-lg)] font-semibold">{t('home.jobQueue')}</h2>
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
            <JobQueuePanel query={jobs} />
          </div>
        </section>
      )}

      {audit && <RecentActivity />}
      <React.Suspense fallback={null}>
        <ReportsHome />
      </React.Suspense>
      <Slot name="home.widgets" className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3" />
    </PageContainer>
  );
}

export default function HomePage() {
  return (
    <RequireBundle name="home">
      <Home />
    </RequireBundle>
  );
}
