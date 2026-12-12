import React from 'react';
import { useTranslation } from 'react-i18next';
import { Tabs } from '@hieunyit/webkit-ui';
import { useUrlState } from '../../lib/urlState';
import { BindingsSection } from './rbac/BindingsSection';
import { PermissionsCatalog } from './rbac/PermissionsCatalog';
import { RoleDetail } from './rbac/RoleDetail';
import { RolesSection } from './rbac/RolesSection';

export default function AdminRbacPage() {
  const { t } = useTranslation('core');
  const [urlState, setUrl] = useUrlState({
    tab: { default: 'roles', oneOf: ['roles', 'permissions', 'bindings'] },
    role: { default: '' },
  });
  return (
    <div className="space-y-4">
      <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
        {t('admin.rbacTitle')}
      </h1>
      {urlState.role ? (
        <RoleDetail roleId={urlState.role} onBack={() => setUrl({ role: '' })} />
      ) : (
        <Tabs
          activeId={urlState.tab}
          onChange={(id) => setUrl({ tab: id }, { reset: true })}
          tabs={[
            { id: 'roles', label: t('admin.roles'), content: <RolesSection onOpen={(id) => setUrl({ role: id })} /> },
            { id: 'permissions', label: t('admin.rbac.permissionsTab'), content: <PermissionsCatalog /> },
            { id: 'bindings', label: t('admin.roleBindings'), content: <BindingsSection /> },
          ]}
        />
      )}
    </div>
  );
}
