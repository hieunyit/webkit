import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Lock, LockOpen, MoreHorizontal, Pencil, ShieldOff } from 'lucide-react';
import { LockUserBodySchema, UpdateUserBodySchema, useAuth, usePermission, type User } from '@hieunyit/webkit-core';
import {
  Button,
  Dialog,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  Select,
  Textarea,
  applyProblemErrorsToForm,
  useConflict412,
  useToast,
  useWebkitForm,
  versionIfMatch,
} from '@hieunyit/webkit-ui';
import { useUserLifecycle } from './users/UserLifecycle';
import { usePermissionName } from './rbac/permissions';

// Schema sinh từ OpenAPI (PATCH /users/{id}; :lock và :resetMfa cùng body {reason}).
const editSchema = UpdateUserBodySchema.pick({ name: true, locale: true }).required();
const reasonSchema = LockUserBodySchema;

type Dialogs = 'edit' | 'lock' | 'unlock' | 'resetMfa' | null;

/**
 * Nhóm thao tác trên một người dùng: sửa hồ sơ (PATCH /users/{id}), khoá/mở khoá
 * (:lock/:unlock), đặt lại MFA (:resetMfa). Mọi nút gắn quyền user:manage.
 * Các thao tác ghi cần If-Match nên GET /users/{id} trước để nạp ETag.
 */
