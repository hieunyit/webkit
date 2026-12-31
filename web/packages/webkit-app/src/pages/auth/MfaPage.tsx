import React, { useState } from 'react';
import { Controller } from 'react-hook-form';
import { z } from 'zod';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { KeyRound } from 'lucide-react';
import { VerifySessionMfaBodySchema, useAuth } from '@hieunyit/webkit-core';
import {
  Button,
  FormErrorSummary,
  FormField,
  Input,
  OtpField,
  applyProblemErrorsToForm,
  useWebkitForm,
} from '@hieunyit/webkit-ui';
import { getAssertion } from '../../lib/webauthn';
import { safeInternalPath } from '../../lib/safePath';
import { AuthCardShell } from './AuthCardShell';

// Cùng ô nhập cho mã TOTP (6–12) và mã khôi phục (≤64): lấy giới hạn trên của recovery_code từ schema sinh.
const mfaSchema = z.strictObject({
  code: VerifySessionMfaBodySchema.shape.recovery_code.unwrap().min(6),
});

export default function MfaPage() {
  const { t } = useTranslation('core');
  const { api, user, verifyMfa } = useAuth();
  const navigate = useNavigate();
  const [useRecovery, setUseRecovery] = useState(false);
  const [topErrors, setTopErrors] = useState<string[]>([]);

  const returnTo =
    typeof window !== 'undefined'
      ? safeInternalPath(new URLSearchParams(window.location.search).get('return_to'))
      : '/';

  const form = useWebkitForm(mfaSchema, { defaultValues: { code: '' } });

  const onSubmit = form.handleSubmit(async ({ code }) => {
    setTopErrors([]);
    try {
      await verifyMfa(useRecovery ? { recovery_code: code } : { code });
      await navigate({ to: returnTo as any });
    } catch (err) {
      setTopErrors(applyProblemErrorsToForm(err, form.setError, ['code']));
    }
  });

  const handlePasskey = async () => {
    setTopErrors([]);
    try {
      const challenge = await api.POST('/auth/sessions/current:webauthnChallenge', {
        body: {},
        autoIdempotency: false,
        skipErrorHooks: true,
      });
      if (typeof navigator !== 'undefined' && navigator.credentials) {
        const assertion = await getAssertion(challenge);
        await verifyMfa({ webauthn_assertion: assertion });
        await navigate({ to: returnTo as any });
      }
    } catch (err) {
      setTopErrors(applyProblemErrorsToForm(err, form.setError));
    }
  };

  return (
    <AuthCardShell
      title={t('auth.mfaTitle')}
      subtitle={user?.email ? t('auth.mfaSigningInAs', { email: user.email }) : t('auth.mfaSubtitle')}
    >
      <FormErrorSummary errors={topErrors} />

      <Button variant="primary" size="lg" className="min-h-11 w-full" onClick={() => void handlePasskey()}>
        <KeyRound className="h-4 w-4" aria-hidden="true" />
        {t('auth.usePasskey')}
      </Button>

      <div className="flex items-center gap-3 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
        <span className="h-px flex-1 bg-[var(--wk-border)]" aria-hidden="true" />
        <span>{t('auth.mfaOrCode')}</span>
        <span className="h-px flex-1 bg-[var(--wk-border)]" aria-hidden="true" />
      </div>

      <form onSubmit={onSubmit} className="space-y-4" noValidate>
        {useRecovery ? (
          <FormField label={t('auth.recoveryCode')} error={form.formState.errors.code?.message}>
            <Input autoFocus autoComplete="one-time-code" className="h-11 font-mono" {...form.register('code')} />
          </FormField>
        ) : (
          <Controller
            control={form.control}
            name="code"
            render={({ field }) => (
              <OtpField
                autoFocus
                label={t('auth.mfaCode')}
                description={t('auth.mfaAttemptsHint')}
                error={form.formState.errors.code?.message}
                value={field.value}
                onChange={field.onChange}
              />
            )}
          />
        )}

        <Button
          type="submit"
          variant="outline"
          size="lg"
          className="min-h-11 w-full"
          disabled={form.formState.isSubmitting}
          aria-busy={form.formState.isSubmitting || undefined}
        >
          {form.formState.isSubmitting ? t('app.loading') : t('auth.verify')}
        </Button>
      </form>

      <div className="flex flex-wrap items-center justify-between gap-x-3 text-[length:var(--wk-text-sm)] [&>button]:min-h-10">
        <button
          type="button"
          onClick={() => {
            setUseRecovery((v) => !v);
            form.reset({ code: '' });
          }}
          className="text-[var(--wk-primary)] hover:underline"
        >
          {useRecovery ? t('auth.useTotpCode') : t('auth.useRecoveryCode')}
        </button>
        <button
          type="button"
          onClick={() => void navigate({ to: '/login' })}
          className="text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)] hover:underline"
        >
          {t('auth.backToLogin')}
        </button>
      </div>
    </AuthCardShell>
  );
}
