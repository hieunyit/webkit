import React, { lazy, Suspense, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { usePermission } from '@hieunyit/webkit-core';
import { Button, HubPage, LoadingState, type HubTab } from '@hieunyit/webkit-ui';
import { PAGE_TOKEN_FIELD, useUrlState } from '../../lib/urlState';
import { AuditSection } from './audit/AuditSection';
import { AuditEventDetail } from './audit/AuditEventDetail';

const SsoSection = lazy(() => import('./SsoScimSections').then((m) => ({ default: m.SsoSection })));
const ScimSection = lazy(() => import('./SsoScimSections').then((m) => ({ default: m.ScimSection })));

export default function AdminSecurityPage() {
  const { t } = useTranslation('core');
  const [urlState, setUrl] = useUrlState({ tab: { default: '', oneOf: ['', 'audit', 'sso', 'scim'] }, event: { default: '' }, page_token: PAGE_TOKEN_FIELD });
  const canSystem = usePermission('system:manage');
  const canGroup = usePermission('group:manage');
  const canAudit = usePermission('audit:read');
  const [dialog, setDialog] = useState<'mapping' | 'scim' | null>(null);
  const lazyTab = (node: React.ReactNode) => <Suspense fallback={<LoadingState rows={3} />}>{node}</Suspense>;
  const denied = (allowed: boolean, permission: string) =>
    allowed ? undefined : t('admin.requiresPermission', { permission });
  const tabs: HubTab[] = [
    ...(canAudit.allowed ? [{ id: 'audit', label: t('admin.auditLog'), content: <AuditSection /> }] : []),
    ...(canSystem.allowed || canGroup.allowed
      ? [
          {
            id: 'sso',
            label: t('admin.sso'),
            content: lazyTab(
              <SsoSection createOpen={dialog === 'mapping'} onCreateOpenChange={(open) => setDialog(open ? 'mapping' : null)} />,
            ),
            actions: (
              <Button disabledReason={denied(canGroup.allowed, 'group:manage')} onClick={() => setDialog('mapping')}>
                <Plus className="h-4 w-4" aria-hidden="true" />
                {t('admin.addMapping')}
              </Button>
            ),
          },
        ]
      : []),
    ...(canSystem.allowed
      ? [
          {
            id: 'scim',
            label: t('admin.scimTokens'),
            content: lazyTab(
              <ScimSection createOpen={dialog === 'scim'} onCreateOpenChange={(open) => setDialog(open ? 'scim' : null)} />,
            ),
            actions: (
              <Button onClick={() => setDialog('scim')}>
                <Plus className="h-4 w-4" aria-hidden="true" />
                {t('admin.createScimToken')}
              </Button>
            ),
          },
        ]
      : []),
  ];
  // Mở tab đầu tiên user được xem (không mặc định audit nếu thiếu audit:read).
  const activeTab = tabs.some((x) => x.id === urlState.tab) ? urlState.tab : (tabs[0]?.id ?? 'audit');
  return (
    <HubPage
      title={t('admin.securityTitle')}
      tabs={tabs}
      activeTab={activeTab}
      onTabChange={(id) => setUrl({ tab: id }, { reset: true })}
      detail={
        urlState.event && activeTab === 'audit' ? (
          <AuditEventDetail eventId={urlState.event} onBack={() => setUrl({ event: '', page_token: urlState.page_token })} />
        ) : undefined
      }
    />
  );
}
