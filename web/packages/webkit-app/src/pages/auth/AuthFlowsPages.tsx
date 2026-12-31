import React, { useState } from 'react';
import { z } from 'zod';
import { useNavigate, useParams } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import {
  AcceptInvitationBodySchema,
  ConfirmSsoLinkBodySchema,
  RequestPasswordResetBodySchema,
  ResetPasswordBodySchema,
  errorText,
  useAuth,
} from '@hieunyit/webkit-core';
import {
  Alert,
  Button,
  FormErrorSummary,
  FormField,
  Input,
  applyProblemErrorsToForm,
  useWebkitForm,
} from '@hieunyit/webkit-ui';
import { AuthCardShell } from './AuthCardShell';

// Schema form dựng từ schema zod sinh từ OpenAPI (spec §5 #31); trường chỉ có ở UI thêm bằng .extend.
const forgotSchema = RequestPasswordResetBodySchema;
const resetSchema = ResetPasswordBodySchema.pick({ new_password: true });
const reactivateSchema = resetSchema
  .extend({ confirm_password: z.string().min(1) })
  .refine((v) => v.new_password === v.confirm_password, {
    path: ['confirm_password'],
    message: 'passwordMismatch',
  });
const inviteSchema = AcceptInvitationBodySchema.pick({ name: true, password: true }).required({ name: true });
// Spec đòi `code`, nhưng tài khoản chưa có MFA thì server bỏ qua code: để trống = không gửi.
const linkSchema = ConfirmSsoLinkBodySchema.extend({
  password: ConfirmSsoLinkBodySchema.shape.password.min(1),
  code: z.preprocess((v) => (v === '' ? undefined : v), ConfirmSsoLinkBodySchema.shape.code.optional()),
});

export function ForgotPasswordPage() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const navigate = useNavigate();
  const [sent, setSent] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);
  const form = useWebkitForm(forgotSchema, { defaultValues: { email: '' } });

  const onSubmit = form.handleSubmit(async ({ email }) => {
    setErrors([]);
    try {
      await api.POST('/auth/password-reset-requests', { body: { email }, autoIdempotency: false, skipErrorHooks: true });
      setSent(true);
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['email']));
    }
  });

  return (
    <AuthCardShell title={t('auth.forgotTitle')} subtitle={t('auth.forgotSubtitle')}>
      <FormErrorSummary errors={errors} />
      {sent ? (
        <div className="space-y-4">
          <Alert variant="success">{t('auth.forgotSent')}</Alert>
          <Button variant="outline" size="lg" className="min-h-11 w-full whitespace-normal" onClick={() => void navigate({ to: '/login' })}>
            {t('auth.backToLogin')}
          </Button>
        </div>
      ) : (
        <form onSubmit={onSubmit} className="space-y-4" noValidate>
          <FormField label={t('auth.email')} error={form.formState.errors.email?.message} required>
            <Input className="h-11" type="email" autoComplete="email" {...form.register('email')} />
          </FormField>
          <Button type="submit" size="lg" className="min-h-11 w-full whitespace-normal" disabled={form.formState.isSubmitting} aria-busy={form.formState.isSubmitting || undefined}>
            {form.formState.isSubmitting ? t('app.loading') : t('app.confirm')}
          </Button>
          <div className="text-center">
            <button
              type="button"
              onClick={() => void navigate({ to: '/login' })}
              className="min-h-10 text-[length:var(--wk-text-sm)] font-medium text-[var(--wk-primary)] hover:text-[var(--wk-fg)] hover:underline"
            >
              {t('auth.backToLogin')}
            </button>
          </div>
        </form>
      )}
    </AuthCardShell>
  );
}

