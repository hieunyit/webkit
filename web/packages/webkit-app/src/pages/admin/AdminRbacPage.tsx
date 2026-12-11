import { useUrlState } from '../../lib/urlState';
import { formatScope, parseScope } from '../../lib/scope';
import React, { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { z } from 'zod';
import type { ColumnDef } from '@tanstack/react-table';
import {
  useAuth,
  usePermission,
  type Role,
  type RoleBinding,
} from '@hieuny/webkit-core';
import {
  Badge,
  Button,
  CopyableValue,
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  ListPage,
  Select,
  Tabs,
  applyProblemErrorsToForm,
  useWebkitForm,
} from '@hieuny/webkit-ui';

const roleSchema = z.object({
  name: z.string().min(1),
  description: z.string().optional(),
  permissionsText: z.string().min(1),
});

const bindingSchema = z.object({
  subject_type: z.enum(['user', 'group', 'service_account']),
  subject_id: z.string().min(1),
  role_id: z.string().min(1),
  scope: z.string().optional(),
});

function RolesSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const canManage = usePermission('role:manage');
  const [openCreate, setOpenCreate] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);

  const rolesQuery = useQuery({
    queryKey: ['admin', 'roles'],
    queryFn: () => api.GET('/roles'),
  });

  const form = useWebkitForm(roleSchema, {
    defaultValues: { name: '', description: '', permissionsText: '' },
  });

  const onCreate = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      const permissions = values.permissionsText
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
      await api.POST('/roles', {
        body: {
          name: values.name,
          description: values.description || undefined,
          permissions,
        },
      });
      setOpenCreate(false);
      form.reset();
      await qc.invalidateQueries({ queryKey: ['admin', 'roles'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'description']));
    }
  });

  const columns = useMemo<ColumnDef<Role, any>[]>(
    () => [
      { id: 'name', accessorKey: 'name', header: t('admin.colName') },
      { id: 'description', accessorKey: 'description', header: t('admin.colDescription') },
      {
        id: 'is_system',
        accessorKey: 'is_system',
        header: t('admin.colType'),
        cell: ({ getValue }) => (
          <Badge variant={getValue() ? 'primary' : 'default'}>
            {getValue() ? t('admin.typeSystem') : t('admin.typeCustom')}
          </Badge>
        ),
      },
      {
        id: 'permissions',
        accessorKey: 'permissions',
        header: t('admin.colPermissions'),
        cell: ({ getValue }) => {
          const list = (getValue() as string[]) ?? [];
          return <span className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{list.length}</span>;
        },
      },
    ],
    [t],
  );

  return (
    <>
      <ListPage
        primaryAction={
          <Button
            disabledReason={
              canManage.allowed
                ? undefined
                : t('admin.requiresPermission', { permission: 'role:manage' })
            }
            onClick={() => setOpenCreate(true)}
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('admin.createRole')}
          </Button>
        }
        tableProps={{
          tableId: 'admin.roles',
          data: rolesQuery.data?.items ?? [],
          columns,
          isLoading: rolesQuery.isLoading,
          error: rolesQuery.error,
          onRetry: () => void rolesQuery.refetch(),
        }}
      />
      <FormDialog
        open={openCreate}
        onClose={() => setOpenCreate(false)}
        title={t('admin.createRole')}
        isSubmitting={form.formState.isSubmitting}
        onSubmit={onCreate}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('admin.colName')} error={form.formState.errors.name?.message} required>
          <Input {...form.register('name')} />
        </FormField>
        <FormField label={t('admin.colDescription')}>
          <Input {...form.register('description')} />
        </FormField>
        <FormField
          label={t('admin.permissionsHint')}
          error={form.formState.errors.permissionsText?.message}
          required
        >
          <Input placeholder="user:manage, audit:read" {...form.register('permissionsText')} />
        </FormField>
      </FormDialog>
    </>
  );
}

function RoleBindingsSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const canManage = usePermission('member:manage');
  const [openCreate, setOpenCreate] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);

  const bindingsQuery = useQuery({
    queryKey: ['admin', 'role-bindings'],
    queryFn: () => api.GET('/role-bindings'),
  });
  const rolesLookup = useQuery({ queryKey: ['admin', 'roles'], queryFn: () => api.GET('/roles') });
  const roleNames = useMemo(
    () => new Map((rolesLookup.data?.items ?? []).map((r) => [r.id, r.name])),
    [rolesLookup.data],
  );

  const form = useWebkitForm(bindingSchema, {
    defaultValues: { subject_type: 'user', subject_id: '', role_id: '', scope: '' },
  });

  const onCreate = form.handleSubmit(async (values) => {
    setErrors([]);
    const scope = values.scope ? parseScope(values.scope) : undefined;
    if (scope === null) {
      form.setError('scope', { message: t('admin.scopeFormat') });
      return;
    }
    try {
      await api.POST('/role-bindings', {
        body: {
          subject_type: values.subject_type,
          subject_id: values.subject_id,
          role_id: values.role_id,
          scope,
        },
      });
      setOpenCreate(false);
      form.reset();
      await qc.invalidateQueries({ queryKey: ['admin', 'role-bindings'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['subject_id', 'role_id', 'scope']));
    }
  });

  const columns = useMemo<ColumnDef<RoleBinding, any>[]>(
    () => [
      {
        id: 'subject_type',
        accessorKey: 'subject_type',
        header: t('admin.colSubjectType'),
        cell: ({ getValue }) => <Badge>{getValue()}</Badge>,
      },
      {
        id: 'subject_id',
        accessorKey: 'subject_id',
        header: t('admin.colSubjectId'),
        cell: ({ getValue }) => <CopyableValue value={String(getValue())} />,
      },
      {
        id: 'role_id',
        accessorKey: 'role_id',
        header: t('admin.colRole'),
        cell: ({ row }) => <span className="font-semibold">{roleNames.get(row.original.role_id) ?? row.original.role_id}</span>,
      },
      {
        id: 'scope',
        accessorFn: (b) => formatScope(b.scope),
        header: t('admin.colScope'),
        cell: ({ getValue }) => (
          getValue() ? (
            <span className="font-mono text-[length:var(--wk-text-xs)]">{String(getValue())}</span>
          ) : (
            <Badge>{t('admin.scopeGlobal')}</Badge>
          )
        ),
      },
    ],
    [t, roleNames],
  );

  return (
    <>
      <ListPage
        primaryAction={
          <Button
            disabledReason={
              canManage.allowed
                ? undefined
                : t('admin.requiresPermission', { permission: 'member:manage' })
            }
            onClick={() => setOpenCreate(true)}
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('admin.assignRole')}
          </Button>
        }
        tableProps={{
          tableId: 'admin.role-bindings',
          data: bindingsQuery.data?.items ?? [],
          columns,
          isLoading: bindingsQuery.isLoading,
          error: bindingsQuery.error,
          onRetry: () => void bindingsQuery.refetch(),
        }}
      />
      <FormDialog
        open={openCreate}
        onClose={() => setOpenCreate(false)}
        title={t('admin.assignRole')}
        isSubmitting={form.formState.isSubmitting}
        onSubmit={onCreate}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('admin.colSubjectType')}>
          <Select {...form.register('subject_type')}>
            <option value="user">{t('admin.users')}</option>
            <option value="group">{t('admin.groups')}</option>
            <option value="service_account">{t('admin.serviceAccounts')}</option>
          </Select>
        </FormField>
        <FormField label={t('admin.colSubjectId')} error={form.formState.errors.subject_id?.message} required>
          <Input {...form.register('subject_id')} />
        </FormField>
        <FormField label={t('admin.colRole')} error={form.formState.errors.role_id?.message} required>
          <Input {...form.register('role_id')} />
        </FormField>
        <FormField label={t('admin.scopeOptional')}>
          <Input {...form.register('scope')} />
        </FormField>
      </FormDialog>
    </>
  );
}

export default function AdminRbacPage() {
  const { t } = useTranslation('core');
  const [urlState, setUrl] = useUrlState({ tab: { default: 'roles', oneOf: ['roles', 'bindings'] } });
  return (
    <div className="space-y-4">
      <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
        {t('admin.rbacTitle')}
      </h1>
      <Tabs
        activeId={urlState.tab}
        onChange={(id) => setUrl({ tab: id }, { reset: true })}
        tabs={[
          { id: 'roles', label: t('admin.roles'), content: <RolesSection /> },
          { id: 'bindings', label: t('admin.roleBindings'), content: <RoleBindingsSection /> },
        ]}
      />
    </div>
  );
}
