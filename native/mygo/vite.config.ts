import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';
import { resolve } from 'node:path';
import { defaultTreeAdapter, parse, serialize } from 'parse5';
import type { Declaration } from 'postcss';
import { createRendererCspPlugin } from '../../scripts/renderer-csp';
import { getAmbientSteps, getPetFrames, isDockHoldState, petStates } from '../../src/renderer/pet/model';
import { version } from '../../package.json';

// WebView2 file URLs can't import ES modules across opaque file origins.
// Use one classic script and relative assets without relaxing CSP or CORS.
const windowsDocument: Plugin = {
  name: 'youyu-windows-document',
  apply: 'build',
  enforce: 'post',
  config: () => ({
    base: './',
    build: {
      modulePreload: false,
      rollupOptions: { output: { format: 'iife' } }
    }
  }),
  transformIndexHtml(html) {
    const doc = parse(html);
    const root = doc.childNodes.find(defaultTreeAdapter.isElementNode);
    const head = root?.childNodes.filter(defaultTreeAdapter.isElementNode).find((node) => node.tagName === 'head');
    const elements = head?.childNodes.filter(defaultTreeAdapter.isElementNode) ?? [];
    const scripts = elements.filter((node) => node.tagName === 'script');
    if (scripts.length !== 1 || !scripts[0].attrs.some((a) => a.name === 'src' && a.value.startsWith('./assets/'))) {
      throw new Error('Expected one local Windows entry script');
    }
    const script = scripts[0];
    script.attrs = script.attrs.filter((a) => a.name !== 'type' && a.name !== 'crossorigin');
    script.attrs.push({ name: 'defer', value: '' });
    for (const link of elements.filter((node) => node.tagName === 'link')) {
      link.attrs = link.attrs.filter((a) => a.name !== 'crossorigin');
    }
    return serialize(doc);
  }
};

const platformFontsVirtualId = 'virtual:youyu-platform-fonts';
const platformFontsResolvedId = '\0' + platformFontsVirtualId;
const bundleWindowsFonts = process.platform === 'win32' || process.env.YOUYU_BUNDLE_WINDOWS_FONTS === '1';

const platformFonts: Plugin = {
  name: 'youyu-platform-fonts',
  resolveId(id) {
    if (id === platformFontsVirtualId) return platformFontsResolvedId;
  },
  load(id) {
    if (id !== platformFontsResolvedId) return;
    if (bundleWindowsFonts) return "import '/src/renderer/styles/fonts-windows.css';\n";
    return 'export {};\n';
  }
};

export default defineConfig({
  root: resolve(import.meta.dirname, '../..'),
  publicDir: false,
  build: {
    target: ['safari17', 'edge120'],
    // A fresh WKWebView can't request a lazy main window until the role RPC resolves.
    // Fetch all first-frame code and styles in the initial navigation on both platforms.
    cssCodeSplit: false,
    rollupOptions: { output: { inlineDynamicImports: true } },
    outDir: resolve(import.meta.dirname, '.cache/web'),
    emptyOutDir: true
  },
  define: { __YOUYU_APP_VERSION__: JSON.stringify(version) },
  plugins: [
    createRendererCspPlugin(),
    platformFonts,
    react(),
    process.platform === 'win32' && windowsDocument,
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
