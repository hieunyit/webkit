import { useEffect, useRef, useState } from 'react';
import { useDensityPreference, type DensityMode } from '@hieunyit/webkit-core';

/** Open state of the column menu; a click outside closes it. */
export function useColumnMenu() {
  const [showColumnMenu, setShowColumnMenu] = useState(false);
  const columnMenuRef = useRef<HTMLDivElement | null>(null);
  const columnButtonRef = useRef<HTMLButtonElement | null>(null);
  // Menu cột: click ra ngoài thì đóng (Esc xử lý ở onKeyDown của khung bảng, không đụng tới lựa chọn dòng).
  useEffect(() => {
    if (!showColumnMenu) return;
    const onDown = (e: MouseEvent | TouchEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (columnMenuRef.current?.contains(target) || columnButtonRef.current?.contains(target)) return;
      setShowColumnMenu(false);
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('touchstart', onDown);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('touchstart', onDown);
    };
  }, [showColumnMenu]);
  return { showColumnMenu, setShowColumnMenu, columnMenuRef, columnButtonRef };
}

export function useTableDensity() {
  // Mật độ theo tuỳ chọn tài khoản (preferences.table_density); ngoài app (story/test) giữ cục bộ.
  const densityPref = useDensityPreference();
  const [localDensity, setLocalDensity] = useState<DensityMode>('comfortable');
  const density: DensityMode = densityPref?.density ?? localDensity;
  const compactDensity = density === 'compact';
  const toggleDensity = () => {
    const next: DensityMode = compactDensity ? 'comfortable' : 'compact';
    if (densityPref) void densityPref.setDensity(next).catch(() => undefined);
    else setLocalDensity(next);
  };
  return { density, compactDensity, toggleDensity };
}
