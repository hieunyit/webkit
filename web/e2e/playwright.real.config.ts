// E2E THẬT: trình duyệt -> máy chủ same-origin (bản build demo + proxy /api) -> binary Go thật -> Postgres thật. Không mockApi.
// Chạy bằng `npm run test:e2e:real` (kịch bản dựng binary/DB: e2e/real/run.sh). Docker: xem run.sh (image theo bản @playwright/test đã cài, --network host).
import { defineConfig } from '@playwright/test';

const PORT = Number(process.env.E2E_PORT ?? 4174);

export default defineConfig({
  testDir: './real',
  testMatch: /.*\.spec\.ts/,
  globalSetup: './real/global-setup.ts',
  timeout: 45_000,
  outputDir: '../test-results-real',
  workers: 1,
  retries: 0,
  reporter: [['list']],
  use: {
    baseURL: process.env.E2E_ORIGIN ?? `https://localhost:${PORT}`,
    locale: 'vi-VN',
    ignoreHTTPSErrors: true,
    acceptDownloads: true,
    trace: 'retain-on-failure',
  },
  webServer: {
    command: 'node e2e/real/serve.mjs',
    cwd: '..',
    url: `https://localhost:${PORT}`,
    ignoreHTTPSErrors: true,
    reuseExistingServer: false,
    timeout: 30_000,
  },
});
