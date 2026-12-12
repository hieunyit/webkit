import React, { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import type { ColumnDef } from '@tanstack/react-table';
import { isApiError, useAuth, usePermission, type Role } from '@hieunyit/webkit-core';
import { Alert, Badge, Button, Dialog, FormField, Input, ListPage } from '@hieunyit/webkit-ui';
import { PAGE_TOKEN_FIELD, pagerProps, useUrlPagination, useUrlState } from '../../../lib/urlState';
import { PermissionPicker } from './PermissionPicker';

const PAGE_SPEC = { page_token: PAGE_TOKEN_FIELD } as const;

export function errorText(err: unknown): string {
  if (isApiError(err)) return err.problem.detail || err.problem.title;
  return err instanceof Error ? err.message : String(err);
}

export function RolesSection({ onOpen }: { onOpen: (id: string) => void }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const canManage = usePermission('role:manage');
  const [openCreate, setOpenCreate] = useState(false);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [perms, setPerms] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [fieldErr, setFieldErr] = useState<{ name?: string; perms?: string }>({});
  const [busy, setBusy] = useState(false);

  const [pg, setPg] = useUrlState(PAGE_SPEC);
  const rolesQuery = useQuery({
    queryKey: ['admin', 'roles', 'list', pg.page_token],
    queryFn: () => api.GET('/roles', { query: { page_token: pg.page_token || undefined } }),
  });
  const pager = useUrlPagination(pg.page_token, setPg, rolesQuery.data?.next_page_token);

  const close = () => {
    setOpenCreate(false);
    setName('');
    setDescription('');
    setPerms([]);
    setError(null);
    setFieldErr({});
  };

  const submit = async () => {
    const fe: typeof fieldErr = {};
    if (!name.trim()) fe.name = t('validation.required', { defaultValue: 'Bắt buộc' });
    if (perms.length === 0) fe.perms = t('admin.rbac.role.needPermission');
    setFieldErr(fe);
    if (fe.name || fe.perms) return;
    setBusy(true);
    setError(null);
    try {
      await api.POST('/roles', {
        body: { name: name.trim(), description: description.trim() || undefined, permissions: perms },
      });
      close();
      await qc.invalidateQueries({ queryKey: ['admin', 'roles'] });
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const columns = useMemo<ColumnDef<Role, any>[]>(
    () => [
      {
        id: 'name',
        accessorKey: 'name',
        header: t('admin.colName'),
        cell: ({ row }) => (
          <button
            type="button"
            className="font-semibold text-[var(--wk-primary)] hover:underline"
            onClick={(e) => {
              e.stopPropagation();
              onOpen(row.original.id);
            }}
          >
            {row.original.name}
          </button>
        ),
      },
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
        cell: ({ getValue }) => (
          <span className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
            {((getValue() as string[]) ?? []).length}
          </span>
        ),
      },
    ],
    [t, onOpen],
  );

  return (
    <>
      <ListPage
        primaryAction={
          <Button
            disabledReason={
              canManage.allowed ? undefined : t('admin.requiresPermission', { permission: 'role:manage' })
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
          ...pagerProps(pager),
          onRowClick: (r) => onOpen(r.id),
        }}
      />
      <Dialog
        open={openCreate}
        onClose={close}
        title={t('admin.createRole')}
        maxWidthClass="max-w-[720px]"
        footer={
          <>
            <Button variant="outline" onClick={close} disabled={busy}>
              {t('app.cancel')}
            </Button>
            <Button onClick={() => void submit()} disabled={busy}>
              {t('app.create')}
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          {error && <Alert variant="danger">{error}</Alert>}
          <FormField label={t('admin.colName')} error={fieldErr.name} required>
            <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} />
          </FormField>
          <FormField label={t('admin.colDescription')}>
            <Input value={description} onChange={(e) => setDescription(e.target.value)} maxLength={500} />
          </FormField>
          <div className="space-y-1.5">
            <div className="text-[length:var(--wk-text-sm)] font-medium">{t('admin.colPermissions')}</div>
            <PermissionPicker value={perms} onChange={setPerms} />
            {fieldErr.perms && <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-danger)]">{fieldErr.perms}</p>}
          </div>
        </div>
      </Dialog>
    </>
  );
}
