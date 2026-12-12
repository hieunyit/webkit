import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Eraser, KeyRound, MailPlus, MailX, UserCheck } from 'lucide-react';
import { useAuth, usePermission, type User } from '@hieunyit/webkit-core';
import {
  Alert,
  Button,
  Dialog,
  DropdownMenuItem,
  FormErrorSummary,
  FormField,
  Input,
  Textarea,
  applyProblemErrorsToForm,
  useToast,
} from '@hieunyit/webkit-ui';

type Kind = 'enable' | 'sendReset' | 'resend' | 'revoke' | 'anonymize' | null;

/**
 * Thao tác vòng đời người dùng: :enable, :sendPasswordReset, :resendInvitation, :revokeInvitation, :anonymize.
 * Trả về `menuItems` (đặt trong DropdownMenuContent) và `dialogs` (đặt cạnh menu).
 * Mọi POST trên đối tượng có sẵn đều GET /users/{id} trước để nạp ETag (If-Match).
 */
export function useUserLifecycle(user: User, onChanged: () => void) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const { toast } = useToast();
  // Spec: anonymize yêu cầu user:manage (x-elevated); chỉ áp dụng cho người dùng đã bị vô hiệu hoá.
  const canManage = usePermission('user:manage');
  const [open, setOpen] = useState<Kind>(null);
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);
  const [step, setStep] = useState<1 | 2>(1);
  const [reason, setReason] = useState('');
  const [typedEmail, setTypedEmail] = useState('');

  const close = () => {
    setOpen(null);
    setErrors([]);
    setStep(1);
    setReason('');
    setTypedEmail('');
  };

  const run = async (message: string, fn: () => Promise<unknown>) => {
    setBusy(true);
    setErrors([]);
    try {
      await api.GET('/users/{user_id}', { path: { user_id: user.id } });
      await fn();
      toast({ title: message, tone: 'success' });
      close();
      onChanged();
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, () => undefined, []));
    } finally {
      setBusy(false);
    }
  };

  const path = { user_id: user.id };
  const submit = () => {
    if (open === 'enable') return run(t('admin.users.userEnabled'), () => api.POST('/users/{user_id}:enable', { path, body: {} }));
    if (open === 'sendReset')
      return run(t('admin.users.resetSent'), () => api.POST('/users/{user_id}:sendPasswordReset', { path, body: {} }));
    if (open === 'resend')
      return run(t('admin.users.invitationResent'), () => api.POST('/users/{user_id}:resendInvitation', { path, body: {} }));
    if (open === 'revoke')
      return run(t('admin.users.invitationRevoked'), () => api.POST('/users/{user_id}:revokeInvitation', { path, body: {} }));
    if (open === 'anonymize')
      return run(t('admin.users.userAnonymized'), () => api.POST('/users/{user_id}:anonymize', { path, body: { reason: reason.trim() } }));
    return Promise.resolve();
  };

  const showEnable = user.status === 'disabled';
  const showInvite = user.status === 'invited';
  const showReset = user.status === 'active' || user.status === 'locked';
  const showAnonymize = canManage.allowed && user.status === 'disabled';
  const icon = 'h-4 w-4 text-[var(--wk-muted-fg)]';

  const menuItems = (
    <>
      {showEnable && (
        <DropdownMenuItem onSelect={() => setOpen('enable')}>
          <UserCheck className={icon} aria-hidden="true" />
          {t('admin.users.actionEnable')}
        </DropdownMenuItem>
      )}
      {showReset && (
        <DropdownMenuItem onSelect={() => setOpen('sendReset')}>
          <KeyRound className={icon} aria-hidden="true" />
          {t('admin.users.actionSendReset')}
        </DropdownMenuItem>
      )}
      {showInvite && (
        <>
          <DropdownMenuItem onSelect={() => setOpen('resend')}>
            <MailPlus className={icon} aria-hidden="true" />
            {t('admin.users.actionResendInvitation')}
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setOpen('revoke')}>
            <MailX className={icon} aria-hidden="true" />
            {t('admin.users.actionRevokeInvitation')}
          </DropdownMenuItem>
        </>
      )}
      {showAnonymize && (
        <DropdownMenuItem onSelect={() => setOpen('anonymize')}>
          <Eraser className="h-4 w-4 text-[var(--wk-danger)]" aria-hidden="true" />
          {t('admin.users.actionAnonymize')}
        </DropdownMenuItem>
      )}
    </>
  );

  const simple: Record<'enable' | 'sendReset' | 'resend' | 'revoke', { title: string; desc: string; cta: string; danger?: boolean }> = {
    enable: { title: t('admin.users.enableTitle', { name: user.name }), desc: t('admin.users.enableDesc'), cta: t('admin.users.actionEnable') },
    sendReset: { title: t('admin.users.sendResetTitle', { name: user.name }), desc: t('admin.users.sendResetDesc', { email: user.email }), cta: t('admin.users.actionSendReset') },
    resend: { title: t('admin.users.resendTitle', { name: user.name }), desc: t('admin.users.resendDesc'), cta: t('admin.users.actionResendInvitation') },
    revoke: { title: t('admin.users.revokeInvTitle', { name: user.name }), desc: t('admin.users.revokeInvDesc'), cta: t('admin.users.actionRevokeInvitation'), danger: true },
  };

  const emailMatches = typedEmail.trim().toLowerCase() === user.email.toLowerCase();

  const dialogs = (
    <>
      {(['enable', 'sendReset', 'resend', 'revoke'] as const).map((k) => (
        <Dialog
          key={k}
          open={open === k}
          onClose={close}
          title={simple[k].title}
          description={simple[k].desc}
          maxWidthClass="max-w-lg"
          footer={
            <>
              <Button variant="outline" onClick={close}>
                {t('app.cancel')}
              </Button>
              <Button variant={simple[k].danger ? 'danger' : 'primary'} disabled={busy} onClick={() => void submit()}>
                {simple[k].cta}
              </Button>
            </>
          }
        >
          <FormErrorSummary errors={errors} />
        </Dialog>
      ))}
      <Dialog
        open={open === 'anonymize'}
        onClose={close}
        title={t('admin.users.anonymizeTitle', { name: user.name })}
        description={step === 1 ? t('admin.users.anonymizeStep1') : t('admin.users.anonymizeStep2')}
        maxWidthClass="max-w-lg"
        // <form>: Enter ở bước 2 (đã gõ đúng email) gửi luôn.
        onSubmit={(e) => {
          e.preventDefault();
          if (step === 1) {
            if (reason.trim() !== '') setStep(2);
          } else if (!busy && emailMatches) void submit();
        }}
        footer={
          step === 1 ? (
            <>
              <Button variant="outline" onClick={close}>
                {t('app.cancel')}
              </Button>
              <Button type="submit" variant="danger" disabled={reason.trim() === ''}>
                {t('admin.users.continue')}
              </Button>
            </>
          ) : (
            <>
              <Button variant="outline" onClick={() => setStep(1)}>
                {t('admin.users.back')}
              </Button>
              <Button type="submit" variant="danger" disabled={busy || !emailMatches}>
                {t('admin.users.actionAnonymize')}
              </Button>
            </>
          )
        }
      >
        <FormErrorSummary errors={errors} />
        <Alert variant="danger">{t('admin.users.anonymizeWarning')}</Alert>
        {step === 1 ? (
          <FormField label={t('admin.reasonLabel')} description={t('admin.reasonHelp')} required>
            <Textarea value={reason} maxLength={500} onChange={(e) => setReason(e.target.value)} />
          </FormField>
        ) : (
          <FormField label={t('admin.users.typeEmailToConfirm', { email: user.email })} required>
            <Input value={typedEmail} autoComplete="off" onChange={(e) => setTypedEmail(e.target.value)} />
          </FormField>
        )}
      </Dialog>
    </>
  );

  return { menuItems, dialogs, hasItems: showEnable || showInvite || showReset || showAnonymize };
}
