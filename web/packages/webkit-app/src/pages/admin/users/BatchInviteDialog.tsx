import React, { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { describeFieldError, errorText, isApiError, UserInviteRequestSchema, useAuth } from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  Dialog,
  FormErrorSummary,
  FormField,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Textarea,
  useIdempotencyKey,
} from '@hieunyit/webkit-ui';

const BATCH_INVITE_MAX = 200;
const inviteEmailSchema = UserInviteRequestSchema.shape.email.max(254);

interface InviteRow {
  line: number;
  email: string;
  name: string;
  error?: 'invalidEmail' | 'duplicate' | 'overLimit';
}

/** Mỗi dòng: `email` hoặc `email, tên` (phân tách bằng dấu phẩy, chấm phẩy hoặc tab). Thiếu tên thì lấy phần trước @. */
export function parseInviteList(text: string): InviteRow[] {
  const seen = new Set<string>();
  const rows: InviteRow[] = [];
  text.split(/\r?\n/).forEach((raw, idx) => {
    const line = raw.trim();
    if (!line) return;
    const [emailPart, ...rest] = line.split(/[,;\t]/);
    const email = (emailPart ?? '').trim();
    const name = rest.join(' ').trim() || email.split('@')[0] || email;
    const row: InviteRow = { line: idx + 1, email, name: name.slice(0, 120) };
    if (!inviteEmailSchema.safeParse(email).success) row.error = 'invalidEmail';
    else if (seen.has(email.toLowerCase())) row.error = 'duplicate';
    else if (rows.length >= BATCH_INVITE_MAX) row.error = 'overLimit';
    seen.add(email.toLowerCase());
    rows.push(row);
  });
  return rows;
}

type Result = { line: number; email: string; ok: boolean; message?: string };

/** Mời hàng loạt (POST /users:batchInvite, tất cả hoặc không gì): nhập, xem trước, gửi, xem kết quả từng dòng. */
export function BatchInviteDialog({ open, onClose, onDone }: { open: boolean; onClose: () => void; onDone: () => void }) {
  const { t, i18n } = useTranslation('core');
  const { api } = useAuth();
  const [text, setText] = useState('');
  const [stage, setStage] = useState<'input' | 'preview' | 'result'>('input');
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);
  const [results, setResults] = useState<Result[]>([]);
  const idem = useIdempotencyKey(open);
  const rows = useMemo(() => parseInviteList(text), [text]);
  const invalid = rows.filter((r) => r.error).length;

  const reset = () => {
    setText('');
    setStage('input');
    setErrors([]);
    setResults([]);
  };
  const close = () => {
    const changed = stage === 'result' && results.some((r) => r.ok);
    reset();
    onClose();
    if (changed) onDone();
  };

  const submit = async () => {
    setBusy(true);
    setErrors([]);
    try {
      await api.POST('/users:batchInvite', {
        body: { items: rows.map((r) => ({ email: r.email, name: r.name })) },
        idempotencyKey: idem.key,
      });
      setResults(rows.map((r) => ({ line: r.line, email: r.email, ok: true })));
      setStage('result');
    } catch (err) {
      if (isApiError(err) && err.status === 422) {
        // Lỗi theo dòng: pointer dạng /items/3/email. Tất cả hoặc không gì nên mọi dòng khác không được mời.
        const byIndex = new Map<number, string>();
        for (const e of err.problem.errors ?? []) {
          const m = /items[/[](\d+)/.exec(e.pointer ?? '');
          if (m) byIndex.set(Number(m[1]), describeFieldError(e, t));
        }
        if (byIndex.size > 0) {
          setResults(rows.map((r, i) => ({ line: r.line, email: r.email, ok: false, message: byIndex.get(i) ?? t('admin.users.batchNotApplied') })));
          setStage('result');
          return;
        }
      }
      setErrors([errorText(err, t)]);
    } finally {
      setBusy(false);
    }
  };

  const footer =
    stage === 'input' ? (
      <>
        <Button variant="outline" onClick={close}>
          {t('app.cancel')}
        </Button>
        <Button disabled={rows.length === 0} onClick={() => setStage('preview')}>
          {t('admin.users.batchPreview')}
        </Button>
      </>
    ) : stage === 'preview' ? (
      <>
        <Button variant="outline" onClick={() => setStage('input')}>
          {t('admin.users.back')}
        </Button>
        <Button disabled={busy || invalid > 0 || rows.length === 0} onClick={() => void submit()}>
          {t('admin.users.batchSend', { count: rows.length })}
        </Button>
      </>
    ) : (
      <Button onClick={close}>{t('app.close')}</Button>
    );

  return (
    <Dialog open={open} onClose={close} title={t('admin.users.batchInviteTitle')} description={t('admin.users.batchInviteDesc', { max: BATCH_INVITE_MAX })} maxWidthClass="max-w-2xl" footer={footer}>
      <FormErrorSummary errors={errors} />
      {stage === 'input' && (
        <FormField label={t('admin.users.batchListLabel')} description={t('admin.users.batchListHelp')}>
          <Textarea
            rows={8}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={
              i18n.language?.startsWith('en')
                ? 'alice@example.com, Alice Nguyen\nbob@example.com'
                : 'an@example.com, Nguyễn An\nbinh@example.com'
            }
          />
        </FormField>
      )}
      {stage === 'preview' && (
        <>
          {invalid > 0 && <Alert variant="warning">{t('admin.users.batchInvalid', { count: invalid })}</Alert>}
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>#</TableHead>
                <TableHead>{t('auth.email')}</TableHead>
                <TableHead>{t('admin.colName')}</TableHead>
                <TableHead>{t('admin.colStatus')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((r) => (
                <TableRow key={r.line}>
                  <TableCell>{r.line}</TableCell>
                  <TableCell>{r.email}</TableCell>
                  <TableCell>{r.name}</TableCell>
                  <TableCell>
                    {r.error ? <Badge variant="danger">{t(`admin.users.batchErr.${r.error}`)}</Badge> : <Badge variant="success">{t('admin.users.batchReady')}</Badge>}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </>
      )}
      {stage === 'result' && (
        <>
          <Alert variant={results.every((r) => r.ok) ? 'success' : 'danger'}>
            {results.every((r) => r.ok) ? t('admin.users.batchAllOk', { count: results.length }) : t('admin.users.batchNoneApplied')}
          </Alert>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>#</TableHead>
                <TableHead>{t('auth.email')}</TableHead>
                <TableHead>{t('admin.users.batchResult')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {results.map((r) => (
                <TableRow key={r.line}>
                  <TableCell>{r.line}</TableCell>
                  <TableCell>{r.email}</TableCell>
                  <TableCell>{r.ok ? <Badge variant="success">{t('admin.users.batchInvited')}</Badge> : <Badge variant="danger">{r.message}</Badge>}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </>
      )}
    </Dialog>
  );
}
