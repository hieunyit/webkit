import { createContext, useContext, useEffect } from 'react';

/** Cho trang con đặt nhãn cuối breadcrumb (vd. tên user ở trang chi tiết). */
export const BreadcrumbTailContext = createContext<(label: string | null) => void>(() => undefined);

export function useBreadcrumbTail(label: string | null | undefined) {
  const set = useContext(BreadcrumbTailContext);
  useEffect(() => {
    set(label ?? null);
    return () => set(null);
  }, [label, set]);
}
