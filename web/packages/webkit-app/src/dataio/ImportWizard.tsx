import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { describeFieldError, errorText, isApiError, useAuth, type ImportRow, type ImportSession } from '@hieunyit/webkit-core';
import { Alert, Badge, Input, Select, Wizard } from '@hieunyit/webkit-ui';
import { autoMap, parseCsv, readText, remapCsv } from './csv';
import {
  commitImport,
  fetchTemplateFields,
  listImportRows,
  uploadImport,
  waitImport,
  waitImportCommit,
} from './api';

export interface ImportWizardProps {
  /** Loại nhập đã đăng ký phía máy chủ (vd. "inventory.resources"). */
  kind: string;
  scope?: string | null;
  params?: Record<string, unknown>;
  /** Tiêu đề h1 của wizard; bỏ trống khi đặt wizard trong Dialog đã có tiêu đề (tránh 2 tiêu đề). */
  title?: string;
  onClose: () => void;
  /** Gọi sau khi commit thành công (để làm mới danh sách). */
  onDone?: (result: ImportSession) => void;
}

type Phase = 'idle' | 'uploading' | 'validating' | 'ready' | 'committing' | 'succeeded' | 'failed';

const PREVIEW_ROWS = 5;

/**
 * Wizard nhập CSV thật (UI-03/CSV-01): chọn file -> ghép cột -> xem trước và kiểm tra trên máy chủ
 * (POST /imports, chưa ghi) -> chạy (POST /imports/{id}:commit) -> xem kết quả.
 */
