import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { ArrowLeft } from 'lucide-react';
import { isApiError, useAuth, usePermission, type AuditEvent, type Role } from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Dialog,
  ErrorState,
  FormField,
  Input,
  LoadingState,
  RelativeTime,
} from '@hieunyit/webkit-ui';
import { PermissionPicker } from './PermissionPicker';
import { groupByModule, useLocalized, usePermissionCatalog } from './permissions';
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

  const patchBody = () => ({
    name: name.trim(),
    description: description.trim() ? description.trim() : null,
    permissions: perms,
  });
  const validate = () => {
    setNameErr(name.trim() ? null : t('validation.required', { defaultValue: 'Bắt buộc' }));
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
      } as never);
      if (dry) setPreview(res as unknown as DryRun);
      else onSaved();
    } catch (err) {
      setError(isApiError(err) && (err.status === 412 || err.status === 409) ? t('admin.rbac.role.conflict') : errorText(err));
    } finally {
      setBusy(false);
    }
  };
  const reset = () => setPreview(null);

  return (
    <Dialog
      open
      onClose={onClose}
      title={t('admin.rbac.role.edit')}
      maxWidthClass="max-w-[720px]"
      footer={
        <>
          <Button variant="outline" onClick={onClose} disabled={busy}>
            {t('app.cancel')}
          </Button>
          <Button variant="outline" onClick={() => void run(true)} disabled={busy}>
            {t('admin.rbac.role.preview')}
          </Button>
          <Button onClick={() => void run(false)} disabled={busy}>
            {t('admin.rbac.role.save')}
          </Button>
        </>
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
    </Dialog>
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
    <Dialog
      open
      onClose={onClose}
      title={t('admin.rbac.role.deleteTitle', { name: role.name })}
      description={t('admin.rbac.role.deleteDesc')}
      footer={
        <>
          <Button variant="outline" onClick={onClose} disabled={busy}>
            {t('app.cancel')}
          </Button>
          <Button variant="danger" onClick={() => void confirm()} disabled={busy}>
            {t('admin.rbac.role.delete')}
          </Button>
        </>
      }
    >
      {error && <Alert variant="danger">{error}</Alert>}
    </Dialog>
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
  const canManage = usePermission('role:manage');
  const canHistory = usePermission('audit:read');
  const catalog = usePermissionCatalog();
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);

  const q = useQuery({
    queryKey: ['admin', 'role', roleId],
    queryFn: () => api.GET('/roles/{role_id}', { path: { role_id: roleId } }),
  });

  const back = (
    <Button variant="ghost" onClick={onBack}>
      <ArrowLeft className="h-4 w-4" aria-hidden="true" />
      {t('admin.rbac.back')}
    </Button>
  );
  if (q.isLoading) return <LoadingState rows={4} />;
  if (q.error || !q.data) {
    const nf = isApiError(q.error) && q.error.status === 404;
    return (
      <div className="space-y-3">
        {back}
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
  const groups = groupByModule(role.permissions.map((c) => byCode.get(c) ?? { code: c, module: '—', description: { vi: '', en: '' }, is_global_only: false }));

  return (
    <div className="space-y-4">
      {back}
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="text-[length:var(--wk-text-lg)] font-semibold">{role.name}</h2>
        <Badge variant={role.is_system ? 'primary' : 'default'}>
          {role.is_system ? t('admin.typeSystem') : t('admin.typeCustom')}
        </Badge>
        <div className="ml-auto flex gap-2">
          <Button variant="outline" disabledReason={reason} onClick={() => setEditing(true)}>
            {t('admin.rbac.role.edit')}
          </Button>
          <Button variant="danger" disabledReason={reason} onClick={() => setDeleting(true)}>
            {t('admin.rbac.role.delete')}
          </Button>
        </div>
      </div>
      {role.is_system && <Alert variant="info">{t('admin.rbac.role.systemReadonly')}</Alert>}
      <Card>
        <CardHeader>
          <CardTitle>{t('admin.rbac.role.info')}</CardTitle>
        </CardHeader>
        <CardContent>
          <dl className="grid grid-cols-[160px_1fr] gap-y-2 text-[length:var(--wk-text-sm)]">
            <dt className="text-[var(--wk-muted-fg)]">{t('admin.colName')}</dt>
            <dd>{role.name}</dd>
            <dt className="text-[var(--wk-muted-fg)]">{t('admin.colDescription')}</dt>
            <dd>{role.description || '—'}</dd>
            <dt className="text-[var(--wk-muted-fg)]">ID</dt>
            <dd className="font-mono text-[length:var(--wk-text-xs)]">{role.id}</dd>
          </dl>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>{t('admin.rbac.role.permissionsCount', { count: role.permissions.length })}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          {groups.map(([module, items]) => (
            <div key={module}>
              <div className="mb-1 text-[length:var(--wk-text-sm)] font-semibold">{module}</div>
              <ul className="space-y-1 pl-2">
                {items.map((p) => (
                  <li key={p.code} className="text-[length:var(--wk-text-sm)]">
                    <span className="font-mono text-[length:var(--wk-text-xs)]">{p.code}</span>
                    {p.is_global_only && (
                      <Badge variant="warning" className="ml-2" title={t('admin.rbac.globalOnlyHint')}>
                        {t('admin.rbac.globalOnly')}
                      </Badge>
                    )}
                    <span className="ml-2 text-[var(--wk-muted-fg)]">{loc(p.description)}</span>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </CardContent>
      </Card>
      {(canHistory.allowed || canManage.allowed) && <RoleHistory roleId={role.id} />}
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
    </div>
  );
}
