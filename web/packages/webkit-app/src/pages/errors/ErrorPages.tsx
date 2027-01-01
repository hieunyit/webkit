import React from 'react';
import { ArrowLeft, Compass, Lock, RefreshCw, Server, WifiOff } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button, Card, CopyableValue } from '@hieunyit/webkit-ui';

export function ErrorShell({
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
    <div className="flex min-h-[60vh] items-center justify-center py-8 sm:px-6" data-testid={testId}>
      <Card className="flex min-h-[300px] w-full max-w-[440px] flex-col items-center justify-center gap-4 p-5 text-center sm:p-9 [overflow-wrap:anywhere]">
        <span
          className={`flex h-14 w-14 items-center justify-center rounded-[var(--wk-r-3)] ring-1 ring-[var(--wk-border)] bg-[var(--wk-subtle)] ${iconToneClass}`}
        >
          {icon}
        </span>
        <h1 className="text-[length:var(--wk-text-xl)] tracking-tight font-semibold leading-7 text-[var(--wk-fg)]">
          {title}
        </h1>
        <p className="max-w-[340px] text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
          {description}
        </p>
        {extra}
        {requestId && (
          <div className="flex items-center justify-center">
            <CopyableValue value={requestId} full />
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
  plugin,
}: {
  requestId?: string;
  onRetry?: () => void;
  onGoHome?: () => void;
  /** Trang của plugin ném lỗi lúc render (1.9.5): tiêu đề "Plugin X gặp lỗi". */
  plugin?: string;
}) {
  const { t } = useTranslation('core');
  return (
    <ErrorShell
      testId={plugin ? 'wk-plugin-crash' : 'wk-page-500'}
      icon={<Server className="h-6 w-6" aria-hidden="true" />}
      iconToneClass="text-[var(--wk-danger)]"
      title={plugin ? t('errors.pluginCrashed', { plugin }) : t('errors.serverErrorTitle')}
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

// Trang hiếm gặp (bảo trì, phiên hết hạn) ở chunk riêng: createApp nạp lười, vẫn export ở đây cho API cũ.
export { MaintenancePage, SessionExpiredPage } from './RareErrorPages';
