import React, { useState } from 'react';
import { Paperclip, Pencil, Server } from 'lucide-react';
import { useQuery } from '@tanstack/react-query';
import { useNavigate, useParams } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { useAuth, usePermission } from '@hieunyit/webkit-core';
import { Button, DetailPage, DetailPageFallback, EnvBadge } from '@hieunyit/webkit-ui';
import { useInventoryApi, type Resource } from '../api/client';
import { ResourceAttachmentsDialog } from './ResourceAttachmentsDialog';
import { ResourceEditDialog } from './ResourceEditDialog';
import { ResourceStatusBadge } from './ResourceStatusBadge';

export default function ResourceDetail() {
  const { t } = useTranslation('inventory');
  const { scope } = useAuth();
  const inventoryApi = useInventoryApi();
  const navigate = useNavigate();
  const { resourceId } = useParams({ strict: false }) as { resourceId: string };
  const [editing, setEditing] = useState<Resource | null>(null);
  const [showAttachments, setShowAttachments] = useState(false);
  const query = useQuery({
    queryKey: ['inventory', 'resources', 'detail', resourceId, scope],
    queryFn: () => inventoryApi.GET('/resources/{resource_id}', { path: { resource_id: resourceId } }),
  });
  const resource = query.data;
  const resourceScope = resource?.scope_id ? `inventory.customer:${resource.scope_id}` : '';
  const canWrite = usePermission('resource:write', resourceScope).allowed;
  const back = () => void navigate({ to: '/resources', search: true });
  const backLabel = t('resources.back');

  if (!resource) {
    return <DetailPageFallback onBack={back} backLabel={backLabel} isLoading={query.isLoading} error={query.error} onRetry={() => void query.refetch()} />;
  }

  return (
    <>
      <DetailPage
        title={resource.name}
        avatar={<span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-[var(--wk-r-3)] bg-[var(--wk-primary-soft)] text-[var(--wk-primary)]"><Server className="h-5 w-5" aria-hidden="true" /></span>}
        subtitle={t(`kind.${resource.kind}`)}
        copyableId={resource.id}
        statusBadge={<ResourceStatusBadge status={resource.status} />}
        onBack={back}
        backLabel={backLabel}
        actions={(
          <>
            <Button variant="outline" onClick={() => setShowAttachments(true)}><Paperclip className="h-4 w-4" aria-hidden="true" />{t('attachments.column')}</Button>
            {canWrite && <Button onClick={() => setEditing(resource)}><Pencil className="h-4 w-4" aria-hidden="true" />{t('resources.edit')}</Button>}
          </>
        )}
      >
        <dl className="grid gap-4 rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-4 [box-shadow:var(--wk-shadow-1)] sm:grid-cols-2 sm:p-5 text-[length:var(--wk-text-sm)]">
          <div className="space-y-1">
            <dt className="text-[var(--wk-muted-fg)]">{t('resources.env')}</dt>
            <dd>{resource.labels?.env ? <EnvBadge env={resource.labels.env} className="[overflow-wrap:anywhere]" /> : t('resources.summaryNoEnv')}</dd>
          </div>
          {resource.archive_reason && (
            <div className="min-w-0 space-y-1">
              <dt className="text-[var(--wk-muted-fg)]">{t('bulk.archiveReason')}</dt>
              <dd className="[overflow-wrap:anywhere]">{resource.archive_reason}</dd>
            </div>
          )}
        </dl>
      </DetailPage>
      <ResourceEditDialog resource={canWrite && editing?.id === resourceId ? editing : null} onClose={() => setEditing(null)} />
      <ResourceAttachmentsDialog resource={showAttachments ? resource : null} canWrite={canWrite} onClose={() => setShowAttachments(false)} />
    </>
  );
}
