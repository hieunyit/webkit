import React, { useEffect, useState } from 'react';
import type { z } from 'zod';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { KeyRound } from 'lucide-react';
import {
  CreateSessionBodySchema,
  SSO_ERROR_CODES,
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
import { AuthCardShell } from './AuthCardShell';

// Schema sinh từ OpenAPI (POST /auth/sessions), spec §5 #31.
const loginSchema = CreateSessionBodySchema;

/** Chỉ nhận https://, http:// hoặc đường dẫn nội bộ `/…` (không `//host`, không `javascript:`). */
function safePrivacyUrl(raw: string | undefined): string | null {
  if (!raw) return null;
  if (raw.startsWith('/') && !raw.startsWith('//')) return raw;
  return /^https?:\/\//i.test(raw) ? raw : null;
}

type LoginFormValues = z.infer<typeof loginSchema>;

export default function LoginPage() {
  const { t } = useTranslation('core');
  const { api, login } = useAuth();
  const navigate = useNavigate();
  const privacyUrl = safePrivacyUrl(useTheme().brand.privacyPolicyUrl);

  const [ssoMode, setSsoMode] = useState<'off' | 'optional' | 'enforced'>('optional');
  const [providers, setProviders] = useState<{ id: string; name: string }[]>([]);
  const [topErrors, setTopErrors] = useState<string[]>([]);
  const [showPassword, setShowPassword] = useState(false);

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

  useEffect(() => {
    let active = true;
    api
      .GET('/auth/sso/providers', { skipErrorHooks: true })
      .then((res) => {
        if (!active) return;
        setSsoMode(res.mode ?? 'optional');
        setProviders(res.providers ?? []);
      })
      .catch(() => {
        // Ignore if SSO endpoint unavailable
      });
    return () => {
      active = false;
    };
  }, [api]);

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
      const unmapped = applyProblemErrorsToForm(err, form.setError, ['email', 'password']);
      setTopErrors(unmapped);
    }
  });

  return (
    <AuthCardShell title={t('auth.loginTitle')} subtitle={t('auth.loginSubtitle')}>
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
      <FormErrorSummary errors={topErrors} />

      {ssoMode !== 'enforced' && (
        <form onSubmit={onSubmit} className="space-y-4" noValidate>
          <FormField label={t('auth.email')} error={form.formState.errors.email?.message}>
            <Input
              type="email"
              autoComplete="email"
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
                className="text-[length:var(--wk-text-xs)] text-[var(--wk-primary)] hover:underline"
              >
                {t('auth.forgotPassword')}
              </button>
            }
            inputSuffix={
              <button
                type="button"
                onClick={() => setShowPassword((v) => !v)}
                className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
              >
                {showPassword ? t('app.hide') : t('app.show')}
              </button>
            }
            error={form.formState.errors.password?.message}
          >
            <Input
              type={showPassword ? 'text' : 'password'}
              autoComplete="current-password"
              className="pr-14"
              {...form.register('password')}
            />
          </FormField>

          <Button
            type="submit"
            size="lg"
            className="w-full"
            disabled={form.formState.isSubmitting}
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
