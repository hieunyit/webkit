import React, { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ConfirmDialog } from './ConfirmDialog';

/**
 * Cảnh báo bỏ thay đổi khi đóng hộp thoại đang nhập dở (X, Huỷ, Esc, click nền).
 * `requestClose` thay cho `onClose`: còn thay đổi thì hỏi "Bỏ thay đổi?", không thì đóng ngay.
 * `element` là hộp xác nhận, đặt cạnh hộp thoại.
 *
 * ```tsx
 * const discard = useDiscardChangesGuard(form.formState.isDirty, onClose);
 * <Dialog onClose={discard.requestClose} ...>...</Dialog>
 * {discard.element}
 * ```
 */
export function useDiscardChangesGuard(dirty: boolean, onClose: () => void) {
  const { t } = useTranslation('core');
  const [asking, setAsking] = useState(false);
  const requestClose = useCallback(() => {
    if (dirty) setAsking(true);
    else onClose();
  }, [dirty, onClose]);
  const element = (
    <ConfirmDialog
      open={asking}
      onClose={() => setAsking(false)}
      onConfirm={() => {
        setAsking(false);
        onClose();
      }}
      title={t('errors.discardTitle')}
      description={t('errors.discardDesc')}
      confirmLabel={t('errors.discardConfirm')}
      cancelLabel={t('errors.keepEditing')}
    />
  );
  return { requestClose, element, asking };
}