export function ImportWizard({ kind, scope, params, title, onClose, onDone }: ImportWizardProps) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const [fields, setFields] = useState<string[]>([]);
  const [fieldsError, setFieldsError] = useState<string | null>(null);
  const [file, setFile] = useState<{ name: string; rows: string[][] } | null>(null);
  const [fileError, setFileError] = useState<string | null>(null);
  const [mode, setMode] = useState<'create_only' | 'upsert'>('create_only');
  const [mapping, setMapping] = useState<Record<string, number>>({});
  const [phase, setPhase] = useState<Phase>('idle');
  const [session, setSession] = useState<ImportSession | null>(null);
  const [errorRows, setErrorRows] = useState<ImportRow[]>([]);
  const [skipErrors, setSkipErrors] = useState(false);
  const [runError, setRunError] = useState<string | null>(null);
  const validatedKey = useRef<string>('');
  const aborter = useRef<AbortController | null>(null);

  useEffect(() => () => aborter.current?.abort(), []);

  useEffect(() => {
    let alive = true;
    fetchTemplateFields(api, kind)
      .then((f) => alive && setFields(f))
      .catch(() => alive && setFieldsError(t('dataio.templateFailed')));
    return () => {
      alive = false;
    };
  }, [api, kind, t]);

  const onFile = useCallback(
    async (f: File | undefined) => {
      setFileError(null);
      setFile(null);
      validatedKey.current = '';
      setPhase('idle');
      if (!f) return;
      if (!/\.csv$/i.test(f.name) && f.type !== 'text/csv') {
        setFileError(t('dataio.notCsv'));
        return;
      }
      const rows = parseCsv(await readText(f));
      if (rows.length < 2) {
        setFileError(t('dataio.emptyFile'));
        return;
      }
      setFile({ name: f.name, rows });
      setMapping(autoMap(rows[0]!, fields));
    },
    [fields, t],
  );

  const mappedCount = fields.filter((f) => (mapping[f] ?? -1) >= 0).length;
  const mapKey = JSON.stringify([file?.name, mapping, mode, scope]);

  const validate = useCallback(async () => {
    if (!file || validatedKey.current === mapKey) return;
    validatedKey.current = mapKey;
    setRunError(null);
    setErrorRows([]);
    setSession(null);
    setPhase('uploading');
    aborter.current?.abort();
    const ac = new AbortController();
    aborter.current = ac;
    try {
      const created = await uploadImport(api, {
        csv: remapCsv(file.rows, mapping, fields),
        filename: file.name,
        kind,
        mode,
        scope,
        params,
      });
      setPhase('validating');
      const settled = await waitImport(api, created.id, { signal: ac.signal, onUpdate: setSession });
      setSession(settled);
      if (settled.status === 'ready') {
        setPhase('ready');
        if ((settled.summary?.errors ?? 0) > 0) setErrorRows(await listImportRows(api, settled.id, 'error'));
      } else {
        setPhase('failed');
      }
    } catch (err) {
      if (ac.signal.aborted) return;
      validatedKey.current = '';
      setPhase('failed');
      setRunError(isApiError(err) ? errorText(err, t) : t('dataio.genericError'));
    }
  }, [api, file, fields, kind, mapKey, mapping, mode, params, scope, t]);

  const commit = useCallback(async () => {
    if (!session) return;
    setRunError(null);
    setPhase('committing');
    aborter.current?.abort();
    const ac = new AbortController();
    aborter.current = ac;
    try {
      await commitImport(api, session.id, skipErrors);
      const done = await waitImportCommit(api, session.id, { signal: ac.signal, onUpdate: setSession });
      if (ac.signal.aborted) return;
      setSession(done);
      if (done.status === 'succeeded') {
        setPhase('succeeded');
        onDone?.(done);
      } else {
        setPhase('failed');
      }
    } catch (err) {
      if (ac.signal.aborted) return;
      setPhase('failed');
      setRunError(isApiError(err) ? errorText(err, t) : t('dataio.genericError'));
    }
  }, [api, onDone, session, skipErrors, t]);

  const preview = useMemo(() => {
    if (!file) return [];
    const cols = fields.filter((f) => (mapping[f] ?? -1) >= 0);
    return file.rows.slice(1, 1 + PREVIEW_ROWS).map((r) => cols.map((f) => r[mapping[f]!] ?? ''));
  }, [file, fields, mapping]);
  const mappedCols = fields.filter((f) => (mapping[f] ?? -1) >= 0);
  const errCount = session?.summary?.errors ?? 0;
  const finished = phase === 'succeeded';

  return (
    <Wizard
      title={title}
      onCancel={onClose}
      onFinish={finished ? onClose : commit}
      isFinishing={phase === 'committing'}
      steps={[
        {
          id: 'upload',
          title: t('dataio.stepUpload'),
          canProceed: Boolean(file) && !fileError,
          content: (
            <div className="space-y-3">
              {fieldsError && <Alert variant="danger">{fieldsError}</Alert>}
              <label className="block space-y-1 text-[length:var(--wk-text-sm)]">
                <span>{t('dataio.chooseFile')}</span>
                <Input type="file" accept=".csv,text/csv" onChange={(e) => void onFile(e.target.files?.[0])} />
              </label>
              <label className="block space-y-1 text-[length:var(--wk-text-sm)]">
                <span>{t('dataio.mode')}</span>
                <Select value={mode} onChange={(e) => setMode(e.target.value as 'create_only' | 'upsert')}>
                  <option value="create_only">{t('dataio.modeCreate')}</option>
                  <option value="upsert">{t('dataio.modeUpsert')}</option>
                </Select>
              </label>
              {fileError && <Alert variant="danger">{fileError}</Alert>}
              {file && (
                <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                  {t('dataio.fileInfo', { name: file.name, rows: file.rows.length - 1, cols: file.rows[0]!.length })}
                </p>
              )}
            </div>
          ),
        },
        {
          id: 'map',
          title: t('dataio.stepMap'),
          canProceed: mappedCount > 0,
          content: (
            <div className="space-y-3">
              <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('dataio.mapHint')}</p>
              {file &&
                fields.map((f) => (
                  <label key={f} className="flex items-center justify-between gap-3 text-[length:var(--wk-text-sm)]">
                    <span className="font-mono">{f}</span>
                    <Select
                      aria-label={t('dataio.mapField', { field: f })}
                      className="w-56"
                      value={String(mapping[f] ?? -1)}
                      onChange={(e) => setMapping((m) => ({ ...m, [f]: Number(e.target.value) }))}
                    >
                      <option value="-1">{t('dataio.skipColumn')}</option>
                      {file.rows[0]!.map((h, i) => (
                        <option key={i} value={i}>
                          {h || t('dataio.columnN', { n: i + 1 })}
                        </option>
                      ))}
                    </Select>
                  </label>
                ))}
              {mappedCols.length > 0 && (
                <div className="overflow-x-auto" data-testid="import-preview">
                  <table className="w-full text-[length:var(--wk-text-xs)]">
                    <thead>
                      <tr>
                        {mappedCols.map((c) => (
                          <th key={c} className="px-2 py-1 text-left font-mono">
                            {c}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {preview.map((r, i) => (
                        <tr key={i}>
                          {r.map((v, j) => (
                            <td key={j} className="px-2 py-1">
                              {v}
                            </td>
                          ))}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          ),
        },
        {
          id: 'validate',
          title: t('dataio.stepValidate'),
          canProceed: phase === 'ready' && (errCount === 0 || skipErrors),
          footerExtra:
            errCount > 0 ? (
              <label className="flex items-center gap-2 text-[length:var(--wk-text-sm)]">
                <input type="checkbox" checked={skipErrors} onChange={(e) => setSkipErrors(e.target.checked)} />
                {t('dataio.skipErrors')}
              </label>
            ) : undefined,
          content: (
            <ValidateStep
              onMount={validate}
              phase={phase}
              session={session}
              errorRows={errorRows}
              runError={runError}
            />
          ),
        },
        {
          id: 'run',
          title: t('dataio.stepRun'),
          canProceed: phase === 'ready' || finished,
          content: (
            <div className="space-y-3" data-testid="import-run">
              {phase === 'ready' && (
                <Alert variant="info">
                  {t('dataio.readyToRun', {
                    create: session?.summary?.to_create ?? 0,
                    update: session?.summary?.to_update ?? 0,
                  })}
                </Alert>
              )}
              {phase === 'committing' && <Alert variant="info">{t('dataio.committing')}</Alert>}
              {finished && (
                <Alert variant="success" data-testid="import-result">
                  {t('dataio.done', {
                    create: session?.summary?.to_create ?? 0,
                    update: session?.summary?.to_update ?? 0,
                    errors: errCount,
                  })}
                </Alert>
              )}
              {phase === 'failed' && <Alert variant="danger">{runError ?? t('dataio.failed')}</Alert>}
            </div>
          ),
        },
      ]}
    />
  );
}

function ValidateStep({
  onMount,
  phase,
  session,
  errorRows,
  runError,
}: {
  onMount: () => Promise<void>;
  phase: Phase;
  session: ImportSession | null;
  errorRows: ImportRow[];
  runError: string | null;
}) {
  const { t } = useTranslation('core');
  useEffect(() => {
    void onMount();
  }, [onMount]);
  const s = session?.summary;
  return (
    <div className="space-y-3" data-testid="import-validate">
      {(phase === 'uploading' || phase === 'validating') && (
        <p role="status">{phase === 'uploading' ? t('dataio.uploading') : t('dataio.validating')}</p>
      )}
      {runError && phase === 'failed' && <Alert variant="danger">{runError}</Alert>}
      {s && phase !== 'uploading' && (
        <div className="flex flex-wrap gap-2">
          <Badge variant="success">{t('dataio.toCreate', { n: s.to_create })}</Badge>
          <Badge variant="primary">{t('dataio.toUpdate', { n: s.to_update })}</Badge>
          <Badge>{t('dataio.unchanged', { n: s.unchanged })}</Badge>
          <Badge variant={s.errors > 0 ? 'danger' : 'default'}>{t('dataio.errorsN', { n: s.errors })}</Badge>
        </div>
      )}
      {errorRows.length > 0 && (
        <ul className="space-y-1 text-[length:var(--wk-text-xs)]" data-testid="import-errors">
          {errorRows.map((r) => (
            <li key={r.line}>
              {t('dataio.lineN', { n: r.line })}: {r.errors.map((e) => `${e.pointer ? `${e.pointer.replace(/^\//, '')}: ` : ''}${describeFieldError(e, t)}`).join('; ')}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
