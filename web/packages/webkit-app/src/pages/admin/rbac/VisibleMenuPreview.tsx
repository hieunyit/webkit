import React, { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge, Card, CardContent, CardDescription, CardHeader, CardTitle } from '@hieunyit/webkit-ui';
import { ADMIN_ACCESS } from '../../../shell/adminAccess';
import { useAppModules } from '../../../shell/appModules';

interface MenuPreviewItem {
  to: string;
  label: string;
  section: 'main' | 'admin';
  /** Quyền làm mục hiện ra ('' = mọi người đã đăng nhập). */
  permission: string;
  /** Mục của plugin đang tắt: không hiện dù vai trò có quyền. */
  hiddenPluginOff?: string;
}

const CORE_ADMIN: Array<{ to: string; key: keyof typeof ADMIN_ACCESS; label: string }> = [
  { to: '/admin/iam', key: 'iam', label: 'nav.adminIam' },
  { to: '/admin/rbac', key: 'rbac', label: 'nav.adminRbac' },
  { to: '/admin/security', key: 'security', label: 'nav.adminSecurity' },
  { to: '/admin/system', key: 'system', label: 'nav.adminSystem' },
];

/**
 * Xem trước menu người chỉ có vai trò này thấy (tab "Menu thấy được", tham khảo GVA): mục lõi theo ADMIN_ACCESS
 * (cùng nguồn với sidebar), mục module/plugin theo `nav[].permission`. Plugin đang tắt: mục bị ẩn kèm lý do.
 */
export function VisibleMenuPreview({ permissions }: { permissions: string[] }) {
  const { t, i18n } = useTranslation('core');
  const mods = useAppModules();
  const items = useMemo(() => {
    const has = new Set(permissions);
    const out: MenuPreviewItem[] = [];
    for (const c of CORE_ADMIN) {
      const perm = ADMIN_ACCESS[c.key].find((p) => has.has(p));
      if (perm) out.push({ to: c.to, label: t(c.label), section: 'admin', permission: perm });
    }
    for (const { module, enabled } of mods) {
      for (const n of [...module.nav].sort((a, b) => (a.order ?? 100) - (b.order ?? 100))) {
        if (!n.public && !has.has(n.permission)) continue;
        const key = `${module.id}:${n.label}`;
        out.push({
          to: n.to,
          label: i18n.exists(key) ? i18n.t(key) : n.label,
          section: n.section,
          permission: n.public ? '' : n.permission,
          hiddenPluginOff: enabled ? undefined : module.id,
        });
      }
    }
    return out;
  // eslint-disable-next-line react-hooks/exhaustive-deps -- language change must recompute the labels
  }, [permissions, mods, t, i18n, i18n.language]);

  const section = (s: 'main' | 'admin', title: string) => {
    const list = items.filter((i) => i.section === s);
    if (list.length === 0) return null;
    return (
      <div>
        <h3 className="mb-2 text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-muted-fg)]">{title}</h3>
        <ul className="divide-y divide-[var(--wk-border)]">
          {list.map((i) => (
            <li
              key={`${i.section}:${i.to}`}
              className={`flex flex-wrap items-center gap-2 py-2 text-[length:var(--wk-text-sm)]${i.hiddenPluginOff ? ' text-[var(--wk-muted-fg)]' : ''}`}
              data-testid="wk-menu-preview-item"
              data-hidden={i.hiddenPluginOff ? 'plugin-off' : undefined}
            >
              <span className={i.hiddenPluginOff ? 'line-through' : 'font-medium'}>{i.label}</span>
              <code className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{i.to}</code>
              {i.permission && (
                <span className="ml-auto text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                  {t('rolePerm.menuNeeds', { permission: i.permission })}
                </span>
              )}
              {i.hiddenPluginOff && <Badge variant="warning">{t('rolePerm.menuHiddenPluginOff')}</Badge>}
            </li>
          ))}
        </ul>
      </div>
    );
  };

  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('rolePerm.menuTab')}</CardTitle>
        <CardDescription>{t('rolePerm.menuHint')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <ul className="text-[length:var(--wk-text-sm)]">
          <li className="font-medium">{t('nav.home')}</li>
        </ul>
        {items.length === 0 ? (
          <p className="text-[var(--wk-muted-fg)]">{t('rolePerm.menuNone')}</p>
        ) : (
          <>
            {section('main', t('rolePerm.menuMain'))}
            {section('admin', t('rolePerm.menuAdmin'))}
          </>
        )}
      </CardContent>
    </Card>
  );
}
