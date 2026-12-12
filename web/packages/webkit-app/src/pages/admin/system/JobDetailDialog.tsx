import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { translateErrorCode, useAuth } from '@hieunyit/webkit-core';
import { enumLabel } from '../../../lib/enumLabel';
import { Badge, Button, CopyableValue, DataRegion, Dialog, RelativeTime } from '@hieunyit/webkit-ui';

/** Chi tiết một job nền: GET /jobs/{job_id} (tiến độ, kết quả, lỗi). Tự làm mới khi job còn chạy. */
export function JobDetailDialog({ jobId, onClose }: { jobId: string | null; onClose: () => void }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const query = useQuery({
    queryKey: ['admin', 'jobs', jobId],
    enabled: jobId !== null,
    queryFn: () => api.GET('/jobs/{job_id}', { path: { job_id: jobId! } }),
    refetchInterval: (q) => (q.state.data && ['queued', 'running'].includes(q.state.data.status) ? 3000 : false),
  });
  const job = query.data;
  const pct = job && job.progress.total > 0 ? Math.round((job.progress.processed / job.progress.total) * 100) : 0;
  return (
    <Dialog
      open={jobId !== null}
      onClose={onClose}
      title={t('admin.system.jobDetailTitle')}
      maxWidthClass="max-w-2xl"
      footer={<Button onClick={onClose}>{t('app.close')}</Button>}
    >
      <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={false} onRetry={() => void query.refetch()}>
        {job && (
          <dl className="grid grid-cols-[140px_1fr] gap-x-4 gap-y-3 text-[length:var(--wk-text-sm)]">
            <dt className="text-[var(--wk-muted-fg)]">ID</dt>
            <dd>
              <CopyableValue value={job.id} />
            </dd>
            <dt className="text-[var(--wk-muted-fg)]">{t('admin.colKind')}</dt>
            <dd>
              {job.module} / {job.kind}
            </dd>
            <dt className="text-[var(--wk-muted-fg)]">{t('admin.colStatus')}</dt>
            <dd>
              <Badge variant={job.status === 'succeeded' ? 'success' : job.status === 'failed' ? 'danger' : 'default'} dot>
                {enumLabel(t, 'jobStatus', job.status)}
              </Badge>
            </dd>
            <dt className="text-[var(--wk-muted-fg)]">{t('admin.system.jobProgress')}</dt>
            <dd>
              {job.progress.processed}/{job.progress.total} ({pct}%)
              <progress className="ml-2 align-middle" max={100} value={pct} aria-label={t('admin.system.jobProgress')} />
            </dd>
            <dt className="text-[var(--wk-muted-fg)]">{t('admin.colCreated')}</dt>
            <dd>
              <RelativeTime value={job.created_at} />
            </dd>
            {job.finished_at && (
              <>
                <dt className="text-[var(--wk-muted-fg)]">{t('admin.system.jobFinished')}</dt>
                <dd>
                  <RelativeTime value={job.finished_at} />
                </dd>
              </>
            )}
            {job.error && (
              <>
                <dt className="text-[var(--wk-muted-fg)]">{t('admin.system.jobError')}</dt>
                <dd className="text-[var(--wk-danger)]">
                  {translateErrorCode(job.error.code ?? '', {}, t) ?? t('errors.generic')}
                  {job.error.detail && (
                    <span lang="en" className="block text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                      {job.error.detail}
                    </span>
                  )}
                </dd>
              </>
            )}
            {job.result !== undefined && job.result !== null && (
              <>
                <dt className="text-[var(--wk-muted-fg)]">{t('admin.system.jobResult')}</dt>
                <dd>
                  <pre className="max-h-48 overflow-auto rounded bg-[var(--wk-subtle)] p-2 font-mono text-[length:var(--wk-text-xs)]">
                    {JSON.stringify(job.result, null, 2)}
                  </pre>
                </dd>
              </>
            )}
          </dl>
        )}
      </DataRegion>
    </Dialog>
  );
}