export function ResetPasswordPage() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const navigate = useNavigate();
  const { token } = useParams({ strict: false }) as { token: string };
  const [errors, setErrors] = useState<string[]>([]);
  const form = useWebkitForm(resetSchema, { defaultValues: { new_password: '' } });

  const onSubmit = form.handleSubmit(async ({ new_password }) => {
    setErrors([]);
    try {
      const raw = await api.POST('/auth/password-resets', {
        body: { token, new_password },
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      const res = raw ?? undefined;
      if (res?.status === 'mfa_enrollment_required') {
        await navigate({ to: '/login/enroll' });
      } else {
        await navigate({ to: '/login' });
      }
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['new_password']));
    }
  });

  return (
    <AuthCardShell title={t('auth.resetTitle')}>
      <FormErrorSummary errors={errors} />
      <form onSubmit={onSubmit} className="space-y-4" noValidate>
        <FormField label={t('auth.newPassword')} error={form.formState.errors.new_password?.message} required>
          <Input className="h-11" type="password" autoComplete="new-password" {...form.register('new_password')} />
        </FormField>
        <Button type="submit" size="lg" className="min-h-11 w-full whitespace-normal" disabled={form.formState.isSubmitting} aria-busy={form.formState.isSubmitting || undefined}>
          {form.formState.isSubmitting ? t('app.loading') : t('app.save')}
        </Button>
      </form>
    </AuthCardShell>
  );
}

/** UI-02: kích hoạt lại tài khoản bằng token loại reactivate (POST /auth/password-resets -> 201 phiên chờ đăng ký MFA). */
export function ReactivatePage() {
  const { t } = useTranslation('core');
  const { api, refreshSession } = useAuth();
  const navigate = useNavigate();
  const { token } = useParams({ strict: false }) as { token: string };
  const [errors, setErrors] = useState<string[]>([]);
  const form = useWebkitForm(reactivateSchema, {
    defaultValues: { new_password: '', confirm_password: '' },
  });

  const onSubmit = form.handleSubmit(async ({ new_password }) => {
    setErrors([]);
    try {
      const raw = await api.POST('/auth/password-resets', {
        body: { token, new_password },
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      const res = raw ?? undefined;
      if (res?.csrf_token) api.setCsrfToken(res.csrf_token);
      if (res?.status) {
        await refreshSession();
        await navigate({ to: '/login/enroll' });
      } else {
        await navigate({ to: '/login' });
      }
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['new_password']));
    }
  });

  const mismatch = form.formState.errors.confirm_password?.message;
  return (
    <AuthCardShell title={t('auth.reactivateTitle')}>
      <p className="mb-3 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
        {t('auth.reactivateDesc')}
      </p>
      <FormErrorSummary errors={errors} />
      <form onSubmit={onSubmit} className="space-y-4" noValidate>
        <FormField label={t('auth.newPassword')} error={form.formState.errors.new_password?.message} required>
          <Input className="h-11" type="password" autoComplete="new-password" {...form.register('new_password')} />
        </FormField>
        <FormField
          label={t('auth.confirmPassword')}
          error={mismatch === 'passwordMismatch' ? t('auth.passwordMismatch') : mismatch}
          required
        >
          <Input className="h-11" type="password" autoComplete="new-password" {...form.register('confirm_password')} />
        </FormField>
        <Button type="submit" size="lg" className="min-h-11 w-full whitespace-normal" disabled={form.formState.isSubmitting} aria-busy={form.formState.isSubmitting || undefined}>
          {form.formState.isSubmitting ? t('app.loading') : t('auth.reactivateSubmit')}
        </Button>
      </form>
    </AuthCardShell>
  );
}

