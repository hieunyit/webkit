import { useUrlState } from '../../lib/urlState';
import React, { lazy, Suspense, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import type { ColumnDef } from '@tanstack/react-table';
import {
  useAuth,
  type AuditEvent,
  usePermission,
} from '@hieuny/webkit-core';
import {
  Badge,
  CopyableValue,
  Dialog,
  ListPage,
  LoadingState,
  RelativeTime,
  Select,
  Tabs,
} from '@hieuny/webkit-ui';

function AuditSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const [urlState, setUrl] = useUrlState({ action: { default: '' }, result: { default: '', oneOf: ['', 'success', 'failed', 'denied'] } });
  const actionFilter = urlState.action;
  const resultFilter = urlState.result;
  const setActionFilter = (v: string) => setUrl({ action: v }, { replace: true });
  const setResultFilter = (v: string) => setUrl({ result: v });
  const [selectedEvent, setSelectedEvent] = useState<AuditEvent | null>(null);

  const query = useQuery({
    queryKey: ['admin', 'audit-events', actionFilter, resultFilter],
    queryFn: () =>
      api.GET('/audit-events', {
        query: {
          action: actionFilter || undefined,
          result: (resultFilter || undefined) as AuditEvent['result'] | undefined,
          order_by: '-occurred_at',
        },
      }),
  });

  const columns = useMemo<ColumnDef<AuditEvent, any>[]>(
    () => [
      { id: 'occurred_at', accessorKey: 'occurred_at', header: t('admin.colTime'), cell: ({ getValue }) => <RelativeTime value={getValue()} /> },
      { id: 'actor_name', accessorFn: (e) => e.actor.name, header: t('admin.colActor'), cell: ({ row }) => row.original.actor.name || row.original.actor.id || 'system' },
      { id: 'action', accessorKey: 'action', header: t('admin.colAction'), cell: ({ getValue }) => <code className="font-mono text-[length:var(--wk-text-xs)]">{getValue()}</code> },
      {
        id: 'result',
        accessorKey: 'result',
        header: t('admin.colResult'),
        cell: ({ getValue }) => {
          const r = String(getValue());
          return (
            <Badge variant={r === 'success' ? 'success' : 'danger'} dot>
              {r === 'success' ? t('admin.resultSuccess') : r === 'denied' ? t('admin.resultDenied') : t('admin.resultFailure')}
            </Badge>
          );
        },
      },
      {
        id: 'request_id',
        accessorKey: 'request_id',
        header: t('app.requestId'),
        cell: ({ getValue }) => (getValue() ? <CopyableValue value={String(getValue())} /> : '—'),
      },
    ],
    [t],
  );

  return (
    <>
      <ListPage
        searchValue={actionFilter}
        onSearchChange={setActionFilter}
        searchPlaceholder="action (vd. user.*)"
        filterControls={
          <Select
            aria-label={t('admin.colResult')}
            value={resultFilter}
            onChange={(e) => setResultFilter(e.target.value)}
            className="w-40"
          >
            <option value="">{t('admin.allResults')}</option>
            <option value="success">{t('admin.resultSuccess')}</option>
            <option value="failed">{t('admin.resultFailure')}</option>
            <option value="denied">{t('admin.resultDenied')}</option>
          </Select>
        }
        tableProps={{
          tableId: 'admin.audit',
          data: query.data?.items ?? [],
          columns,
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          onRowClick: setSelectedEvent,
          onExportCsv: () =>
            void api.POST('/exports', {
              body: {
                kind: 'core.audit_events',
                format: 'csv',
                filter: { action: actionFilter || undefined, result: resultFilter || undefined },
              },
            }),
        }}
      />

      <Dialog
        open={Boolean(selectedEvent)}
        onClose={() => setSelectedEvent(null)}
        title={selectedEvent?.action ?? ''}
        description={selectedEvent?.occurred_at}
      >
        {selectedEvent && (
          <div className="space-y-3 text-[length:var(--wk-text-sm)]">
            <div>
              <strong>{t('admin.colActor')}:</strong> {selectedEvent.actor.name || selectedEvent.actor.id}
            </div>
            {selectedEvent.target && (
              <div>
                <strong>Target:</strong> {selectedEvent.target.type} / {selectedEvent.target.name || selectedEvent.target.id}
              </div>
            )}
            {selectedEvent.changes && selectedEvent.changes.length > 0 && (
              <pre className="overflow-x-auto rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-3 font-mono text-[length:var(--wk-text-xs)]">
                {JSON.stringify(selectedEvent.changes, null, 2)}
              </pre>
            )}
          </div>
        )}
      </Dialog>
    </>
  );
}

const SsoSection = lazy(() => import('./SsoScimSections').then((m) => ({ default: m.SsoSection })));
const ScimSection = lazy(() => import('./SsoScimSections').then((m) => ({ default: m.ScimSection })));

export default function AdminSecurityPage() {
  const { t } = useTranslation('core');
  const [urlState, setUrl] = useUrlState({ tab: { default: 'audit', oneOf: ['audit', 'sso', 'scim'] } });
  const canSystem = usePermission('system:manage');
  const canGroup = usePermission('group:manage');
  const lazyTab = (node: React.ReactNode) => <Suspense fallback={<LoadingState rows={3} />}>{node}</Suspense>;
  return (
    <div className="space-y-4">
      <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
        {t('admin.securityTitle')}
      </h1>
      <Tabs
        activeId={urlState.tab}
        onChange={(id) => setUrl({ tab: id }, { reset: true })}
        tabs={[
          { id: 'audit', label: t('admin.auditLog'), content: <AuditSection /> },
          ...(canSystem.allowed || canGroup.allowed
            ? [{ id: 'sso', label: t('admin.sso'), content: lazyTab(<SsoSection />) }]
            : []),
          ...(canSystem.allowed
            ? [{ id: 'scim', label: t('admin.scimTokens'), content: lazyTab(<ScimSection />) }]
            : []),
        ]}
      />
    </div>
  );
}
