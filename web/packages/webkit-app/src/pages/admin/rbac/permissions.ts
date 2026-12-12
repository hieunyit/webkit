import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth, type PermissionEntry } from '@hieunyit/webkit-core';

/** Tải toàn bộ danh mục quyền (GET /permissions, phân trang token, tối đa 200/trang). */
export function usePermissionCatalog() {
  const { api } = useAuth();
  return useQuery({
    queryKey: ['admin', 'permissions'],
    staleTime: 5 * 60_000,
    queryFn: async () => {
      const all: PermissionEntry[] = [];
      let token: string | undefined;
      for (let i = 0; i < 20; i++) {
        const res = await api.GET('/permissions', { query: { page_size: 200, page_token: token } });
        all.push(...res.items);
        token = res.next_page_token || undefined;
        if (!token) break;
      }
      return all;
    },
  });
}

/** Mô tả theo ngôn ngữ đang dùng (fallback sang ngôn ngữ còn lại). */
export function useLocalized() {
  const { i18n } = useTranslation();
  const lang = i18n.language?.startsWith('en') ? 'en' : 'vi';
  return (v?: { vi: string; en: string }) => (v ? v[lang] || v.vi || v.en : '');
}

export function groupByModule(items: PermissionEntry[]): Array<[string, PermissionEntry[]]> {
  const m = new Map<string, PermissionEntry[]>();
  for (const p of items) m.set(p.module, [...(m.get(p.module) ?? []), p]);
  return [...m.entries()].sort((a, b) => a[0].localeCompare(b[0]));
}
