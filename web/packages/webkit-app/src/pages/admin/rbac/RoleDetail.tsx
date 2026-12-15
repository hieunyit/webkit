import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { isApiError, useAuth, usePermission, type AuditEvent, type Role } from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  BackButton,
  ConfirmDialog,
  DetailPage,
  DetailPageFallback,
  ErrorState,
  FormDialog,
  FormField,
  Input,
  LoadingState,
  RelativeTime,
  useConflict412,
  versionIfMatch,
} from '@hieunyit/webkit-ui';
import { useBreadcrumbTail } from '../../../shell/BreadcrumbTail';
import { PermissionPicker } from './PermissionPicker';
import { groupPermissionTree, useLocalized, usePermissionCatalog, useRoleDescription } from './permissions';
import { VisibleMenuPreview } from './VisibleMenuPreview';
import { errorText } from './RolesSection';

interface DryRun {
  affected_bindings_count: number;
  affected_users_count: number;
  added_permissions: string[];
  removed_permissions: string[];
}

function EditRoleDialog({ role, onClose, onSaved }: { role: Role; onClose: () => void; onSaved: () => void }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const [name, setName] = useState(role.name);
  const [description, setDescription] = useState(role.description ?? '');
  const [perms, setPerms] = useState<string[]>(role.permissions);
  const [error, setError] = useState<string | null>(null);
  const [nameErr, setNameErr] = useState<string | null>(null);
  const [preview, setPreview] = useState<DryRun | null>(null);
  const [busy, setBusy] = useState(false);
  // UI-07: If-Match theo version của vai trò lúc mở hộp; 412 -> hộp so sánh chuẩn, "Tải bản mới nhất" nạp lại các ô.
  const conflict = useConflict412<{ name: string; description: string; permissions: string[] }>({
    initialIfMatch: versionIfMatch(role.version),
    loadLatest: async () => {
      const r = await api.GET('/roles/{role_id}', { path: { role_id: role.id } });
      return { values: { name: r.name, description: r.description ?? '', permissions: r.permissions }, etag: versionIfMatch(r.version) };
    },
    onReloadLatest: ({ values }) => {
      setName(values.name);
      setDescription(values.description);
      setPerms(values.permissions);
      setPreview(null);
      setError(null);
    },
    fieldLabels: {
      name: t('admin.colName'),
      description: t('admin.colDescription'),
      permissions: t('admin.rbac.colPermission'),
    },
  });
  const dirty =
    name !== role.name || description !== (role.description ?? '') || perms.join('\n') !== role.permissions.join('\n');

  const patchBody = () => ({
    name: name.trim(),
    description: description.trim() ? description.trim() : null,
    permissions: perms,
  });
  const validate = () => {
    setNameErr(name.trim() ? null : t('validation.required'));
    if (!name.trim()) return false;
    if (perms.length === 0) {
      setError(t('admin.rbac.role.needPermission'));
      return false;
    }
    return true;
  };
  const run = async (dry: boolean) => {
    setError(null);
    if (!validate()) return;
    setBusy(true);
    try {
      const res = await api.PATCH('/roles/{role_id}', {
        path: { role_id: role.id },
        query: dry ? { dry_run: true } : undefined,
        body: patchBody(),
        ifMatch: conflict.ifMatch,
      } as never);
      if (dry) setPreview(res as unknown as DryRun);
      else onSaved();
    } catch (err) {
      if (await conflict.handle(err, { name, description, permissions: perms })) return;
      setError(isApiError(err) && err.status === 409 ? t('admin.rbac.role.conflict') : errorText(err));
    } finally {
      setBusy(false);
    }
  };
  const reset = () => setPreview(null);

  return (
    <FormDialog
      open
      onClose={onClose}
      title={t('admin.rbac.role.edit')}
      maxWidthClass="max-w-[720px]"
      isSubmitting={busy}
      isDirty={dirty}
      conflict={conflict}
      submitLabel={t('admin.rbac.role.save')}
      onSubmit={(e) => {
        e.preventDefault();
        void run(false);
      }}
      footerHint={
        <Button variant="outline" onClick={() => void run(true)} disabled={busy}>
          {t('admin.rbac.role.preview')}
        </Button>
      }
    >
      <div className="space-y-4">
        {error && <Alert variant="danger">{error}</Alert>}
        <FormField label={t('admin.colName')} error={nameErr ?? undefined} required>
          <Input
            value={name}
            maxLength={120}
            onChange={(e) => {
              setName(e.target.value);
              reset();
            }}
          />
        </FormField>
        <FormField label={t('admin.colDescription')}>
          <Input
            value={description}
            maxLength={500}
            onChange={(e) => {
              setDescription(e.target.value);
              reset();
            }}
          />
        </FormField>
        <PermissionPicker
          value={perms}
          onChange={(v) => {
            setPerms(v);
            reset();
          }}
        />
        {preview && (
          <Alert variant="info" aria-label={t('admin.rbac.role.previewTitle')}>
            <p className="font-semibold">{t('admin.rbac.role.previewTitle')}</p>
            <p>
              {t('admin.rbac.role.affectedBindings', { count: preview.affected_bindings_count })} ·{' '}
              {t('admin.rbac.role.affectedUsers', { count: preview.affected_users_count })}
            </p>
            {preview.added_permissions.length + preview.removed_permissions.length === 0 ? (
              <p>{t('admin.rbac.role.noChange')}</p>
            ) : (
              <ul className="font-mono text-[length:var(--wk-text-xs)]">
                {preview.added_permissions.map((p) => (
                  <li key={`a${p}`}>+ {p}</li>
                ))}
                {preview.removed_permissions.map((p) => (
                  <li key={`r${p}`}>- {p}</li>
                ))}
              </ul>
            )}
          </Alert>
        )}
      </div>
    </FormDialog>
  );
}

