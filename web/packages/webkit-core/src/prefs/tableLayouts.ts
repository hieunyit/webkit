// Bố cục bảng (cột ẩn/hiện, thứ tự, độ rộng, ghim) lưu trên SERVER theo user + bảng:
// `PATCH /me/preferences {table_layouts: {[key]: TableLayoutConfig}}` (JSON merge patch: chỉ đụng key đó; null = xoá).
// localStorage `wk.table.<key>` chỉ là cache để vẽ ngay trước khi tuỳ chọn từ server về.
import { useCallback, useMemo } from 'react';
import type { components } from '../api/schema';
import { useOptionalAuth } from '../auth/AuthContext';

export type TableLayoutConfig = components['schemas']['TableLayoutConfig'];

const CACHE_PREFIX = 'wk.table.';

export function readTableLayoutCache<X>(key: string): X | undefined {
  if (typeof window === 'undefined') return undefined;
  try {
    const raw = window.localStorage.getItem(CACHE_PREFIX + key);
    return raw ? (JSON.parse(raw) as X) : undefined;
  } catch {
    return undefined;
  }
}

export function writeTableLayoutCache(key: string, value: unknown): void {
  if (typeof window === 'undefined') return;
  try {
    if (value === null) window.localStorage.removeItem(CACHE_PREFIX + key);
    else window.localStorage.setItem(CACHE_PREFIX + key, JSON.stringify(value));
  } catch {
    // quota / chế độ riêng tư: bỏ qua, server vẫn là nguồn chuẩn
  }
}

export interface TableLayoutStore {
  /** Bố cục đã lưu trên server; undefined = chưa có (hoặc tuỳ chọn chưa tải xong). */
  layout: TableLayoutConfig | undefined;
  /** Đã tải tuỳ chọn từ server chưa. */
  ready: boolean;
  /** Lưu (null = xoá về mặc định). Lỗi mạng bị nuốt: cache cục bộ vẫn giữ. */
  save: (layout: TableLayoutConfig | null) => Promise<void>;
}

/** Store bố cục bảng theo user; null khi không có AuthProvider (Storybook, test thuần) → chỉ dùng cache cục bộ. */
export function useTableLayoutStore(key: string): TableLayoutStore | null {
  const auth = useOptionalAuth();
  const prefs = auth?.preferences ?? null;
  const update = auth?.updatePreferences;
  const save = useCallback(
    async (layout: TableLayoutConfig | null) => {
      if (!update) return;
      try {
        // null xoá key trên server (merge patch); kiểu Partial<UserPreferences> không mô tả null nên ép kiểu.
        await update({ table_layouts: { [key]: layout } as Record<string, TableLayoutConfig> });
      } catch {
        // giữ bố cục cục bộ; lần đổi sau sẽ thử lưu lại
      }
    },
    [key, update],
  );
  return useMemo(() => {
    if (!auth || auth.status !== 'active') return null;
    return { layout: prefs?.table_layouts?.[key], ready: prefs !== null, save };
  }, [auth, prefs, key, save]);
}
