import React, { useCallback, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import type { ColumnDef } from '@tanstack/react-table';
import { batchItems, collectPages, defineBulkAction, isApiError, useAuth, usePermission, type RoleBinding } from '@hieunyit/webkit-core';
import { useBulkTable } from '../../../bulk/useBulkTable';
import {
  Alert,
  Badge,
  Button,
  ConfirmDialog,
  CopyableValue,
  FormDialog,
  FormField,
  Input,
  ListPage,
  RelativeTime,
  Select,
  useConflict412,
  versionIfMatch,
} from '@hieunyit/webkit-ui';
import { formatScope, parseScope } from '../../../lib/scope';
import { ScopePicker } from '../../../lib/ScopePicker';
import { DateInput } from '../../../lib/DateInput';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '../../../lib/urlState';
import { errorText } from './RolesSection';
import { toLocalInput } from '../../../lib/formDates';
import { SubjectPicker } from '../../../lib/SubjectPicker';
import { enumLabel } from '../../../lib/enumLabel';
import { usePermissionName } from './permissions';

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

const subjectLabel = (b: RoleBinding) => b.subject_name || `${b.subject_type}:${b.subject_id}`;

/** Hộp thoại tạo mới điều khiển từ hub (nút mở nằm ở header HubPage). */
interface HubCreateProps {
  createOpen: boolean;
  onCreateOpenChange: (open: boolean) => void;
}

export function BindingsSection({ createOpen, onCreateOpenChange }: HubCreateProps) {
  const permissionName = usePermissionName();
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
    page_size: PAGE_SIZE_FIELD,
  });
  const create = createOpen;
  const setCreate = onCreateOpenChange;
  const [editing, setEditing] = useState<RoleBinding | null>(null);
  const [revoking, setRevoking] = useState<RoleBinding | null>(null);
  const [expires, setExpires] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [subjectName, setSubjectName] = useState('');
  // form tạo
  const [cSubject, setCSubject] = useState<SubjectType>('user');
  const [cId, setCId] = useState('');
  const [cRole, setCRole] = useState('');
  const [cScope, setCScope] = useState('');
  const [cExpires, setCExpires] = useState('');

  const scopeFilter = url.bscope.trim();
  const query = useQuery({
    queryKey: ['admin', 'role-bindings', url.bsubject, url.bsid.trim(), url.brole, scopeFilter, url.page_token, url.page_size],
    queryFn: () =>
      api.GET('/role-bindings', {
        query: {
          subject_type: (url.bsubject || undefined) as SubjectType | undefined,
          subject_id: url.bsid.trim() || undefined,
          role_id: url.brole || undefined,
          scope: scopeFilter || undefined,
          page_token: url.page_token || undefined,
          page_size: Number(url.page_size),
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

  // UI-07: sửa hạn binding gửi If-Match theo version của dòng; 412 -> hộp so sánh chuẩn (bản mới tìm lại qua
  // GET /role-bindings lọc theo subject + role, vì spec không có GET theo id).
  const conflict = useConflict412<{ expires_at: string }>({
    loadLatest: async () => {
      const cur = editing;
      const res = cur
        ? await api.GET('/role-bindings', { query: { subject_type: cur.subject_type, subject_id: cur.subject_id, role_id: cur.role_id } })
        : undefined;
      const latest = res?.items.find((b) => b.id === cur?.id);
      if (latest) setEditing(latest);
      return { values: { expires_at: toLocalInput(latest?.expires_at) }, etag: versionIfMatch(latest?.version) };
    },
    onReloadLatest: ({ values }) => {
      setExpires(values.expires_at);
      setError(null);
    },
    fieldLabels: { expires_at: t('admin.rbac.binding.expiresAt') },
  });
  const beginConflictGuard = conflict.begin;
  const openEdit = useCallback(
    (b: RoleBinding) => {
      setEditing(b);
      setExpires(toLocalInput(b.expires_at));
      beginConflictGuard(versionIfMatch(b.version));
      setError(null);
    },
    [beginConflictGuard],
  );
  const saveExpiry = async () => {
    if (!editing) return;
    setBusy(true);
    setError(null);
    try {
      await api.PATCH('/role-bindings/{role_binding_id}', {
        path: { role_binding_id: editing.id },
        ifMatch: conflict.ifMatch ?? ifMatch(editing.id),
        body: { expires_at: expires ? new Date(expires).toISOString() : null },
      } as never);
      setEditing(null);
      await refresh();
    } catch (err) {
      if (await conflict.handle(err, { expires_at: expires })) return;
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
      setError(t('admin.rbac.binding.subjectRoleRequired'));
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

  const reason = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('member:manage') });
  const columns = useMemo<ColumnDef<RoleBinding, any>[]>(
    () => [
      {
        id: 'subject_id',
        accessorKey: 'subject_id',
        header: t('admin.rbac.binding.colSubject'),
        cell: ({ row: { original: b } }) => (
          <div className="min-w-0">
            {b.subject_name ? <span className="block font-semibold [overflow-wrap:anywhere]" title={b.subject_id}>{b.subject_name}</span> : <CopyableValue value={b.subject_id} />}
            <span className="mt-1 block text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] md:hidden [overflow-wrap:anywhere]">
              {enumLabel(t, 'subjectType', b.subject_type)} · {roleNames.get(b.role_id) ?? b.role_id}
              {b.scope && ` · ${b.scope.name || formatScope(b.scope)}`}
            </span>
            {b.expires_at && <span className="block text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] md:hidden"><RelativeTime value={b.expires_at} /></span>}
          </div>
        ),
      },
      {
        id: 'subject_type',
        accessorKey: 'subject_type',
        header: t('admin.colSubjectType'),
        meta: { nowrap: true, hideOnMobile: true },
        cell: ({ getValue }) => <Badge>{enumLabel(t, 'subjectType', String(getValue()))}</Badge>,
      },
      {
        id: 'role_id',
        accessorKey: 'role_id',
        header: t('admin.colRole'),
        meta: { hideOnMobile: true },
        cell: ({ row }) => roleNames.get(row.original.role_id) ?? row.original.role_id,
      },
      {
        id: 'scope',
        accessorFn: (b) => formatScope(b.scope),
        header: t('admin.colScope'),
        meta: { hideOnMobile: true },
        cell: ({ getValue, row }) =>
          row.original.scope?.name ? (
            <span title={String(getValue())}>{row.original.scope.name}</span>
          ) : getValue() ? (
            <span className="font-mono text-[length:var(--wk-text-xs)]">{String(getValue())}</span>
          ) : (
            <Badge>{t('admin.scopeGlobal')}</Badge>
          ),
      },
      {
        id: 'expires_at',
        accessorKey: 'expires_at',
        header: t('admin.rbac.colExpires'),
        meta: { nowrap: true, hideOnMobile: true },
        cell: ({ getValue }) => (getValue() ? <RelativeTime value={String(getValue())} /> : <span className="text-[var(--wk-muted-fg)]">{t('admin.rbac.noExpiry')}</span>),
      },
      {
        id: 'actions',
        header: t('admin.rbac.colActions'),
        meta: { nowrap: true },
        enableSorting: false,
        cell: ({ row }) => (
          <div className="flex flex-col gap-1 sm:flex-row">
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
    [t, roleNames, reason, openEdit],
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
    getRowLabel: (b) => `${subjectLabel(b)} → ${roleNames.get(b.role_id) ?? b.role_id}`,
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
        filters={[
          {
            key: 'subject',
            label: t('admin.rbac.binding.filterSubjectType'),
            value: url.bsubject,
            options: SUBJECTS.map((s) => ({ value: s, label: enumLabel(t, 'subjectType', s) })),
            // Đổi loại chủ thể thì người/nhóm đang lọc không còn đúng loại.
            onChange: (v) => setUrl({ bsubject: v, bsid: '' }),
          },
          {
            key: 'role',
            label: t('admin.rbac.binding.filterRole'),
            value: url.brole,
            valueLabel: url.brole ? (roles.data?.items.find((r) => r.id === url.brole)?.name ?? url.brole) : undefined,
            options: (roles.data?.items ?? []).map((r) => ({ value: r.id, label: r.name })),
            onChange: (v) => setUrl({ brole: v }),
          },
        ]}
        filterChips={
          url.bsid
            ? [
                {
                  key: 'subject-id',
                  label: t('admin.rbac.binding.colSubject'),
                  value: subjectName || (query.data?.items.find((b) => b.subject_id === url.bsid)?.subject_name ?? url.bsid),
                  onRemove: () => setUrl({ bsid: '' }),
                },
              ]
            : []
        }
        onClearAllFilters={() => setUrl({ bsubject: '', bsid: '', brole: '', bscope: '' })}
        filterControls={
          <>
            {!url.bsid && (
              <div className="w-full min-w-0 sm:w-60">
                <SubjectPicker
                  kind={(url.bsubject || 'user') as SubjectType}
                  value=""
                  aria-label={t('admin.rbac.binding.filterSubject')}
                  onChange={(id, opt) => {
                    setSubjectName(opt?.label ?? '');
                    setUrl({ bsid: id, bsubject: url.bsubject || 'user' });
                  }}
                />
              </div>
            )}
            <Input aria-label={t('admin.colScope')} placeholder={t('admin.rbac.binding.filterScope')} className="h-8 w-full min-w-0 sm:w-56" value={url.bscope} onChange={(e) => setUrl({ bscope: e.target.value }, { replace: true })} />
          </>
        }
        tableProps={{
          tableId: 'admin.role-bindings',
          data: query.data?.items ?? [],
          columns,
          enableSelection: true,
          bulkActions: bulk.bulkActions,
          selectionResetKey: [url.bsubject, url.bsid, url.brole, scopeFilter].join('|'),
          getRowLabel: subjectLabel,
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          ...pagerProps(pager),
          ...pageSizeProps(url.page_size, setUrl),
        }}
        hiddenCount={query.data?.hidden_count}
      />
      <FormDialog
        open={create}
        onClose={closeCreate}
        title={t('admin.assignRole')}
        submitLabel={t('app.create')}
        isSubmitting={busy}
        isDirty={Boolean(cId || cRole || cScope || cExpires)}
        onSubmit={(e) => {
          e.preventDefault();
          void submitCreate();
        }}
      >
        {error && <Alert variant="danger">{error}</Alert>}
        <FormField label={t('admin.colSubjectType')}>
          <Select
            value={cSubject}
            onChange={(e) => {
              setCSubject(e.target.value as SubjectType);
              setCId('');
            }}
          >
            <option value="user">{t('admin.users.title')}</option>
            <option value="group">{t('admin.groups.title')}</option>
            <option value="service_account">{t('admin.serviceAccounts.title')}</option>
          </Select>
        </FormField>
        <FormField label={t('admin.colSubjectId')} required>
          <SubjectPicker kind={cSubject} value={cId} onChange={(id) => setCId(id)} disabled={busy} />
        </FormField>
        <FormField label={t('admin.colRole')} required>
          <Select value={cRole} onChange={(e) => setCRole(e.target.value)}>
            <option value="" />
            {roleOptions}
          </Select>
        </FormField>
        <FormField label={t('admin.scopeOptional')}>
          <ScopePicker value={cScope} onChange={setCScope} disabled={busy} />
        </FormField>
        <FormField label={t('admin.rbac.binding.expiresAt')}>
          <DateInput type="datetime-local" chooseDate={t('admin.audit.chooseDateTime')} value={cExpires} onChange={(e) => setCExpires(e.target.value)} />
        </FormField>
      </FormDialog>
      <FormDialog
        open={Boolean(editing)}
        onClose={() => setEditing(null)}
        title={t('admin.rbac.binding.editTitle')}
        submitLabel={t('admin.rbac.binding.save')}
        isSubmitting={busy}
        isDirty={Boolean(editing) && expires !== toLocalInput(editing?.expires_at)}
        conflict={conflict}
        onSubmit={(e) => {
          e.preventDefault();
          void saveExpiry();
        }}
      >
        {error && <Alert variant="danger">{error}</Alert>}
        <FormField label={t('admin.rbac.binding.expiresAt')} description={t('admin.rbac.binding.expiresHint')}>
          <DateInput type="datetime-local" chooseDate={t('admin.audit.chooseDateTime')} value={expires} onChange={(e) => setExpires(e.target.value)} />
        </FormField>
      </FormDialog>
      <ConfirmDialog
        open={Boolean(revoking)}
        onClose={() => setRevoking(null)}
        onConfirm={revoke}
        title={t('admin.rbac.binding.revokeTitle')}
        description={t('admin.rbac.binding.revokeDesc')}
        affectedSummary={error ?? undefined}
        confirmLabel={t('admin.rbac.binding.revoke')}
        loading={busy}
      />
    </>
  );
}
