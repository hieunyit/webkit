import React from 'react';
import { Clock, RefreshCw, Wrench } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@hieunyit/webkit-ui';
import { ErrorShell } from './ErrorPages';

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

