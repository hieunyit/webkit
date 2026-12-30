import React, { useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Dialog } from './Dialog';
import { Alert, Button, Input, Label } from './primitives';

export interface ConfirmDialogProps {
  open: boolean;
  onClose: () => void;
  onConfirm: () => void | Promise<void>;
  title: string;
  description?: string;
  affectedCount?: number;
  affectedSummary?: string;
  requireConfirmText?: string;
  confirmLabel?: string;
  cancelLabel?: string;
  danger?: boolean;
  loading?: boolean;
  /** Lỗi của lần xác nhận trước (hiện trong hộp, không đóng hộp). */
  error?: string | null;
}

export function ConfirmDialog({
  open,
  onClose,
  onConfirm,
  title,
  description,
  affectedCount,
  affectedSummary,
  requireConfirmText,
  confirmLabel,
  cancelLabel,
  danger = true,
  loading = false,
  error,
}: ConfirmDialogProps) {
  const { t } = useTranslation('core');
  const [typed, setTyped] = useState('');
  const confirmId = useId();

  useEffect(() => {
    if (!open) setTyped('');
  }, [open]);

  const canSubmit = !loading && (!requireConfirmText || typed === requireConfirmText);

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title}
      description={description}
      size="sm"
      // <form>: Enter trong ô "gõ để xác nhận" gửi luôn (khi đã khớp).
      onSubmit={(e) => {
        e.preventDefault();
        if (canSubmit) void onConfirm();
      }}
      footer={
        <>
          <Button variant="outline" onClick={onClose} disabled={loading}>
            {cancelLabel ?? t('app.cancel')}
          </Button>
          <Button type="submit" variant={danger ? 'danger' : 'primary'} disabled={!canSubmit} aria-busy={loading || undefined} className={danger ? 'bg-[var(--wk-danger)] text-[var(--wk-danger-fg)] hover:brightness-95' : undefined} data-testid="wk-confirm-submit">
            {confirmLabel ?? t('app.confirm')}
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {error && (
          <Alert variant="danger" role="alert">
            {error}
          </Alert>
        )}
        {affectedCount !== undefined && (
          <Alert variant={danger ? 'danger' : 'warning'}>
            {t('app.affectedCount', { count: affectedCount })}
            {affectedSummary ? `: ${affectedSummary}` : ''}
          </Alert>
        )}
        {affectedCount === undefined && affectedSummary && (
          <Alert variant={danger ? 'danger' : 'warning'}>{affectedSummary}</Alert>
        )}
        {requireConfirmText && (
          <div className="space-y-1.5">
            <Label htmlFor={confirmId}>
              {t('app.typeToConfirm', { value: requireConfirmText })}
            </Label>
            <Input
              id={confirmId}
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              placeholder={requireConfirmText}
              autoComplete="off"
            />
          </div>
        )}
      </div>
    </Dialog>
  );
}
