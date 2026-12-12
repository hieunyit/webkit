// Reference web module for examples/inventory. Mirrors web/apps/demo/src/modules/inventory (the copy that is
// type-checked and tested inside the web workspace); the demo-only /showcase route is intentionally omitted.
// Copy this folder into your app's web/src/modules/ and keep it in sync by running `diff -r` against the demo.
import { defineModule } from '@hieunyit/webkit-core';
import { ResourceSearchItem } from './slots/ResourceSearchItem';
import { deleteArchivedResources } from './bulk';

export default defineModule({
  id: 'inventory',
  routes: [
    {
      path: '/resources',
      page: () => import('./pages/ResourceList'),
      permission: 'resource:read',
    },
  ],
  nav: [
    {
      section: 'main',
      label: 'nav.resources',
      icon: 'server',
      to: '/resources',
      permission: 'resource:read',
      order: 20,
    },
  ],
  slots: {
    'home.widgets': [
      {
        id: 'resources-summary',
        component: () => import('./slots/ResourcesSummary'),
      },
    ],
    'list.bulkActions': [deleteArchivedResources],
  },
  contextSwitcher: () => import('./slots/CustomerSwitcher'),
  search: { renderResult: ResourceSearchItem },
  i18n: {
    vi: () => import('./i18n/vi.json'),
    en: () => import('./i18n/en.json'),
  },
});
