import { defineModule } from '@hieunyit/webkit-core';

export default defineModule({
  id: 'dxfix',
  routes: [{ path: '/dxfix', title: 'title', page: () => import('./pages/ListPage'), permission: 'dxfix:read' }],
  nav: [{ section: 'main', label: 'nav.dxfix', icon: 'server', to: '/dxfix', permission: 'dxfix:read', order: 30 }],
  i18n: { vi: () => import('./i18n/vi.json'), en: () => import('./i18n/en.json') },
});
