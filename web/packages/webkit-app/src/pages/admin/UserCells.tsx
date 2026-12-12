import React from 'react';
import { useTranslation } from 'react-i18next';
import type { User } from '@hieunyit/webkit-core';
import { Badge } from '@hieunyit/webkit-ui';

const MAX_CHIPS = 2;

/** Cột "Nhóm": tối đa hai nhóm đầu, phần còn lại gộp thành "+N" (đầy đủ trong tooltip). */
export function UserGroupsCell({ groups }: { groups: User['groups'] }) {
  const { t } = useTranslation('core');
  if (!groups || groups.length === 0) return <span className="text-[var(--wk-muted-fg)]">—</span>;
  const rest = groups.slice(MAX_CHIPS);
  return (
    <span className="flex flex-wrap items-center gap-1" title={groups.map((g) => g.name).join(', ')} aria-label={t('admin.colGroups')}>
      {groups.slice(0, MAX_CHIPS).map((g) => (
        <Badge key={g.id}>{g.name}</Badge>
      ))}
      {rest.length > 0 ? <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">+{rest.length}</span> : null}
    </span>
  );
}

/** Cột "Đăng nhập": mật khẩu và SSO (các yếu tố MFA đã có cột riêng). */
export function AuthMethodsCell({ methods }: { methods: User['auth_methods'] }) {
  const { t } = useTranslation('core');
  const labels = (methods ?? []).flatMap((m) => {
    if (m === 'password') return [t('admin.authPassword')];
    if (m.startsWith('sso:')) return [t('admin.authSso', { provider: m.slice(4) })];
    return [];
  });
  if (labels.length === 0) return <span className="text-[var(--wk-muted-fg)]">—</span>;
  return (
    <span className="flex flex-wrap items-center gap-1">
      {labels.map((l) => (
        <Badge key={l}>{l}</Badge>
      ))}
    </span>
  );
}
