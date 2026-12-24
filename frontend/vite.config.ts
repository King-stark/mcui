import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  base: '/',
  // Master rewrites entry HTML at request time. Resolve lazy JS/CSS preloads
  // against their importing chunk so deep links also honor the panel base path.
  experimental: {
    renderBuiltUrl: (_file, { hostType }) => ({ relative: hostType === 'js' }),
  },
  plugins: [react()],
  build: {
    outDir: '../internal/master/dist',
    emptyOutDir: false,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('node_modules')) return undefined;
          if (id.includes('/react-dom/') || id.includes('/react/') || id.includes('/react-router')) {
            return 'react-vendor';
          }
          if (id.includes('/@tanstack/react-query/')) {
            return 'query-vendor';
          }
          if (id.includes('/dayjs/')) {
            return 'dayjs-vendor';
          }
          if (id.includes('/qrcode.react/')) {
            return 'qrcode-vendor';
          }
          return undefined;
        },
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:2053',
        changeOrigin: true,
        ws: true,
      },
      '/sub': {
        target: 'http://127.0.0.1:2053',
        changeOrigin: true,
      },
      '/dl': {
        target: 'http://127.0.0.1:2053',
        changeOrigin: true,
      },
      '/install-agent.sh': {
        target: 'http://127.0.0.1:2053',
        changeOrigin: true,
      },
    },
  },
});
