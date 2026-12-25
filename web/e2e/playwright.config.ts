// E2E (9.1): chạy trong docker mcr.microsoft.com/playwright:v1.65.1-noble, --network host. Xem e2e/README ở docs/internal/progress/D5.md.
import { defineConfig } from '@playwright/test';

const PORT = Number(process.env.E2E_PORT ?? 4173);

export default defineConfig({
  testDir: './specs',
  timeout: 30_000,
  retries: 0,
  reporter: [['list']],
  use: {
    baseURL: process.env.BASE ?? `http://localhost:${PORT}`,
    locale: 'vi-VN',
    // A CI failure must be debuggable from web/test-results alone.
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  // Playwright tự dừng server khi xong (không cần pkill).
  webServer: process.env.BASE
    ? undefined
    : {
        command: `npx vite preview --port ${PORT} --strictPort --host 127.0.0.1`,
        cwd: '../apps/demo',
        url: `http://127.0.0.1:${PORT}`,
        reuseExistingServer: false,
        timeout: 60_000,
      },
});
