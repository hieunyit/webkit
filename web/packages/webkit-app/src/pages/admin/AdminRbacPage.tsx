import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { usePermission } from '@hieunyit/webkit-core';
import { Button, HubPage } from '@hieunyit/webkit-ui';
import { useUrlState } from '../../lib/urlState';
import { BindingsSection } from './rbac/BindingsSection';
import { PermissionsCatalog } from './rbac/PermissionsCatalog';
import { RoleDetail } from './rbac/RoleDetail';
import { RolesSection } from './rbac/RolesSection';
import { usePermissionName } from './rbac/permissions';

export default function AdminRbacPage() {
  const permissionName = usePermissionName();
  const { t } = useTranslation('core');
  const [urlState, setUrl] = useUrlState({
    tab: { default: 'roles', oneOf: ['roles', 'permissions', 'bindings'] },
    role: { default: '' },
  });
  const canRoles = usePermission('role:manage').allowed;
  const canMembers = usePermission('member:manage').allowed;
  const [dialog, setDialog] = useState<'role' | 'binding' | null>(null);
  const denied = (allowed: boolean, permission: string) =>
    allowed ? undefined : t('admin.requiresPermission', { permission: permissionName(permission) });
  return (
    <HubPage
      title={t('admin.rbacTitle')}
      activeTab={urlState.tab}
      onTabChange={(id) => setUrl({ tab: id }, { reset: true })}
      detail={urlState.role ? <RoleDetail roleId={urlState.role} onBack={() => setUrl({ role: '' })} /> : undefined}
      tabs={[
        {
          id: 'roles',
          label: t('admin.roles'),
          content: (
            <RolesSection
              onOpen={(id) => setUrl({ role: id })}
              createOpen={dialog === 'role'}
              onCreateOpenChange={(open) => setDialog(open ? 'role' : null)}
            />
          ),
          actions: (
            <Button disabledReason={denied(canRoles, 'role:manage')} onClick={() => setDialog('role')}>
              <Plus className="h-4 w-4" aria-hidden="true" />
              {t('admin.createRole')}
            </Button>
          ),
        },
        { id: 'permissions', label: t('admin.rbac.permissionsTab'), content: <PermissionsCatalog /> },
        {
          id: 'bindings',
          label: t('admin.roleBindings'),
          content: (
            <BindingsSection
              createOpen={dialog === 'binding'}
              onCreateOpenChange={(open) => setDialog(open ? 'binding' : null)}
            />
          ),
          actions: (
            <Button disabledReason={denied(canMembers, 'member:manage')} onClick={() => setDialog('binding')}>
              <Plus className="h-4 w-4" aria-hidden="true" />
              {t('admin.assignRole')}
            </Button>
          ),
        },
      ]}
    />
  );
}
