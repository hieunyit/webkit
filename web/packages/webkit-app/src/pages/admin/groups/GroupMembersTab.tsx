import React, { useCallback, useMemo, useState } from 'react';
import type { ColumnDef } from '@tanstack/react-table';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { defineBulkAction, errorText, isApiError, useAuth, usePermission, type GroupMember } from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  DataTable,
  FormDialog,
  FormField,
  Input,
  RelativeTime,
  useToast,
} from '@hieunyit/webkit-ui';
import { useBulkTable } from '../../../bulk/useBulkTable';
import { freshGroupIfMatch } from '../../../lib/concurrency';
import { DateInput } from '../../../lib/DateInput';
import { toIso, toLocalInput } from '../../../lib/formDates';
import { enumLabel } from '../../../lib/enumLabel';
import { usePermissionName } from '../rbac/permissions';

/** Hộp thoại thêm thành viên: tìm user (GET /users?q=), chọn một, đặt hạn tuỳ chọn. 403 (chặn leo thang quyền) hiện rõ trong hộp thoại. */
type PickedUser = { id: string; name: string; email: string };

/**
 * Chọn MỘT người: POST đơn lẻ (lỗi 403 chặn leo thang hiện ngay trong hộp thoại).
 * Chọn NHIỀU người: giao cho `onAddMany` (POST :batchAdd, có tiến độ và kết quả từng dòng).
 */
