import React, { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import type { ColumnDef } from '@tanstack/react-table';
import { errorText as coreErrorText, useAuth, type Role } from '@hieunyit/webkit-core';
import { Alert, Badge, FormDialog, FormField, Input, ListPage } from '@hieunyit/webkit-ui';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '../../../lib/urlState';
import { PermissionPicker } from './PermissionPicker';
import { useRoleDescription } from './permissions';

const PAGE_SPEC = { page_token: PAGE_TOKEN_FIELD, page_size: PAGE_SIZE_FIELD } as const;

/** O2: thông điệp lỗi đã dịch theo `code` (không dùng `detail` tiếng Anh của server làm thông điệp chính). */
export function errorText(err: unknown): string {
  return coreErrorText(err);
}

export function RolesSection({
  onOpen,
  createOpen,
  onCreateOpenChange,
}: {
  onOpen: (id: string) => void;
  /** Hộp thoại "Tạo vai trò" điều khiển từ hub (nút ở header HubPage). */
  createOpen: boolean;
  onCreateOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const roleDescription = useRoleDescription();
  const openCreate = createOpen;
  const setOpenCreate = onCreateOpenChange;
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [perms, setPerms] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [fieldErr, setFieldErr] = useState<{ name?: string; perms?: string }>({});
  const [busy, setBusy] = useState(false);

  const [pg, setPg] = useUrlState(PAGE_SPEC);
  const rolesQuery = useQuery({
    queryKey: ['admin', 'roles', 'list', pg.page_token, pg.page_size],
    queryFn: () => api.GET('/roles', { query: { page_token: pg.page_token || undefined, page_size: Number(pg.page_size) } }),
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
    if (!name.trim()) fe.name = t('validation.required');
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
          <div className="space-y-1 [overflow-wrap:anywhere]">
            <button
              type="button"
              className="text-left font-semibold text-[var(--wk-primary)] hover:underline"
              onClick={(e) => {
                e.stopPropagation();
                onOpen(row.original.id);
              }}
            >
              {row.original.name}
            </button>
            <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] md:hidden">
              {t('admin.colDescription')} · {roleDescription(row.original) || '—'}
            </p>
          </div>
        ),
      },
      {
        id: 'description',
        meta: { hideOnMobile: true },
        accessorFn: (r) => roleDescription(r),
        header: t('admin.colDescription'),
        cell: ({ row }) => roleDescription(row.original) || '—',
      },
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
        cell: ({ row }) => {
          const perms = row.original.permissions ?? [];
          // super_admin holds every permission by its code, not through role_permissions, so a count is misleading.
          if (row.original.code === 'super_admin' || perms.includes('*')) {
            return <Badge variant="primary">{t('admin.allPermissions')}</Badge>;
          }
          return <span className="tabular-nums text-[var(--wk-fg)]">{perms.length}</span>;
        },
      },
    ],
    [t, onOpen, roleDescription],
  );

  return (
    <>
      <ListPage
        tableProps={{
          tableId: 'admin.roles',
          data: rolesQuery.data?.items ?? [],
          columns,
          isLoading: rolesQuery.isLoading,
          error: rolesQuery.error,
          onRetry: () => void rolesQuery.refetch(),
          ...pagerProps(pager),
          ...pageSizeProps(pg.page_size, setPg),
          onRowClick: (r) => onOpen(r.id),
        }}
      />
      <FormDialog
        open={openCreate}
        onClose={close}
        title={t('admin.createRole')}
        maxWidthClass="max-w-4xl"
        isSubmitting={busy}
        isDirty={Boolean(name.trim() || description.trim() || perms.length > 0)}
        submitLabel={t('app.create')}
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        {error && <Alert variant="danger">{error}</Alert>}
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <FormField label={t('admin.colName')} error={fieldErr.name} required>
            <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} />
          </FormField>
          <FormField label={t('admin.colDescription')}>
            <Input value={description} onChange={(e) => setDescription(e.target.value)} maxLength={500} />
          </FormField>
        </div>
        <div className="space-y-2">
          <div className="text-[length:var(--wk-text-sm)] font-medium text-[var(--wk-fg)]">{t('admin.colPermissions')}</div>
          <PermissionPicker value={perms} onChange={setPerms} />
          {fieldErr.perms && <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-danger)]">{fieldErr.perms}</p>}
        </div>
      </FormDialog>
    </>
  );
}
