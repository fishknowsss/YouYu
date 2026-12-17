import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { resolve } from 'node:path';
import type { Declaration } from 'postcss';
import { createRendererCspPlugin } from '../../scripts/renderer-csp';
import { getAmbientSteps, getPetFrames, isDockHoldState, petStates } from '../../src/renderer/pet/model';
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
  plugins: [
    createRendererCspPlugin(),
    react(),
    {
      name: 'youyu-pet-atlas',
      enforce: 'post',
      generateBundle(_, bundle) {
        // Keep the native overlay and the React previews on exactly the same
        // hashed image files and frame sequence. No second copy in the payload.
        const files = Object.keys(bundle);
        const images = Object.fromEntries(
          ['main', 'extra'].map((key) => {
            const image = files.find(
              (name) => name.startsWith('assets/' + key + '-spritesheet-') && name.endsWith('.webp')
            );
            if (!image) throw new Error('Missing sprite atlas: ' + key);
            return [key, image];
          })
        );
        const states = Object.fromEntries(
          petStates.map((state) => [state, { ...getPetFrames(state), docked: isDockHoldState(state) }])
        );
        const ambient = Object.fromEntries(
          (['idle', 'happy', 'comfortSad', 'focusWait'] as const).map((state) => [state, getAmbientSteps(state)])
        );
        this.emitFile({
          type: 'asset',
          fileName: 'assets/pet.json',
          source: JSON.stringify({ images, states, ambient })
        });
      }
    }
  ],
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
