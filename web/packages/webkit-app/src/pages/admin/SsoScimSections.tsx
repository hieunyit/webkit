import React, { useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { datePlus } from '../../lib/formDates';
import { z } from 'zod';
import type { ColumnDef } from '@tanstack/react-table';
import {
  useAuth,
  usePermission,
  type IdpGroupMapping,
  type ScimTokenCreated,
  type ScimToken,
  type SsoProviderAdmin,
  CreateScimTokenBodySchema,
  CreateSsoGroupMappingBodySchema,
} from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  ConfirmDialog,
  CopyableValue,
  DataTable,
  Dialog,
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  RelativeTime,
  Select,
  applyProblemErrorsToForm,
  useIdempotencyKey,
  useToast,
  useWebkitForm,
} from '@hieunyit/webkit-ui';

// Schema sinh từ OpenAPI (POST /sso-group-mappings, /scim-tokens); expires_on (ngày) là trường chỉ có ở UI.
const mappingSchema = CreateSsoGroupMappingBodySchema.extend({
  provider_id: CreateSsoGroupMappingBodySchema.shape.provider_id.min(1),
});

const scimSchema = CreateScimTokenBodySchema.pick({ name: true }).extend({ expires_on: z.string().min(1) });

/** SSO: danh sách IdP (chỉ đọc, có kiểm tra kết nối) và CRUD ánh xạ nhóm IdP -> nhóm nội bộ. */
export function SsoSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canSystem = usePermission('system:manage');
  const canGroup = usePermission('group:manage');
  const [openCreate, setOpenCreate] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<IdpGroupMapping | null>(null);
  const [errors, setErrors] = useState<string[]>([]);
  const idem = useIdempotencyKey(openCreate);

  const providersQuery = useQuery({
    queryKey: ['admin', 'sso-providers'],
    queryFn: () => api.GET('/sso-providers'),
    enabled: canSystem.allowed,
  });
  const mappingsQuery = useQuery({
    queryKey: ['admin', 'sso-group-mappings'],
    queryFn: () => api.GET('/sso-group-mappings'),
    enabled: canGroup.allowed,
  });
  const groupsQuery = useQuery({
    queryKey: ['admin', 'groups', 'options'],
    queryFn: () => api.GET('/groups', { query: { page_size: 100 } }),
    enabled: canGroup.allowed,
  });
  const groupNames = useMemo(
    () => new Map((groupsQuery.data?.items ?? []).map((g) => [g.id, g.name])),
    [groupsQuery.data],
  );

  const form = useWebkitForm(mappingSchema, { defaultValues: { provider_id: '', idp_group: '', group_id: '' } });

  const testMutation = useMutation({
    mutationFn: (id: string) => api.POST('/sso-providers/{provider_id}:test', { path: { provider_id: id }, body: {} }),
    onSuccess: (res) => {
      const failed = res.checks.filter((c) => c.status === 'failed');
      toast({
        title: failed.length === 0 ? t('admin.testPassed') : t('admin.testFailed'),
        description: res.checks.map((c) => `${c.name}: ${c.status}${c.detail ? ` (${c.detail})` : ''}`).join(' · '),
        tone: failed.length === 0 ? 'success' : 'danger',
      });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: (m: IdpGroupMapping) =>
      api.DELETE('/sso-group-mappings/{mapping_id}', {
        path: { mapping_id: m.id },
        ifMatch: m.version !== undefined ? `"v${m.version}"` : undefined,
      }),
    onSuccess: () => {
      setDeleteTarget(null);
      toast({ title: t('admin.mappingDeleted'), tone: 'success' });
      void qc.invalidateQueries({ queryKey: ['admin', 'sso-group-mappings'] });
    },
  });

  const onCreate = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.POST('/sso-group-mappings', { body: values, idempotencyKey: idem.key });
      setOpenCreate(false);
      form.reset();
      toast({ title: t('admin.mappingCreated'), tone: 'success' });
      await qc.invalidateQueries({ queryKey: ['admin', 'sso-group-mappings'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['provider_id', 'idp_group', 'group_id']));
    }
  });

  const statusLabel = (s: string) =>
    s === 'ok'
      ? t('admin.ssoStatusOk')
      : s === 'discovery_failed'
        ? t('admin.ssoStatusDiscoveryFailed')
        : t('admin.ssoStatusJwksFailed');

  const providerCols = useMemo<ColumnDef<SsoProviderAdmin, any>[]>(
    () => [
      { id: 'name', accessorKey: 'name', header: t('admin.colProvider') },
      { id: 'issuer', accessorKey: 'issuer', header: t('admin.colIssuer') },
      {
        id: 'status',
        accessorKey: 'status',
        header: t('admin.colStatus'),
        cell: ({ getValue }) => (
          <Badge variant={getValue() === 'ok' ? 'success' : 'warning'} dot>
            {statusLabel(String(getValue()))}
          </Badge>
        ),
      },
      {
        id: 'last_login_at',
        accessorKey: 'last_login_at',
        header: t('admin.colLastLogin'),
        cell: ({ getValue }) => <RelativeTime value={getValue()} />,
      },
      {
        id: 'actions',
        header: t('app.actions'),
        enableHiding: false,
        cell: ({ row }) => (
          <Button
            size="sm"
            variant="outline"
            disabled={testMutation.isPending}
            onClick={() => testMutation.mutate(row.original.id)}
          >
            {t('admin.testConnection')}
          </Button>
        ),
      },
    ],
    [t, testMutation.isPending],
  );

  const providerName = (id: string) => providersQuery.data?.items.find((p) => p.id === id)?.name ?? id;

  const mappingCols = useMemo<ColumnDef<IdpGroupMapping, any>[]>(
    () => [
      {
        id: 'provider_id',
        accessorKey: 'provider_id',
        header: t('admin.colProvider'),
        cell: ({ getValue }) => providerName(String(getValue())),
      },
      { id: 'idp_group', accessorKey: 'idp_group', header: t('admin.colIdpGroup') },
      {
        id: 'group_id',
        accessorKey: 'group_id',
        header: t('admin.colLocalGroup'),
        cell: ({ row }) => groupNames.get(row.original.group_id) ?? <CopyableValue value={row.original.group_id} />,
      },
      {
        id: 'actions',
        header: t('app.actions'),
        enableHiding: false,
        cell: ({ row }) => (
          <Button
            size="sm"
            variant="danger"
            disabledReason={
              canGroup.allowed ? undefined : t('admin.requiresPermission', { permission: 'group:manage' })
            }
            onClick={() => setDeleteTarget(row.original)}
          >
            {t('admin.deleteMapping')}
          </Button>
        ),
      },
    ],
    [t, canGroup.allowed, providersQuery.data, groupNames],
  );

  return (
    <div className="space-y-6">
      {canSystem.allowed && (
        <section className="space-y-3" aria-labelledby="wk-sso-providers">
          <h2 id="wk-sso-providers" className="text-[length:var(--wk-text-base)] font-semibold leading-6">
            {t('admin.ssoProvidersTitle')}
          </h2>
          <Alert variant="info">{t('admin.ssoProvidersNote')}</Alert>
          <DataTable
            tableId="admin.sso-providers"
            data={providersQuery.data?.items ?? []}
            columns={providerCols}
            isLoading={providersQuery.isLoading}
            error={providersQuery.error}
            onRetry={() => void providersQuery.refetch()}
          />
        </section>
      )}
      <section className="space-y-3" aria-labelledby="wk-sso-mappings">
        <div className="flex items-center justify-between gap-3">
          <h2 id="wk-sso-mappings" className="text-[length:var(--wk-text-base)] font-semibold leading-6">
            {t('admin.mappingsTitle')}
          </h2>
          <Button
            disabledReason={
              canGroup.allowed ? undefined : t('admin.requiresPermission', { permission: 'group:manage' })
            }
            onClick={() => setOpenCreate(true)}
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('admin.addMapping')}
          </Button>
        </div>
        <DataTable
          tableId="admin.sso-mappings"
          data={mappingsQuery.data?.items ?? []}
          columns={mappingCols}
          isLoading={mappingsQuery.isLoading}
          error={mappingsQuery.error}
          onRetry={() => void mappingsQuery.refetch()}
          onCreate={canGroup.allowed ? () => setOpenCreate(true) : undefined}
          createLabel={t('admin.addMapping')}
        />
      </section>

      <FormDialog
        open={openCreate}
        onClose={() => setOpenCreate(false)}
        title={t('admin.addMapping')}
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty}
        onSubmit={onCreate}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('admin.colProvider')} error={form.formState.errors.provider_id?.message} required>
          {canSystem.allowed ? (
            <Select {...form.register('provider_id')}>
              <option value="">{t('admin.chooseOption')}</option>
              {(providersQuery.data?.items ?? []).map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </Select>
          ) : (
            <Input {...form.register('provider_id')} />
          )}
        </FormField>
        <FormField label={t('admin.colIdpGroup')} error={form.formState.errors.idp_group?.message} required>
          <Input {...form.register('idp_group')} />
        </FormField>
        <FormField label={t('admin.colLocalGroup')} error={form.formState.errors.group_id?.message} required>
          <Select {...form.register('group_id')}>
            <option value="">{t('admin.chooseOption')}</option>
            {(groupsQuery.data?.items ?? []).map((g) => (
              <option key={g.id} value={g.id}>
                {g.name}
              </option>
            ))}
          </Select>
        </FormField>
      </FormDialog>

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        onConfirm={async () => {
          if (deleteTarget) await deleteMutation.mutateAsync(deleteTarget);
        }}
        title={t('admin.deleteMappingTitle', { group: deleteTarget?.idp_group ?? '' })}
        loading={deleteMutation.isPending}
      />
    </div>
  );
}

