import React, { useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth, usePermission, type User, type UserApiToken } from '@hieunyit/webkit-core';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  CopyableValue,
  DataRegion,
  RelativeTime,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  HiddenCountNote,
  useToast,
} from '@hieunyit/webkit-ui';
import { formatScope } from '../../lib/scope';
import { describeUserAgent } from '../../lib/userAgent';
import { AuthMethodsCell } from './UserCells';
import { usePermissionName } from './rbac/permissions';

/** Tab "Quyền hiệu lực": GET /users/{id}/effective-permissions (nguồn cấp quyền: vai trò, phạm vi, đường cấp). */
export function EffectivePermissionsTab({ userId }: { userId: string }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const query = useQuery({
    queryKey: ['admin', 'users', userId, 'effective-permissions'],
    queryFn: () => api.GET('/users/{user_id}/effective-permissions', { path: { user_id: userId } }),
  });
  const items = query.data?.items ?? [];
  return (
    <Card>
      <CardContent className="p-0">
        <DataRegion
          isLoading={query.isLoading}
          error={query.error}
          isEmpty={items.length === 0}
          onRetry={() => void query.refetch()}
        >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('admin.colRole')}</TableHead>
                <TableHead>{t('admin.colScope')}</TableHead>
                <TableHead>{t('admin.colVia')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((s, i) => (
                <TableRow key={`${s.role.id}:${formatScope(s.scope) ?? 'global'}:${s.via.binding_id}:${i}`}>
                  <TableCell className="font-semibold">{s.role.name}</TableCell>
                  <TableCell>
                    {s.scope ? (
                      <span className="font-mono text-[length:var(--wk-text-xs)]">{formatScope(s.scope)}</span>
                    ) : (
                      <Badge>{t('admin.scopeGlobal')}</Badge>
                    )}
                  </TableCell>
                  <TableCell>{s.via.type === 'group' ? (s.via.group_name ?? s.via.group_id) : t('admin.viaDirect')}</TableCell>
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

/** Tab "Phiên": GET /users/{id}/sessions và thu hồi toàn bộ (:revokeAll). */
export function UserSessionsTab({ user }: { user: User }) {
  const permissionName = usePermissionName();
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canManage = usePermission('user:manage');
  const [confirmOpen, setConfirmOpen] = useState(false);
  const query = useQuery({
    queryKey: ['admin', 'users', user.id, 'sessions'],
    queryFn: () => api.GET('/users/{user_id}/sessions', { path: { user_id: user.id } }),
  });
  const revokeAll = useMutation({
    mutationFn: () => api.POST('/users/{user_id}/sessions:revokeAll', { path: { user_id: user.id }, body: {} }),
    onSuccess: (res) => {
      setConfirmOpen(false);
      toast({ title: t('admin.sessionsRevoked', { count: res.revoked_count }), tone: 'success' });
      void qc.invalidateQueries({ queryKey: ['admin', 'users', user.id, 'sessions'] });
    },
  });
  const items = query.data?.items ?? [];
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('user:manage') });
  return (
    <Card>
      <CardHeader bordered className="flex-row items-center justify-between gap-3">
        <CardTitle>{t('admin.tabSessions')}</CardTitle>
        <Button
          size="sm"
          variant="danger"
          disabledReason={denied}
          disabled={items.length === 0}
          onClick={() => setConfirmOpen(true)}
        >
          {t('admin.revokeAllSessions')}
        </Button>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion
          isLoading={query.isLoading}
          error={query.error}
          isEmpty={items.length === 0}
          onRetry={() => void query.refetch()}
        >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('admin.colUserAgent')}</TableHead>
                <TableHead>{t('admin.colIp')}</TableHead>
                <TableHead>{t('admin.colCreated')}</TableHead>
                <TableHead>{t('admin.colLastSeen')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((s) => (
                <TableRow key={s.id}>
                  <TableCell title={s.user_agent || undefined}>{s.user_agent ? describeUserAgent(s.user_agent) : s.id}</TableCell>
                  <TableCell>{s.ip ? <CopyableValue value={s.ip} /> : '—'}</TableCell>
                  <TableCell>
                    <RelativeTime value={s.created_at} />
                  </TableCell>
                  <TableCell>{s.last_seen_at ? <RelativeTime value={s.last_seen_at} /> : '—'}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DataRegion>
      </CardContent>
      <ConfirmDialog
        open={confirmOpen}
        onClose={() => setConfirmOpen(false)}
        onConfirm={async () => {
          await revokeAll.mutateAsync();
        }}
        title={t('admin.revokeAllSessions')}
        description={t('admin.revokeSessionsConfirm', { name: user.name })}
        affectedCount={items.length}
        loading={revokeAll.isPending}
      />
    </Card>
  );
}

/** Tab "Tổng quan": người này đăng nhập bằng gì, ở nhóm nào và có vai trò gì (kèm nguồn cấp). */
export function UserOverviewTab({ user }: { user: User }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const canManage = usePermission('user:manage');
  const roles = useQuery({
    queryKey: ['admin', 'users', user.id, 'effective-permissions'],
    queryFn: () => api.GET('/users/{user_id}/effective-permissions', { path: { user_id: user.id } }),
    enabled: canManage.allowed,
  });
  const groups = user.groups ?? [];
  const items = roles.data?.items ?? [];
  const row = 'grid grid-cols-1 gap-1 px-5 py-3 sm:grid-cols-[160px_1fr] sm:gap-4';
  return (
    <Card>
      <dl className="divide-y divide-[var(--wk-border)] text-[length:var(--wk-text-sm)]">
        <div className={row}>
          <dt className="text-[var(--wk-muted-fg)]">{t('admin.colSignIn')}</dt>
          <dd>
            <AuthMethodsCell methods={user.auth_methods} />
          </dd>
        </div>
        <div className={row}>
          <dt className="text-[var(--wk-muted-fg)]">{t('admin.colMfa')}</dt>
          <dd>{user.is_mfa_enrolled ? t('admin.mfaEnrolled') : t('admin.mfaNotEnrolled')}</dd>
        </div>
        <div className={row}>
          <dt className="text-[var(--wk-muted-fg)]">{t('admin.colGroups')}</dt>
          <dd className="flex flex-wrap gap-1">
            {groups.length === 0 ? (
              <span className="text-[var(--wk-muted-fg)]">{t('admin.noGroups')}</span>
            ) : (
              groups.map((g) => <Badge key={g.id}>{g.name}</Badge>)
            )}
          </dd>
        </div>
        {canManage.allowed && (
          <div className={row}>
            <dt className="text-[var(--wk-muted-fg)]">{t('admin.users.roles')}</dt>
            <dd>
              <DataRegion
                compact
                isLoading={roles.isLoading}
                error={roles.error}
                isEmpty={items.length === 0}
                emptyTitle={t('admin.users.noRoles')}
                onRetry={() => void roles.refetch()}
              >
                <ul className="space-y-1">
                  {items.map((s, i) => (
                    <li key={`${s.via.binding_id}:${i}`}>
                      <span className="font-medium">{s.role.name}</span>{' '}
                      <span className="text-[var(--wk-muted-fg)]">
                        ({s.via.group_name ?? t('admin.viaDirect')}
                        {s.scope ? `, ${formatScope(s.scope)}` : ''})
                      </span>
                    </li>
                  ))}
                </ul>
              </DataRegion>
              <HiddenCountNote count={roles.data?.hidden_count} />
            </dd>
          </div>
        )}
      </dl>
    </Card>
  );
}

/** Thẻ "Đang sở hữu": GET /users/{id}/ownerships (tài nguyên lõi và module). */
export function OwnershipsCard({ userId }: { userId: string }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const canManage = usePermission('user:manage');
  const query = useQuery({
    queryKey: ['admin', 'users', userId, 'ownerships'],
    queryFn: () => api.GET('/users/{user_id}/ownerships', { path: { user_id: userId } }),
    enabled: canManage.allowed,
  });
  // Gom theo kind để hiện "kind: số lượng"; ref là object tự do nên chỉ lấy tên nếu có.
  const groups = useMemo(() => {
    const map = new Map<string, { module: string; names: string[] }>();
    for (const it of query.data?.items ?? []) {
      const g = map.get(it.kind) ?? { module: it.module, names: [] };
      const ref = it.ref as { name?: unknown; id?: unknown };
      g.names.push(String(ref.name ?? ref.id ?? ''));
      map.set(it.kind, g);
    }
    return [...map.entries()];
  }, [query.data]);
  if (!canManage.allowed) return null;
  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('admin.ownedTitle')}</CardTitle>
      </CardHeader>
      <CardContent>
        <DataRegion
          isLoading={query.isLoading}
          error={query.error}
          isEmpty={groups.length === 0}
          emptyTitle={t('admin.users.ownsNothing')}
          compact
          onRetry={() => void query.refetch()}
        >
          <ul className="space-y-2 text-[length:var(--wk-text-sm)]">
            {groups.map(([kind, g]) => (
              <li key={kind} className="flex items-center justify-between gap-3">
                <span className="min-w-0 truncate">
                  <span className="font-medium">{kind}</span>{' '}
                  <span className="text-[var(--wk-muted-fg)]">({g.module})</span>
                </span>
                <Badge>{g.names.length}</Badge>
              </li>
            ))}
          </ul>
        </DataRegion>
      </CardContent>
    </Card>
  );
}

/** Tab "Token": GET /users/{id}/api-tokens (chỉ metadata, không có bí mật) và thu hồi có xác nhận (DELETE + If-Match). */
export function UserTokensTab({ user }: { user: User }) {
  const permissionName = usePermissionName();
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canManage = usePermission('user:manage');
  const [target, setTarget] = useState<UserApiToken | null>(null);
  const query = useQuery({
    queryKey: ['admin', 'users', user.id, 'api-tokens'],
    queryFn: () => api.GET('/users/{user_id}/api-tokens', { path: { user_id: user.id } }),
  });
  const revoke = useMutation({
    mutationFn: (tok: UserApiToken) =>
      api.DELETE('/users/{user_id}/api-tokens/{token_id}', {
        path: { user_id: user.id, token_id: tok.id },
        ifMatch: `"v${tok.version}"`,
      }),
    onSuccess: () => {
      setTarget(null);
      toast({ title: t('admin.userTokenRevoked'), tone: 'success' });
      void qc.invalidateQueries({ queryKey: ['admin', 'users', user.id, 'api-tokens'] });
    },
  });
  const items = query.data?.items ?? [];
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('user:manage') });
  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('admin.tokensTitle')}</CardTitle>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion
          isLoading={query.isLoading}
          error={query.error}
          isEmpty={items.length === 0}
          onRetry={() => void query.refetch()}
        >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('admin.tokenName')}</TableHead>
                <TableHead>{t('admin.colPrefix')}</TableHead>
                <TableHead>{t('admin.tokenPermissions')}</TableHead>
                <TableHead>{t('admin.tokenLastUsed')}</TableHead>
                <TableHead>{t('admin.tokenExpires')}</TableHead>
                <TableHead>
                  <span className="sr-only">{t('admin.revokeToken')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((tok) => (
                <TableRow key={tok.id}>
                  <TableCell className="font-semibold">{tok.name}</TableCell>
                  <TableCell>
                    <span className="font-mono text-[length:var(--wk-text-xs)]">{tok.prefix}</span>
                  </TableCell>
                  <TableCell>
                    <span className="flex flex-wrap gap-1">
                      {tok.permissions.map((p) => (
                        <Badge key={p}>{p}</Badge>
                      ))}
                      {tok.scope_module ? <Badge variant="primary">{tok.scope_module}</Badge> : null}
                    </span>
                  </TableCell>
                  <TableCell>
                    {tok.last_used_at ? <RelativeTime value={tok.last_used_at} /> : t('admin.tokenNeverUsed')}
                  </TableCell>
                  <TableCell>
                    <RelativeTime value={tok.expires_at} />
                  </TableCell>
                  <TableCell>
                    <Button size="sm" variant="danger" disabledReason={denied} onClick={() => setTarget(tok)}>
                      {t('admin.revokeToken')}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DataRegion>
      </CardContent>
      <ConfirmDialog
        open={target !== null}
        onClose={() => setTarget(null)}
        onConfirm={async () => {
          if (target) await revoke.mutateAsync(target);
        }}
        title={t('admin.revokeUserTokenTitle', { name: target?.name ?? '' })}
        description={t('admin.revokeUserTokenDesc')}
        loading={revoke.isPending}
      />
    </Card>
  );
}
