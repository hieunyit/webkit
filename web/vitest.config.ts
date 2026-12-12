import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';
import path from 'node:path';

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      '@hieunyit/webkit-core': path.resolve(__dirname, 'packages/webkit-core/src/index.ts'),
      '@hieunyit/webkit-ui/styles.css': path.resolve(__dirname, 'packages/webkit-ui/src/styles/tokens.css'),
      '@hieunyit/webkit-ui': path.resolve(__dirname, 'packages/webkit-ui/src/index.ts'),
      '@hieunyit/webkit-testkit': path.resolve(__dirname, 'packages/webkit-testkit/src/index.tsx'),
      '@hieunyit/webkit-app': path.resolve(__dirname, 'packages/webkit-app/src/index.ts'),
    },
  },
  test: {
    environment: 'jsdom',
    globals: true,
    testTimeout: 20000,
    setupFiles: ['./vitest.setup.ts'],
    include: ['tests/**/*.test.{ts,tsx}', 'packages/**/*.test.{ts,tsx}', 'apps/**/*.test.{ts,tsx}'],
    css: false,
  },
});
