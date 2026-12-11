import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { isApiError, useAuth, usePermission, type GroupMember } from '@hieuny/webkit-core';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  DataRegion,
  Dialog,
  FormField,
  Input,
  RelativeTime,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  useToast,
} from '@hieuny/webkit-ui';
import { freshGroupIfMatch } from '../../../lib/concurrency';
import { toIso, toLocalInput } from '../../../lib/formDates';

/** Hộp thoại thêm thành viên: tìm user (GET /users?q=), chọn một, đặt hạn tuỳ chọn. 403 (chặn leo thang quyền) hiện rõ trong hộp thoại. */
function AddMemberDialog({ groupId, open, onClose }: { groupId: string; open: boolean; onClose: () => void }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [q, setQ] = useState('');
  const [picked, setPicked] = useState<{ id: string; name: string; email: string } | null>(null);
  const [expires, setExpires] = useState('');
  const [error, setError] = useState<{ status: number; message: string } | null>(null);
  const [busy, setBusy] = useState(false);

  const search = useQuery({
    queryKey: ['admin', 'groups', groupId, 'user-search', q],
    enabled: open && q.trim().length >= 2,
    queryFn: () => api.GET('/users', { query: { q: q.trim(), page_size: 8 } }),
  });
  const results = (search.data?.items ?? []) as Array<{ id: string; name: string; email: string }>;

  const reset = () => {
    setQ('');
    setPicked(null);
    setExpires('');
    setError(null);
  };
  const close = () => {
    reset();
    onClose();
  };
  const submit = async () => {
    if (!picked) return;
    setError(null);
    setBusy(true);
    try {
      await api.POST('/groups/{group_id}/members', {
        path: { group_id: groupId },
        body: { user_id: picked.id, ...(expires ? { expires_at: toIso(expires) } : {}) },
        idempotencyKey: crypto.randomUUID(),
      });
      toast({ title: t('admin.groups.member.added'), tone: 'success' });
      close();
      await qc.invalidateQueries({ queryKey: ['admin', 'groups'] });
    } catch (err) {
      if (isApiError(err)) setError({ status: err.status, message: err.problem.detail || err.problem.title || err.code });
      else setError({ status: 0, message: String(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open={open}
      onClose={close}
      title={t('admin.groups.member.addTitle')}
      maxWidthClass="max-w-lg"
      footer={
        <>
          <Button variant="outline" onClick={close}>
            {t('app.cancel')}
          </Button>
          <Button disabled={!picked || busy} onClick={() => void submit()}>
            {t('admin.groups.member.add')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {error && (
          <Alert variant="danger" role="alert" data-testid="wk-add-member-error">
            {error.status === 403 && <span className="font-semibold">{t('admin.groups.member.escalationTitle')} </span>}
            {error.message}
          </Alert>
        )}
        <FormField label={t('admin.groups.member.searchUser')} description={t('admin.groups.member.searchHelp')}>
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('admin.groups.member.searchPlaceholder')} />
        </FormField>
        {picked ? (
          <div className="flex items-center justify-between gap-3 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] px-3 py-2 text-[length:var(--wk-text-sm)]">
            <span>
              <span className="font-semibold">{picked.name}</span>{' '}
              <span className="text-[var(--wk-muted-fg)]">{picked.email}</span>
            </span>
            <Button size="sm" variant="ghost" onClick={() => setPicked(null)}>
              {t('admin.groups.member.change')}
            </Button>
          </div>
        ) : (
          q.trim().length >= 2 && (
            <ul role="listbox" aria-label={t('admin.groups.member.searchUser')} className="divide-y divide-[var(--wk-border)] rounded-[var(--wk-r-2)] border border-[var(--wk-border)]">
              {search.isLoading && <li className="px-3 py-2 text-[var(--wk-muted-fg)]">{t('app.loading')}</li>}
              {!search.isLoading && results.length === 0 && (
                <li className="px-3 py-2 text-[var(--wk-muted-fg)]">{t('admin.groups.member.noResults')}</li>
              )}
              {results.map((u) => (
                <li key={u.id} role="option" aria-selected={false}>
                  <button
                    type="button"
                    className="flex w-full flex-col px-3 py-2 text-left text-[length:var(--wk-text-sm)] hover:bg-[var(--wk-subtle)]"
                    onClick={() => setPicked(u)}
                  >
                    <span className="font-semibold">{u.name}</span>
                    <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{u.email}</span>
                  </button>
                </li>
              ))}
            </ul>
          )
        )}
        <FormField label={t('admin.groups.member.expiresAt')} description={t('admin.groups.member.expiresHelp')}>
          <Input type="datetime-local" value={expires} onChange={(e) => setExpires(e.target.value)} />
        </FormField>
      </div>
    </Dialog>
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
      setError(isApiError(err) ? err.problem.detail || err.problem.title || err.code : String(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open={member !== null}
      onClose={onClose}
      title={t('admin.groups.member.editExpiryTitle', { name: member?.user.name ?? '' })}
      maxWidthClass="max-w-lg"
      footer={
        <>
          <Button variant="outline" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button disabled={busy} onClick={() => void save()}>
            {t('app.save')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {error && <Alert variant="danger" role="alert">{error}</Alert>}
        <FormField label={t('admin.groups.member.expiresAt')} description={t('admin.groups.member.expiresHelpClear')}>
          <Input type="datetime-local" value={value} onChange={(e) => setValue(e.target.value)} />
        </FormField>
      </div>
    </Dialog>
  );
}

/** Tab "Thành viên" của nhóm: GET /groups/{id}/members, thêm, sửa hạn, gỡ (group:manage). */
export function GroupMembersTab({ groupId, groupName }: { groupId: string; groupName: string }) {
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

  const items = query.data?.items ?? [];
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: 'group:manage' });
  const sourceLocked = (m: GroupMember) => (m.source === 'manual' ? undefined : t('admin.groups.member.sourceLocked', { source: m.source }));

  return (
    <Card>
      <CardHeader bordered className="flex-row items-center justify-between gap-3">
        <CardTitle>{t('admin.groups.member.title')}</CardTitle>
        <Button size="sm" disabledReason={denied} onClick={() => setAddOpen(true)}>
          <Plus className="h-4 w-4" aria-hidden="true" />
          {t('admin.groups.member.add')}
        </Button>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion
          isLoading={query.isLoading}
          error={query.error}
          isEmpty={items.length === 0}
          onRetry={() => void query.refetch()}
          requiredPermission="group:manage"
        >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('admin.colUser')}</TableHead>
                <TableHead>{t('admin.colSource')}</TableHead>
                <TableHead>{t('admin.groups.member.expiresAt')}</TableHead>
                <TableHead>{t('admin.groups.member.addedAt')}</TableHead>
                <TableHead>
                  <span className="sr-only">{t('admin.common.actions')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((m) => (
                <TableRow key={m.user.id}>
                  <TableCell>
                    <span className="flex flex-col">
                      <span className="font-semibold">{m.user.name}</span>
                      <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{m.user.email}</span>
                    </span>
                  </TableCell>
                  <TableCell>
                    <Badge>{m.source}</Badge>
                  </TableCell>
                  <TableCell>
                    {m.expires_at ? <RelativeTime value={m.expires_at} /> : <span className="text-[var(--wk-muted-fg)]">{t('admin.groups.member.noExpiry')}</span>}
                  </TableCell>
                  <TableCell>
                    <RelativeTime value={m.added_at} />
                  </TableCell>
                  <TableCell>
                    <span className="flex gap-2">
                      <Button size="sm" variant="outline" disabledReason={denied ?? sourceLocked(m)} onClick={() => setEditing(m)}>
                        {t('admin.groups.member.editExpiry')}
                      </Button>
                      <Button size="sm" variant="danger" disabledReason={denied ?? sourceLocked(m)} onClick={() => setRemoving(m)}>
                        {t('admin.groups.member.remove')}
                      </Button>
                    </span>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DataRegion>
      </CardContent>
      <AddMemberDialog groupId={groupId} open={addOpen} onClose={() => setAddOpen(false)} />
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
