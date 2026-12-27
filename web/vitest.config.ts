import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';
import path from 'node:path';
import { pluginDirs } from './scripts/plugin-workspaces.mjs';

export default defineConfig({
  plugins: [react()],
  server: { fs: { allow: [__dirname, ...pluginDirs.map((dir) => path.resolve(__dirname, dir))] } },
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
    // Node 25+ has its own localStorage/sessionStorage globals (unusable without --localstorage-file), and they hide
    // jsdom's. The flag turns them off; Node 22 and 24 accept it too.
    execArgv: ['--no-experimental-webstorage'],
    globals: true,
    testTimeout: 40000,
    setupFiles: ['./vitest.setup.ts'],
    include: ['tests/**/*.test.{ts,tsx}', 'packages/**/*.test.{ts,tsx}', 'apps/**/*.test.{ts,tsx}', ...pluginDirs.map((dir) => dir + '/**/*.test.{ts,tsx}')],
    css: false,
    // TST-08: `--coverage` (CI job test-web) measures the framework packages and the demo app, including files no
    // test imports. Thresholds are a ratchet at the measured value rounded down (functions one point lower: it moves
    // between runs and 77 left no margin): raise them, never lower them.
    coverage: {
      provider: 'v8',
      include: ['packages/*/src/**/*.{ts,tsx}', 'apps/*/src/**/*.{ts,tsx}'],
      exclude: ['**/*.d.ts', '**/*.test.{ts,tsx}', '**/*.stories.{ts,tsx}', '**/schema.zod.ts'],
      reporter: ['text-summary', 'json-summary', 'lcov'],
      thresholds: { statements: 82, branches: 75, functions: 76, lines: 84 },
    },
  },
});
