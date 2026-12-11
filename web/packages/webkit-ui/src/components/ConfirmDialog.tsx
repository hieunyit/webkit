import React, { useEffect, useState } from 'react';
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
  danger?: boolean;
  loading?: boolean;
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
  danger = true,
  loading = false,
}: ConfirmDialogProps) {
  const { t } = useTranslation('core');
  const [typed, setTyped] = useState('');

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
      maxWidthClass="max-w-lg"
      footer={
        <>
          <Button variant="outline" onClick={onClose} disabled={loading}>
            {t('app.cancel')}
          </Button>
          <Button
            variant={danger ? 'danger' : 'primary'}
            disabled={!canSubmit}
            onClick={() => void onConfirm()}
          >
            {confirmLabel ?? t('app.confirm')}
          </Button>
        </>
      }
    >
      <div className="space-y-3">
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
            <Label htmlFor="wk-confirm-text">
              {t('app.typeToConfirm', { value: requireConfirmText })}
            </Label>
            <Input
              id="wk-confirm-text"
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
