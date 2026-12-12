import React from 'react';
import { ArrowLeft, PowerOff } from 'lucide-react';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { Button } from '@hieunyit/webkit-ui';
import { ErrorShell } from './ErrorPages';

/**
 * Route của plugin đang tắt (hoặc failed/tripped/chờ duyệt): báo "Tính năng đang tắt" thay vì 404 trắng.
 * Nạp lười (chunk riêng, cần bundle i18n `plugins`) để không nằm trong bundle ban đầu.
 */
export default function PluginDisabledPage({ plugin }: { plugin: string }) {
  const { t } = useTranslation('core');
  const navigate = useNavigate();
  return (
    <ErrorShell
      testId="wk-plugin-disabled"
      icon={<PowerOff className="h-6 w-6" aria-hidden="true" />}
      iconToneClass="text-[var(--wk-muted-fg)]"
      title={t('plugins.off.title')}
      description={t('plugins.off.desc', { plugin })}
      action={
        <Button variant="outline" onClick={() => void navigate({ to: '/' })}>
          <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
          {t('app.goHome', t('nav.home'))}
        </Button>
      }
    />
  );
}
