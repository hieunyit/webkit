import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { translateErrorCode, useAuth } from '@hieunyit/webkit-core';
import { enumLabel } from '../../../lib/enumLabel';
import { Badge, Button, ConfirmDialog, CopyableValue, DataRegion, Dialog, RelativeTime, useToast, versionIfMatch } from '@hieunyit/webkit-ui';

/** Chi tiết một job nền: GET /jobs/{job_id} (tiến độ, kết quả, lỗi). Tự làm mới khi job còn chạy. */
export function JobDetailDialog({ jobId, onClose }: { jobId: string | null; onClose: () => void }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [confirmCancel, setConfirmCancel] = useState(false);
  const query = useQuery({
    queryKey: ['admin', 'jobs', jobId],
    enabled: jobId !== null,
    queryFn: () => api.GET('/jobs/{job_id}', { path: { job_id: jobId! } }),
    refetchInterval: (q) => (q.state.data && ['queued', 'running'].includes(q.state.data.status) ? 3000 : false),
  });
  const retry = useMutation({
    mutationFn: () => api.POST('/jobs/{job_id}:retry', { path: { job_id: job!.id }, ifMatch: versionIfMatch(job!.version), body: {} }),
    onSuccess: async () => {
      toast({ title: t('admin.system.jobRetryQueued'), tone: 'success' });
      await qc.invalidateQueries({ queryKey: ['admin', 'jobs'] });
      await query.refetch();
    },
  });
  const cancel = useMutation({
    mutationFn: () => api.POST('/jobs/{job_id}:cancel', { path: { job_id: job!.id }, ifMatch: versionIfMatch(job!.version), body: {} }),
    onSuccess: async () => {
      setConfirmCancel(false);
      toast({ title: t('admin.system.jobCancelled'), tone: 'success' });
      await qc.invalidateQueries({ queryKey: ['admin', 'jobs'] });
      await query.refetch();
    },
  });
  const job = query.data;
  const pct = job && job.progress.total > 0 ? Math.round((job.progress.processed / job.progress.total) * 100) : 0;
  return (
    <Dialog
      open={jobId !== null}
      onClose={onClose}
      title={t('admin.system.jobDetailTitle')}
      maxWidthClass="max-w-2xl"
      footer={<div className="flex w-full flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap gap-2">
          {job?.status === 'failed' && <Button variant="secondary" disabled={retry.isPending} onClick={() => retry.mutate()}>{t('admin.retryJob')}</Button>}
          {job?.is_cancellable && <Button variant="danger" disabled={cancel.isPending} onClick={() => setConfirmCancel(true)}>{t('admin.cancelJob')}</Button>}
        </div>
        <Button onClick={onClose}>{t('app.close')}</Button>
      </div>}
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
              {job.progress_message && <span className="mt-1 block text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{job.progress_message}</span>}
            </dd>
            {job.created_by && <><dt className="text-[var(--wk-muted-fg)]">{t('admin.system.jobCreatedBy')}</dt><dd><CopyableValue value={job.created_by} /></dd></>}
            <dt className="text-[var(--wk-muted-fg)]">{t('admin.colCreated')}</dt>
            <dd>
              <RelativeTime value={job.created_at} />
            </dd>
            {job.started_at && <><dt className="text-[var(--wk-muted-fg)]">{t('admin.system.jobStarted')}</dt><dd><RelativeTime value={job.started_at} /></dd></>}
            {job.run_at && <><dt className="text-[var(--wk-muted-fg)]">{t('admin.system.jobRunAt')}</dt><dd><RelativeTime value={job.run_at} /></dd></>}
            {job.updated_at && <><dt className="text-[var(--wk-muted-fg)]">{t('admin.system.updatedAt')}</dt><dd><RelativeTime value={job.updated_at} /></dd></>}
            {job.attempt !== undefined && <><dt className="text-[var(--wk-muted-fg)]">{t('admin.system.jobAttempts')}</dt><dd>{job.attempt}{job.max_attempts !== undefined ? ` / ${job.max_attempts}` : ''}</dd></>}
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
                  <pre className="max-h-48 overflow-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] p-2 font-mono text-[length:var(--wk-text-xs)]">
                    {JSON.stringify(job.result, null, 2)}
                  </pre>
                </dd>
              </>
            )}
            {job.payload !== undefined && job.payload !== null && (
              <>
                <dt className="text-[var(--wk-muted-fg)]">{t('admin.system.jobPayload')}</dt>
                <dd><pre className="max-h-48 overflow-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] p-2 font-mono text-[length:var(--wk-text-xs)]">{JSON.stringify(job.payload, null, 2)}</pre></dd>
              </>
            )}
          </dl>
        )}
      </DataRegion>
      <ConfirmDialog
        open={confirmCancel}
        onClose={() => setConfirmCancel(false)}
        onConfirm={async () => { await cancel.mutateAsync(); }}
        title={t('admin.system.jobCancelTitle')}
        description={t('admin.system.jobCancelDesc')}
        loading={cancel.isPending}
      />
    </Dialog>
  );
}
