import React from 'react';
import { ArrowLeft, Clock, Compass, Lock, RefreshCw, Server, WifiOff, Wrench } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button, Card, CopyableValue } from '@hieunyit/webkit-ui';

function ErrorShell({
  icon,
  iconToneClass,
  title,
  description,
  requestId,
  extra,
  action,
  testId,
}: {
  icon: React.ReactNode;
  iconToneClass: string;
  title: string;
  description: string;
  requestId?: string;
  extra?: React.ReactNode;
  action?: React.ReactNode;
  testId: string;
}) {
  return (
    <div className="flex min-h-[60vh] items-center justify-center p-6" data-testid={testId}>
      <Card className="flex min-h-[300px] w-full max-w-[440px] flex-col items-center justify-center gap-3 p-8 text-center">
        <span
          className={`flex h-12 w-12 items-center justify-center rounded-full bg-[var(--wk-subtle)] ${iconToneClass}`}
        >
          {icon}
        </span>
        <h1 className="text-[length:var(--wk-text-lg)] font-semibold leading-7 text-[var(--wk-fg)]">
          {title}
        </h1>
        <p className="max-w-[340px] text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
          {description}
        </p>
        {extra}
        {requestId && (
          <div className="flex items-center justify-center">
            <CopyableValue value={requestId} />
          </div>
        )}
        {action && <div className="mt-1 flex flex-wrap items-center justify-center gap-3">{action}</div>}
      </Card>
    </div>
  );
}

export function ForbiddenPage({
  requiredPermission,
  scope,
  onGoHome,
}: {
  requiredPermission?: string;
  scope?: string | null;
  onGoHome?: () => void;
}) {
  const { t } = useTranslation('core');
  return (
    <ErrorShell
      testId="wk-page-403"
      icon={<Lock className="h-6 w-6" aria-hidden="true" />}
      iconToneClass="text-[var(--wk-warning)]"
      title={t('errors.forbiddenTitle')}
      description={t('errors.forbiddenDesc')}
      extra={
        (requiredPermission || scope) && (
          <div className="space-y-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
            {requiredPermission && (
              <p>
                {t('errors.missingPermission', { permission: requiredPermission })}
              </p>
            )}
            {scope && (
              <p className="font-mono">{t('errors.missingScope', { scope })}</p>
            )}
          </div>
        )
      }
      action={
        onGoHome && (
          <Button variant="outline" onClick={onGoHome}>
            <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
            {t('app.goHome', t('nav.home'))}
          </Button>
        )
      }
    />
  );
}

export function NotFoundPage({ onGoHome }: { onGoHome?: () => void }) {
  const { t } = useTranslation('core');
  return (
    <ErrorShell
      testId="wk-page-404"
      icon={<Compass className="h-6 w-6" aria-hidden="true" />}
      iconToneClass="text-[var(--wk-muted-fg)]"
      title={t('errors.notFoundTitle')}
      description={t('errors.notFoundDesc')}
      action={
        onGoHome && (
          <Button variant="outline" onClick={onGoHome}>
            <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
            {t('app.goHome', t('nav.home'))}
          </Button>
        )
      }
    />
  );
}

export function ServerErrorPage({
  requestId,
  onRetry,
  onGoHome,
}: {
  requestId?: string;
  onRetry?: () => void;
  onGoHome?: () => void;
}) {
  const { t } = useTranslation('core');
  return (
    <ErrorShell
      testId="wk-page-500"
      icon={<Server className="h-6 w-6" aria-hidden="true" />}
      iconToneClass="text-[var(--wk-danger)]"
      title={t('errors.serverErrorTitle')}
      description={t('errors.serverErrorDesc')}
      requestId={requestId}
      action={
        <>
          {onRetry && (
            <Button variant="primary" onClick={onRetry}>
              <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
              {t('app.retry')}
            </Button>
          )}
          {onGoHome && (
            <Button variant="outline" onClick={onGoHome}>
              <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
              {t('app.goHome', t('nav.home'))}
            </Button>
          )}
        </>
      }
    />
  );
}

export function OfflinePage({ onRetry }: { onRetry?: () => void }) {
  const { t } = useTranslation('core');
  return (
    <ErrorShell
      testId="wk-page-offline"
      icon={<WifiOff className="h-6 w-6" aria-hidden="true" />}
      iconToneClass="text-[var(--wk-warning)]"
      title={t('errors.offlineTitle')}
      description={t('errors.offlineDesc')}
      action={
        onRetry && (
          <Button variant="outline" onClick={onRetry}>
            <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
            {t('app.retryNow', t('app.retry'))}
          </Button>
        )
      }
    />
  );
}

export function MaintenancePage({
  message,
  onRetry,
}: {
  message?: string;
  onRetry?: () => void;
}) {
  const { t } = useTranslation('core');
  return (
    <ErrorShell
      testId="wk-page-503"
      icon={<Wrench className="h-6 w-6" aria-hidden="true" />}
      iconToneClass="text-[var(--wk-primary)]"
      title={t('errors.maintenanceTitle')}
      description={message || t('errors.maintenanceDesc')}
      action={
        onRetry ? (
          <Button variant="outline" onClick={onRetry}>
            <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
            {t('app.retry')}
          </Button>
        ) : (
          <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
            {t('errors.maintenanceFooter')}
          </span>
        )
      }
    />
  );
}

export function SessionExpiredPage({ onSignIn }: { onSignIn?: () => void }) {
  const { t } = useTranslation('core');
  return (
    <ErrorShell
      testId="wk-page-session-expired"
      icon={<Clock className="h-6 w-6" aria-hidden="true" />}
      iconToneClass="text-[var(--wk-muted-fg)]"
      title={t('errors.sessionExpiredTitle')}
      description={t('errors.sessionExpiredDesc')}
      action={
        onSignIn && (
          <Button variant="primary" onClick={onSignIn}>
            {t('auth.signInAgain')}
          </Button>
        )
      }
    />
  );
}

