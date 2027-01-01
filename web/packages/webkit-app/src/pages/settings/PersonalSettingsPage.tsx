import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useUrlState } from '../../lib/urlState';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { ArrowDown, ArrowUp, KeyRound, Laptop, Lock, LogOut, Monitor, Moon, Plus, Smartphone, Sun } from 'lucide-react';
import { z } from 'zod';
import {
  Slot,
  browserTimeZone,
  useAuth,
  usePermissions,
  useSlot,
  useTheme,
  type MfaFactor,
  usePreferenceActions,
  useUserTimeZone,
  ChangeMyPasswordBodySchema,
  CreateMyApiTokenBodySchema,
  UpdateMeBodySchema,
  collectPages,
  errorText,
  readNavigationPreference,
  writeNavigationPreference,
  type NavigationPreference,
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
  FormDialog,
  FormErrorSummary,
  FormField,
  FormPage,
  HubPage,
  Input,
  RelativeTime,
  Select,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  applyProblemErrorsToForm,
  isConflict412,
  useConflict412,
  useToast,
  useWebkitForm,
  versionIfMatch,
  type HubTab,
} from '@hieunyit/webkit-ui';
import { createAttestation } from '../../lib/webauthn';
import { RecoveryCodesList } from '../auth/RecoveryCodesList';
import { useActiveModules } from '../../shell/plugins';
import { ADMIN_ACCESS } from '../../shell/adminAccess';
import { datePlus } from '../../lib/formDates';
import { DateInput } from '../../lib/DateInput';
import { parseScope } from '../../lib/scope';
import { ScopePicker } from '../../lib/ScopePicker';
import { describeUserAgent } from '../../lib/userAgent';
import { PermissionPicker } from '../admin/rbac/PermissionPicker';
import { ChangeEmailButton, LoginHistoryCard, NotificationPreferencesCard, RenameFilterButton } from './ProfileExtras';

type PersonalSettingsSection =
  | 'profile'
  | 'security'
  | 'appearance'
  | 'notifications'
  | 'filters'
  | 'tokens';

// Schema form dựng từ schema zod sinh từ OpenAPI (spec §5 #31).
const profileSchema = UpdateMeBodySchema.required();
const passwordSchema = ChangeMyPasswordBodySchema.extend({
  current_password: ChangeMyPasswordBodySchema.shape.current_password.min(1),
});
// expires_at ở form là ngày (input date); đổi sang Timestamp khi gửi. permissions chọn bằng PermissionPicker.
const tokenSchema = CreateMyApiTokenBodySchema.pick({ name: true, scope: true }).extend({ expires_at: z.string().min(1) });

/** Hành động phá huỷ (xoá token/bộ lọc, thu hồi phiên...): hỏi xác nhận, lỗi hiện trong hộp (không nuốt), thành công thì toast. */
interface PendingAction {
  title: string;
  description?: string;
  confirmLabel: string;
  danger?: boolean;
  run: () => Promise<unknown>;
  successMessage?: string;
}

function useConfirmAction() {
  const { t } = useTranslation('core');
  const { toast } = useToast();
  const [target, setTarget] = useState<PendingAction | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const ask = (action: PendingAction) => {
    setError(null);
    setTarget(action);
  };
  const element = (
    <ConfirmDialog
      open={Boolean(target)}
      onClose={() => {
        if (!busy) setTarget(null);
      }}
      title={target?.title ?? ''}
      description={target?.description}
      confirmLabel={target?.confirmLabel}
      danger={target?.danger ?? true}
      loading={busy}
      error={error}
      onConfirm={async () => {
        if (!target) return;
        setBusy(true);
        setError(null);
        try {
          await target.run();
          if (target.successMessage) toast({ title: target.successMessage, tone: 'success' });
          setTarget(null);
        } catch (err) {
          setError(errorText(err, t));
        } finally {
          setBusy(false);
        }
      }}
    />
  );
  return { ask, element };
}

function ProfileTab() {
  const { t, i18n } = useTranslation('core');
  const { api, user, refreshSession } = useAuth();
  const { toast } = useToast();
  const [errors, setErrors] = useState<string[]>([]);

  const form = useWebkitForm(profileSchema, {
    draftKey: `profile:${user?.id ?? ''}`,
    defaultValues: {
      name: user?.name ?? '',
      locale: (user?.locale === 'en' ? 'en' : 'vi') as 'vi' | 'en',
    },
  });

  // UI-07: PATCH /me gửi If-Match theo ETag của GET /me (cache client); 412 -> hộp so sánh chuẩn.
  const conflict = useConflict412({
    form,
    loadLatest: async () => {
      const me = await api.GET('/me');
      return { values: { name: me.name, locale: (me.locale === 'en' ? 'en' : 'vi') as 'vi' | 'en' } };
    },
    fieldLabels: { name: t('auth.fullName'), locale: t('settings.language') },
  });

  const onSubmit = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.PATCH('/me', { body: values });
      await i18n.changeLanguage(values.locale);
      await refreshSession();
      form.reset(values);
      toast({ title: t('app.savedChanges'), tone: 'success' });
    } catch (err) {
      if (await conflict.handle(err)) return;
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'locale']));
    }
  });

  return (
    <div className="max-w-3xl space-y-4">
      <FormPage
        headingLevel={2}
        title={t('settings.profile.title')}
        onSubmit={onSubmit}
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty}
        conflict={conflict}
        banner={
          <>
            <FormErrorSummary errors={errors} />
          </>
        }
      >
        <FormField label={t('auth.email')}>
          <div className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center">
            <Input value={user?.email ?? ''} readOnly disabled aria-label={t('auth.email')} />
            <ChangeEmailButton />
          </div>
        </FormField>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <FormField label={t('auth.fullName')} error={form.formState.errors.name?.message} required>
            <Input {...form.register('name')} />
          </FormField>
          <FormField label={t('settings.language')}>
            <Select {...form.register('locale')}>
              <option value="vi">{t('app.localeVietnamese')}</option>
              <option value="en">{t('app.localeEnglish')}</option>
            </Select>
          </FormField>
        </div>
      </FormPage>
      <Card>
        <CardHeader bordered>
          <CardTitle>{t('settings.personalDataTitle')}</CardTitle>
        </CardHeader>
        <CardContent>
          <Button variant="outline" onClick={() => window.open(`${api.getBaseUrl()}/me/personal-data`, '_blank', 'noopener,noreferrer')}>
            {t('settings.downloadPersonalData')}
          </Button>
        </CardContent>
      </Card>
    </div>
  );
}

