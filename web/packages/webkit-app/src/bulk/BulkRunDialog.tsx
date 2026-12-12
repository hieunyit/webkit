import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  BULK_CHUNK_SIZE,
  runBulk,
  useAuth,
  type BulkConfirmOptions,
  type BulkItemResult,
  type BulkProgress,
  type BulkRunSummary,
} from '@hieunyit/webkit-core';
import { Alert, Badge, Button, Dialog, Input, Label, useToast } from '@hieunyit/webkit-ui';
import { RequireBundle } from '../i18n/lazyBundles';
import type { PendingBulk } from './useBulkTable';

type Row = { id: string };

interface BulkRunDialogProps {
  pending: PendingBulk<Row>;
  getRowLabel?: (row: Row) => string;
  onClose: () => void;
  onDone?: () => void;
}

type Phase =
  | { kind: 'confirm' }
  | { kind: 'running'; progress: BulkProgress }
  | { kind: 'result'; summary: BulkRunSummary };

function confirmOptions(c: boolean | BulkConfirmOptions | undefined): BulkConfirmOptions | null {
  if (c === false) return null;
  return c === true || c === undefined ? {} : c;
}

function Inner({ pending, getRowLabel, onClose, onDone }: BulkRunDialogProps) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const { toast } = useToast();
  const { action, label, selection } = pending;
  const confirm = confirmOptions(action.confirm);
  const [rows, setRows] = useState<Row[]>(pending.rows);
  const [params, setParams] = useState<unknown>(action.initialParams);
  const [typed, setTyped] = useState('');
  const [phase, setPhase] = useState<Phase>({ kind: 'confirm' });
  const abort = useRef<AbortController | null>(null);
  const started = useRef(false);

  const byFilter = selection.kind === 'filter' && Boolean(action.supportsFilter) && pending.filter !== undefined;
  const applicable = useMemo(() => (action.appliesTo ? rows.filter(action.appliesTo) : rows), [rows, action]);
  const count = byFilter && selection.kind === 'filter' ? selection.count : applicable.length;
  const skippedUpfront = byFilter ? 0 : rows.length - applicable.length;
  const chunks = Math.ceil(applicable.length / BULK_CHUNK_SIZE);
  const paramsError = action.validateParams?.(params);
  const canRun =
    (byFilter || applicable.length > 0) && !paramsError && (!confirm?.requireText || typed === confirm.requireText);
  const labels = useMemo(() => new Map(rows.map((r) => [r.id, getRowLabel?.(r) ?? r.id])), [rows, getRowLabel]);

  const execute = async (target: Row[]) => {
    const ctrl = new AbortController();
    abort.current = ctrl;
    setPhase({ kind: 'running', progress: { done: 0, total: byFilter ? 1 : target.length } });
    const summary = await runBulk({
      api,
      action,
      rows: target,
      getId: (r) => r.id,
      params,
      filter: byFilter ? pending.filter : undefined,
      signal: ctrl.signal,
      onProgress: (progress) => setPhase({ kind: 'running', progress }),
    });
    abort.current = null;
    if (summary.ok > 0 || (byFilter && !summary.error)) onDone?.();
    if (!summary.error && summary.failed === 0 && summary.skipped === 0) {
      toast({
        title: byFilter && summary.items.length === 0
          ? t('bulkRun.filterDone', { action: label })
          : t('bulkRun.allOk', { action: label, count: summary.ok }),
        tone: 'success',
      });
      pending.clear();
      onClose();
      return;
    }
    setPhase({ kind: 'result', summary });
  };

  // Action không cần xác nhận: chạy ngay khi mở.
  useEffect(() => {
    if (!confirm && !started.current) {
      started.current = true;
      void execute(pending.rows);
    }
  }, []);

  const retryFailed = (items: BulkItemResult[]) => {
    const ids = new Set(items.filter((i) => i.status !== 'ok').map((i) => i.id));
    const next = rows.filter((r) => ids.has(r.id));
    setRows(next);
    void execute(next);
  };

  const codeText = (i: BulkItemResult) =>
    i.code ? t(`bulkRun.codes.${i.code}`, { defaultValue: i.message ?? i.code }) : (i.message ?? '');

  if (phase.kind === 'running') {
    const { done, total } = phase.progress;
    const pct = total > 0 ? Math.round((done / total) * 100) : 0;
    return (
      <Dialog
        open
        onClose={() => undefined}
        title={t('bulkRun.runningTitle', { action: label })}
        maxWidthClass="max-w-lg"
        footer={
          !byFilter && total > BULK_CHUNK_SIZE ? (
            <Button variant="outline" onClick={() => abort.current?.abort()} disabled={abort.current?.signal.aborted}>
              {t('bulkRun.stop')}
            </Button>
          ) : undefined
        }
      >
        <div className="space-y-2" data-testid="wk-bulk-progress">
          <div
            role="progressbar"
            aria-label={t('bulkRun.progressLabel')}
            aria-valuemin={0}
            aria-valuemax={total}
            aria-valuenow={done}
            className="h-2 w-full overflow-hidden rounded-full bg-[var(--wk-subtle)]"
          >
            <div className="h-full bg-[var(--wk-primary)] transition-[width]" style={{ width: `${pct}%` }} />
          </div>
          <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]" aria-live="polite">
            {t('bulkRun.progress', { done, total })}
          </p>
        </div>
      </Dialog>
    );
  }

  if (phase.kind === 'result') {
    const s = phase.summary;
    const notOk = s.items.filter((i) => i.status !== 'ok');
    return (
      <Dialog
        open
        onClose={() => {
          if (s.ok > 0) pending.clear();
          onClose();
        }}
        title={t('bulkRun.resultTitle', { action: label })}
        maxWidthClass="max-w-2xl"
        footer={
          <>
            <Button variant="outline" onClick={() => { if (s.ok > 0) pending.clear(); onClose(); }}>
              {t('bulkRun.close')}
            </Button>
            {notOk.length > 0 && !byFilter && (
              <Button onClick={() => retryFailed(s.items)}>{t('bulkRun.retryFailed', { count: notOk.length })}</Button>
            )}
          </>
        }
      >
        <div className="space-y-3" data-testid="wk-bulk-result">
          {s.error ? (
            <Alert variant="danger">
              {s.error.code === 'batch_too_large'
                ? t('bulkRun.tooLarge', { count: s.error.count ?? count, max: s.error.max ?? BULK_CHUNK_SIZE })
                : t('bulkRun.failedWhole', { message: s.error.message ?? s.error.code })}
            </Alert>
          ) : (
            <p className="text-[length:var(--wk-text-sm)] font-semibold" aria-live="polite">
              {t('bulkRun.summary', { ok: s.ok, failed: s.failed, skipped: s.skipped })}
            </p>
          )}
          {s.items.some((i) => i.code === 'rolled_back') && (
            <Alert variant="warning">{t('bulkRun.rolledBackNote')}</Alert>
          )}
          {notOk.length > 0 && (
            <div className="max-h-80 overflow-y-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)]">
              <table className="w-full text-left text-[length:var(--wk-text-sm)]">
                <thead className="bg-[var(--wk-subtle)] text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                  <tr>
                    <th scope="col" className="px-3 py-2">{t('bulkRun.colItem')}</th>
                    <th scope="col" className="px-3 py-2">{t('bulkRun.colStatus')}</th>
                    <th scope="col" className="px-3 py-2">{t('bulkRun.colReason')}</th>
                  </tr>
                </thead>
                <tbody>
                  {notOk.map((i) => (
                    <tr key={i.id} className="border-t border-[var(--wk-border)]" data-result-status={i.status}>
                      <td className="px-3 py-2">{labels.get(i.id) ?? i.id}</td>
                      <td className="px-3 py-2">
                        <Badge variant={i.status === 'error' ? 'danger' : 'default'}>
                          {i.status === 'error' ? t('bulkRun.statusError') : t('bulkRun.statusSkipped')}
                        </Badge>
                      </td>
                      <td className="px-3 py-2 text-[var(--wk-muted-fg)]">{codeText(i)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </Dialog>
    );
  }

  if (!confirm) return null;
  const danger = confirm.danger ?? true;
  const ParamsForm = action.paramsForm;
  return (
    <Dialog
      open
      onClose={onClose}
      title={
        confirm.title ??
        (byFilter
          ? t('bulkRun.confirmTitleFilter', { action: label, count })
          : t('bulkRun.confirmTitle', { action: label, count }))
      }
      description={confirm.description}
      maxWidthClass="max-w-lg"
      footer={
        <>
          <Button variant="outline" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button variant={danger ? 'danger' : 'primary'} disabled={!canRun} onClick={() => void execute(rows)}>
            {t('bulkRun.run')}
          </Button>
        </>
      }
    >
      <div className="space-y-3" data-testid="wk-bulk-confirm">
        <Alert variant={danger ? 'danger' : 'warning'}>
          {byFilter ? t('bulkRun.affectedFilter', { count }) : t('bulkRun.affected', { count })}
        </Alert>
        {!byFilter && applicable.length === 0 && <Alert variant="warning">{t('bulkRun.noneApplicable')}</Alert>}
        {skippedUpfront > 0 && applicable.length > 0 && (
          <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
            {t('bulkRun.notApplicable', { count: skippedUpfront })}
          </p>
        )}
        {chunks > 1 && !byFilter && (
          <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
            {t('bulkRun.chunks', { chunks, size: BULK_CHUNK_SIZE })}
          </p>
        )}
        {ParamsForm && <ParamsForm value={params} onChange={setParams} />}
        {paramsError && <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-danger)]">{paramsError}</p>}
        {confirm.requireText && (
          <div className="space-y-1.5">
            <Label htmlFor="wk-bulk-confirm-text">{t('bulkRun.typeToConfirm', { value: confirm.requireText })}</Label>
            <Input
              id="wk-bulk-confirm-text"
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              autoComplete="off"
            />
          </div>
        )}
      </div>
    </Dialog>
  );
}

/** Hộp thoại chạy action hàng loạt (chunk lười): xác nhận → tiến độ → kết quả từng dòng + thử lại dòng lỗi. */
export default function BulkRunDialog(props: BulkRunDialogProps) {
  return (
    <RequireBundle name="bulk">
      <Inner {...props} />
    </RequireBundle>
  );
}