function DeleteRoleDialog({ role, onClose, onDeleted }: { role: Role; onClose: () => void; onDeleted: () => void }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const confirm = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.DELETE('/roles/{role_id}', { path: { role_id: role.id } });
      onDeleted();
    } catch (err) {
      setError(isApiError(err) && err.status === 409 ? `${t('admin.rbac.role.inUse')} (${errorText(err)})` : errorText(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <ConfirmDialog
      open
      onClose={onClose}
      onConfirm={confirm}
      title={t('admin.rbac.role.deleteTitle', { name: role.name })}
      description={t('admin.rbac.role.deleteDesc')}
      confirmLabel={t('admin.rbac.role.delete')}
      loading={busy}
      error={error}
    />
  );
}

function RoleHistory({ roleId }: { roleId: string }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const q = useQuery({
    queryKey: ['admin', 'role-history', roleId],
    queryFn: () => api.GET('/roles/{role_id}/history', { path: { role_id: roleId } }),
  });
  const items: AuditEvent[] = q.data?.items ?? [];
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('admin.rbac.role.history')}</CardTitle>
      </CardHeader>
      <CardContent>
        {q.isLoading ? (
          <LoadingState rows={2} />
        ) : q.error ? (
          <ErrorState error={q.error} onRetry={() => void q.refetch()} />
        ) : items.length === 0 ? (
          <p className="text-[var(--wk-muted-fg)]">{t('admin.rbac.role.historyEmpty')}</p>
        ) : (
          <ul className="divide-y divide-[var(--wk-border)]">
            {items.map((e) => (
              <li key={e.id} className="flex flex-wrap items-center gap-3 py-2 text-[length:var(--wk-text-sm)]">
                <RelativeTime value={e.occurred_at} />
                <Link
                  to={'/admin/security' as never}
                  search={{ event: e.id } as never}
                  className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-primary)] hover:underline"
                >
                  {e.action}
                </Link>
                <span>{e.actor.name || e.actor.id || t('admin.audit.system')}</span>
                <Badge variant={e.result === 'success' ? 'success' : 'danger'} dot>
                  {e.result === 'success'
                    ? t('admin.resultSuccess')
                    : e.result === 'denied'
                      ? t('admin.resultDenied')
                      : t('admin.resultFailure')}
                </Badge>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}

export function RoleDetail({ roleId, onBack }: { roleId: string; onBack: () => void }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const loc = useLocalized();
  const roleDescription = useRoleDescription();
  const canManage = usePermission('role:manage');
  const canHistory = usePermission('audit:read');
  const catalog = usePermissionCatalog();
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);

  const q = useQuery({
    queryKey: ['admin', 'role', roleId],
    queryFn: () => api.GET('/roles/{role_id}', { path: { role_id: roleId } }),
  });

  useBreadcrumbTail(q.data?.name);
  const backLabel = t('admin.rbac.back');
  if (q.isLoading) return <DetailPageFallback onBack={onBack} backLabel={backLabel} isLoading />;
  if (q.error || !q.data) {
    const nf = isApiError(q.error) && q.error.status === 404;
    return (
      <div className="space-y-4">
        <BackButton onClick={onBack} label={backLabel} />
        <ErrorState error={q.error} title={nf ? t('admin.rbac.role.notFound') : undefined} onRetry={() => void q.refetch()} />
      </div>
    );
  }
  const role = q.data;
  const reason = role.is_system
    ? t('admin.rbac.role.systemReadonly')
    : canManage.allowed
      ? undefined
      : t('admin.requiresPermission', { permission: 'role:manage' });
  const byCode = new Map((catalog.data ?? []).map((p) => [p.code, p]));
  const groups = groupPermissionTree(role.permissions.map((c) => byCode.get(c) ?? { code: c, module: '—', description: { vi: '', en: '' }, is_global_only: false }));

  return (
    <>
      <DetailPage
        onBack={onBack}
        backLabel={backLabel}
        title={role.name}
        subtitle={roleDescription(role) || undefined}
        copyableId={role.id}
        statusBadge={
          <Badge variant={role.is_system ? 'primary' : 'default'}>
            {role.is_system ? t('admin.typeSystem') : t('admin.typeCustom')}
          </Badge>
        }
        banner={role.is_system ? <Alert variant="info">{t('admin.rbac.role.systemReadonly')}</Alert> : undefined}
        actions={
          <>
            <Button variant="outline" disabledReason={reason} onClick={() => setEditing(true)}>
              {t('admin.rbac.role.edit')}
            </Button>
            <Button variant="danger" disabledReason={reason} onClick={() => setDeleting(true)}>
              {t('admin.rbac.role.delete')}
            </Button>
          </>
        }
        tabs={[
          {
            id: 'permissions',
            label: t('admin.colPermissions'),
            badge: role.permissions.length,
            content: (
              <Card>
                <CardHeader>
                  <CardTitle>{t('admin.rbac.role.permissionsCount', { count: role.permissions.length })}</CardTitle>
                </CardHeader>
                <CardContent className="p-0">
                  <div className="overflow-x-auto">
                    <table className="w-full border-collapse text-left text-[length:var(--wk-text-sm)]">
                      <thead className="border-b border-[var(--wk-border)] text-[length:var(--wk-text-xs)] font-semibold uppercase tracking-wide text-[var(--wk-muted-fg)]">
                        <tr>
                          <th scope="col" className="px-4 py-2.5">
                            {t('admin.rbac.colPermission')}
                          </th>
                          <th scope="col" className="px-4 py-2.5">
                            {t('admin.colDescription')}
                          </th>
                          <th scope="col" className="whitespace-nowrap px-4 py-2.5 text-right">
                            {t('admin.colScope')}
                          </th>
                        </tr>
                      </thead>
                      <tbody>
                        {groups.map((g) => (
                          <React.Fragment key={g.key}>
                            <tr data-group={g.key} className="border-b border-[var(--wk-border)] bg-[var(--wk-subtle)]">
                              <td colSpan={3} className="px-4 py-2">
                                <div className="flex items-center gap-2 font-semibold text-[var(--wk-fg)]">
                                  <span>{g.label}</span>
                                  {g.plugin && <Badge>{t('rolePerm.pluginTag')}</Badge>}
                                  {g.pluginDisabled && (
                                    <Badge variant="warning" title={t('rolePerm.pluginOffHint')} data-testid="wk-perm-plugin-off">
                                      {t('rolePerm.pluginOff')}
                                    </Badge>
                                  )}
                                  <span className="ml-auto font-mono text-[length:var(--wk-text-xs)] font-normal text-[var(--wk-muted-fg)]">
                                    {g.items.length}
                                  </span>
                                </div>
                              </td>
                            </tr>
                            {g.items.map((p) => (
                              <tr key={p.code} className="border-b border-[var(--wk-border)] last:border-b-0">
                                <td className="whitespace-nowrap px-4 py-2 font-mono text-[length:var(--wk-text-xs)]">
                                  <span className={p.is_plugin_disabled ? 'line-through text-[var(--wk-muted-fg)]' : ''}>
                                    {p.code}
                                  </span>
                                </td>
                                <td className="px-4 py-2 text-[var(--wk-muted-fg)]">{loc(p.description) || '—'}</td>
                                <td className="whitespace-nowrap px-4 py-2 text-right">
                                  {p.is_global_only ? (
                                    <Badge variant="warning" title={t('admin.rbac.globalOnlyHint')}>
                                      {t('admin.rbac.globalOnly')}
                                    </Badge>
                                  ) : (
                                    <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">—</span>
                                  )}
                                </td>
                              </tr>
                            ))}
                          </React.Fragment>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </CardContent>
              </Card>
            ),
          },
          {
            id: 'menu',
            label: t('rolePerm.menuTab'),
            content: <VisibleMenuPreview permissions={role.permissions} />,
          },
          ...(canHistory.allowed || canManage.allowed
            ? [{ id: 'history', label: t('admin.historyTab'), content: <RoleHistory roleId={role.id} /> }]
            : []),
        ]}
      />
      {editing && (
        <EditRoleDialog
          role={role}
          onClose={() => setEditing(false)}
          onSaved={() => {
            setEditing(false);
            void qc.invalidateQueries({ queryKey: ['admin', 'roles'] });
            void qc.invalidateQueries({ queryKey: ['admin', 'role', roleId] });
            void qc.invalidateQueries({ queryKey: ['admin', 'role-history', roleId] });
          }}
        />
      )}
      {deleting && (
        <DeleteRoleDialog
          role={role}
          onClose={() => setDeleting(false)}
          onDeleted={() => {
            void qc.invalidateQueries({ queryKey: ['admin', 'roles'] });
            onBack();
          }}
        />
      )}
    </>
  );
}
