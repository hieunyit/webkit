import { defineModule } from '@hieunyit/webkit-core';

// Anti-exploit fixture (TEST ONLY): a dashboard widget that throws while rendering. The app must show "Plugin evil
// gặp lỗi" in place of the widget (PluginErrorBoundary) and keep every other widget and page working.
export default defineModule({
  id: 'evil',
  slots: {
    'home.widgets': [{ id: 'evil-broken', component: () => import('./slots/BrokenWidget') }],
  },
});
