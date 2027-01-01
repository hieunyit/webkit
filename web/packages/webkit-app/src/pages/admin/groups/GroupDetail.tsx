import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Pencil } from 'lucide-react';
import { UpdateGroupBodySchema, useAuth, usePermission, useHasAnyPermission } from '@hieunyit/webkit-core';
import {
  Badge,
  Button,
  Card,
  CardContent,
  ConfirmDialog,
  DataRegion,
  DetailPage,
  DetailPageFallback,
  FormDialog,
  FormErrorSummary,
  FormField,
  HiddenCountNote,
  Input,
  RelativeTime,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  applyProblemErrorsToForm,
  useConflict412,
  useToast,
  useWebkitForm,
  versionIfMatch,
} from '@hieunyit/webkit-ui';
import { useBreadcrumbTail } from '../../../shell/BreadcrumbTail';
import { formatScope } from '../../../lib/scope';
import { GroupMembersTab } from './GroupMembersTab';
import { usePermissionName } from '../rbac/permissions';

// Schema sinh từ OpenAPI (PATCH /groups/{id}).
const editSchema = UpdateGroupBodySchema.pick({ name: true, description: true }).required({ name: true });

/** Tab "Role binding": GET /role-bindings?subject_type=group&subject_id=<id> (chỉ đọc). */
function GroupRoleBindingsTab({ groupId }: { groupId: string }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const query = useQuery({
    queryKey: ['admin', 'groups', groupId, 'role-bindings'],
    queryFn: () =>
      api.GET('/role-bindings', { query: { subject_type: 'group', subject_id: groupId, include_hidden_count: true } }),
  });
  const roles = useQuery({
    queryKey: ['admin', 'roles', 'names'],
    queryFn: () => api.GET('/roles'),
  });
  const roleName = (id: string) => roles.data?.items.find((r) => r.id === id)?.name ?? id;
  const items = query.data?.items ?? [];
  return (
    <Card>
      <CardContent className="p-0">
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={items.length === 0} onRetry={() => void query.refetch()}>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('admin.colRole')}</TableHead>
                <TableHead>{t('admin.colScope')}</TableHead>
                <TableHead>{t('admin.groups.bindingExpires')}</TableHead>
                <TableHead>{t('admin.colCreated')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((b) => (
                <TableRow key={b.id}>
                  <TableCell className="font-semibold">{roleName(b.role_id)}</TableCell>
                  <TableCell>
                    {b.scope ? (
                      <span className="font-mono text-[length:var(--wk-text-xs)]">{formatScope(b.scope)}</span>
                    ) : (
                      <Badge>{t('admin.scopeGlobal')}</Badge>
                    )}
                  </TableCell>
                  <TableCell>{b.expires_at ? <RelativeTime value={b.expires_at} /> : t('admin.groups.member.noExpiry')}</TableCell>
                  <TableCell>
                    <RelativeTime value={b.created_at} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DataRegion>
        <HiddenCountNote count={query.data?.hidden_count} className="px-4 py-3" />
      </CardContent>
    </Card>
  );
}

/** Chi tiết nhóm: sửa (PATCH + If-Match), xoá (DELETE + If-Match, có xác nhận), tab Thành viên / Role binding / Lịch sử. */
export function GroupDetail({ groupId, onClose }: { groupId: string; onClose: () => void }) {
  const permissionName = usePermissionName();
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canManage = usePermission('group:manage');
  const canSeeMembers = useHasAnyPermission(['group:manage', 'member:manage']);
  const canSeeBindings = useHasAnyPermission(['member:manage', 'group:manage']);
  const canSeeHistory = useHasAnyPermission(['audit:read', 'group:manage']);
  const [editOpen, setEditOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);

  const query = useQuery({
    queryKey: ['admin', 'groups', groupId],
    queryFn: () => api.GET('/groups/{group_id}', { path: { group_id: groupId } }),
  });
  const group = query.data;
  useBreadcrumbTail(group?.name);
  const historyQuery = useQuery({
    queryKey: ['admin', 'groups', groupId, 'history'],
    enabled: Boolean(group) && canSeeHistory,
    queryFn: () => api.GET('/groups/{group_id}/history', { path: { group_id: groupId } }),
  });

  const form = useWebkitForm(editSchema, { defaultValues: { name: '', description: '' }, draftKey: `group:${groupId}`, draftAfterReset: true });
  // UI-07: If-Match theo version người dùng đã thấy lúc mở form; 412 -> hộp so sánh chuẩn.
  const conflict = useConflict412({
    form,
    loadLatest: async () => {
      const g = await api.GET('/groups/{group_id}', { path: { group_id: groupId } });
      return { values: { name: g.name, description: g.description ?? '' }, etag: versionIfMatch(g.version) };
    },
    fieldLabels: { name: t('admin.colName'), description: t('admin.colDescription') },
  });
  const openEdit = () => {
    form.reset({ name: group?.name ?? '', description: group?.description ?? '' });
    conflict.begin(versionIfMatch(group?.version));
    setErrors([]);
    setEditOpen(true);
  };
  const onEdit = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.PATCH('/groups/{group_id}', {
        path: { group_id: groupId },
        body: { name: values.name, description: values.description ? values.description : null },
        ifMatch: conflict.ifMatch,
      });
      setEditOpen(false);
      toast({ title: t('admin.groups.updated'), tone: 'success' });
      await qc.invalidateQueries({ queryKey: ['admin', 'groups'] });
    } catch (err) {
      if (await conflict.handle(err)) return;
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'description']));
    }
  });

  const del = useMutation({
    mutationFn: async () => {
      await api.GET('/groups/{group_id}', { path: { group_id: groupId } });
      await api.DELETE('/groups/{group_id}', { path: { group_id: groupId } });
    },
    onSuccess: () => {
      setDeleteOpen(false);
      toast({ title: t('admin.groups.deleted'), tone: 'success' });
      onClose();
      void qc.invalidateQueries({ queryKey: ['admin', 'groups'] });
    },
  });

  if (query.isLoading || query.error || !group) {
    return (
      <DetailPageFallback
        onBack={onClose}
        backLabel={t('admin.groups.title')}
        isLoading={query.isLoading}
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    );
  }
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('group:manage') });

  return (
    <div className="space-y-4">
      <DetailPage
        onBack={onClose}
        backLabel={t('admin.groups.title')}
        title={group.name}
        subtitle={group.description || undefined}
        copyableId={group.id}
        statusBadge={<Badge>{t('admin.groups.memberCount', { count: group.member_count })}</Badge>}
        actions={
          <>
            <Button variant="outline" disabledReason={denied} onClick={openEdit}>
              <Pencil className="h-4 w-4" aria-hidden="true" />
              {t('admin.actionEdit')}
            </Button>
            <Button variant="danger" disabledReason={denied} onClick={() => setDeleteOpen(true)}>
              {t('admin.groups.delete')}
            </Button>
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
                      <dd className="mt-2 break-words font-medium text-[var(--wk-fg)]">{group.description || '—'}</dd>
                    </div>
                    <div className="min-w-0 rounded-[var(--wk-r-2)] bg-[var(--wk-primary-soft)] p-4">
                      <dt className="text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">{t('admin.groups.members')}</dt>
                      <dd className="mt-2 text-[length:var(--wk-text-2xl)] font-semibold tabular-nums text-[var(--wk-primary)]">{group.member_count}</dd>
                    </div>
                    <div className="min-w-0 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-4">
                      <dt className="text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">{t('admin.colCreated')}</dt>
                      <dd className="mt-2 font-medium text-[var(--wk-fg)]">
                        <RelativeTime value={group.created_at} />
                      </dd>
                    </div>
                    <div className="min-w-0 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-4">
                      <dt className="text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">{t('admin.common.updatedAt')}</dt>
                      <dd className="mt-2 font-medium text-[var(--wk-fg)]">
                        <RelativeTime value={group.updated_at} />
                      </dd>
                    </div>
                  </dl>
                </CardContent>
              </Card>
            ),
          },
          ...(canSeeMembers
            ? [{ id: 'members', label: t('admin.groups.members'), badge: group.member_count, content: <GroupMembersTab groupId={groupId} groupName={group.name} /> }]
            : []),
          ...(canSeeBindings ? [{ id: 'bindings', label: t('admin.groups.bindings'), content: <GroupRoleBindingsTab groupId={groupId} /> }] : []),
        ]}
        history={
          canSeeHistory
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
        title={t('admin.groups.editTitle')}
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty}
        onSubmit={onEdit}
        conflict={conflict}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('admin.colName')} error={form.formState.errors.name?.message} required>
          <Input {...form.register('name')} />
        </FormField>
        <FormField label={t('admin.colDescription')} error={form.formState.errors.description?.message}>
          <Input {...form.register('description')} />
        </FormField>
      </FormDialog>
      <ConfirmDialog
        open={deleteOpen}
        onClose={() => setDeleteOpen(false)}
        onConfirm={async () => {
          await del.mutateAsync().catch(() => undefined);
        }}
        title={t('admin.groups.deleteTitle', { name: group.name })}
        description={t('admin.groups.deleteDesc')}
        requireConfirmText={group.name}
        loading={del.isPending}
      />
    </div>
  );
}
