import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Pencil } from 'lucide-react';
import {
  DisableServiceAccountBodySchema,
  UpdateServiceAccountBodySchema,
  useAuth,
  usePermission,
} from '@hieunyit/webkit-core';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CopyableValue,
  DetailPage,
  DetailPageFallback,
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  RelativeTime,
  Textarea,
  applyProblemErrorsToForm,
  useConflict412,
  useToast,
  useWebkitForm,
} from '@hieunyit/webkit-ui';
import { useBreadcrumbTail } from '../../../shell/BreadcrumbTail';
import { ServiceAccountTokensTab } from './ServiceAccountTokensTab';
import { usePermissionName } from '../rbac/permissions';

// Schema sinh từ OpenAPI (PATCH /service-accounts/{id}, :disable).
const editSchema = UpdateServiceAccountBodySchema.pick({ name: true, description: true }).required({ name: true });
const disableSchema = DisableServiceAccountBodySchema;

/** Chi tiết service account: sửa (PATCH), bật/tắt (:enable/:disable, If-Match), tab Token và Lịch sử. */
export function ServiceAccountDetail({ accountId, onClose }: { accountId: string; onClose: () => void }) {
  const permissionName = usePermissionName();
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canManage = usePermission('member:manage');
  const [editOpen, setEditOpen] = useState(false);
  const [disableOpen, setDisableOpen] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);

  const query = useQuery({
    queryKey: ['admin', 'service-accounts', accountId],
    queryFn: () => api.GET('/service-accounts/{service_account_id}', { path: { service_account_id: accountId } }),
  });
  const account = query.data;
  useBreadcrumbTail(account?.name);
  const historyQuery = useQuery({
    queryKey: ['admin', 'service-accounts', accountId, 'history'],
    enabled: Boolean(account) && canManage.allowed,
    queryFn: () => api.GET('/service-accounts/{service_account_id}/history', { path: { service_account_id: accountId } }),
  });
  const refresh = () => qc.invalidateQueries({ queryKey: ['admin', 'service-accounts'] });
  const load = () => api.GET('/service-accounts/{service_account_id}', { path: { service_account_id: accountId } }); // nạp ETag cho If-Match

  const editForm = useWebkitForm(editSchema, { defaultValues: { name: '', description: '' }, draftKey: `service-account:${accountId}`, draftAfterReset: true });
  const disableForm = useWebkitForm(disableSchema, { defaultValues: { reason: '' } });

  // UI-07: SA không có trường version nên chụp ETag (cache của GET chi tiết) lúc mở form; 412 -> hộp so sánh chuẩn.
  const etagPath = `/service-accounts/${encodeURIComponent(accountId)}`;
  const conflict = useConflict412({
    form: editForm,
    loadLatest: async () => {
      const latest = await load();
      return { values: { name: latest.name, description: latest.description ?? '' }, etag: api.getCachedEtag(etagPath) };
    },
    fieldLabels: { name: t('admin.colName'), description: t('admin.colDescription') },
  });
  const openEdit = () => {
    editForm.reset({ name: account?.name ?? '', description: account?.description ?? '' });
    conflict.begin(api.getCachedEtag(etagPath));
    setErrors([]);
    setEditOpen(true);
  };
  const onEdit = editForm.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.PATCH('/service-accounts/{service_account_id}', {
        path: { service_account_id: accountId },
        body: { name: values.name, description: values.description ? values.description : null },
        ifMatch: conflict.ifMatch,
      });
      setEditOpen(false);
      toast({ title: t('admin.serviceAccounts.updated'), tone: 'success' });
      await refresh();
    } catch (err) {
      if (await conflict.handle(err)) return;
      setErrors(applyProblemErrorsToForm(err, editForm.setError, ['name', 'description']));
    }
  });
  const onDisable = disableForm.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await load();
      await api.POST('/service-accounts/{service_account_id}:disable', {
        path: { service_account_id: accountId },
        body: { reason: values.reason },
      });
      setDisableOpen(false);
      disableForm.reset();
      toast({ title: t('admin.serviceAccounts.disabled'), tone: 'success' });
      await refresh();
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, disableForm.setError, ['reason']));
    }
  });
  const enable = useMutation({
    mutationFn: async () => {
      await load();
      await api.POST('/service-accounts/{service_account_id}:enable', { path: { service_account_id: accountId }, body: {} });
    },
    onSuccess: () => {
      toast({ title: t('admin.serviceAccounts.enabled'), tone: 'success' });
      void refresh();
    },
  });

  if (query.isLoading || query.error || !account) {
    return (
      <DetailPageFallback
        onBack={onClose}
        backLabel={t('admin.serviceAccounts.title')}
        isLoading={query.isLoading}
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    );
  }
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('member:manage') });
  const active = account.status === 'active';

  return (
    <div className="space-y-4">
      <DetailPage
        onBack={onClose}
        backLabel={t('admin.serviceAccounts.title')}
        title={account.name}
        subtitle={account.description || undefined}
        copyableId={account.id}
        statusBadge={
          <Badge variant={active ? 'success' : 'default'} dot>
            {active ? t('admin.statusActive') : t('admin.statusDisabled')}
          </Badge>
        }
        actions={
          <>
            <Button variant="outline" disabledReason={denied} onClick={openEdit}>
              <Pencil className="h-4 w-4" aria-hidden="true" />
              {t('admin.actionEdit')}
            </Button>
            {active ? (
              <Button
                variant="danger"
                disabledReason={denied}
                onClick={() => {
                  setErrors([]);
                  setDisableOpen(true);
                }}
              >
                {t('admin.serviceAccounts.disable')}
              </Button>
            ) : (
              <Button disabledReason={denied} disabled={enable.isPending} onClick={() => enable.mutate()}>
                {t('admin.serviceAccounts.enable')}
              </Button>
            )}
          </>
        }
        tabs={[
          {
            id: 'overview',
            label: t('app.overview'),
            content: (
              <Card>
                <CardContent className="p-5">
                  <dl className="grid grid-cols-1 gap-3 text-[length:var(--wk-text-sm)] sm:grid-cols-2">
                    <div className="min-w-0 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-4">
                      <dt className="text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">{t('admin.colDescription')}</dt>
                      <dd className="mt-2 break-words font-medium text-[var(--wk-fg)]">{account.description || '—'}</dd>
                    </div>
                    <div className="min-w-0 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-4">
                      <dt className="text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">{t('admin.colOwner')}</dt>
                      <dd className="mt-2 break-all font-medium text-[var(--wk-fg)]">
                        <CopyableValue value={account.owner_user_id} />
                      </dd>
                    </div>
                    <div className="min-w-0 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-4">
                      <dt className="text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">{t('admin.colCreated')}</dt>
                      <dd className="mt-2 font-medium text-[var(--wk-fg)]">
                        <RelativeTime value={account.created_at} />
                      </dd>
                    </div>
                    <div className="min-w-0 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-4">
                      <dt className="text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">{t('admin.common.updatedAt')}</dt>
                      <dd className="mt-2 font-medium text-[var(--wk-fg)]">
                        <RelativeTime value={account.updated_at} />
                      </dd>
                    </div>
                  </dl>
                </CardContent>
              </Card>
            ),
          },
          { id: 'tokens', label: t('admin.tabTokens'), content: <ServiceAccountTokensTab account={account} /> },
        ]}
        history={
          canManage.allowed
            ? {
                events: historyQuery.data?.items ?? [],
                isLoading: historyQuery.isLoading,
                error: historyQuery.error,
                onRetry: () => void historyQuery.refetch(),
              }
            : undefined
        }
      />
      <FormDialog
        open={editOpen}
        onClose={() => setEditOpen(false)}
        title={t('admin.serviceAccounts.editTitle')}
        isSubmitting={editForm.formState.isSubmitting}
        isDirty={editForm.formState.isDirty}
        onSubmit={onEdit}
        conflict={conflict}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('admin.colName')} error={editForm.formState.errors.name?.message} required>
          <Input {...editForm.register('name')} />
        </FormField>
        <FormField label={t('admin.colDescription')}>
          <Input {...editForm.register('description')} />
        </FormField>
      </FormDialog>
      <FormDialog
        open={disableOpen}
        onClose={() => setDisableOpen(false)}
        title={t('admin.serviceAccounts.disableTitle', { name: account.name })}
        description={t('admin.serviceAccounts.disableDesc')}
        isSubmitting={disableForm.formState.isSubmitting}
        isDirty={disableForm.formState.isDirty}
        submitLabel={t('admin.serviceAccounts.disable')}
        onSubmit={onDisable}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('admin.reasonLabel')} error={disableForm.formState.errors.reason?.message} required>
          <Textarea {...disableForm.register('reason')} />
        </FormField>
      </FormDialog>
    </div>
  );
}
