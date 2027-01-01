import React, { useEffect, useRef, useState } from 'react';
import type { z } from 'zod';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { KeyRound } from 'lucide-react';
import {
  CreateSessionBodySchema,
  SSO_ERROR_CODES,
  isApiError,
  useAuth,
  useTheme,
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
import { safeInternalPath } from '../../lib/safePath';
import { AuthCardShell, usePublicSignInConfig } from './AuthCardShell';

// Schema sinh từ OpenAPI (POST /auth/sessions), spec §5 #31.
const loginSchema = CreateSessionBodySchema;

/** Chỉ nhận https://, http:// hoặc đường dẫn nội bộ `/…` (không `//host`, không `javascript:`). */
function safePrivacyUrl(raw: string | undefined): string | null {
  if (!raw) return null;
  if (raw.startsWith('/') && !raw.startsWith('//')) return raw;
  return /^https?:\/\//i.test(raw) ? raw : null;
}

type LoginFormValues = z.infer<typeof loginSchema>;

/** "m:ss" for the sign-in wait (at most 15 minutes). */
function formatWait(seconds: number): string {
  const m = Math.floor(seconds / 60);
  const s = seconds % 60;
  return `${m}:${String(s).padStart(2, '0')}`;
}

export default function LoginPage() {
  const { t } = useTranslation('core');
  const { api, login } = useAuth();
  const navigate = useNavigate();
  const { brand } = useTheme();
  const privacyUrl = safePrivacyUrl(brand.privacyPolicyUrl);

  const signIn = usePublicSignInConfig().data;
  const ssoMode = signIn?.mode ?? 'optional';
  const providers = signIn?.providers ?? [];
  const [topErrors, setTopErrors] = useState<string[]>([]);
  const [showPassword, setShowPassword] = useState(false);
  // 429 on sign-in (too many failed attempts for this account and address): wait out Retry-After before the next try.
  const [waitUntil, setWaitUntil] = useState(0);
  const [now, setNow] = useState(() => Date.now());
  const waitSeconds = Math.max(0, Math.ceil((waitUntil - now) / 1000));
  useEffect(() => {
    if (waitUntil <= Date.now()) return;
    const id = window.setInterval(() => {
      setNow(Date.now());
      if (Date.now() >= waitUntil) window.clearInterval(id);
    }, 1000);
    return () => window.clearInterval(id);
  }, [waitUntil]);

  const errorSummary = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (topErrors.length) errorSummary.current?.focus();
  }, [topErrors]);

  const searchParams =
    typeof window !== 'undefined' ? new URLSearchParams(window.location.search) : new URLSearchParams();
  const returnTo = safeInternalPath(searchParams.get('return_to'));
  const ssoErrorParam = searchParams.get('error');
  const ssoErrorMessage =
    ssoErrorParam && (SSO_ERROR_CODES as readonly string[]).includes(ssoErrorParam)
      ? t(`errors.sso.${ssoErrorParam}`)
      : null;

  const form = useWebkitForm(loginSchema, {
    defaultValues: { email: '', password: '' },
  });

  const onSubmit = form.handleSubmit(async (values: LoginFormValues) => {
    setTopErrors([]);
    try {
      const sess = await login(values.email, values.password);
      if (sess.status === 'pending_mfa') {
        await navigate({ to: '/login/mfa', search: { return_to: returnTo } as any });
      } else if (sess.status === 'mfa_enrollment_required') {
        await navigate({ to: '/login/enroll', search: { return_to: returnTo } as any });
      } else if (sess.status === 'pending_link') {
        await navigate({ to: '/login/link' });
      } else {
        const safeReturn = returnTo;
        await navigate({ to: safeReturn as any });
      }
    } catch (err) {
      if (isApiError(err) && err.status === 429) {
        const start = Date.now();
        setNow(start);
        setWaitUntil(start + Math.max(1, err.retryAfterSeconds ?? 60) * 1000);
        setTopErrors([]);
        return;
      }
      const unmapped = applyProblemErrorsToForm(err, form.setError, ['email', 'password']);
      setTopErrors(unmapped);
      if (!unmapped.length) {
        form.setFocus(form.getFieldState('email').error ? 'email' : 'password');
      }
    }
  });

  return (
    <AuthCardShell title={t('auth.loginTitle')} subtitle={t('auth.loginSubtitle', { brand: brand.name })}>
      {providers.length > 0 && (
        <div className="space-y-3">
          <div className="space-y-2">
            {providers.map((p) => (
              <Button
                key={p.id}
                variant="outline"
                size="lg"
                className="w-full"
                onClick={() => {
                  const baseUrl = api.getBaseUrl().replace(/\/$/, '');
                  window.location.assign(
                    `${baseUrl}/auth/sso/${encodeURIComponent(p.id)}/authorize?return_to=${encodeURIComponent(returnTo)}`,
                  );
                }}
              >
                <KeyRound className="h-4 w-4" aria-hidden="true" />
                {t('auth.signInWith', { provider: p.name })}
              </Button>
            ))}
          </div>
          {ssoMode !== 'enforced' && (
            <div className="flex items-center gap-3 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
              <span className="h-px flex-1 bg-[var(--wk-border)]" aria-hidden="true" />
              <span>{t('auth.orSso')}</span>
              <span className="h-px flex-1 bg-[var(--wk-border)]" aria-hidden="true" />
            </div>
          )}
        </div>
      )}

      {ssoErrorMessage && <Alert variant="danger">{ssoErrorMessage}</Alert>}
      {topErrors.length > 0 && (
        <div ref={errorSummary} tabIndex={-1} className="rounded-[var(--wk-r-2)] focus:outline-2 focus:outline-offset-2 focus:outline-[var(--wk-focus)]">
          <FormErrorSummary errors={topErrors} />
        </div>
      )}

      {ssoMode !== 'enforced' && (
        <form onSubmit={onSubmit} className="space-y-4" aria-busy={form.formState.isSubmitting} noValidate>
          <FormField label={t('auth.email')} error={form.formState.errors.email?.message}>
            <Input
              type="email"
              autoComplete="email"
              className="h-11"
              placeholder="name@congty.vn"
              {...form.register('email')}
            />
          </FormField>

          <FormField
            label={t('auth.password')}
            labelRight={
              <button
                type="button"
                onClick={() => void navigate({ to: '/forgot' })}
                className="rounded-sm py-1 text-[length:var(--wk-text-sm)] font-medium text-[var(--wk-primary)] underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
              >
                {t('auth.forgotPassword')}
              </button>
            }
            inputSuffix={
              <button
                type="button"
                onClick={() => setShowPassword((v) => !v)}
                className="min-h-8 min-w-10 rounded-sm text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)] focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
              >
                {showPassword ? t('app.hide') : t('app.show')}
              </button>
            }
            error={form.formState.errors.password?.message}
          >
            <Input
              type={showPassword ? 'text' : 'password'}
              autoComplete="current-password"
              className="h-11 pr-16"
              {...form.register('password')}
            />
          </FormField>

          {waitSeconds > 0 && (
            <Alert variant="warning" role="status">
              {t('auth.loginWait', { time: formatWait(waitSeconds) })}
            </Alert>
          )}

          <Button
            type="submit"
            size="lg"
            className="h-11 w-full"
            disabled={form.formState.isSubmitting || waitSeconds > 0}
            aria-busy={form.formState.isSubmitting || undefined}
          >
            {form.formState.isSubmitting ? t('app.loading') : t('auth.continue')}
          </Button>
        </form>
      )}

      {privacyUrl && (
        <p className="text-center text-[length:var(--wk-text-xs)] leading-4 text-[var(--wk-muted-fg)]">
          {t('auth.privacyFooterPrefix')}{' '}
          <a
            href={privacyUrl}
            {...(privacyUrl.startsWith('/') ? {} : { target: '_blank', rel: 'noopener noreferrer' })}
            className="text-[var(--wk-primary)] underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
            data-testid="wk-privacy-link"
          >
            {t('auth.privacyFooterLink')}
          </a>
          .
        </p>
      )}
    </AuthCardShell>
  );
}
