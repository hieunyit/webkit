import React, { useEffect, useRef, useState } from 'react';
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
import { safeInternalPath } from '../../lib/safePath';
import { QrCode } from './QrCode';
import { AuthCardShell } from './AuthCardShell';
import { RecoveryCodesList } from './RecoveryCodesList';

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
  const enrollPromiseRef = useRef<Promise<{ otpauth_uri: string; secret: string }> | null>(null);

  const returnTo = safeInternalPath(
    typeof window !== 'undefined' ? new URLSearchParams(window.location.search).get('return_to') : null,
  );

  const form = useWebkitForm(schema, { defaultValues: { code: '' } });

  useEffect(() => {
    let active = true;
    const promise = (enrollPromiseRef.current ??= enrollMfa());
    promise
      .then((res) => {
        if (!active) return;
        setSecret(res.secret);
        setOtpUri(res.otpauth_uri);
      })
      .catch((err) => {
        enrollPromiseRef.current = null;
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

  // Cảnh báo mã khôi phục chỉ hiện một lần (Alert bên dưới), không lặp ở subtitle.
  return (
    <AuthCardShell
      title={recoveryCodes ? t('auth.recoveryCodesTitle') : t('auth.enrollTitle')}
      subtitle={recoveryCodes ? undefined : t('auth.enrollSubtitle')}
    >
      <FormErrorSummary errors={topErrors} />

      {recoveryCodes ? (
        <div className="space-y-4">
          <Alert variant="warning">{t('auth.recoveryCodesWarning')}</Alert>
          <RecoveryCodesList codes={recoveryCodes} />
          <Button size="lg" className="min-h-11 w-full whitespace-normal" onClick={() => void navigate({ to: returnTo as any })}>
            {t('auth.continueToApp')}
          </Button>
          {/* Passkey chỉ đăng ký được khi phiên đã active (POST /me/mfa-factors): đưa tới Cài đặt › Bảo mật. */}
          <Button variant="outline" size="lg" className="min-h-11 w-full whitespace-normal" onClick={() => void navigate({ to: '/settings/security' })}>
            {t('auth.enrollAddPasskey')}
          </Button>
        </div>
      ) : (
        <form onSubmit={onSubmit} className="space-y-4" noValidate>
          <div className="flex flex-col items-center gap-4 sm:flex-row sm:items-start">
            <QrCode value={otpUri} label={t('auth.enrollQrLabel')} />
            <div className="flex min-w-0 flex-1 flex-col gap-2 text-[length:var(--wk-text-xs)] leading-4 text-[var(--wk-fg)]">
              <span>{t('auth.enrollStep1')}</span>
              <span>{t('auth.enrollStep2')}</span>
              {secret && (
                <div className="rounded-[var(--wk-r-1)] bg-[var(--wk-subtle)] px-2 py-1" data-testid="enroll-secret">
                  <CopyableValue value={secret} full className="break-all text-[var(--wk-fg)]" />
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

          <Button type="submit" size="lg" className="min-h-11 w-full whitespace-normal" disabled={form.formState.isSubmitting} aria-busy={form.formState.isSubmitting || undefined}>
            {form.formState.isSubmitting ? t('app.loading') : t('auth.enrollConfirmAndView')}
          </Button>

          {/* Phiên đang "mfa_enrollment_required" chỉ đăng ký được TOTP (/login/mfa là bước xác minh, không phải đăng ký):
              passkey thêm sau ở Cài đặt › Bảo mật, nút nằm ở màn hình mã khôi phục. */}
          <p className="text-center text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]" data-testid="enroll-passkey-hint">
            {t('auth.enrollPasskeyHint')}
          </p>
        </form>
      )}
    </AuthCardShell>
  );
}
