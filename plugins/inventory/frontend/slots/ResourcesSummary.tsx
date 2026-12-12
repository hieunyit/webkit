import React from 'react';
import { useTranslation } from 'react-i18next';
import { Card, CardContent, CardDescription, CardHeader, CardTitle, EnvBadge } from '@hieunyit/webkit-ui';

export default function ResourcesSummary() {
  const { t } = useTranslation('inventory');

  return (
    <Card data-testid="inventory-summary-widget">
      <CardHeader>
        <CardTitle>{t('resources.summaryTitle')}</CardTitle>
        <CardDescription>{t('resources.summarySubtitle')}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-wrap items-center gap-3">
        <div className="flex items-center gap-1.5">
          <EnvBadge env="prod" />
          <span className="font-mono text-[length:var(--wk-text-sm)] font-semibold">12</span>
        </div>
        <div className="flex items-center gap-1.5">
          <EnvBadge env="staging" />
          <span className="font-mono text-[length:var(--wk-text-sm)] font-semibold">8</span>
        </div>
        <div className="flex items-center gap-1.5">
          <EnvBadge env="dev" />
          <span className="font-mono text-[length:var(--wk-text-sm)] font-semibold">15</span>
        </div>
      </CardContent>
    </Card>
  );
}
