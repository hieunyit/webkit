import React, { useEffect, useState } from 'react';
import * as ToastPrimitive from '@radix-ui/react-toast';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '../lib/cn';
import type { ToastEntry, ToastTone } from './Toast';

const toneBar: Record<ToastTone, string> = {
  default: 'bg-[var(--wk-primary)]',
  success: 'bg-[var(--wk-success)]',
  danger: 'bg-[var(--wk-danger)]',
  warning: 'bg-[var(--wk-warning)]',
};

/** Phần Radix Toast; nạp lười khi có thông báo đầu tiên để không nằm trong bundle ban đầu. */
export default function ToastViewport({
  items,
  onRemove,
}: {
  items: ToastEntry[];
  onRemove: (id: number) => void;
}) {
  const { t } = useTranslation('core');
  return (
    <ToastPrimitive.Provider swipeDirection="right" label={t('nav.notifications')}>
      {items.map((item) => (
        <ToastItem key={item.id} item={item} onRemove={onRemove} closeLabel={t('app.close')} />
      ))}
      <ToastPrimitive.Viewport className="fixed bottom-4 right-4 z-[70] flex w-[360px] max-w-[calc(100vw-2rem)] flex-col gap-2 outline-none" />
    </ToastPrimitive.Provider>
  );
}

function ToastItem({
  item,
  onRemove,
  closeLabel,
}: {
  item: ToastEntry;
  onRemove: (id: number) => void;
  closeLabel: string;
}) {
  const [open, setOpen] = useState(true);

  // Own the expiry timer so unmounting an app/test also clears it. Radix's
  // internal timer can otherwise fire after the owning document is gone.
  useEffect(() => {
    const duration = item.duration ?? 5000;
    if (duration <= 0 || duration === Infinity) return;
    const timer = window.setTimeout(() => setOpen(false), duration);
    return () => window.clearTimeout(timer);
  }, [item.duration]);

  return (
    <ToastPrimitive.Root
      open={open}
      duration={Infinity}
      onOpenChange={(nextOpen) => {
        setOpen(nextOpen);
        if (!nextOpen) onRemove(item.id);
      }}
      className="wk-anim-toast relative flex w-full items-start gap-3 overflow-hidden rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] py-3 pl-5 pr-3 text-[var(--wk-fg)] [box-shadow:var(--wk-shadow-2)]"
    >
      <span aria-hidden="true" className={cn('absolute inset-y-0 left-0 w-1', toneBar[item.tone ?? 'default'])} />
      <div className="min-w-0 flex-1">
        <ToastPrimitive.Title className="text-[length:var(--wk-text-sm)] font-semibold">
          {item.title}
        </ToastPrimitive.Title>
        {item.description && (
          <ToastPrimitive.Description className="mt-0.5 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
            {item.description}
          </ToastPrimitive.Description>
        )}
      </div>
      <ToastPrimitive.Close
        aria-label={closeLabel}
        className="inline-flex h-7 w-7 items-center justify-center rounded-[var(--wk-r-1)] hover:bg-[var(--wk-subtle)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
      >
        <X className="h-4 w-4" aria-hidden="true" />
      </ToastPrimitive.Close>
    </ToastPrimitive.Root>
  );
}
