import { defineModule } from '@hieunyit/webkit-core';

// Demo-only page (public): wizard, empty/error states and the 412 conflict dialog, for screenshots and review.
export default defineModule({
  id: 'showcase',
  routes: [{ path: '/showcase', page: () => import('./pages/Showcase'), public: true }],
});
