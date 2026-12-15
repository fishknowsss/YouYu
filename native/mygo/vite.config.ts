import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { resolve } from 'node:path';
import type { Declaration } from 'postcss';
import { createRendererCspPlugin } from '../../scripts/renderer-csp';
import { version } from '../../package.json';

export default defineConfig({
  root: resolve(import.meta.dirname, '../..'),
  publicDir: false,
  build: {
    target: ['safari17', 'edge120'],
    outDir: resolve(import.meta.dirname, '.cache/web'),
    emptyOutDir: true
  },
  define: { __YOUYU_APP_VERSION__: JSON.stringify(version) },
  plugins: [createRendererCspPlugin(), react()],
  css: {
    postcss: {
      plugins: [
        {
          postcssPlugin: 'youyu-native-drag-regions',
          Declaration: {
            '-webkit-app-region': (declaration: Declaration) => {
              declaration.cloneAfter({ prop: '--app-region' });
            }
          }
        }
      ]
    }
  },
  server: { host: '127.0.0.1', port: 5173, strictPort: true }
});