export function UserActions({ user, onChanged }: { user: User; onChanged: () => void }) {
  const permissionName = usePermissionName();
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const { toast } = useToast();
  const canManage = usePermission('user:manage');
  const [open, setOpen] = useState<Dialogs>(null);
  const [errors, setErrors] = useState<string[]>([]);
  const denied = canManage.allowed ? undefined : t('admin.requiresPermission', { permission: permissionName('user:manage') });

  const editForm = useWebkitForm(editSchema, {
    defaultValues: { name: user.name, locale: user.locale === 'en' ? 'en' : 'vi' },
  });
  const reasonForm = useWebkitForm(reasonSchema, { defaultValues: { reason: '' } });
  // UI-07: sửa hồ sơ gửi If-Match theo version đã thấy lúc mở form; 412 -> hộp so sánh chuẩn.
  const toEditValues = (u: User) => ({ name: u.name, locale: (u.locale === 'en' ? 'en' : 'vi') as 'vi' | 'en' });
  const conflict = useConflict412({
    form: editForm,
    loadLatest: async () => {
      const latest = await api.GET('/users/{user_id}', { path: { user_id: user.id } });
      return { values: toEditValues(latest), etag: versionIfMatch(latest.version) };
    },
    fieldLabels: { name: t('admin.colName'), locale: t('admin.colLocale') },
  });
  const openEdit = () => {
    editForm.reset(toEditValues(user));
    conflict.begin(versionIfMatch(user.version));
    setErrors([]);
    setOpen('edit');
  };
  const lifecycle = useUserLifecycle(user, onChanged);

  const close = () => {
    setOpen(null);
    setErrors([]);
  };
  const done = (message: string) => {
    toast({ title: message, tone: 'success' });
    close();
    onChanged();
  };

  const onEdit = editForm.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.PATCH('/users/{user_id}', {
        path: { user_id: user.id },
        body: { name: values.name, locale: values.locale as 'vi' | 'en' },
        ifMatch: conflict.ifMatch,
      });
      done(t('admin.userUpdated'));
    } catch (err) {
      if (await conflict.handle(err)) return;
      setErrors(applyProblemErrorsToForm(err, editForm.setError, ['name', 'locale']));
    }
  });

  const onReason = (action: 'lock' | 'resetMfa') =>
    reasonForm.handleSubmit(async (values) => {
      setErrors([]);
      try {
        await api.GET('/users/{user_id}', { path: { user_id: user.id } });
        if (action === 'lock') {
          await api.POST('/users/{user_id}:lock', { path: { user_id: user.id }, body: values });
        } else {
          await api.POST('/users/{user_id}:resetMfa', { path: { user_id: user.id }, body: values });
        }
        reasonForm.reset();
        done(action === 'lock' ? t('admin.userLocked') : t('admin.mfaReset'));
      } catch (err) {
        setErrors(applyProblemErrorsToForm(err, reasonForm.setError, ['reason']));
      }
    });

  const onUnlock = async () => {
    setErrors([]);
    try {
      await api.GET('/users/{user_id}', { path: { user_id: user.id } });
      await api.POST('/users/{user_id}:unlock', { path: { user_id: user.id }, body: {} });
      done(t('admin.userUnlocked'));
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, () => undefined, []));
    }
  };

  const reasonDialog = (kind: 'lock' | 'resetMfa') => (
    <FormDialog
      open={open === kind}
      onClose={close}
      title={t(kind === 'lock' ? 'admin.lockUserTitle' : 'admin.resetMfaTitle', { name: user.name })}
      description={t(kind === 'lock' ? 'admin.lockUserDesc' : 'admin.resetMfaDesc')}
      isSubmitting={reasonForm.formState.isSubmitting}
      isDirty={reasonForm.formState.isDirty}
      submitLabel={t(kind === 'lock' ? 'admin.actionLock' : 'admin.actionResetMfa')}
      onSubmit={onReason(kind)}
    >
      <FormErrorSummary errors={errors} />
      <FormField
        label={t('admin.reasonLabel')}
        description={t('admin.reasonHelp')}
        error={reasonForm.formState.errors.reason?.message}
        required
      >
        <Textarea {...reasonForm.register('reason')} />
      </FormField>
    </FormDialog>
  );

  return (
    <>
      <Button variant="outline" disabledReason={denied} onClick={openEdit}>
        <Pencil className="h-4 w-4" aria-hidden="true" />
        {t('admin.actionEdit')}
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="icon" aria-label={t('admin.moreActions')} disabled={Boolean(denied)}>
            <MoreHorizontal className="h-4 w-4" aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {user.status === 'locked' ? (
            <DropdownMenuItem onSelect={() => setOpen('unlock')}>
              <LockOpen className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
              {t('admin.actionUnlock')}
            </DropdownMenuItem>
          ) : (
            <DropdownMenuItem disabled={user.status !== 'active'} onSelect={() => setOpen('lock')}>
              <Lock className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
              {t('admin.actionLock')}
            </DropdownMenuItem>
          )}
          <DropdownMenuItem onSelect={() => setOpen('resetMfa')}>
            <ShieldOff className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
            {t('admin.actionResetMfa')}
          </DropdownMenuItem>
          {lifecycle.menuItems}
        </DropdownMenuContent>
      </DropdownMenu>

      <FormDialog
        open={open === 'edit'}
        onClose={close}
        title={t('admin.editUser')}
        isSubmitting={editForm.formState.isSubmitting}
        isDirty={editForm.formState.isDirty}
        onSubmit={onEdit}
        conflict={conflict}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('admin.colName')} error={editForm.formState.errors.name?.message} required>
          <Input {...editForm.register('name')} />
        </FormField>
        <FormField label={t('admin.colLocale')} error={editForm.formState.errors.locale?.message}>
          <Select {...editForm.register('locale')}>
            <option value="vi">{t('app.localeVietnamese')}</option>
            <option value="en">{t('app.localeEnglish')}</option>
          </Select>
        </FormField>
      </FormDialog>
      {lifecycle.dialogs}
      {reasonDialog('lock')}
      {reasonDialog('resetMfa')}
      <Dialog
        open={open === 'unlock'}
        onClose={close}
        title={t('admin.unlockTitle', { name: user.name })}
        description={t('admin.unlockDesc')}
        maxWidthClass="max-w-lg"
        footer={
          <>
            <Button variant="outline" onClick={close}>
              {t('app.cancel')}
            </Button>
            <Button onClick={() => void onUnlock()}>{t('admin.actionUnlock')}</Button>
          </>
        }
      >
        <FormErrorSummary errors={errors} />
      </Dialog>
    </>
  );
}