/** Token SCIM: danh sách, tạo (giá trị token hiện đúng một lần), thu hồi. */
export function ScimSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canManage = usePermission('system:manage');
  const [openCreate, setOpenCreate] = useState(false);
  const [created, setCreated] = useState<ScimTokenCreated | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<ScimToken | null>(null);
  const [errors, setErrors] = useState<string[]>([]);
  const idem = useIdempotencyKey(openCreate);
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: 'system:manage' });

  const query = useQuery({
    queryKey: ['admin', 'scim-tokens'],
    queryFn: () => api.GET('/scim-tokens'),
    enabled: canManage.allowed,
  });

  const form = useWebkitForm(scimSchema, { defaultValues: { name: '', expires_on: datePlus(90) } });

  const revokeMutation = useMutation({
    mutationFn: (tok: ScimToken) => api.DELETE('/scim-tokens/{token_id}', { path: { token_id: tok.id } }),
    onSuccess: () => {
      setRevokeTarget(null);
      toast({ title: t('admin.tokenRevoked'), tone: 'success' });
      void qc.invalidateQueries({ queryKey: ['admin', 'scim-tokens'] });
    },
  });

  const onCreate = form.handleSubmit(async (values) => {
    setErrors([]);
    const expires = new Date(`${values.expires_on}T23:59:59`);
    const limit = new Date();
    limit.setDate(limit.getDate() + 365);
    if (Number.isNaN(expires.getTime()) || expires > limit || expires < new Date()) {
      form.setError('expires_on', { message: t('admin.scimExpiresHelp') });
      return;
    }
    try {
      const res = await api.POST('/scim-tokens', {
        body: { name: values.name, expires_at: expires.toISOString() },
        idempotencyKey: idem.key,
      });
      setOpenCreate(false);
      form.reset({ name: '', expires_on: datePlus(90) });
      setCreated(res);
      await qc.invalidateQueries({ queryKey: ['admin', 'scim-tokens'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'expires_at']));
    }
  });

  const cols = useMemo<ColumnDef<ScimToken, any>[]>(
    () => [
      { id: 'name', accessorKey: 'name', header: t('admin.colName') },
      {
        id: 'prefix',
        accessorKey: 'prefix',
        header: t('admin.colPrefix'),
        cell: ({ getValue }) => (getValue() ? <code className="font-mono text-[length:var(--wk-text-xs)]">{getValue()}…</code> : '—'),
      },
      { id: 'expires_at', accessorKey: 'expires_at', header: t('admin.colExpires'), cell: ({ getValue }) => <RelativeTime value={getValue()} /> },
      { id: 'last_used_at', accessorKey: 'last_used_at', header: t('admin.colLastUsed'), cell: ({ getValue }) => <RelativeTime value={getValue()} /> },
      {
        id: 'actions',
        header: t('app.actions'),
        enableHiding: false,
        cell: ({ row }) => (
          <Button size="sm" variant="danger" disabledReason={denied} onClick={() => setRevokeTarget(row.original)}>
            {t('admin.revokeToken')}
          </Button>
        ),
      },
    ],
    [t, denied],
  );

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-[length:var(--wk-text-base)] font-semibold leading-6">{t('admin.scimTitle')}</h2>
        <Button disabledReason={denied} onClick={() => setOpenCreate(true)}>
          <Plus className="h-4 w-4" aria-hidden="true" />
          {t('admin.createScimToken')}
        </Button>
      </div>
      <DataTable
        tableId="admin.scim-tokens"
        data={query.data?.items ?? []}
        columns={cols}
        isLoading={query.isLoading}
        error={query.error}
        onRetry={() => void query.refetch()}
        onCreate={canManage.allowed ? () => setOpenCreate(true) : undefined}
        createLabel={t('admin.createScimToken')}
      />

      <FormDialog
        open={openCreate}
        onClose={() => setOpenCreate(false)}
        title={t('admin.createScimToken')}
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty}
        onSubmit={onCreate}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('admin.scimTokenName')} error={form.formState.errors.name?.message} required>
          <Input {...form.register('name')} />
        </FormField>
        <FormField
          label={t('admin.scimExpiresOn')}
          description={t('admin.scimExpiresHelp')}
          error={form.formState.errors.expires_on?.message}
          required
        >
          <Input type="date" min={datePlus(1)} max={datePlus(365)} {...form.register('expires_on')} />
        </FormField>
      </FormDialog>

      <Dialog
        open={Boolean(created)}
        onClose={() => setCreated(null)}
        title={t('admin.scimTokenCreatedTitle')}
        description={t('admin.scimTokenCreatedDesc')}
        maxWidthClass="max-w-lg"
        footer={<Button onClick={() => setCreated(null)}>{t('app.close')}</Button>}
      >
        {created?.token && (
          <div className="break-all rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-3">
            <CopyableValue value={created.token} />
          </div>
        )}
      </Dialog>

      <ConfirmDialog
        open={Boolean(revokeTarget)}
        onClose={() => setRevokeTarget(null)}
        onConfirm={async () => {
          if (revokeTarget) await revokeMutation.mutateAsync(revokeTarget);
        }}
        title={t('admin.revokeTokenTitle', { name: revokeTarget?.name ?? '' })}
        description={t('admin.revokeTokenDesc')}
        confirmLabel={t('admin.revokeToken')}
        loading={revokeMutation.isPending}
      />
    </div>
  );
}
