import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  // `make dev-web`: same origin as the API, like production. The server only accepts writes whose Origin is
  // app.base_url, which `make env` sets to this address: open http://localhost:5173 (not 127.0.0.1). Browsers keep
  // the Secure/__Host- session cookie on http://localhost because it is a secure context.
  server: {
    port: 5173,
    strictPort: true,
    proxy: { '/api': process.env.WEBKIT_API ?? 'http://localhost:8080' },
  },
  build: {
    target: 'es2022',
    sourcemap: false,
    rollupOptions: {
      output: {
        manualChunks: {
          react: ['react', 'react-dom'],
          router: ['@tanstack/react-router', '@tanstack/react-query'],
          i18n: ['i18next', 'react-i18next'],
        },
      },
    },
  },
});
