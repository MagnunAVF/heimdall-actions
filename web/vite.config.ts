import react from '@vitejs/plugin-react';
import { loadEnv } from 'vite';
import { defineConfig } from 'vitest/config';

// The API listens on 8081 by default (8080 is Keycloak). Override with HEIMDALL_API_URL.
const defaultApiUrl = 'http://localhost:8081';

export default defineConfig(({ mode }) => {
  // An empty prefix also reads the process environment, not only VITE_* variables.
  const env = loadEnv(mode, '.', '');
  const apiUrl = env.HEIMDALL_API_URL ?? defaultApiUrl;

  return {
    plugins: [react()],
    server: {
      port: 5173,
      strictPort: true,
      proxy: {
        // No rewrite: the API serves its routes under /api.
        '/api': { target: apiUrl, changeOrigin: true },
      },
    },
    test: {
      environment: 'jsdom',
      setupFiles: ['./src/test/setup.ts'],
      restoreMocks: true,
      unstubGlobals: true,
    },
  };
});
