import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth, usePermission, type User, type UserIdentity } from '@hieunyit/webkit-core';
import {
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  DataRegion,
  RelativeTime,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  useToast,
} from '@hieunyit/webkit-ui';
import { usePermissionName } from '../rbac/permissions';

/** Tab "Liên kết SSO": GET /users/{id}/identities; gỡ liên kết = DELETE kèm If-Match (version của identity). */
export function UserIdentitiesTab({ user }: { user: User }) {
  const permissionName = usePermissionName();
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canManage = usePermission('user:manage');
  const [target, setTarget] = useState<UserIdentity | null>(null);
  const key = ['admin', 'users', user.id, 'identities'];
  const query = useQuery({
    queryKey: key,
    queryFn: () => api.GET('/users/{user_id}/identities', { path: { user_id: user.id } }),
  });
  const unlink = useMutation({
    mutationFn: (i: UserIdentity) =>
      api.DELETE('/users/{user_id}/identities/{identity_id}', {
        path: { user_id: user.id, identity_id: i.id },
        ifMatch: `"v${i.version ?? 1}"`,
      }),
    onSuccess: () => {
      setTarget(null);
      toast({ title: t('admin.users.identityUnlinked'), tone: 'success' });
      void qc.invalidateQueries({ queryKey: key });
    },
  });
  const items = query.data?.items ?? [];
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('user:manage') });
  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('admin.users.identitiesTitle')}</CardTitle>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={items.length === 0} onRetry={() => void query.refetch()}>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('admin.users.idpProvider')}</TableHead>
                <TableHead>{t('admin.users.idpSubject')}</TableHead>
                <TableHead>{t('admin.users.idpEmail')}</TableHead>
                <TableHead>{t('admin.users.idpLinkedAt')}</TableHead>
                <TableHead>{t('admin.users.idpLastLogin')}</TableHead>
                <TableHead>
                  <span className="sr-only">{t('admin.users.unlink')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((i) => (
                <TableRow key={i.id}>
                  <TableCell className="font-semibold">{i.provider_id}</TableCell>
                  <TableCell>
                    <span className="font-mono text-[length:var(--wk-text-xs)]">{i.subject}</span>
                  </TableCell>
                  <TableCell>{i.email_at_link}</TableCell>
                  <TableCell>
                    <RelativeTime value={i.linked_at} />
                  </TableCell>
                  <TableCell>{i.last_login_at ? <RelativeTime value={i.last_login_at} /> : t('admin.neverLoggedIn')}</TableCell>
                  <TableCell>
                    <Button size="sm" variant="danger" disabledReason={denied} onClick={() => setTarget(i)}>
                      {t('admin.users.unlink')}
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
          if (target) await unlink.mutateAsync(target);
        }}
        title={t('admin.users.unlinkTitle', { provider: target?.provider_id ?? '' })}
        description={t('admin.users.unlinkDesc')}
        loading={unlink.isPending}
      />
    </Card>
  );
}
