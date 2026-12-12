import React from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@hieunyit/webkit-ui';
import type { pagerProps } from './urlState';

/** Nút Trang trước/sau cho danh sách không dùng DataTable (phân trang keyset phía server). */
export function PagerBar({ pager }: { pager: ReturnType<typeof pagerProps> }) {
  const { t } = useTranslation('core');
  if (!pager.hasPrevPage && !pager.hasNextPage) return null;
  return (
    <div className="flex items-center justify-end gap-2 p-3">
      <Button size="sm" variant="outline" disabled={!pager.hasPrevPage} onClick={pager.onPrevPage}>
        {t('app.previousPage')}
      </Button>
      <Button size="sm" variant="outline" disabled={!pager.hasNextPage} onClick={pager.onNextPage}>
        {t('app.nextPage')}
      </Button>
    </div>
  );
}
