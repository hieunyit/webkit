import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { isApiError, useAuth } from '@hieunyit/webkit-core';
import {
  BackButton,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CopyableValue,
  DetailPage,
  DetailPageFallback,
  ErrorState,
  RelativeTime,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@hieunyit/webkit-ui';
import { useBreadcrumbTail } from '../../../shell/BreadcrumbTail';
import { enumLabel } from '../../../lib/enumLabel';
import { describeUserAgent } from '../../../lib/userAgent';
import { ResultBadge, actorLabel, useAuditActionLabel } from './AuditSection';

const MASK = '••••';
const MASKED = /^(\*{2,}|•{2,}|\[?redacted\]?|<redacted>|\[masked\]|\{"?redacted"?:\s*true\})$/i;

/** Giá trị đã che phía server (***, [REDACTED], {redacted:true}) hiển thị thống nhất là "••••". */
function isMasked(v: unknown): boolean {
  if (typeof v === 'string') return MASKED.test(v.trim());
  return Boolean(v && typeof v === 'object' && (v as { redacted?: unknown }).redacted === true);
}

function Value({ v }: { v: unknown }) {
  const { t } = useTranslation('core');
  if (isMasked(v))
    return (
      <span title={t('admin.audit.masked')} aria-label={t('admin.audit.masked')} className="font-mono">
        {MASK}
      </span>
    );
  if (v === undefined || v === null || v === '') return <span className="text-[var(--wk-muted-fg)]">{t('admin.audit.empty')}</span>;
  return <span className="break-all font-mono">{typeof v === 'string' ? v : JSON.stringify(v)}</span>;
}

function ChangesTable({ changes }: { changes: Array<{ field: string; before?: unknown; after?: unknown }> }) {
  const { t } = useTranslation('core');
  if (changes.length === 0) return <p className="text-[var(--wk-muted-fg)]">{t('admin.audit.noChanges')}</p>;
  return (
    <Table>
      <TableHeader>
        <TableRow className="hover:bg-transparent">
          <TableHead>{t('admin.audit.field')}</TableHead>
          <TableHead>{t('admin.audit.before')}</TableHead>
          <TableHead>{t('admin.audit.after')}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {changes.map((c, i) => {
          const changed = isMasked(c.before) || isMasked(c.after) ? true : JSON.stringify(c.before) !== JSON.stringify(c.after);
          return (
            <TableRow key={`${c.field}-${i}`} data-changed={changed} className="align-top text-[length:var(--wk-text-xs)]">
              <TableCell className="font-mono font-medium">{c.field}</TableCell>
              <TableCell className={changed ? 'bg-[var(--wk-danger-soft)]' : undefined}><Value v={c.before} /></TableCell>
              <TableCell className={changed ? 'bg-[var(--wk-success-soft)]' : undefined}><Value v={c.after} /></TableCell>
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <>
      <dt className="text-[var(--wk-muted-fg)]">{label}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </>
  );
}

export function AuditEventDetail({ eventId, onBack }: { eventId: string; onBack: () => void }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const q = useQuery({
    queryKey: ['admin', 'audit-event', eventId],
    queryFn: () => api.GET('/audit-events/{audit_event_id}', { path: { audit_event_id: eventId } }),
  });
  const actionLabel = useAuditActionLabel(true);
  const title = q.data ? (actionLabel(q.data.action) ?? q.data.action) : undefined;
  useBreadcrumbTail(title);
  const backLabel = t('admin.audit.back');
  if (q.isLoading) return <DetailPageFallback onBack={onBack} backLabel={backLabel} isLoading />;
  if (q.error || !q.data) {
    const nf = isApiError(q.error) && q.error.status === 404;
    return (
      <div className="space-y-4">
        <BackButton onClick={onBack} label={backLabel} />
        <ErrorState error={q.error} title={nf ? t('admin.audit.notFound') : undefined} onRetry={() => void q.refetch()} />
      </div>
    );
  }
  const e = q.data;
  const actor = actorLabel(e, t);
  const scope = e.scope ? `${e.scope.module}.${e.scope.type}:${e.scope.id}` : t('admin.scopeGlobal');
  return (
    <DetailPage
      onBack={onBack}
      backLabel={backLabel}
      title={title ?? e.action}
      subtitle={title === e.action ? e.module : e.action}
      copyableId={e.id}
      statusBadge={<ResultBadge result={e.result} />}
    >
      <Card>
        <CardHeader bordered>
          <CardTitle>{t('admin.audit.general')}</CardTitle>
        </CardHeader>
        <CardContent>
          <dl className="grid grid-cols-[120px_1fr] gap-x-3 gap-y-2.5 sm:grid-cols-[180px_1fr] text-[length:var(--wk-text-sm)]">
            <Row label={t('admin.colTime')}>
              <RelativeTime value={e.occurred_at} />
            </Row>
            <Row label={t('admin.audit.actor')}>
              <span title={e.actor.id ?? undefined}>{actor}</span>
              {e.actor.email && e.actor.email !== actor ? ` (${e.actor.email})` : ''}{' '}
              <span className="text-[var(--wk-muted-fg)]">{enumLabel(t, 'subjectType', e.actor.type)}</span>
            </Row>
            <Row label={t('admin.audit.target')}>
              {e.target ? (
                <>
                  <span title={e.target.id ?? undefined}>{e.target.name || e.target.id}</span>{' '}
                  <span className="text-[var(--wk-muted-fg)]">{enumLabel(t, 'subjectType', e.target.type)}</span>
                </>
              ) : (
                '—'
              )}
            </Row>
            <Row label={t('admin.colResult')}>
              <ResultBadge result={e.result} />
            </Row>
            <Row label={t('admin.rbac.colModule')}>{e.module}</Row>
            <Row label={t('admin.audit.scope')}>{scope}</Row>
            <Row label={t('admin.audit.ip')}>{e.ip || '—'}</Row>
            <Row label={t('admin.audit.userAgent')}>{e.user_agent ? <span title={e.user_agent}>{describeUserAgent(e.user_agent)}</span> : '—'}</Row>
            <Row label={t('app.requestId')}>{e.request_id ? <CopyableValue value={e.request_id} full className="[overflow-wrap:anywhere]" /> : '—'}</Row>
            {e.reason && <Row label={t('admin.audit.reason')}>{e.reason}</Row>}
            {e.batch_id && <Row label={t('admin.audit.batch')}>{e.batch_id}</Row>}
            {e.seq !== undefined && <Row label={t('admin.audit.seq')}>{e.seq}</Row>}
            {e.anonymized_at && <Row label={t('admin.audit.anonymized')}><RelativeTime value={e.anonymized_at} /></Row>}
          </dl>
        </CardContent>
      </Card>
      <Card>
        <CardHeader bordered>
          <CardTitle>{t('admin.audit.changes')}</CardTitle>
        </CardHeader>
        <CardContent className={e.changes && e.changes.length > 0 ? 'p-0' : undefined}>
          <ChangesTable changes={e.changes ?? []} />
        </CardContent>
      </Card>
    </DetailPage>
  );
}
