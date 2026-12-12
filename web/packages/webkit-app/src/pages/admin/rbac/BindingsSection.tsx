import React, { useCallback, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import type { ColumnDef } from '@tanstack/react-table';
import { batchItems, collectPages, defineBulkAction, isApiError, useAuth, usePermission, type RoleBinding } from '@hieunyit/webkit-core';
import { useBulkTable } from '../../../bulk/useBulkTable';
import { Alert, Badge, Button, CopyableValue, Dialog, FormField, Input, ListPage, RelativeTime, Select } from '@hieunyit/webkit-ui';
import { formatScope, parseScope } from '../../../lib/scope';
import { PAGE_TOKEN_FIELD, pagerProps, useUrlPagination, useUrlState } from '../../../lib/urlState';
import { errorText } from './RolesSection';
import { toLocalInput } from '../../../lib/formDates';

const SUBJECTS = ['user', 'group', 'service_account'] as const;
type SubjectType = (typeof SUBJECTS)[number];


/**
 * Spec không có GET /role-bindings/{id} để nạp ETag; nếu client chưa có ETag (từ lúc tạo) thì gửi
 * `If-Match: *` (server chấp nhận) để PATCH/DELETE vẫn đi qua điều kiện bắt buộc.
 */
function useIfMatch() {
  const { api } = useAuth();
  return (id: string) => api.getCachedEtag(`/role-bindings/${id}`) ?? '*';
}

export function BindingsSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const ifMatch = useIfMatch();
  const canManage = usePermission('member:manage');
  const [url, setUrl] = useUrlState({
    bsubject: { default: '', oneOf: ['', ...SUBJECTS] },
    bsid: { default: '' },
    brole: { default: '' },
    bscope: { default: '' },
    page_token: PAGE_TOKEN_FIELD,
  });
  const [create, setCreate] = useState(false);
  const [editing, setEditing] = useState<RoleBinding | null>(null);
  const [revoking, setRevoking] = useState<RoleBinding | null>(null);
  const [expires, setExpires] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  // form tạo
  const [cSubject, setCSubject] = useState<SubjectType>('user');
  const [cId, setCId] = useState('');
  const [cRole, setCRole] = useState('');
  const [cScope, setCScope] = useState('');
  const [cExpires, setCExpires] = useState('');

  const scopeFilter = url.bscope.trim();
  const query = useQuery({
    queryKey: ['admin', 'role-bindings', url.bsubject, url.bsid.trim(), url.brole, scopeFilter, url.page_token],
    queryFn: () =>
      api.GET('/role-bindings', {
        query: {
          subject_type: (url.bsubject || undefined) as SubjectType | undefined,
          subject_id: url.bsid.trim() || undefined,
          role_id: url.brole || undefined,
          scope: scopeFilter || undefined,
          page_token: url.page_token || undefined,
          include_hidden_count: true,
        },
      }),
  });
  const pager = useUrlPagination(url.page_token, setUrl, query.data?.next_page_token);
  const roles = useQuery({ queryKey: ['admin', 'roles'], queryFn: () => api.GET('/roles') });
  const roleNames = useMemo(() => new Map((roles.data?.items ?? []).map((r) => [r.id, r.name])), [roles.data]);

  const refresh = () => qc.invalidateQueries({ queryKey: ['admin', 'role-bindings'] });
  const failText = (err: unknown) =>
    isApiError(err) && (err.status === 412 || err.status === 409 || err.status === 428) ? t('admin.rbac.binding.conflict') : errorText(err);

  const openEdit = (b: RoleBinding) => {
    setEditing(b);
    setExpires(toLocalInput(b.expires_at));
    setError(null);
  };
  const saveExpiry = async () => {
    if (!editing) return;
    setBusy(true);
    setError(null);
    try {
      await api.PATCH('/role-bindings/{role_binding_id}', {
        path: { role_binding_id: editing.id },
        ifMatch: ifMatch(editing.id),
        body: { expires_at: expires ? new Date(expires).toISOString() : null },
      } as never);
      setEditing(null);
      await refresh();
    } catch (err) {
      setError(failText(err));
    } finally {
      setBusy(false);
    }
  };
  const revoke = async () => {
    if (!revoking) return;
    setBusy(true);
    setError(null);
    try {
      await api.DELETE('/role-bindings/{role_binding_id}', {
        path: { role_binding_id: revoking.id },
        ifMatch: ifMatch(revoking.id),
      } as never);
      setRevoking(null);
      await refresh();
    } catch (err) {
      setError(failText(err));
    } finally {
      setBusy(false);
    }
  };
  const closeCreate = () => {
    setCreate(false);
    setCId('');
    setCRole('');
    setCScope('');
    setCExpires('');
    setError(null);
  };
  const submitCreate = async () => {
    setError(null);
    if (!cId.trim() || !cRole) {
      setError(t('validation.required', { defaultValue: 'Bắt buộc' }));
      return;
    }
    const scope = cScope ? parseScope(cScope) : undefined;
    if (scope === null) {
      setError(t('admin.scopeFormat'));
      return;
    }
    setBusy(true);
    try {
      await api.POST('/role-bindings', {
        body: {
          subject_type: cSubject,
          subject_id: cId.trim(),
          role_id: cRole,
          scope,
          expires_at: cExpires ? new Date(cExpires).toISOString() : undefined,
        },
      });
      closeCreate();
      await refresh();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const reason = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: 'member:manage' });
  const columns = useMemo<ColumnDef<RoleBinding, any>[]>(
    () => [
      { id: 'subject_type', accessorKey: 'subject_type', header: t('admin.colSubjectType'), cell: ({ getValue }) => <Badge>{getValue()}</Badge> },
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
        cell: ({ getValue }) =>
          getValue() ? (
            <span className="font-mono text-[length:var(--wk-text-xs)]">{String(getValue())}</span>
          ) : (
            <Badge>{t('admin.scopeGlobal')}</Badge>
          ),
      },
      {
        id: 'expires_at',
        accessorKey: 'expires_at',
        header: t('admin.rbac.colExpires'),
        cell: ({ getValue }) => (getValue() ? <RelativeTime value={String(getValue())} /> : <span className="text-[var(--wk-muted-fg)]">{t('admin.rbac.noExpiry')}</span>),
      },
      {
        id: 'actions',
        header: t('admin.rbac.colActions'),
        enableSorting: false,
        cell: ({ row }) => (
          <div className="flex gap-1">
            <Button size="sm" variant="outline" disabledReason={reason} onClick={() => openEdit(row.original)}>
              {t('admin.rbac.binding.editExpiry')}
            </Button>
            <Button size="sm" variant="danger" disabledReason={reason} onClick={() => { setError(null); setRevoking(row.original); }}>
              {t('admin.rbac.binding.revoke')}
            </Button>
          </div>
        ),
      },
    ],
    [t, roleNames, reason],
  );

  const bindingActions = useMemo(
    () => [
      defineBulkAction<RoleBinding>({
        id: 'revoke',
        label: t('admin.bulk.revokeBindings'),
        permission: 'member:manage',
        variant: 'danger',
        confirm: { description: t('admin.rbac.binding.revokeDesc') },
        run: ({ api: c, idempotencyKey, ...ctx }) => c.POST('/role-bindings:batchDelete', { body: batchItems(ctx), idempotencyKey }),
      }),
    ],
    [t],
  );
  // Thử lại sau lỗi "dữ liệu đã đổi": tải lại binding (version mới) với cùng bộ lọc.
  const loadAllBindings = useCallback(
    (max: number) =>
      collectPages(
        (pageToken) =>
          api.GET('/role-bindings', {
            query: {
              subject_type: (url.bsubject || undefined) as SubjectType | undefined,
              subject_id: url.bsid.trim() || undefined,
              role_id: url.brole || undefined,
              scope: scopeFilter || undefined,
              page_size: 200,
              page_token: pageToken,
            },
          }),
        max,
      ),
    [api, url.bsubject, url.bsid, url.brole, scopeFilter],
  );
  const bulk = useBulkTable<RoleBinding>({
    tableId: 'admin.role-bindings',
    actions: bindingActions,
    loadAll: loadAllBindings,
    getRowLabel: (b) => `${b.subject_type}:${b.subject_id} → ${roleNames.get(b.role_id) ?? b.role_id}`,
    onDone: () => void refresh(),
  });

  const roleOptions = (roles.data?.items ?? []).map((r) => (
    <option key={r.id} value={r.id}>
      {r.name}
    </option>
  ));

  return (
    <>
      {bulk.element}
      <ListPage
        primaryAction={
          <Button disabledReason={reason} onClick={() => setCreate(true)}>
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('admin.assignRole')}
          </Button>
        }
        filterControls={
          <>
            <Select aria-label={t('admin.rbac.binding.filterSubjectType')} className="w-40" value={url.bsubject} onChange={(e) => setUrl({ bsubject: e.target.value })}>
              <option value="">{t('admin.rbac.binding.allSubjects')}</option>
              {SUBJECTS.map((s) => (
                <option key={s} value={s}>
                  {s}
                </option>
              ))}
            </Select>
            <Input aria-label={t('admin.rbac.binding.filterSubjectId')} placeholder={t('admin.rbac.binding.filterSubjectId')} className="w-44" value={url.bsid} onChange={(e) => setUrl({ bsid: e.target.value }, { replace: true })} />
            <Select aria-label={t('admin.rbac.binding.filterRole')} className="w-44" value={url.brole} onChange={(e) => setUrl({ brole: e.target.value })}>
              <option value="">{t('admin.rbac.binding.allRoles')}</option>
              {roleOptions}
            </Select>
            <Input aria-label={t('admin.colScope')} placeholder={t('admin.rbac.binding.filterScope')} className="w-56" value={url.bscope} onChange={(e) => setUrl({ bscope: e.target.value }, { replace: true })} />
          </>
        }
        tableProps={{
          tableId: 'admin.role-bindings',
          data: query.data?.items ?? [],
          columns,
          enableSelection: true,
          bulkActions: bulk.bulkActions,
          selectionResetKey: [url.bsubject, url.bsid, url.brole, scopeFilter].join('|'),
          getRowLabel: (b: RoleBinding) => `${b.subject_type}:${b.subject_id}`,
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          ...pagerProps(pager),
        }}
        hiddenCount={query.data?.hidden_count}
      />
      <Dialog
        open={create}
        onClose={closeCreate}
        title={t('admin.assignRole')}
        footer={
          <>
            <Button variant="outline" onClick={closeCreate} disabled={busy}>
              {t('app.cancel')}
            </Button>
            <Button onClick={() => void submitCreate()} disabled={busy}>
              {t('app.create')}
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          {error && <Alert variant="danger">{error}</Alert>}
          <FormField label={t('admin.colSubjectType')}>
            <Select value={cSubject} onChange={(e) => setCSubject(e.target.value as SubjectType)}>
              <option value="user">{t('admin.users.title')}</option>
              <option value="group">{t('admin.groups.title')}</option>
              <option value="service_account">{t('admin.serviceAccounts.title')}</option>
            </Select>
          </FormField>
          <FormField label={t('admin.colSubjectId')} required>
            <Input value={cId} onChange={(e) => setCId(e.target.value)} />
          </FormField>
          <FormField label={t('admin.colRole')} required>
            <Select value={cRole} onChange={(e) => setCRole(e.target.value)}>
              <option value="" />
              {roleOptions}
            </Select>
          </FormField>
          <FormField label={t('admin.scopeOptional')}>
            <Input value={cScope} onChange={(e) => setCScope(e.target.value)} />
          </FormField>
          <FormField label={t('admin.rbac.binding.expiresAt')}>
            <Input type="datetime-local" value={cExpires} onChange={(e) => setCExpires(e.target.value)} />
          </FormField>
        </div>
      </Dialog>
      <Dialog
        open={Boolean(editing)}
        onClose={() => setEditing(null)}
        title={t('admin.rbac.binding.editTitle')}
        footer={
          <>
            <Button variant="outline" onClick={() => setEditing(null)} disabled={busy}>
              {t('app.cancel')}
            </Button>
            <Button onClick={() => void saveExpiry()} disabled={busy}>
              {t('admin.rbac.binding.save')}
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          {error && <Alert variant="danger">{error}</Alert>}
          <FormField label={t('admin.rbac.binding.expiresAt')}>
            <Input type="datetime-local" value={expires} onChange={(e) => setExpires(e.target.value)} />
          </FormField>
          <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('admin.rbac.binding.expiresHint')}</p>
        </div>
      </Dialog>
      <Dialog
        open={Boolean(revoking)}
        onClose={() => setRevoking(null)}
        title={t('admin.rbac.binding.revokeTitle')}
        description={t('admin.rbac.binding.revokeDesc')}
        footer={
          <>
            <Button variant="outline" onClick={() => setRevoking(null)} disabled={busy}>
              {t('app.cancel')}
            </Button>
            <Button variant="danger" onClick={() => void revoke()} disabled={busy}>
              {t('admin.rbac.binding.revoke')}
            </Button>
          </>
        }
      >
        {error && <Alert variant="danger">{error}</Alert>}
      </Dialog>
    </>
  );
}
