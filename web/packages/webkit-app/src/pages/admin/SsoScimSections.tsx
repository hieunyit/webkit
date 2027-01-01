import React, { useCallback, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { datePlus } from '../../lib/formDates';
import { DateInput } from '../../lib/DateInput';
import { SubjectPicker } from '../../lib/SubjectPicker';
import { useLocalPagination } from '../../lib/urlState';
import { z } from 'zod';
import type { ColumnDef } from '@tanstack/react-table';
import {
  collectPages,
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
  Dialog,
  FormDialog,
  ListPage,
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
import { usePermissionName } from './rbac/permissions';

// Schema sinh từ OpenAPI (POST /sso-group-mappings, /scim-tokens); expires_on (ngày) là trường chỉ có ở UI.
const mappingSchema = CreateSsoGroupMappingBodySchema.extend({
  provider_id: CreateSsoGroupMappingBodySchema.shape.provider_id.min(1),
});

const scimSchema = CreateScimTokenBodySchema.pick({ name: true }).extend({ expires_on: z.string().min(1) });

/** SSO: danh sách IdP (chỉ đọc, có kiểm tra kết nối) và CRUD ánh xạ nhóm IdP -> nhóm nội bộ. */
/** Hộp thoại tạo mới điều khiển từ hub (nút mở ở header HubPage). */
interface HubCreateProps {
  createOpen: boolean;
  onCreateOpenChange: (open: boolean) => void;
}

export function SsoSection() {
  const permissionName = usePermissionName();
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
  const [mappingToken, setMappingToken] = useState('');

  const providersQuery = useQuery({
    queryKey: ['admin', 'sso-providers'],
    queryFn: async () => (await collectPages(
      (page_token) => api.GET('/sso-providers', { query: { page_token, page_size: 200 } }),
      Infinity,
    )).rows,
    enabled: canSystem.allowed,
  });
  // A group manager can enter an IdP identifier without system permissions.
  const noProviders = canSystem.allowed && providersQuery.isSuccess && providersQuery.data.length === 0;
  const canCreateMapping = canGroup.allowed && (
    !canSystem.allowed || (providersQuery.isSuccess && providersQuery.data.length > 0)
  );
  const mappingsQuery = useQuery({
    queryKey: ['admin', 'sso-group-mappings', mappingToken],
    queryFn: () => api.GET('/sso-group-mappings', { query: { page_token: mappingToken || undefined } }),
    enabled: canGroup.allowed,
  });
  const mappingPager = useLocalPagination(mappingToken, setMappingToken, mappingsQuery.data?.next_page_token);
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
      setMappingToken('');
      toast({ title: t('admin.mappingDeleted'), tone: 'success' });
      void qc.invalidateQueries({ queryKey: ['admin', 'sso-group-mappings'] });
    },
  });

  const onCreate = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.POST('/sso-group-mappings', { body: values, idempotencyKey: idem.key });
      setOpenCreate(false);
      setMappingToken('');
      form.reset();
      toast({ title: t('admin.mappingCreated'), tone: 'success' });
      await qc.invalidateQueries({ queryKey: ['admin', 'sso-group-mappings'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['provider_id', 'idp_group', 'group_id']));
    }
  });

  const statusLabel = useCallback(
    (s: string) =>
      s === 'ok'
        ? t('admin.ssoStatusOk')
        : s === 'discovery_failed'
          ? t('admin.ssoStatusDiscoveryFailed')
          : t('admin.ssoStatusJwksFailed'),
    [t],
  );

  const { mutate: testProvider, isPending: testPending } = testMutation;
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
            disabled={testPending}
            onClick={() => testProvider(row.original.id)}
          >
            {t('admin.testConnection')}
          </Button>
        ),
      },
    ],
    [t, statusLabel, testProvider, testPending],
  );

  const providerName = useCallback(
    (id: string) => providersQuery.data?.find((p) => p.id === id)?.name ?? id,
    [providersQuery.data],
  );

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
              canGroup.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('group:manage') })
            }
            onClick={() => setDeleteTarget(row.original)}
          >
            {t('admin.deleteMapping')}
          </Button>
        ),
      },
    ],
    [t, canGroup.allowed, providerName, groupNames, permissionName],
  );

  return (
    <div className="space-y-6">
      {canSystem.allowed && (
        <div className="space-y-3">
          <Alert variant="info">{t(noProviders ? 'admin.ssoSetupRequired' : 'admin.ssoProvidersNote')}</Alert>
          {!noProviders && <ListPage
            headingLevel={2}
            title={t('admin.ssoProvidersTitle')}
            tableProps={{
              tableId: 'admin.sso-providers',
              data: providersQuery.data ?? [],
              clientSide: true,
              columns: providerCols,
              isLoading: providersQuery.isLoading,
              error: providersQuery.error,
              onRetry: () => void providersQuery.refetch(),
            }}
          />}
        </div>
      )}
      {canGroup.allowed && <ListPage
        headingLevel={2}
        title={t('admin.mappingsTitle')}
        description={t('admin.ssoMappingsHelp')}
        primaryAction={canCreateMapping ? (
          <Button onClick={() => setOpenCreate(true)}>
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('admin.addMapping')}
          </Button>
        ) : undefined}
        tableProps={{
          tableId: 'admin.sso-mappings',
          data: mappingsQuery.data?.items ?? [],
          columns: mappingCols,
          isLoading: mappingsQuery.isLoading,
          error: mappingsQuery.error,
          onRetry: () => void mappingsQuery.refetch(),
          emptyTitle: t('admin.ssoMappingsEmpty'),
          ...mappingPager,
        }}
      />}

      <FormDialog
        open={openCreate && canCreateMapping}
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
              {(providersQuery.data ?? []).map((p) => (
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
          <SubjectPicker
            kind="group"
            value={form.watch('group_id')}
            onChange={(id) => form.setValue('group_id', id, { shouldDirty: true, shouldValidate: true })}
          />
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
export function ScimSection({ createOpen, onCreateOpenChange }: HubCreateProps) {
  const permissionName = usePermissionName();
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canManage = usePermission('system:manage');
  const openCreate = createOpen;
  const setOpenCreate = onCreateOpenChange;
  const [created, setCreated] = useState<ScimTokenCreated | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<ScimToken | null>(null);
  const [errors, setErrors] = useState<string[]>([]);
  const idem = useIdempotencyKey(openCreate);
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('system:manage') });
  const [token, setToken] = useState('');

  const query = useQuery({
    queryKey: ['admin', 'scim-tokens', token],
    queryFn: () => api.GET('/scim-tokens', { query: { page_token: token || undefined } }),
    enabled: canManage.allowed,
  });
  const pager = useLocalPagination(token, setToken, query.data?.next_page_token);

  const form = useWebkitForm(scimSchema, { defaultValues: { name: '', expires_on: datePlus(90) } });

  const revokeMutation = useMutation({
    mutationFn: (tok: ScimToken) => api.DELETE('/scim-tokens/{token_id}', { path: { token_id: tok.id } }),
    onSuccess: () => {
      setRevokeTarget(null);
      setToken('');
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
      setToken('');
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
      <ListPage
        tableProps={{
          tableId: 'admin.scim-tokens',
          data: query.data?.items ?? [],
          columns: cols,
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          onCreate: canManage.allowed ? () => setOpenCreate(true) : undefined,
          createLabel: t('admin.createScimToken'),
          ...pager,
        }}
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
          <DateInput type="date" chooseDate={t('admin.audit.chooseDate')} min={datePlus(1)} max={datePlus(365)} {...form.register('expires_on')} />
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
          <div className="min-w-0 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] p-3 [overflow-wrap:anywhere]">
            <CopyableValue value={created.token} full className="break-all text-[length:var(--wk-text-sm)]" />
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
