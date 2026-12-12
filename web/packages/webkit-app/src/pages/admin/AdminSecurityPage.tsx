import { useUrlState } from '../../lib/urlState';
import { AuditSection } from './audit/AuditSection';
import { AuditEventDetail } from './audit/AuditEventDetail';
import React, { lazy, Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { usePermission } from '@hieunyit/webkit-core';
import { LoadingState, Tabs } from '@hieunyit/webkit-ui';

const SsoSection = lazy(() => import('./SsoScimSections').then((m) => ({ default: m.SsoSection })));
const ScimSection = lazy(() => import('./SsoScimSections').then((m) => ({ default: m.ScimSection })));

export default function AdminSecurityPage() {
  const { t } = useTranslation('core');
  const [urlState, setUrl] = useUrlState({ tab: { default: '', oneOf: ['', 'audit', 'sso', 'scim'] }, event: { default: '' } });
  const canSystem = usePermission('system:manage');
  const canGroup = usePermission('group:manage');
  const canAudit = usePermission('audit:read');
  const lazyTab = (node: React.ReactNode) => <Suspense fallback={<LoadingState rows={3} />}>{node}</Suspense>;
  const tabs = [
    ...(canAudit.allowed ? [{ id: 'audit', label: t('admin.auditLog'), content: <AuditSection /> }] : []),
    ...(canSystem.allowed || canGroup.allowed ? [{ id: 'sso', label: t('admin.sso'), content: lazyTab(<SsoSection />) }] : []),
    ...(canSystem.allowed ? [{ id: 'scim', label: t('admin.scimTokens'), content: lazyTab(<ScimSection />) }] : []),
  ];
  // Mở tab đầu tiên user được xem (không mặc định audit nếu thiếu audit:read).
  const activeTab = tabs.some((x) => x.id === urlState.tab) ? urlState.tab : (tabs[0]?.id ?? 'audit');
  return (
    <div className="space-y-4">
      <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
        {t('admin.securityTitle')}
      </h1>
      {urlState.event && activeTab === 'audit' ? (
        <AuditEventDetail eventId={urlState.event} onBack={() => setUrl({ event: '' })} />
      ) : (
      <Tabs
        activeId={activeTab}
        onChange={(id) => setUrl({ tab: id }, { reset: true })}
        tabs={tabs}
      />
      )}
    </div>
  );
}