export function AcceptInvitePage() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const navigate = useNavigate();
  const { token } = useParams({ strict: false }) as { token: string };
  const [errors, setErrors] = useState<string[]>([]);
  const form = useWebkitForm(inviteSchema, { defaultValues: { name: '', password: '' } });

  const onSubmit = form.handleSubmit(async ({ name, password }) => {
    setErrors([]);
    try {
      await api.POST('/auth/invitation-acceptances', {
        body: { token, name, password },
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      await navigate({ to: '/login/enroll' });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'password']));
    }
  });

  return (
    <AuthCardShell title={t('auth.inviteTitle')}>
      <FormErrorSummary errors={errors} />
      <form onSubmit={onSubmit} className="space-y-4" noValidate>
        <FormField label={t('auth.fullName')} error={form.formState.errors.name?.message} required>
          <Input className="h-11" autoComplete="name" {...form.register('name')} />
        </FormField>
        <FormField label={t('auth.newPassword')} error={form.formState.errors.password?.message} required>
          <Input className="h-11" type="password" autoComplete="new-password" {...form.register('password')} />
        </FormField>
        <Button type="submit" size="lg" className="min-h-11 w-full whitespace-normal" disabled={form.formState.isSubmitting} aria-busy={form.formState.isSubmitting || undefined}>
          {form.formState.isSubmitting ? t('app.loading') : t('auth.inviteTitle')}
        </Button>
      </form>
    </AuthCardShell>
  );
}

export function ConfirmEmailPage() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const navigate = useNavigate();
  const { token } = useParams({ strict: false }) as { token: string };
  const [done, setDone] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  // Không tự POST khi mở link (trình quét mail/prefetch có thể tiêu token): người dùng phải bấm xác nhận.
  // Spec: POST /auth/email-change-confirmations {token} -> 204 (public, không Idempotency-Key).
  const confirm = async () => {
    if (busy || done) return;
    setBusy(true);
    setError(null);
    try {
      await api.post('/auth/email-change-confirmations', { token }, { autoIdempotency: false, skipErrorHooks: true });
      setDone(true);
    } catch (err) {
      setError(errorText(err, t));
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthCardShell title={t('auth.emailConfirmTitle')}>
      {done && <Alert variant="success">{t('auth.emailConfirmed')}</Alert>}
      {error && <Alert variant="danger">{error}</Alert>}
      {!done && (
        <Button size="lg" className="min-h-11 w-full whitespace-normal" disabled={busy} onClick={() => void confirm()}>
          {t('auth.emailConfirmAction')}
        </Button>
      )}
      <Button variant="outline" size="lg" className="min-h-11 w-full whitespace-normal" onClick={() => void navigate({ to: '/login' })}>
        {t('auth.loginTitle')}
      </Button>
    </AuthCardShell>
  );
}

export function ConfirmSsoLinkPage() {
  const { t } = useTranslation('core');
  const { confirmLink } = useAuth();
  const navigate = useNavigate();
  const [errors, setErrors] = useState<string[]>([]);
  const form = useWebkitForm(linkSchema, { defaultValues: { password: '', code: '' } });

  const onSubmit = form.handleSubmit(async ({ password, code }) => {
    setErrors([]);
    try {
      await confirmLink(password, code || undefined);
      await navigate({ to: '/' });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['password', 'code']));
    }
  });

  return (
    <AuthCardShell title={t('auth.linkTitle')} subtitle={t('auth.linkSubtitle')}>
      <FormErrorSummary errors={errors} />
      <form onSubmit={onSubmit} className="space-y-4" noValidate>
        <FormField label={t('auth.password')} error={form.formState.errors.password?.message} required>
          <Input className="h-11" type="password" autoComplete="current-password" {...form.register('password')} />
        </FormField>
        <FormField label={t('auth.mfaCode')} error={form.formState.errors.code?.message}>
          <Input className="h-11" inputMode="numeric" autoComplete="one-time-code" {...form.register('code')} />
        </FormField>
        <Button type="submit" size="lg" className="min-h-11 w-full whitespace-normal" disabled={form.formState.isSubmitting} aria-busy={form.formState.isSubmitting || undefined}>
          {form.formState.isSubmitting ? t('app.loading') : t('app.confirm')}
        </Button>
      </form>
    </AuthCardShell>
  );
}

