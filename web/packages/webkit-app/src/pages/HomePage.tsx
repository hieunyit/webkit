import React from 'react';
import { useTranslation } from 'react-i18next';
import { Slot, useAuth, useTheme } from '@hieunyit/webkit-core';
import { Card, CardContent, CardDescription, CardHeader, CardTitle, LoadingState } from '@hieunyit/webkit-ui';

export default function HomePage() {
  const { t } = useTranslation('core');
  const { user } = useAuth();
  const { brand } = useTheme();

  return (
    <div className="space-y-6">
      <div className="space-y-1">
        <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
          {t('nav.home')}
        </h1>
        <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
          {brand.name} {user ? `— ${user.name}` : ''}
        </p>
      </div>

      <Slot
        name="home.widgets"
        fallback={<LoadingState rows={2} />}
        className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3"
      />

      <Card>
        <CardHeader bordered>
          <CardTitle>{brand.name}</CardTitle>
          <CardDescription>{t('shortcuts.globalSearch')}: Ctrl K</CardDescription>
        </CardHeader>
        <CardContent className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
          {t('shortcuts.showHelp')}: ?
        </CardContent>
      </Card>
    </div>
  );
}