function SecurityTab() {
  const { t } = useTranslation('core');
  const { api, session } = useAuth();
  // policies.step_up off: no action asks for the MFA code again, so neither the banner nor the lock is shown.
  const stepUp = session?.is_step_up_required !== false;
  const qc = useQueryClient();
  const [pwErrors, setPwErrors] = useState<string[]>([]);
  const [showPwForm, setShowPwForm] = useState(false);
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null);

  const pwForm = useWebkitForm(passwordSchema, {
    defaultValues: { current_password: '', new_password: '' },
  });

  const factorsQuery = useQuery({
    queryKey: ['me', 'mfa-factors'],
    queryFn: () => api.GET('/me/mfa-factors'),
  });
  const sessionsQuery = useQuery({
    queryKey: ['me', 'sessions'],
    queryFn: () => api.GET('/me/sessions'),
  });
  const identitiesQuery = useQuery({
    queryKey: ['me', 'identities'],
    queryFn: () => api.GET('/me/identities'),
  });

  const confirmAction = useConfirmAction();
  const askRevokeOthers = () =>
    confirmAction.ask({
      title: t('settings.revokeOthersTitle'),
      description: t('settings.revokeOthersDesc'),
      confirmLabel: t('settings.revokeOthers'),
      successMessage: t('settings.revokeOthersDone'),
      run: async () => {
        await api.POST('/me/sessions:revokeOthers', { body: {} });
        await qc.invalidateQueries({ queryKey: ['me', 'sessions'] });
      },
    });
  const askRevokeSession = (s: { id: string; user_agent?: string | null }) =>
    confirmAction.ask({
      title: t('settings.revokeSessionTitle'),
      description: t('settings.revokeSessionDesc', { device: s.user_agent ? describeUserAgent(s.user_agent) : s.id }),
      confirmLabel: t('nav.signOut'),
      successMessage: t('settings.sessionRevoked'),
      run: async () => {
        await api.DELETE('/me/sessions/{session_id}', { path: { session_id: s.id } });
        await qc.invalidateQueries({ queryKey: ['me', 'sessions'] });
      },
    });

  const [removeTarget, setRemoveTarget] = useState<MfaFactor | null>(null);
  const [addOpen, setAddOpen] = useState(false);
  const [passkeyName, setPasskeyName] = useState('');
  const [factorErrors, setFactorErrors] = useState<string[]>([]);
  const [adding, setAdding] = useState(false);

  // DELETE /me/mfa-factors/{id} (x-elevated: client tự hỏi nhập lại MFA khi gặp reauthentication_required)
  const removeFactor = useMutation({
    mutationFn: (id: string) => api.DELETE('/me/mfa-factors/{factor_id}', { path: { factor_id: id } }),
    onSuccess: () => {
      setRemoveTarget(null);
      void qc.invalidateQueries({ queryKey: ['me', 'mfa-factors'] });
    },
    onError: (err) => {
      setRemoveTarget(null);
      setFactorErrors(applyProblemErrorsToForm(err, () => undefined));
    },
  });

  // POST /me/mfa-factors {type:webauthn,label} -> navigator.credentials.create -> POST :confirm {attestation}
  const addPasskey = async () => {
    setFactorErrors([]);
    if (typeof PublicKeyCredential === 'undefined' || !navigator.credentials?.create) {
      setFactorErrors([t('settings.passkeyUnsupported')]);
      return;
    }
    setAdding(true);
    try {
      const created = (await api.POST('/me/mfa-factors', {
        body: { type: 'webauthn', label: passkeyName.trim() },
      })) as { id: string; creation_options?: unknown };
      const attestation = await createAttestation(created.creation_options);
      await api.POST('/me/mfa-factors/{factor_id}:confirm', {
        path: { factor_id: created.id },
        body: { attestation },
      });
      setAddOpen(false);
      setPasskeyName('');
      void qc.invalidateQueries({ queryKey: ['me', 'mfa-factors'] });
    } catch (err) {
      setFactorErrors(applyProblemErrorsToForm(err, () => undefined));
      setAddOpen(false);
    } finally {
      setAdding(false);
    }
  };

  // Tạo lại mã khôi phục làm mất hiệu lực bộ cũ: hỏi trước, lỗi hiện trong hộp.
  const askRegenCodes = () =>
    confirmAction.ask({
      title: t('settings.regenerateRecoveryTitle'),
      description: t('settings.regenerateRecoveryDesc'),
      confirmLabel: t('settings.regenerateRecovery'),
      run: async () => {
        const res = await api.POST('/me/recovery-codes:regenerate', { body: {} });
        setRecoveryCodes(res.recovery_codes);
      },
    });

  const onChangePassword = pwForm.handleSubmit(async (values) => {
    setPwErrors([]);
    try {
      await api.PUT('/me/password', { body: values });
      pwForm.reset();
      setShowPwForm(false);
    } catch (err) {
      setPwErrors(applyProblemErrorsToForm(err, pwForm.setError, ['current_password', 'new_password']));
    }
  });

  return (
    <div className="min-w-0 max-w-full space-y-4">
      {stepUp && <Alert variant="info">{t('settings.mfaReauthBanner')}</Alert>}

      {/* Password section */}
      <Card>
        <CardHeader bordered className="flex-row items-center justify-between gap-3">
          <CardTitle>{t('settings.passwordSection', t('settings.changePassword'))}</CardTitle>
          <Button variant="outline" size="sm" onClick={() => setShowPwForm((v) => !v)}>
            {t('settings.changePassword')}
          </Button>
        </CardHeader>
        <CardContent className="space-y-3">
          <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
            {t('settings.passwordHelp')}
          </p>
          {showPwForm && (
            <form onSubmit={onChangePassword} className="space-y-3 border-t border-[var(--wk-border)] pt-3" noValidate>
              <FormErrorSummary errors={pwErrors} />
              <FormField
                label={t('settings.currentPassword')}
                error={pwForm.formState.errors.current_password?.message}
                required
              >
                <Input type="password" {...pwForm.register('current_password')} />
              </FormField>
              <FormField
                label={t('auth.newPassword')}
                error={pwForm.formState.errors.new_password?.message}
                required
              >
                <Input type="password" {...pwForm.register('new_password')} />
              </FormField>
              <div className="flex items-center gap-2">
                <Button type="submit" disabled={pwForm.formState.isSubmitting}>
                  {t('app.save')}
                </Button>
                <Button variant="outline" onClick={() => setShowPwForm(false)}>
                  {t('app.cancel')}
                </Button>
              </div>
            </form>
          )}
        </CardContent>
      </Card>

      {/* MFA factors section */}
      <Card>
        <CardHeader bordered className="flex-row flex-wrap items-center justify-between gap-3">
          <div className="min-w-0 flex-1">
            <CardTitle>{t('settings.mfaDevices')}</CardTitle>
            <p className="mt-0.5 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
              {t('settings.mfaAtLeastOne')}
            </p>
          </div>
          <Button variant="outline" size="sm" onClick={() => setAddOpen(true)}>
            <Plus className="h-3.5 w-3.5" aria-hidden="true" />
            {t('settings.addPasskey')}
          </Button>
        </CardHeader>
        {factorErrors.length > 0 && (
          <CardContent className="pb-0">
            <FormErrorSummary errors={factorErrors} />
          </CardContent>
        )}
        <CardContent className="p-0">
          <DataRegion
            isLoading={factorsQuery.isLoading}
            error={factorsQuery.error}
            isEmpty={(factorsQuery.data?.items.length ?? 0) === 0}
          >
            <ul className="divide-y divide-[var(--wk-border)]">
              {(factorsQuery.data?.items ?? []).map((f) => {
                const isPasskey = f.type === 'webauthn';
                return (
                  <li key={f.id} className="flex items-center gap-3 px-5 py-4">
                    <span className="flex shrink-0 text-[var(--wk-muted-fg)]">
                      {isPasskey ? (
                        <KeyRound className="h-5 w-5" aria-hidden="true" />
                      ) : (
                        <Smartphone className="h-5 w-5" aria-hidden="true" />
                      )}
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2 font-medium text-[var(--wk-fg)]">
                        <span>{f.label}</span>
                        {isPasskey && (
                          <Badge variant="success">{t('settings.phishingResistant')}</Badge>
                        )}
                      </div>
                      <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                        {f.type.toUpperCase()} · <RelativeTime value={f.created_at} />
                      </div>
                    </div>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={(factorsQuery.data?.items.length ?? 0) <= 1}
                      onClick={() => setRemoveTarget(f)}
                    >
                      {t('settings.removeFactor')}
                    </Button>
                  </li>
                );
              })}
            </ul>
          </DataRegion>
        </CardContent>
      </Card>

      <ConfirmDialog
        open={Boolean(removeTarget)}
        onClose={() => setRemoveTarget(null)}
        title={t('settings.removeFactorTitle')}
        description={t('settings.removeFactorDesc', { label: removeTarget?.label ?? '' })}
        confirmLabel={t('settings.removeFactor')}
        loading={removeFactor.isPending}
        onConfirm={() => (removeTarget ? removeFactor.mutateAsync(removeTarget.id).catch(() => undefined) : undefined)}
      />
      <FormDialog
        open={addOpen}
        onClose={() => {
          setAddOpen(false);
          setPasskeyName('');
        }}
        title={t('settings.addPasskey')}
        maxWidthClass="max-w-md"
        isSubmitting={adding}
        isDirty={passkeyName.trim() !== ''}
        submitDisabled={passkeyName.trim() === ''}
        submitLabel={t('settings.addPasskey')}
        onSubmit={(e) => {
          e.preventDefault();
          void addPasskey();
        }}
      >
        <FormField label={t('settings.passkeyLabel')} required>
          <Input value={passkeyName} maxLength={100} onChange={(e) => setPasskeyName(e.target.value)} />
        </FormField>
      </FormDialog>
      {confirmAction.element}

      {/* Recovery codes section */}
      <Card>
        <CardHeader bordered={Boolean(recoveryCodes)} className="flex-row flex-wrap items-center justify-between gap-3">
          <div className="min-w-0 flex-1">
            <CardTitle>{t('settings.recoveryCodesSection')}</CardTitle>
            <p className="mt-0.5 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
              {t('settings.recoveryCodesDesc')}
            </p>
          </div>
          <Button variant="outline" size="sm" onClick={askRegenCodes}>
            {stepUp && <Lock className="h-3 w-3" aria-hidden="true" />}
            {t('settings.regenerateRecovery')}
          </Button>
        </CardHeader>
        {recoveryCodes && (
          <CardContent>
            <Alert variant="warning">
              <div className="mb-2 font-medium">{t('auth.recoveryCodesWarning')}</div>
              <RecoveryCodesList codes={recoveryCodes} />
            </Alert>
          </CardContent>
        )}
      </Card>

      {/* Active sessions table */}
      <Card className="min-w-0 max-w-full overflow-hidden">
        <CardHeader bordered className="flex-row flex-wrap items-center justify-between gap-3">
          <CardTitle>{t('settings.activeSessions')}</CardTitle>
          <Button variant="danger" size="sm" onClick={askRevokeOthers}>
            <LogOut className="h-3.5 w-3.5" aria-hidden="true" />
            {t('settings.revokeOthers')}
          </Button>
        </CardHeader>
        <CardContent className="min-w-0 max-w-full overflow-x-auto p-0">
          <DataRegion
            isLoading={sessionsQuery.isLoading}
            error={sessionsQuery.error}
            isEmpty={(sessionsQuery.data?.items.length ?? 0) === 0}
          >
            <Table className="max-lg:block">
              <TableHeader className="max-lg:sr-only">
                <TableRow>
                  <TableHead>{t('settings.device')}</TableHead>
                  <TableHead className="w-[180px]">{t('settings.ipAddress')}</TableHead>
                  <TableHead className="w-[140px]">{t('settings.activity')}</TableHead>
                  <TableHead className="w-[110px]">
                    <span className="sr-only">{t('app.actions')}</span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody className="max-lg:block">
                {(sessionsQuery.data?.items ?? []).map((s) => (
                  <TableRow key={s.id} className="max-lg:grid max-lg:gap-3 max-lg:p-4 max-lg:[&>td]:min-w-0 max-lg:[&>td]:p-0 max-lg:[overflow-wrap:anywhere]">
                    <TableCell>
                      <span className="flex flex-wrap items-center gap-2">
                        <Monitor className="h-[18px] w-[18px] shrink-0 text-[var(--wk-muted-fg)]" aria-hidden="true" />
                        <span className="min-w-0 flex-1 font-medium text-[var(--wk-fg)] [overflow-wrap:anywhere]" title={s.user_agent || undefined}>{s.user_agent ? describeUserAgent(s.user_agent) : s.id}</span>
                        {s.is_current && <Badge variant="primary">{t('settings.currentSession')}</Badge>}
                      </span>
                    </TableCell>
                    <TableCell>
                      <span className="mb-1 block text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] lg:hidden">{t('settings.ipAddress')}</span>
                      {s.ip ? <CopyableValue value={s.ip} /> : <span className="text-[var(--wk-muted-fg)]">—</span>}
                    </TableCell>
                    <TableCell className="text-[var(--wk-muted-fg)]">
                      <span className="mb-1 block text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] lg:hidden">{t('settings.activity')}</span>
                      {s.is_current ? t('settings.activeNow') : <RelativeTime value={s.created_at} />}
                    </TableCell>
                    <TableCell className={s.is_current ? 'max-lg:hidden' : 'text-right'}>
                      {!s.is_current && (
                        <Button size="sm" variant="outline" onClick={() => askRevokeSession(s)}>
                          {t('nav.signOut')}
                        </Button>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </DataRegion>
        </CardContent>
      </Card>

      {/* Linked SSO identities */}
      <Card>
        <CardHeader bordered>
          <CardTitle>{t('settings.linkedIdentities')}</CardTitle>
        </CardHeader>
        <CardContent className="p-0">
          <DataRegion
            isLoading={identitiesQuery.isLoading}
            error={identitiesQuery.error}
            isEmpty={(identitiesQuery.data?.items.length ?? 0) === 0}
          >
            <ul className="divide-y divide-[var(--wk-border)]">
              {(identitiesQuery.data?.items ?? []).map((id) => (
                <li key={id.id} className="flex flex-wrap items-center gap-3 px-5 py-4">
                  <KeyRound className="h-5 w-5 shrink-0 text-[var(--wk-muted-fg)]" aria-hidden="true" />
                  <div className="min-w-0 flex-1">
                    <div className="font-medium text-[var(--wk-fg)]">
                      {id.provider_id}
                    </div>
                    <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                      {id.email_at_link} · <RelativeTime value={id.linked_at} />
                    </div>
                  </div>
                  <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                    {t('settings.linkedAdminOnly')}
                  </span>
                </li>
              ))}
            </ul>
          </DataRegion>
        </CardContent>
      </Card>
      <LoginHistoryCard />
    </div>
  );
}

function AppearanceTab() {
  const { t, i18n } = useTranslation('core');
  const { theme, density } = useTheme();
  const { preferences } = useAuth();
  const modules = useActiveModules();
  const { hasPermission } = usePermissions();
  const actions = usePreferenceActions();
  const { toast } = useToast();
  const [navigation, setNavigation] = useState<NavigationPreference>(readNavigationPreference);
  const navEntries = React.useMemo(() => {
    const entries: Array<{ to: string; label: string; section: 'main' | 'admin' }> = [{ to: '/', label: t('nav.home'), section: 'main' }];
    const admin = [
      ['/admin/iam', 'nav.adminIam', ADMIN_ACCESS.iam],
      ['/admin/rbac', 'nav.adminRbac', ADMIN_ACCESS.rbac],
      ['/admin/security', 'nav.adminSecurity', ADMIN_ACCESS.security],
      ['/admin/system', 'nav.adminSystem', ADMIN_ACCESS.system],
    ] as const;
    for (const [to, key, permissions] of admin) {
      if (permissions.some((permission) => hasPermission(permission))) entries.push({ to, label: t(key), section: 'admin' });
    }
    for (const mod of modules) {
      for (const item of mod.nav) {
        if (hasPermission(item.permission)) {
          entries.push({
            to: item.to,
            label: i18n.exists(`${mod.id}:${item.label}`) ? i18n.t(`${mod.id}:${item.label}`) : item.label,
            section: item.section,
          });
        }
      }
    }
    return entries;
  }, [modules, hasPermission, t, i18n]);
  const saveNavigation = (nextOrder: string[], nextHidden: string[]) => {
    const next = { order: nextOrder, hidden: nextHidden };
    setNavigation(next);
    writeNavigationPreference(next);
  };
  const persist = (p: Promise<unknown>) =>
    void p.catch((err) =>
      toast({
        // 412: tuỳ chọn vừa đổi ở nơi khác; tải lại trang nếu thao tác tiếp tục thất bại.
        title: isConflict412(err) ? t('errors.conflict412Toast') : errorText(err, t),
        tone: 'danger',
      }),
    );
  const effectiveTz = useUserTimeZone();
  const zones = React.useMemo(() => {
    let list: string[] = [];
    try {
      list = (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.('timeZone') ?? [];
    } catch {
      list = [];
    }
    return list.includes(effectiveTz) ? list : [effectiveTz, ...list];
  }, [effectiveTz]);

  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('settings.appearance')}</CardTitle>
      </CardHeader>
      <CardContent className="border-b border-[var(--wk-border)] bg-[var(--wk-subtle)]">
        <p id="appearance-theme" className="mb-3 font-medium">{t('settings.theme')}</p>
        <div role="group" aria-labelledby="appearance-theme" className="grid grid-cols-3 gap-2 sm:gap-4">
          {([
            { id: 'light', icon: Sun, label: t('settings.themeLight') },
            { id: 'dark', icon: Moon, label: t('settings.themeDark') },
            { id: 'system', icon: Laptop, label: t('settings.themeSystem') },
          ] as const).map(({ id, icon: Icon, label }) => (
            <button
              key={id}
              type="button"
              aria-pressed={theme === id}
              onClick={() => { if (theme !== id) persist(actions.setTheme(id)); }}
              className="flex min-w-0 flex-col items-center justify-center gap-2 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-1 py-3 text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)] transition-colors hover:border-[var(--wk-control-border)] aria-pressed:border-[var(--wk-primary)] aria-pressed:bg-[var(--wk-primary-soft)] aria-pressed:text-[var(--wk-primary)] sm:flex-row sm:text-[length:var(--wk-text-sm)]"
            >
              <Icon aria-hidden="true" className="h-5 w-5 shrink-0" />
              {label}
            </button>
          ))}
        </div>
      </CardContent>
      <CardContent className="grid grid-cols-1 gap-4 md:grid-cols-3">
        <FormField label={t('settings.density')}>
          <Select value={density} onChange={(e) => persist(actions.setDensity(e.target.value as 'comfortable' | 'compact'))}>
            <option value="comfortable">{t('settings.densityComfortable')}</option>
            <option value="compact">{t('settings.densityCompact')}</option>
          </Select>
        </FormField>
        <FormField label={t('settings.timezone')} description={t('settings.timezoneHint', { tz: effectiveTz })}>
          <Select
            value={preferences?.timezone ?? ''}
            onChange={(e) => persist(actions.setTimezone(e.target.value))}
          >
            <option value="">{t('settings.timezoneAuto', { tz: browserTimeZone() })}</option>
            {zones.map((z) => (
              <option key={z} value={z}>
                {z}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField label={t('settings.language')}>
          <Select
            value={i18n.language}
            onChange={(e) => persist(actions.setLocale(e.target.value === 'en' ? 'en' : 'vi'))}
          >
            <option value="vi">{t('app.localeVietnamese')}</option>
            <option value="en">{t('app.localeEnglish')}</option>
          </Select>
        </FormField>
      </CardContent>
      <CardContent className="space-y-3 border-t border-[var(--wk-border)]">
        <div>
          <h3 className="text-[length:var(--wk-text-sm)] font-semibold">{t('settings.navigationTitle')}</h3>
          <p className="mt-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('settings.navigationHint')}</p>
        </div>
        <ol className="divide-y divide-[var(--wk-border)] overflow-hidden rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)]">
          {[...navEntries]
            .sort((a, b) => {
              if (a.section !== b.section) return a.section === 'main' ? -1 : 1;
              const saved = navigation.order;
              const ai = saved.indexOf(a.to);
              const bi = saved.indexOf(b.to);
              return (ai < 0 ? Number.MAX_SAFE_INTEGER : ai) - (bi < 0 ? Number.MAX_SAFE_INTEGER : bi);
            })
            .map((entry, index, ordered) => {
              const hidden = navigation.hidden.includes(entry.to);
              const toggleHidden = () => {
                const old = navigation.hidden;
                saveNavigation(navigation.order.length ? navigation.order : ordered.map((item) => item.to), hidden ? old.filter((p) => p !== entry.to) : [...old, entry.to]);
              };
              const move = (delta: number) => {
                const next = ordered.map((item) => item.to);
                const target = index + delta;
                if (target < 0 || target >= next.length || ordered[target]?.section !== entry.section || entry.to === '/') return;
                [next[index], next[target]] = [next[target]!, next[index]!];
                saveNavigation(next, navigation.hidden);
              };
              return (
                <li key={entry.to} className="flex flex-wrap items-center gap-2 px-3 py-2.5 transition-colors hover:bg-[var(--wk-subtle)] sm:gap-3">
                  <span className={`min-w-0 flex-1 truncate text-[length:var(--wk-text-sm)] ${hidden ? 'text-[var(--wk-muted-fg)] line-through' : ''}`}>{entry.label}</span>
                  <Button type="button" variant="ghost" size="sm" disabled={entry.to === '/' || index === 0 || ordered[index - 1]?.section !== entry.section} aria-label={t('settings.navigationMoveUp', { name: entry.label })} onClick={() => move(-1)}><ArrowUp className="h-4 w-4" aria-hidden="true" /></Button>
                  <Button type="button" variant="ghost" size="sm" disabled={entry.to === '/' || index === ordered.length - 1 || ordered[index + 1]?.section !== entry.section} aria-label={t('settings.navigationMoveDown', { name: entry.label })} onClick={() => move(1)}><ArrowDown className="h-4 w-4" aria-hidden="true" /></Button>
                  <Switch checked={!hidden} disabled={entry.to === '/'} aria-label={hidden ? t('settings.navigationShow', { name: entry.label }) : t('settings.navigationHide', { name: entry.label })} onCheckedChange={toggleHidden} />
                </li>
              );
            })}
        </ol>
      </CardContent>
    </Card>
  );
}

function NotificationsTab() {
  const { t } = useTranslation('core');
  const { preferences, updatePreferences } = useAuth();
  const save = useMutation({ mutationFn: updatePreferences });
  const channels = [
    ['in_app', t('settings.inAppNotifications')],
    ['email', t('settings.emailNotifications')],
    ['job_finished', t('settings.jobFinishedNotifications')],
  ] as const;

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader bordered>
          <CardTitle>{t('settings.notifications')}</CardTitle>
        </CardHeader>
        <CardContent className="divide-y divide-[var(--wk-border)] p-0">
          {channels.map(([field, label]) => {
            const preference = preferences?.notifications?.[field];
            return (
              <div key={field} className="flex items-center justify-between px-5 py-4">
                <span>{label}</span>
                <Switch
                  aria-label={label}
                  checked={preference !== false && preference !== 'off'}
                  disabled={save.isPending}
                  onCheckedChange={(checked) => save.mutate({ notifications: { [field]: checked } })}
                />
              </div>
            );
          })}
          <div className="flex items-center justify-between px-5 py-4 opacity-75">
            <span>{t('settings.securityAlertsLocked')}</span>
            <Switch aria-label={t('settings.securityAlertsLocked')} checked disabled onCheckedChange={() => undefined} />
          </div>
        </CardContent>
      </Card>
      <NotificationPreferencesCard />
    </div>
  );
}

function SavedFiltersTab() {
  const { t } = useTranslation('core');
  const { api, user } = useAuth();
  const qc = useQueryClient();

  const query = useQuery({
    queryKey: ['me', 'saved-filters'],
    queryFn: async () => collectPages(
      (page_token) => api.GET('/me/saved-filters', { query: { page_token, page_size: 200 } }),
      Infinity,
    ),
  });
  const confirmAction = useConfirmAction();

  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('settings.filters')}</CardTitle>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion
          isLoading={query.isLoading}
          error={query.error}
          isEmpty={(query.data?.rows.length ?? 0) === 0}
        >
          <ul className="divide-y divide-[var(--wk-border)]">
            {(query.data?.rows ?? []).map((f) => (
              <li key={f.id} className="flex items-center justify-between px-5 py-3.5">
                <div>
                  <div className="font-medium text-[var(--wk-fg)]">{f.name}</div>
                  <div className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                    {f.target}: {f.query}
                  </div>
                </div>
                {user?.id === f.owner_user_id && (
                  <span className="flex items-center gap-2">
                    <RenameFilterButton filter={f} />
                    <Button
                      size="sm"
                      variant="danger"
                      onClick={() =>
                        confirmAction.ask({
                          title: t('settings.deleteFilterTitle', { name: f.name }),
                          description: t('settings.deleteFilterDesc'),
                          confirmLabel: t('app.delete'),
                          successMessage: t('settings.filterDeleted'),
                          run: async () => {
                            await api.DELETE('/me/saved-filters/{saved_filter_id}', {
                              path: { saved_filter_id: f.id },
                              ifMatch: versionIfMatch(f.version),
                            });
                            await qc.invalidateQueries({ queryKey: ['me', 'saved-filters'] });
                          },
                        })
                      }
                    >
                      {t('app.delete')}
                    </Button>
                  </span>
                )}
              </li>
            ))}
          </ul>
        </DataRegion>
      </CardContent>
      {confirmAction.element}
    </Card>
  );
}

function ApiTokensTab({
  createOpen,
  onCreateOpenChange,
}: {
  createOpen: boolean;
  onCreateOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const [createdToken, setCreatedToken] = useState<string | null>(null);
  const [errors, setErrors] = useState<string[]>([]);

  const query = useQuery({
    queryKey: ['me', 'api-tokens'],
    queryFn: () => api.GET('/me/api-tokens'),
  });

  const form = useWebkitForm(tokenSchema, {
    defaultValues: { name: '', expires_at: '', scope: '' },
  });
  const { permissions: myPerms } = usePermissions();
  const [tokenPerms, setTokenPerms] = useState<string[]>([]);
  const [permError, setPermError] = useState<string | null>(null);
  const confirmAction = useConfirmAction();

  const closeCreate = () => {
    onCreateOpenChange(false);
    setErrors([]);
    setPermError(null);
    setTokenPerms([]);
    form.reset({ name: '', expires_at: '', scope: '' });
  };

  const onCreate = form.handleSubmit(async (values) => {
    setErrors([]);
    setPermError(null);
    const scope = (values.scope ?? '').trim();
    if (scope && !parseScope(scope)) {
      form.setError('scope', { message: t('settings.tokenScopeInvalid') });
      return;
    }
    if (tokenPerms.length === 0) {
      setPermError(t('settings.tokenNeedPermission'));
      return;
    }
    try {
      const res = await api.POST('/me/api-tokens', {
        body: {
          name: values.name,
          permissions: tokenPerms,
          ...(scope ? { scope } : {}),
          expires_at: new Date(values.expires_at).toISOString(),
        },
      });
      setCreatedToken(res.token ?? null);
      closeCreate();
      await qc.invalidateQueries({ queryKey: ['me', 'api-tokens'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'expires_at', 'scope']));
    }
  });

  const items = query.data?.items ?? [];

  return (
    <div className="space-y-4">
      {createdToken && (
        <Alert variant="warning">
          <div className="mb-1 font-medium">{t('settings.tokenCreatedOnce')}</div>
          <CopyableValue value={createdToken} full />
        </Alert>
      )}
      <Card className="overflow-hidden">
        <CardHeader bordered>
          <CardTitle>{t('settings.tokens')}</CardTitle>
        </CardHeader>
        <CardContent className="p-0">
          <DataRegion
            isLoading={query.isLoading}
            error={query.error}
            isEmpty={items.length === 0}
            onRetry={() => void query.refetch()}
          >
            <Table className="max-lg:block">
              <TableHeader className="max-lg:sr-only">
                <TableRow>
                  <TableHead>{t('settings.tokenName')}</TableHead>
                  <TableHead>{t('settings.tokenPermissions')}</TableHead>
                  <TableHead className="w-[160px]">{t('settings.tokenExpiresAt')}</TableHead>
                  <TableHead className="w-[100px] text-right">
                    <span className="sr-only">{t('app.actions')}</span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody className="max-lg:block">
                {items.map((tok) => (
                  <TableRow key={tok.id} className="max-lg:grid max-lg:gap-3 max-lg:p-4 max-lg:[&>td]:min-w-0 max-lg:[&>td]:p-0 max-lg:[overflow-wrap:anywhere]">
                    <TableCell className="font-medium text-[var(--wk-fg)]">{tok.name}</TableCell>
                    <TableCell>
                      <span className="mb-1 block text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] lg:hidden">{t('settings.tokenPermissions')}</span>
                      <div className="flex flex-wrap gap-1">
                        {(tok.permissions ?? []).map((p) => (
                          <Badge key={p} className="h-auto min-h-6 max-w-full whitespace-normal [overflow-wrap:anywhere]">{p}</Badge>
                        ))}
                      </div>
                    </TableCell>
                    <TableCell className="text-[var(--wk-muted-fg)]">
                      <span className="mb-1 block text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] lg:hidden">{t('settings.tokenExpiresAt')}</span>
                      <RelativeTime value={tok.expires_at} />
                    </TableCell>
                    <TableCell className="text-right">
                      <Button
                        size="sm"
                        variant="danger"
                        onClick={() =>
                          confirmAction.ask({
                            title: t('settings.deleteTokenTitle', { name: tok.name }),
                            description: t('settings.deleteTokenDesc'),
                            confirmLabel: t('app.delete'),
                            successMessage: t('settings.tokenDeleted'),
                            run: async () => {
                              await api.DELETE('/me/api-tokens/{token_id}', { path: { token_id: tok.id } });
                              await qc.invalidateQueries({ queryKey: ['me', 'api-tokens'] });
                            },
                          })
                        }
                      >
                        {t('app.delete')}
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </DataRegion>
        </CardContent>
      </Card>

      <FormDialog
        open={createOpen}
        onClose={closeCreate}
        title={t('settings.createToken')}
        maxWidthClass="max-w-4xl"
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty || tokenPerms.length > 0}
        onSubmit={onCreate}
      >
        <FormErrorSummary errors={errors} />
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <FormField label={t('settings.tokenName')} error={form.formState.errors.name?.message} required>
            <Input {...form.register('name')} />
          </FormField>
          <FormField label={t('settings.tokenExpiresAt')} description={t('settings.tokenMaxExpiry')} error={form.formState.errors.expires_at?.message} required>
            <DateInput type="date" chooseDate={t('settings.chooseDate')} min={datePlus(1)} max={datePlus(90)} {...form.register('expires_at')} />
          </FormField>
        </div>
        <FormField label={t('settings.tokenScope')} description={t('settings.tokenScopeHint')} error={form.formState.errors.scope?.message}>
          <ScopePicker
            value={form.watch('scope') ?? ''}
            onChange={(v) => form.setValue('scope', v, { shouldDirty: true, shouldValidate: false })}
            permissions={tokenPerms}
          />
        </FormField>
        <div className="space-y-2">
          <div>
            <div className="text-[length:var(--wk-text-sm)] font-medium text-[var(--wk-fg)]">
              {t('settings.tokenPermissions')}
              <span aria-hidden="true" className="ml-0.5 text-[var(--wk-danger)]">
                *
              </span>
            </div>
            <p className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('settings.tokenPermissionsHint')}</p>
          </div>
          <PermissionPicker
            value={tokenPerms}
            onChange={(next) => {
              setTokenPerms(next);
              if (next.length > 0) setPermError(null);
            }}
            allowedCodes={myPerms}
          />
          {permError && (
            <p role="alert" className="text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-danger)]">
              {permError}
            </p>
          )}
        </div>
      </FormDialog>
      {confirmAction.element}
    </div>
  );
}

export default function PersonalSettingsPage({
  section,
}: {
  section: PersonalSettingsSection;
}) {
  const { t } = useTranslation('core');
  const navigate = useNavigate();
  const extraTabs = useSlot('settings.personal.tabs');
  const [{ tab: activeExtra }, setUrl] = useUrlState({ tab: { default: '', oneOf: extraTabs.map((slot) => slot.id) } });
  const [createTokenOpen, setCreateTokenOpen] = useState(false);
  const wrap = (node: React.ReactNode) => <div className="min-w-0 w-full max-w-full">{node}</div>;

  const tabs: HubTab[] = [
    { id: 'profile', label: t('settings.profile.title'), content: wrap(<ProfileTab />) },
    { id: 'security', label: t('settings.security'), content: wrap(<SecurityTab />) },
    { id: 'appearance', label: t('settings.appearance'), content: wrap(<AppearanceTab />) },
    { id: 'notifications', label: t('settings.notifications'), content: wrap(<NotificationsTab />) },
    { id: 'filters', label: t('settings.filters'), content: wrap(<SavedFiltersTab />) },
    {
      id: 'tokens',
      label: t('settings.tokens'),
      content: wrap(<ApiTokensTab createOpen={createTokenOpen} onCreateOpenChange={setCreateTokenOpen} />),
      actions: (
        <Button onClick={() => setCreateTokenOpen(true)}>
          <Plus className="h-4 w-4" aria-hidden="true" />
          {t('settings.createToken')}
        </Button>
      ),
    },
    ...extraTabs.map((slot) => ({
      id: slot.id,
      label: slot.title ? t(slot.title, { ns: slot.moduleId, defaultValue: slot.title }) : slot.id,
      content: wrap(<Slot name="settings.personal.tabs" onlyId={slot.id} slotProps={{ activeId: slot.id }} />),
    })),
  ];

  const activeTab = activeExtra || section;

  return (
    <HubPage
      title={t('settings.title')}
      tabs={tabs}
      activeTab={activeTab}
      onTabChange={(id) => {
        if (extraTabs.some((s) => s.id === id)) {
          setUrl({ tab: id });
          return;
        }
        void navigate({ to: `/settings/${id}` });
      }}
    />
  );
}