function AddMemberDialog({
  groupId,
  open,
  onClose,
  onAddMany,
}: {
  groupId: string;
  open: boolean;
  onClose: () => void;
  onAddMany: (users: PickedUser[], expiresAt?: string) => void;
}) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [q, setQ] = useState('');
  const [picked, setPicked] = useState<PickedUser[]>([]);
  const [expires, setExpires] = useState('');
  const [error, setError] = useState<{ status: number; message: string } | null>(null);
  const [busy, setBusy] = useState(false);

  const search = useQuery({
    queryKey: ['admin', 'groups', groupId, 'user-search', q],
    enabled: open && q.trim().length >= 2,
    queryFn: () => api.GET('/users', { query: { q: q.trim(), page_size: 8 } }),
  });
  const results = ((search.data?.items ?? []) as PickedUser[]).filter((u) => !picked.some((p) => p.id === u.id));

  const reset = () => {
    setQ('');
    setPicked([]);
    setExpires('');
    setError(null);
  };
  const close = () => {
    reset();
    onClose();
  };
  const submit = async () => {
    if (picked.length === 0) return;
    if (picked.length > 1) {
      const users = picked;
      const exp = expires ? toIso(expires) : undefined;
      close();
      onAddMany(users, exp);
      return;
    }
    const one = picked[0]!;
    setError(null);
    setBusy(true);
    try {
      await api.POST('/groups/{group_id}/members', {
        path: { group_id: groupId },
        body: { user_id: one.id, ...(expires ? { expires_at: toIso(expires) } : {}) },
        idempotencyKey: crypto.randomUUID(),
      });
      toast({ title: t('admin.groups.member.added'), tone: 'success' });
      close();
      await qc.invalidateQueries({ queryKey: ['admin', 'groups'] });
    } catch (err) {
      if (isApiError(err)) setError({ status: err.status, message: errorText(err, t) });
      else setError({ status: 0, message: String(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <FormDialog
      open={open}
      onClose={close}
      title={t('admin.groups.member.addTitle')}
      maxWidthClass="max-w-lg"
      isSubmitting={busy}
      isDirty={picked.length > 0 || q.trim() !== '' || expires !== ''}
      submitDisabled={picked.length === 0}
      submitLabel={picked.length > 1 ? t('admin.bulk.addSelected', { count: picked.length }) : t('admin.groups.member.add')}
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <div className="space-y-4">
        {error && (
          <Alert variant="danger" role="alert" data-testid="wk-add-member-error">
            {error.status === 403 && <span className="font-semibold">{t('admin.groups.member.escalationTitle')} </span>}
            {error.message}
          </Alert>
        )}
        <FormField label={t('admin.groups.member.searchUser')} description={t('admin.groups.member.searchHelp')}>
          <Input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder={t('admin.groups.member.searchPlaceholder')}
            onKeyDown={(e) => {
              // Enter trong ô tìm: chọn kết quả đầu (nếu có), chưa gửi form; Enter lần nữa ở ô khác mới gửi.
              if (e.key !== 'Enter') return;
              const first = results[0];
              if (q.trim() !== '' && (first || picked.length === 0)) {
                e.preventDefault();
                if (first) {
                  setPicked((p) => [...p, first]);
                  setQ('');
                }
              }
            }}
          />
        </FormField>
        {picked.length > 0 && (
          <ul aria-label={t('admin.bulk.picked', { count: picked.length })} className="space-y-1">
            {picked.map((u) => (
              <li
                key={u.id}
                className="flex items-center justify-between gap-3 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] px-3 py-2 text-[length:var(--wk-text-sm)]"
              >
                <span>
                  <span className="font-semibold">{u.name}</span>{' '}
                  <span className="text-[var(--wk-muted-fg)]">{u.email}</span>
                </span>
                <Button size="sm" variant="ghost" onClick={() => setPicked((p) => p.filter((x) => x.id !== u.id))}>
                  {t('admin.groups.member.remove')}
                </Button>
              </li>
            ))}
          </ul>
        )}
        {q.trim().length >= 2 && (
            <ul role="listbox" aria-multiselectable="true" aria-label={t('admin.groups.member.searchUser')} className="divide-y divide-[var(--wk-border)] rounded-[var(--wk-r-2)] border border-[var(--wk-border)]">
              {search.isLoading && <li className="px-3 py-2 text-[var(--wk-muted-fg)]">{t('app.loading')}</li>}
              {!search.isLoading && results.length === 0 && (
                <li className="px-3 py-2 text-[var(--wk-muted-fg)]">{t('admin.groups.member.noResults')}</li>
              )}
              {results.map((u) => (
                <li key={u.id} role="option" aria-selected={false}>
                  <button
                    type="button"
                    className="flex w-full flex-col px-3 py-2 text-left text-[length:var(--wk-text-sm)] hover:bg-[var(--wk-subtle)]"
                    onClick={() => setPicked((p) => [...p, u])}
                  >
                    <span className="font-semibold">{u.name}</span>
                    <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{u.email}</span>
                  </button>
                </li>
              ))}
            </ul>
        )}
        <FormField label={t('admin.groups.member.expiresAt')} description={t('admin.groups.member.expiresHelp')}>
          <DateInput type="datetime-local" chooseDate={t('admin.audit.chooseDateTime')} value={expires} onChange={(e) => setExpires(e.target.value)} />
        </FormField>
      </div>
    </FormDialog>
  );
}

/** Hộp thoại sửa hạn thành viên: PATCH (If-Match = version nhóm); để trống = bỏ hạn (null). */
function EditExpiryDialog({ groupId, member, onClose }: { groupId: string; member: GroupMember | null; onClose: () => void }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [value, setValue] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  React.useEffect(() => {
    setValue(toLocalInput(member?.expires_at));
    setError(null);
  }, [member]);
  const save = async () => {
    if (!member) return;
    setBusy(true);
    setError(null);
    try {
      const ifMatch = await freshGroupIfMatch(api, groupId);
      await api.PATCH('/groups/{group_id}/members/{user_id}', {
        path: { group_id: groupId, user_id: member.user.id },
        body: { expires_at: value ? (toIso(value) ?? null) : null },
        ifMatch,
      });
      toast({ title: t('admin.groups.member.expiryUpdated'), tone: 'success' });
      onClose();
      await qc.invalidateQueries({ queryKey: ['admin', 'groups'] });
    } catch (err) {
      setError(errorText(err, t));
    } finally {
      setBusy(false);
    }
  };
  return (
    <FormDialog
      open={member !== null}
      onClose={onClose}
      title={t('admin.groups.member.editExpiryTitle', { name: member?.user.name ?? '' })}
      maxWidthClass="max-w-lg"
      isSubmitting={busy}
      isDirty={member !== null && value !== toLocalInput(member.expires_at)}
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <div className="space-y-4">
        {error && <Alert variant="danger" role="alert">{error}</Alert>}
        <FormField label={t('admin.groups.member.expiresAt')} description={t('admin.groups.member.expiresHelpClear')}>
          <DateInput type="datetime-local" chooseDate={t('admin.audit.chooseDateTime')} value={value} onChange={(e) => setValue(e.target.value)} />
        </FormField>
      </div>
    </FormDialog>
  );
}

type MemberRow = GroupMember & { id: string };

/** Tab "Thành viên" của nhóm: GET /groups/{id}/members, thêm, sửa hạn, gỡ (group:manage). */
export function GroupMembersTab({ groupId, groupName }: { groupId: string; groupName: string }) {
  const permissionName = usePermissionName();
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canManage = usePermission('group:manage');
  const [addOpen, setAddOpen] = useState(false);
  const [editing, setEditing] = useState<GroupMember | null>(null);
  const [removing, setRemoving] = useState<GroupMember | null>(null);

  const query = useQuery({
    queryKey: ['admin', 'groups', groupId, 'members'],
    queryFn: () => api.GET('/groups/{group_id}/members', { path: { group_id: groupId } }),
  });
  const remove = useMutation({
    mutationFn: async (m: GroupMember) => {
      const ifMatch = await freshGroupIfMatch(api, groupId);
      await api.DELETE('/groups/{group_id}/members/{user_id}', {
        path: { group_id: groupId, user_id: m.user.id },
        ifMatch,
      });
    },
    onSuccess: () => {
      setRemoving(null);
      toast({ title: t('admin.groups.member.removed'), tone: 'success' });
      void qc.invalidateQueries({ queryKey: ['admin', 'groups'] });
    },
  });

  const items = useMemo<MemberRow[]>(() => (query.data?.items ?? []).map((m) => ({ ...m, id: m.user.id })), [query.data]);
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('group:manage') });
  const sourceLocked = useCallback(
    (m: GroupMember) => (m.source === 'manual' ? undefined : t('admin.groups.member.sourceLocked', { source: enumLabel(t, 'groupSource', m.source) })),
    [t],
  );
  const refresh = () => void qc.invalidateQueries({ queryKey: ['admin', 'groups'] });

  const memberActions = useMemo(
    () => [
      defineBulkAction<MemberRow>({
        id: 'remove',
        label: t('admin.bulk.removeMembers'),
        permission: 'group:manage',
        variant: 'danger',
        // Thành viên đồng bộ từ IdP/SCIM không gỡ tay được.
        appliesTo: (m) => m.source === 'manual',
        confirm: { description: t('admin.groups.member.removeDesc', { group: groupName }) },
        // Thành viên không có version riêng: như DELETE đơn lẻ, lô mang If-Match là ETag của nhóm (spec 5.1).
        versioned: false,
        run: async ({ api: c, ids, idempotencyKey }) =>
          c.POST('/groups/{group_id}/members:batchRemove', {
            path: { group_id: groupId },
            body: { ids },
            idempotencyKey,
            ifMatch: await freshGroupIfMatch(c, groupId),
          }),
      }),
    ],
    [t, groupId, groupName],
  );
  const bulk = useBulkTable<MemberRow>({
    tableId: 'admin.group-members',
    actions: memberActions,
    getRowLabel: (m) => m.user.email,
    onDone: refresh,
  });
  const adder = useBulkTable<PickedUser>({ tableId: 'admin.group-members.add', getRowLabel: (u) => u.email, onDone: refresh });
  const addMany = (users: PickedUser[], expiresAt?: string) =>
    adder.start(
      defineBulkAction<PickedUser>({
        id: 'add',
        label: t('admin.groups.member.add'),
        permission: 'group:manage',
        confirm: false,
        versioned: false, // tạo thành viên mới: ids, không If-Match
        run: ({ api: c, ids, idempotencyKey }) =>
          c.POST('/groups/{group_id}/members:batchAdd', {
            path: { group_id: groupId },
            body: { ids, ...(expiresAt ? { expires_at: expiresAt } : {}) },
            idempotencyKey,
          }),
      }),
      users,
    );

  const columns = useMemo<ColumnDef<MemberRow, any>[]>(
    () => [
      {
        id: 'user',
        header: t('admin.colUser'),
        cell: ({ row }) => (
          <span className="flex flex-col">
            <span className="font-semibold">{row.original.user.name}</span>
            <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{row.original.user.email}</span>
          </span>
        ),
      },
      { id: 'source', header: t('admin.colSource'), cell: ({ row }) => <Badge>{enumLabel(t, 'groupSource', row.original.source)}</Badge> },
      {
        id: 'expires_at',
        header: t('admin.groups.member.expiresAt'),
        cell: ({ row }) =>
          row.original.expires_at ? (
            <RelativeTime value={row.original.expires_at} />
          ) : (
            <span className="text-[var(--wk-muted-fg)]">{t('admin.groups.member.noExpiry')}</span>
          ),
      },
      { id: 'added_at', header: t('admin.groups.member.addedAt'), cell: ({ row }) => <RelativeTime value={row.original.added_at} /> },
      {
        id: 'actions',
        header: () => <span className="sr-only">{t('admin.common.actions')}</span>,
        enableHiding: false,
        cell: ({ row }) => (
          <span className="flex gap-2">
            <Button size="sm" variant="outline" disabledReason={denied ?? sourceLocked(row.original)} onClick={() => setEditing(row.original)}>
              {t('admin.groups.member.editExpiry')}
            </Button>
            <Button size="sm" variant="danger" disabledReason={denied ?? sourceLocked(row.original)} onClick={() => setRemoving(row.original)}>
              {t('admin.groups.member.remove')}
            </Button>
          </span>
        ),
      },
    ],
    [t, denied, sourceLocked],
  );

  return (
    <Card>
      <CardHeader bordered className="flex-row items-center justify-between gap-3">
        <CardTitle>{t('admin.groups.member.title')}</CardTitle>
        <Button size="sm" disabledReason={denied} onClick={() => setAddOpen(true)}>
          <Plus className="h-4 w-4" aria-hidden="true" />
          {t('admin.groups.member.add')}
        </Button>
      </CardHeader>
      <CardContent className="p-4">
        <DataTable
          tableId="admin.group-members"
          data={items}
          columns={columns}
          isLoading={query.isLoading}
          error={query.error}
          onRetry={() => void query.refetch()}
          requiredPermission="group:manage"
          enableSelection
          bulkActions={bulk.bulkActions}
          getRowLabel={(m) => m.user.email}
          selectionResetKey={groupId}
        />
      </CardContent>
      {bulk.element}
      {adder.element}
      <AddMemberDialog groupId={groupId} open={addOpen} onClose={() => setAddOpen(false)} onAddMany={addMany} />
      <EditExpiryDialog groupId={groupId} member={editing} onClose={() => setEditing(null)} />
      <ConfirmDialog
        open={removing !== null}
        onClose={() => setRemoving(null)}
        onConfirm={async () => {
          if (removing) await remove.mutateAsync(removing).catch(() => undefined);
        }}
        title={t('admin.groups.member.removeTitle', { name: removing?.user.name ?? '' })}
        description={t('admin.groups.member.removeDesc', { group: groupName })}
        loading={remove.isPending}
      />
    </Card>
  );
}
