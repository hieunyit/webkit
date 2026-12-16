// Frontend of the reports plugin (plugins/reports, R2). Mounted by createApp({ plugins }) while the plugin is enabled.
// The page (builder + charts) is a lazy chunk: nothing here grows the initial bundle.
import { defineModule } from '@hieunyit/webkit-core';
import { ChartIcon } from './icon';

export default defineModule({
  id: 'reports',
  routes: [
    {
      path: '/reports',
      title: 'nav.reports',
      page: () => import('./pages/ReportsPage'),
      permission: 'reports:read',
    },
  ],
  nav: [
    {
      section: 'main',
      label: 'nav.reports',
      icon: 'chart',
      to: '/reports',
      permission: 'reports:read',
      order: 30,
    },
  ],
  icons: { chart: ChartIcon },
  i18n: {
    vi: () => import('./i18n/vi.json'),
    en: () => import('./i18n/en.json'),
  },
});
