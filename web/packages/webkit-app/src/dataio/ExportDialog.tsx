import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError, useAuth, type ExportJob } from '@hieunyit/webkit-core';
import { Alert, Button, Dialog, Select } from '@hieunyit/webkit-ui';
import { createExport, downloadExport, waitExport } from './api';

export interface ExportDialogProps {
  open: boolean;
  onClose: () => void;
  /** Loại xuất đã đăng ký phía máy chủ. */
  kind: string;
  filter?: Record<string, unknown>;
  title: string;
}

/** Xuất dữ liệu (CSV-01): tạo job POST /exports, theo dõi tiến độ, tải file khi xong. */
export function ExportDialog({ open, onClose, kind, filter, title }: ExportDialogProps) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const [format, setFormat] = useState<'csv' | 'json'>('csv');
  const [job, setJob] = useState<ExportJob | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const aborter = useRef<AbortController | null>(null);

  useEffect(() => {
    if (!open) {
      aborter.current?.abort();
      setJob(null);
      setBusy(false);
      setError(null);
    }
  }, [open]);

  const fail = useCallback(
    (err: unknown) => setError(isApiError(err) ? err.problem.detail || err.problem.title : t('dataio.genericError')),
    [t],
  );

  const start = async () => {
    setError(null);
    setBusy(true);
    const ac = new AbortController();
    aborter.current = ac;
    try {
      const created = await createExport(api, { kind, format, filter });
      setJob(created);
      const done = await waitExport(api, created.id, { signal: ac.signal, onUpdate: setJob });
      setJob(done);
      if (done.status !== 'succeeded') setError(t('dataio.exportFailed'));
    } catch (err) {
      if (!ac.signal.aborted) fail(err);
    } finally {
      setBusy(false);
    }
  };

  const download = async () => {
    if (!job) return;
    try {
      await downloadExport(api, job);
    } catch (err) {
      fail(err);
    }
  };

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title}
      footer={
        <>
          <Button variant="outline" onClick={onClose}>
            {t('app.close')}
          </Button>
          {job?.status === 'succeeded' ? (
            <Button onClick={() => void download()}>{t('dataio.download')}</Button>
          ) : (
            <Button disabled={busy} onClick={() => void start()}>
              {busy ? t('dataio.exporting') : t('dataio.startExport')}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-3">
        <label className="block space-y-1 text-[length:var(--wk-text-sm)]">
          <span>{t('dataio.format')}</span>
          <Select value={format} disabled={busy} onChange={(e) => setFormat(e.target.value as 'csv' | 'json')}>
            <option value="csv">CSV</option>
            <option value="json">JSON</option>
          </Select>
        </label>
        {job && (
          <div role="status" data-testid="export-status" className="space-y-1 text-[length:var(--wk-text-sm)]">
            <p>{t(`dataio.exportStatus.${job.status}`)}</p>
            {job.status === 'succeeded' && job.row_count !== undefined && (
              <p className="text-[var(--wk-muted-fg)]">{t('dataio.exportRows', { n: job.row_count })}</p>
            )}
            {(job.status === 'queued' || job.status === 'running') && (
              <progress className="w-full" aria-label={t('dataio.exporting')} />
            )}
          </div>
        )}
        {error && <Alert variant="danger">{error}</Alert>}
      </div>
    </Dialog>
  );
}
