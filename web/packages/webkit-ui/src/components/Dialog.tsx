import React from 'react';
import * as DialogPrimitive from '@radix-ui/react-dialog';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '../lib/cn';

export interface DialogProps {
  open: boolean;
  onClose: () => void;
  title: string;
  description?: string;
  children: React.ReactNode;
  footer?: React.ReactNode;
  /** Chuẩn kích thước cho dialog. `maxWidthClass` có thể dùng để giữ các kích thước tuỳ biến hiện có. */
  size?: DialogSize;
  maxWidthClass?: string;
  /**
   * Có thì thân + footer nằm trong một `<form>` (Enter trong ô nhập = gửi, nút `type="submit"` ở footer).
   * Dùng cho mọi hộp thoại có ô nhập; form đầy đủ (react-hook-form, cảnh báo bỏ thay đổi) dùng `FormDialog`.
   */
  onSubmit?: (e: React.FormEvent<HTMLFormElement>) => void;
}

export type DialogSize = 'sm' | 'md' | 'lg' | 'xl' | 'full';

const dialogSizeClasses: Record<DialogSize, string> = {
  sm: 'max-w-[420px]',
  md: 'max-w-[600px]',
  lg: 'max-w-3xl',
  xl: 'max-w-5xl',
  full: 'min-h-[calc(100dvh-2rem)] max-w-none',
};

/** Hộp thoại dựa trên Radix Dialog (bẫy tiêu điểm, Esc, aria-modal, trả tiêu điểm). */
export function Dialog({
  open,
  onClose,
  title,
  description,
  children,
  footer,
  size = 'md',
  maxWidthClass,
  onSubmit,
}: DialogProps) {
  const { t } = useTranslation('core');
  const returnFocus = React.useRef<HTMLElement | null>(null);
  const body = (
    <>
      <div className="max-h-[70vh] overflow-y-auto px-6 py-4">{children}</div>
      {footer && (
        <div className="flex flex-wrap items-center justify-end gap-3 border-t border-[var(--wk-border)] px-6 py-4">
          {footer}
        </div>
      )}
    </>
  );
  return (
    <DialogPrimitive.Root open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="wk-anim-fade fixed inset-0 z-50 bg-[var(--wk-overlay)]" />
        <div className="pointer-events-none fixed inset-0 z-50 flex items-start justify-center overflow-y-auto p-4 pt-16 sm:pt-24">
          <DialogPrimitive.Content
            onOpenAutoFocus={(e) => {
              returnFocus.current = document.activeElement as HTMLElement | null;
              // Ưu tiên trường nhập đầu tiên, nếu không thì để Radix chọn phần tử đầu.
              const el = (e.currentTarget as HTMLElement).querySelector<HTMLElement>(
                'input:not([disabled]):not([type="hidden"]),select:not([disabled]),textarea:not([disabled])',
              );
              if (el) {
                e.preventDefault();
                el.focus();
              }
            }}
            onCloseAutoFocus={(e) => {
              // Không có Trigger của Radix: tự trả tiêu điểm về phần tử đã mở hộp thoại.
              e.preventDefault();
              returnFocus.current?.focus?.();
            }}
            {...(description ? {} : { 'aria-describedby': undefined })}
            className={cn(
              'wk-anim-dialog pointer-events-auto flex w-full flex-col rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] [box-shadow:var(--wk-shadow-3)] focus:outline-none',
              maxWidthClass ?? dialogSizeClasses[size],
            )}
          >
            <div className="flex items-start justify-between gap-3 px-6 pt-5 pb-1">
              <div className="min-w-0 flex-1">
                <DialogPrimitive.Title className="text-[length:var(--wk-text-lg)] font-semibold leading-7 text-[var(--wk-fg)]">
                  {title}
                </DialogPrimitive.Title>
                {description ? (
                  <DialogPrimitive.Description className="mt-1 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
                    {description}
                  </DialogPrimitive.Description>
                ) : null}
              </div>
              <DialogPrimitive.Close
                aria-label={t('app.close')}
                className="inline-flex h-9 w-9 items-center justify-center rounded-[var(--wk-r-2)] text-[var(--wk-fg)] hover:bg-[var(--wk-subtle)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
              >
                <X className="h-4 w-4" aria-hidden="true" />
              </DialogPrimitive.Close>
            </div>
            {onSubmit ? (
              <form
                noValidate
                onSubmit={(e) => {
                  // Portal vẫn nổi bọt sự kiện React lên cây cha: hộp thoại mở từ trong một form khác không được gửi form đó.
                  e.stopPropagation();
                  onSubmit(e);
                }}
                className="flex min-h-0 flex-col"
              >
                {body}
              </form>
            ) : (
              body
            )}
          </DialogPrimitive.Content>
        </div>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
