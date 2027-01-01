import { useCallback } from 'react';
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
  return useCallback((v?: { vi: string; en: string }) => (v ? v[lang] || v.vi || v.en : ''), [lang]);
}

/**
 * Readable name of a permission for "requires permission" hints: its catalog description with the code in brackets,
 * e.g. "Quản lý người dùng (user:manage)". Falls back to the bare code while the catalog loads or when it is unknown.
 * GET /permissions only needs a session, so this works for the users who lack the permission.
 */
export function usePermissionName() {
  const { data } = usePermissionCatalog();
  const localized = useLocalized();
  return useCallback(
    (code: string) => {
      const name = localized(data?.find((p) => p.code === code)?.description);
      return name && name !== code ? `${name} (${code})` : code;
    },
    [data, localized],
  );
}

/** Mô tả vai trò: vai trò hệ thống dùng bản dịch theo `code` (DB seed tiếng Việt), vai trò tuỳ chỉnh giữ nguyên. */
export function useRoleDescription() {
  const { t, i18n } = useTranslation('core');
  const lang = i18n.language;
  return useCallback(
    (role: { is_system?: boolean; code?: string | null; description?: string | null }) => {
      if (role.is_system && role.code) {
        return t(`admin.rbac.systemRoleDesc.${role.code}`, { defaultValue: role.description ?? '' });
      }
      return role.description ?? '';
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps -- language change must give a new callback
    [t, lang],
  );
}

/** Nhóm của cây quyền: theo plugin (nếu quyền thuộc plugin) hoặc module lõi; lõi trước, plugin sau. */
interface PermissionGroup {
  key: string;
  label: string;
  plugin?: string;
  /** Plugin sở hữu đang tắt: quyền vẫn trong vai trò nhưng chưa có tác dụng. */
  pluginDisabled: boolean;
  items: PermissionEntry[];
}

export function groupPermissionTree(items: PermissionEntry[]): PermissionGroup[] {
  const m = new Map<string, PermissionGroup>();
  for (const p of items) {
    const key = p.plugin ? `plugin:${p.plugin}` : `module:${p.module}`;
    let g = m.get(key);
    if (!g) m.set(key, (g = { key, label: p.plugin ?? p.module, plugin: p.plugin, pluginDisabled: false, items: [] }));
    g.items.push(p);
    if (p.is_plugin_disabled) g.pluginDisabled = true;
  }
  return [...m.values()].sort((a, b) => Number(Boolean(a.plugin)) - Number(Boolean(b.plugin)) || a.label.localeCompare(b.label));
}
