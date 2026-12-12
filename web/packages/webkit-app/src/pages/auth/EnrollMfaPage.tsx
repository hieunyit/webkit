import React, { useEffect, useState } from 'react';
import { Controller } from 'react-hook-form';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { ConfirmSessionMfaBodySchema, useAuth } from '@hieunyit/webkit-core';
import {
  Alert,
  Button,
  CopyableValue,
  FormErrorSummary,
  OtpField,
  applyProblemErrorsToForm,
  useWebkitForm,
} from '@hieunyit/webkit-ui';
import { QrCode } from './QrCode';
import { AuthCardShell } from './AuthCardShell';

// POST /auth/sessions/current:confirmMfa (schema sinh từ OpenAPI).
const schema = ConfirmSessionMfaBodySchema;

export default function EnrollMfaPage() {
  const { t } = useTranslation('core');
  const { enrollMfa, confirmMfa } = useAuth();
  const navigate = useNavigate();

  const [secret, setSecret] = useState<string>('');
  const [otpUri, setOtpUri] = useState<string>('');
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null);
  const [topErrors, setTopErrors] = useState<string[]>([]);

  const form = useWebkitForm(schema, { defaultValues: { code: '' } });

  useEffect(() => {
    let active = true;
    enrollMfa()
      .then((res) => {
        if (!active) return;
        setSecret(res.secret);
        setOtpUri(res.otpauth_uri);
      })
      .catch((err) => {
        if (active) setTopErrors(applyProblemErrorsToForm(err, form.setError));
      });
    return () => {
      active = false;
    };
  }, [enrollMfa, form.setError]);

  const onSubmit = form.handleSubmit(async ({ code }) => {
    setTopErrors([]);
    try {
      const res = await confirmMfa(code);
      setRecoveryCodes(res.recovery_codes);
    } catch (err) {
      setTopErrors(applyProblemErrorsToForm(err, form.setError, ['code']));
    }
  });

  return (
    <AuthCardShell
      title={recoveryCodes ? t('auth.recoveryCodesTitle') : t('auth.enrollTitle')}
      subtitle={recoveryCodes ? t('auth.recoveryCodesWarning') : t('auth.enrollSubtitle')}
    >
      <FormErrorSummary errors={topErrors} />

      {recoveryCodes ? (
        <div className="space-y-4">
          <Alert variant="warning">{t('auth.recoveryCodesWarning')}</Alert>
          <div className="grid grid-cols-2 gap-2 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] p-3 font-mono text-[length:var(--wk-text-xs)]">
            {recoveryCodes.map((c) => (
              <span key={c}>{c}</span>
            ))}
          </div>
          <Button size="lg" className="w-full" onClick={() => void navigate({ to: '/' })}>
            {t('auth.continueToApp')}
          </Button>
        </div>
      ) : (
        <form onSubmit={onSubmit} className="space-y-4" noValidate>
          <div className="flex items-start gap-4">
            <QrCode value={otpUri} label={t('auth.enrollQrLabel')} />
            <div className="flex min-w-0 flex-1 flex-col gap-2 text-[length:var(--wk-text-xs)] leading-4 text-[var(--wk-fg)]">
              <span>{t('auth.enrollStep1')}</span>
              <span>{t('auth.enrollStep2')}</span>
              {secret && (
                <div className="rounded-[var(--wk-r-1)] bg-[var(--wk-subtle)] px-2 py-1" data-testid="enroll-secret">
                  <CopyableValue value={secret} className="break-all text-[var(--wk-fg)]" />
                </div>
              )}
            </div>
          </div>

          <Controller
            control={form.control}
            name="code"
            render={({ field }) => (
              <OtpField
                label={t('auth.enrollCodeLabel')}
                error={form.formState.errors.code?.message}
                value={field.value}
                onChange={field.onChange}
              />
            )}
          />

          <Button type="submit" size="lg" className="w-full" disabled={form.formState.isSubmitting}>
            {t('auth.enrollConfirmAndView')}
          </Button>

          <div className="text-center">
            <button
              type="button"
              onClick={() => void navigate({ to: '/login/mfa' })}
              className="text-[length:var(--wk-text-xs)] text-[var(--wk-primary)] hover:underline"
            >
              {t('auth.enrollUsePasskeyInstead')}
            </button>
          </div>
        </form>
      )}
    </AuthCardShell>
  );
}
