import React from 'react';
import { useTranslation } from 'react-i18next';
import { ConfirmDialog } from '@hieunyit/webkit-ui';

/** Hỏi xác nhận khi rời trang lúc form còn thay đổi chưa lưu (nạp lười từ NavigationGuard). */
export default function UnsavedChangesDialog({ onStay, onLeave }: { onStay: () => void; onLeave: () => void }) {
  const { t } = useTranslation('core');
  return (
    <ConfirmDialog
      open
      onClose={onStay}
      onConfirm={onLeave}
      title={t('errors.unsavedTitle')}
      description={t('errors.unsavedDesc')}
      confirmLabel={t('errors.unsavedLeave')}
      danger
    />
  );
}
