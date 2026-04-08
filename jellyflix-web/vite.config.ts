import path from 'node:path';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import { compression } from 'vite-plugin-compression2';

export default defineConfig({
  base: '/',

  plugins: [
    react({
      babel: {
        plugins: [
          ['babel-plugin-react-compiler', { target: '19' }],
        ],
      },
    }),
    tailwindcss(),
    compression({ algorithm: 'brotli', threshold: 1024 }),
    compression({ algorithm: 'gzip', threshold: 1024 }),
  ],

  resolve: {
    alias: {
      '@': path.resolve(__dirname, 'src'),
    },
  },

  build: {
    target: 'esnext',
    minify: 'oxc',
    cssCodeSplit: true,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (id.includes('/src/apps/user/pages/Home')) return 'user-home';
          if (id.includes('/src/apps/user/pages/Details')) return 'user-details';
          if (id.includes('/src/apps/user/pages/Player')) return 'user-player';
          if (id.includes('/src/apps/user/pages/Search')) return 'user-search';
          if (id.includes('/src/apps/user/pages/Watchlist')) return 'user-watchlist';
          if (id.includes('/src/apps/admin/pages/Dashboard')) return 'admin';
          if (id.includes('/src/apps/admin/pages/Users')) return 'admin-tables';
          return undefined;
        },
      },
    },
  },

  server: {
    port: 3000,
    proxy: {
      '/api': 'http://localhost:8080',
      '/socket': {
        target: 'http://localhost:8080',
        ws: true,
      },
    },
  },
});
