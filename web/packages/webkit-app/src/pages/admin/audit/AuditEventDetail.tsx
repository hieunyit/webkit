import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ArrowLeft } from 'lucide-react';
import { isApiError, useAuth } from '@hieunyit/webkit-core';
import { Button, Card, CardContent, CardHeader, CardTitle, CopyableValue, ErrorState, LoadingState, RelativeTime } from '@hieunyit/webkit-ui';
import { ResultBadge } from './AuditSection';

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
    <div className="overflow-x-auto">
      <table className="w-full text-left text-[length:var(--wk-text-xs)]">
        <thead>
          <tr className="border-b border-[var(--wk-border)] text-[var(--wk-muted-fg)]">
            <th scope="col" className="py-2 pr-3 font-semibold">{t('admin.audit.field')}</th>
            <th scope="col" className="py-2 pr-3 font-semibold">{t('admin.audit.before')}</th>
            <th scope="col" className="py-2 font-semibold">{t('admin.audit.after')}</th>
          </tr>
        </thead>
        <tbody>
          {changes.map((c, i) => {
            const changed = isMasked(c.before) || isMasked(c.after) ? true : JSON.stringify(c.before) !== JSON.stringify(c.after);
            return (
              <tr key={`${c.field}-${i}`} data-changed={changed} className="border-b border-[var(--wk-border)] align-top">
                <th scope="row" className="py-2 pr-3 font-mono font-medium">{c.field}</th>
                <td className={`py-2 pr-3 ${changed ? 'bg-[var(--wk-danger-soft)]' : ''}`}><Value v={c.before} /></td>
                <td className={`py-2 ${changed ? 'bg-[var(--wk-success-soft)]' : ''}`}><Value v={c.after} /></td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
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
  const back = (
    <Button variant="ghost" onClick={onBack}>
      <ArrowLeft className="h-4 w-4" aria-hidden="true" />
      {t('admin.audit.back')}
    </Button>
  );
  if (q.isLoading) return <LoadingState rows={4} />;
  if (q.error || !q.data) {
    const nf = isApiError(q.error) && q.error.status === 404;
    return (
      <div className="space-y-3">
        {back}
        <ErrorState error={q.error} title={nf ? t('admin.audit.notFound') : undefined} onRetry={() => void q.refetch()} />
      </div>
    );
  }
  const e = q.data;
  const scope = e.scope ? `${e.scope.module}.${e.scope.type}:${e.scope.id}` : t('admin.scopeGlobal');
  return (
    <div className="space-y-4">
      {back}
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="font-mono text-[length:var(--wk-text-lg)] font-semibold">{e.action}</h2>
        <ResultBadge result={e.result} />
      </div>
      <Card>
        <CardHeader>
          <CardTitle>{t('admin.audit.general')}</CardTitle>
        </CardHeader>
        <CardContent>
          <dl className="grid grid-cols-[160px_1fr] gap-y-2 text-[length:var(--wk-text-sm)]">
            <Row label={t('admin.colTime')}>
              <RelativeTime value={e.occurred_at} />
            </Row>
            <Row label={t('admin.audit.actor')}>
              {e.actor.name || e.actor.id || t('admin.audit.system')}
              {e.actor.email ? ` (${e.actor.email})` : ''} <span className="text-[var(--wk-muted-fg)]">[{e.actor.type}]</span>
            </Row>
            <Row label={t('admin.audit.target')}>
              {e.target ? `${e.target.type} / ${e.target.name || e.target.id}` : '—'}
            </Row>
            <Row label={t('admin.colResult')}>
              <ResultBadge result={e.result} />
            </Row>
            <Row label={t('admin.rbac.colModule')}>{e.module}</Row>
            <Row label={t('admin.audit.scope')}>{scope}</Row>
            <Row label={t('admin.audit.ip')}>{e.ip || '—'}</Row>
            <Row label={t('admin.audit.userAgent')}>{e.user_agent || '—'}</Row>
            <Row label={t('app.requestId')}>{e.request_id ? <CopyableValue value={e.request_id} /> : '—'}</Row>
            {e.reason && <Row label={t('admin.audit.reason')}>{e.reason}</Row>}
            {e.batch_id && <Row label={t('admin.audit.batch')}>{e.batch_id}</Row>}
            {e.seq !== undefined && <Row label={t('admin.audit.seq')}>{e.seq}</Row>}
            {e.anonymized_at && <Row label={t('admin.audit.anonymized')}><RelativeTime value={e.anonymized_at} /></Row>}
          </dl>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>{t('admin.audit.changes')}</CardTitle>
        </CardHeader>
        <CardContent>
          <ChangesTable changes={e.changes ?? []} />
        </CardContent>
      </Card>
    </div>
  );
}
