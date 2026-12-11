import React, { createContext, lazy, Suspense, useCallback, useContext, useMemo, useState } from 'react';

export type ToastTone = 'default' | 'success' | 'danger' | 'warning';

export interface ToastInput {
  title: string;
  description?: string;
  tone?: ToastTone;
  duration?: number;
}

export interface ToastEntry extends ToastInput {
  id: number;
}

const ToastContext = createContext<{ toast: (t: ToastInput) => void } | null>(null);

// Radix Toast nạp lười: chỉ tải khi có thông báo đầu tiên.
const ToastViewport = lazy(() => import('./ToastViewport'));

/** Cung cấp `useToast()`; thông báo nhẹ dựa trên Radix Toast. */
export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<ToastEntry[]>([]);
  const toast = useCallback((input: ToastInput) => {
    setItems((prev) => [...prev, { ...input, id: Date.now() + Math.random() }]);
  }, []);
  const remove = useCallback((id: number) => setItems((prev) => prev.filter((x) => x.id !== id)), []);
  const value = useMemo(() => ({ toast }), [toast]);
  return (
    <ToastContext.Provider value={value}>
      {children}
      {items.length > 0 && (
        <Suspense fallback={null}>
          <ToastViewport items={items} onRemove={remove} />
        </Suspense>
      )}
    </ToastContext.Provider>
  );
}

export function useToast(): { toast: (t: ToastInput) => void } {
  const ctx = useContext(ToastContext);
  return ctx ?? { toast: () => undefined };
}
