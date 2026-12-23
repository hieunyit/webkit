import React, { useContext, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  BULK_CHUNK_SIZE,
  BULK_RESOLVE_MAX,
  PluginScopeContext,
  canonicalErrorCode,
  pluginApi,
  errorText,
  runBulk,
  translateErrorCode,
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
  | { kind: 'loading' }
  | { kind: 'running'; progress: BulkProgress }
  | { kind: 'result'; summary: BulkRunSummary };

/** Mã lỗi "dữ liệu đã đổi" (spec 5.1): thử lại sẽ tải lại dòng trước. */
const STALE_CODES = new Set(['precondition_failed', 'etag_mismatch', 'if_match_required']);

function confirmOptions(c: boolean | BulkConfirmOptions | undefined): BulkConfirmOptions | null {
  if (c === false) return null;
  return c === true || c === undefined ? {} : c;
}

function Inner({ pending, getRowLabel, onClose, onDone }: BulkRunDialogProps) {
  const { t } = useTranslation('core');
  const { api: coreApi } = useAuth();
  const { toast } = useToast();
  const { action, label, selection } = pending;
  // An action contributed by a plugin (slot list.bulkActions) runs here, in the core page: give it the narrowed
  // plugin api, like the rest of the plugin UI gets from PluginScope. Page and app-module actions keep the full client.
  const pluginScope = useContext(PluginScopeContext);
  const moduleId = (action as { moduleId?: string }).moduleId;
  const api = moduleId && pluginScope?.isPlugin(moduleId) ? pluginApi(coreApi) : coreApi;
  const confirm = confirmOptions(action.confirm);
  const [rows, setRows] = useState<Row[]>(pending.rows);
  const [params, setParams] = useState<unknown>(action.initialParams);
  const [typed, setTyped] = useState('');
  const [phase, setPhase] = useState<Phase>({ kind: 'confirm' });
  const abort = useRef<AbortController | null>(null);
  const started = useRef(false);

  // "Tất cả N kết quả": tải các dòng (kèm version) qua danh sách trước khi chạy (server không nhận filter, spec 5.1).
  const byFilter = selection.kind === 'filter' && Boolean(action.supportsFilter) && pending.loadAll !== undefined;
  const applicable = useMemo(() => (action.appliesTo ? rows.filter(action.appliesTo) : rows), [rows, action]);
  const count = byFilter && selection.kind === 'filter' ? selection.count : applicable.length;
  const skippedUpfront = byFilter ? 0 : rows.length - applicable.length;
  const chunks = Math.ceil(applicable.length / BULK_CHUNK_SIZE);
  const paramsError = action.validateParams?.(params);
  const canRun =
    (byFilter || applicable.length > 0) && !paramsError && (!confirm?.requireText || typed === confirm.requireText);
  const labels = useMemo(() => new Map(rows.map((r) => [r.id, getRowLabel?.(r) ?? r.id])), [rows, getRowLabel]);

  // Tải dòng: "tất cả N" (loadAll) hoặc tải lại trước khi thử lại (reload, để có version mới).
  const load = async (fn: () => Promise<Row[]>): Promise<Row[] | null> => {
    setPhase({ kind: 'loading' });
    try {
      return await fn();
    } catch (err) {
      const message = errorText(err, t);
      setPhase({ kind: 'result', summary: { items: [], ok: 0, failed: 0, skipped: 0, error: { code: 'load_failed', message } } });
      return null;
    }
  };

  const execute = async (initial: Row[], opts: { resolve?: boolean } = {}) => {
    let target = initial;
    if (opts.resolve && pending.loadAll) {
      const loadAll = pending.loadAll;
      let total = 0;
      const loaded = await load(async () => {
        const res = await loadAll(BULK_RESOLVE_MAX);
        total = res.total;
        return res.rows;
      });
      if (!loaded) return;
      if (total > loaded.length) {
        setPhase({
          kind: 'result',
          summary: { items: [], ok: 0, failed: 0, skipped: 0, error: { code: 'batch_too_large', count: total, max: BULK_RESOLVE_MAX } },
        });
        return;
      }
      target = loaded;
      setRows(loaded);
    }
    const ctrl = new AbortController();
    abort.current = ctrl;
    setPhase({ kind: 'running', progress: { done: 0, total: target.length } });
    const summary = await runBulk({
      api,
      action,
      rows: target,
      getId: (r) => r.id,
      params,
      signal: ctrl.signal,
      onProgress: (progress) => setPhase({ kind: 'running', progress }),
    });
    abort.current = null;
    if (summary.ok > 0) onDone?.();
    if (!summary.error && summary.failed === 0 && summary.skipped === 0) {
      toast({
        title: t('bulkRun.allOk', { action: label, count: summary.ok }),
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
      void execute(pending.rows, { resolve: byFilter });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- run once on open; later renders must not start the bulk action again
  }, []);

  // Thử lại: tải lại các dòng chưa thành công trước (version mới; dòng "đã bị thay đổi" cần dữ liệu hiện hành).
  const retryFailed = async (items: BulkItemResult[]) => {
    const ids = new Set(items.filter((i) => i.status !== 'ok').map((i) => i.id));
    let next = rows.filter((r) => ids.has(r.id));
    const reload = pending.reloadRows;
    if (reload) {
      const fresh = await load(() => reload(next));
      if (!fresh) return;
      next = fresh;
    }
    setRows(next);
    void execute(next);
  };

  // O2: lý do theo `code` (bulkRun.codes → errors.<code> → thông điệp chung); `message` tiếng Anh chỉ để tooltip.
  const codeText = (i: BulkItemResult) => {
    if (!i.code) return i.message ?? '';
    const code = canonicalErrorCode(i.code);
    return t(`bulkRun.codes.${code}`, { defaultValue: translateErrorCode(code, {}, t) ?? t('errors.generic') });
  };

  if (phase.kind === 'loading') {
    return (
      <Dialog open onClose={() => undefined} title={t('bulkRun.runningTitle', { action: label })} maxWidthClass="max-w-lg">
        <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]" aria-live="polite" data-testid="wk-bulk-loading">
          {t('bulkRun.loading')}
        </p>
      </Dialog>
    );
  }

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
          total > BULK_CHUNK_SIZE ? (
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
            {notOk.length > 0 && (
              <Button onClick={() => void retryFailed(s.items)}>{t('bulkRun.retryFailed', { count: notOk.length })}</Button>
            )}
          </>
        }
      >
        <div className="space-y-3" data-testid="wk-bulk-result">
          {s.error ? (
            <Alert variant="danger">
              {s.error.code === 'batch_too_large'
                ? t('bulkRun.tooLarge', { count: s.error.count ?? count, max: s.error.max ?? BULK_RESOLVE_MAX })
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
          {s.items.some((i) => STALE_CODES.has(i.code ?? '')) && (
            <Alert variant="warning">{t('bulkRun.staleNote')}</Alert>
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
                      <td className="px-3 py-2 text-[var(--wk-muted-fg)]" title={i.message}>{codeText(i)}</td>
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
      // <form>: Enter trong ô xác nhận/tham số chạy luôn (khi đủ điều kiện).
      onSubmit={(e) => {
        e.preventDefault();
        if (canRun) void execute(rows, { resolve: byFilter });
      }}
      footer={
        <>
          <Button variant="outline" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" variant={danger ? 'danger' : 'primary'} disabled={!canRun}>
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
