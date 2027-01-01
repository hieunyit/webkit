import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { z } from 'zod';
import {
  CreateServiceAccountTokenBodySchema,
  useAuth,
  usePermission,
  type ApiToken,
  type ServiceAccount,
} from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  CopyableValue,
  DataRegion,
  Dialog,
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  RelativeTime,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  applyProblemErrorsToForm,
  useIdempotencyKey,
  useToast,
  useWebkitForm,
} from '@hieunyit/webkit-ui';
import { datePlus, toIso } from '../../../lib/formDates';
import { DateInput } from '../../../lib/DateInput';
import { PermissionPicker } from '../rbac/PermissionPicker';
import { usePermissionName } from '../rbac/permissions';


// name lấy từ schema sinh (POST /service-accounts/{id}/tokens); expires_on (ngày, đổi sang Timestamp khi gửi)
// là trường chỉ có ở UI. permissions chọn bằng PermissionPicker (giữ ngoài form, như token cá nhân).
const createSchema = CreateServiceAccountTokenBodySchema.pick({ name: true }).extend({
  expires_on: z.string().min(1),
});

/** Tab "Token" của service account: liệt kê, tạo (token chỉ hiện MỘT lần), thu hồi có xác nhận. */
export function ServiceAccountTokensTab({ account }: { account: ServiceAccount }) {
  const permissionName = usePermissionName();
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const canManage = usePermission('member:manage');
  const [createOpen, setCreateOpen] = useState(false);
  const [created, setCreated] = useState<string | null>(null);
  const [revoking, setRevoking] = useState<ApiToken | null>(null);
  const [errors, setErrors] = useState<string[]>([]);
  const [perms, setPerms] = useState<string[]>([]);
  const idem = useIdempotencyKey(createOpen);

  const query = useQuery({
    queryKey: ['admin', 'service-accounts', account.id, 'tokens'],
    queryFn: () => api.GET('/service-accounts/{service_account_id}/tokens', { path: { service_account_id: account.id } }),
  });
  const form = useWebkitForm(createSchema, { defaultValues: { name: '', expires_on: datePlus(90) } });
  const closeCreate = () => {
    setCreateOpen(false);
    setErrors([]);
    setPerms([]);
    form.reset({ name: '', expires_on: datePlus(90) });
  };

  const onCreate = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      const permissions = perms;
      const res = await api.POST('/service-accounts/{service_account_id}/tokens', {
        path: { service_account_id: account.id },
        body: { name: values.name, expires_at: toIso(values.expires_on, true)!, ...(permissions.length ? { permissions } : {}) },
        idempotencyKey: idem.key,
      });
      closeCreate();
      setCreated(res.token);
      await qc.invalidateQueries({ queryKey: ['admin', 'service-accounts', account.id, 'tokens'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'expires_on']));
    }
  });

  const revoke = useMutation({
    mutationFn: (tok: ApiToken) =>
      api.DELETE('/service-accounts/{service_account_id}/tokens/{token_id}', {
        path: { service_account_id: account.id, token_id: tok.id },
      }),
    onSuccess: () => {
      setRevoking(null);
      toast({ title: t('admin.serviceAccounts.tokenRevoked'), tone: 'success' });
      void qc.invalidateQueries({ queryKey: ['admin', 'service-accounts', account.id, 'tokens'] });
    },
  });

  const items = query.data?.items ?? [];
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('member:manage') });
  const createDenied = denied ?? (account.status === 'disabled' ? t('admin.serviceAccounts.disabledNoToken') : undefined);

  return (
    <Card>
      <CardHeader bordered className="flex-row items-center justify-between gap-3">
        <CardTitle>{t('admin.tokensTitle')}</CardTitle>
        <Button size="sm" disabledReason={createDenied} onClick={() => setCreateOpen(true)}>
          <Plus className="h-4 w-4" aria-hidden="true" />
          {t('admin.serviceAccounts.createToken')}
        </Button>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={items.length === 0} onRetry={() => void query.refetch()}>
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
                    </span>
                  </TableCell>
                  <TableCell>{tok.last_used_at ? <RelativeTime value={tok.last_used_at} /> : t('admin.tokenNeverUsed')}</TableCell>
                  <TableCell>
                    <RelativeTime value={tok.expires_at} />
                  </TableCell>
                  <TableCell>
                    <Button size="sm" variant="danger" disabledReason={denied} onClick={() => setRevoking(tok)}>
                      {t('admin.revokeToken')}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DataRegion>
      </CardContent>

      <FormDialog
        open={createOpen}
        onClose={closeCreate}
        title={t('admin.serviceAccounts.createToken')}
        maxWidthClass="max-w-4xl"
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty || perms.length > 0}
        onSubmit={onCreate}
      >
        <FormErrorSummary errors={errors} />
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <FormField label={t('admin.tokenName')} error={form.formState.errors.name?.message} required>
            <Input {...form.register('name')} />
          </FormField>
          <FormField label={t('admin.tokenExpires')} description={t('admin.serviceAccounts.expiresHelp')} error={form.formState.errors.expires_on?.message} required>
            <DateInput type="date" chooseDate={t('admin.audit.chooseDate')} min={datePlus(1)} max={datePlus(364)} {...form.register('expires_on')} />
          </FormField>
        </div>
        <div className="space-y-2">
          <div>
            <div className="text-[length:var(--wk-text-sm)] font-medium text-[var(--wk-fg)]">{t('admin.tokenPermissions')}</div>
            <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('admin.serviceAccounts.permsHelp')}</p>
          </div>
          <PermissionPicker value={perms} onChange={setPerms} disabled={form.formState.isSubmitting} />
        </div>
      </FormDialog>

      <Dialog
        open={created !== null}
        onClose={() => setCreated(null)}
        title={t('admin.serviceAccounts.tokenCreatedTitle')}
        maxWidthClass="max-w-lg"
        footer={<Button onClick={() => setCreated(null)}>{t('admin.serviceAccounts.tokenSaved')}</Button>}
      >
        <div className="space-y-3">
          <Alert variant="warning" data-testid="wk-token-once">
            {t('admin.serviceAccounts.tokenOnce')}
          </Alert>
          {created && <CopyableValue value={created} full className="break-all text-[length:var(--wk-text-sm)]" />}
        </div>
      </Dialog>

      <ConfirmDialog
        open={revoking !== null}
        onClose={() => setRevoking(null)}
        onConfirm={async () => {
          if (revoking) await revoke.mutateAsync(revoking).catch(() => undefined);
        }}
        title={t('admin.serviceAccounts.revokeTitle', { name: revoking?.name ?? '' })}
        description={t('admin.serviceAccounts.revokeDesc')}
        loading={revoke.isPending}
      />
    </Card>
  );
}
