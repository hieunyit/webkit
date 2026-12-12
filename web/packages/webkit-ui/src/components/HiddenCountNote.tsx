import React from 'react';
import { EyeOff } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '../lib/cn';

export interface HiddenCountNoteProps {
  /** `hidden_count` của phản hồi danh sách: số dòng khớp bộ lọc nhưng nằm ngoài phạm vi quyền (RBAC-06, SEC-09). */
  count?: number | null;
  className?: string;
}

/**
 * Ghi chú nhỏ dưới bảng: "N mục bị ẩn do giới hạn phạm vi quyền". Chỉ hiện khi count > 0; server chỉ trả con số,
 * không bao giờ trả id hay tên của dòng bị ẩn.
 */
export function HiddenCountNote({ count, className }: HiddenCountNoteProps) {
  const { t } = useTranslation('core');
  if (!count || count <= 0) return null;
  return (
    <p
      data-testid="hidden-count-note"
      role="note"
      className={cn(
        'flex items-center gap-1.5 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]',
        className,
      )}
    >
      <EyeOff className="h-3.5 w-3.5" aria-hidden="true" />
      {t('app.hiddenByScope', { count })}
    </p>
  );
}
