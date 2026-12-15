import { build } from 'vite';
import react from '@vitejs/plugin-react';
import { readFile, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

const root = new URL('../', import.meta.url);
import { published } from './publication.mjs';
const { macos: macVersion } = published;

function macDemoPlugin() {
  return {
    name: 'youyu-site-mac-demo',
    enforce: 'pre',
    transform(code, id) {
      const normalized = id.replaceAll('\\', '/');
      if (normalized.endsWith('/src/renderer/desktop/dark.css')) {
        // Scope macOS dark tokens to explicit [data-theme="dark"] so the website toggle works live.
        const body = code.replace(/^[\s\S]*?@media\s*\(prefers-color-scheme:\s*dark\)\s*\{/, '').replace(/\}\s*$/, '');
        return body
          .replace(
            /(?:html)?:is\(\.youyu-desktop,\s*\.youyu-desktop-notice\)/g,
            'html[data-theme="dark"]:is(.youyu-desktop, .youyu-desktop-notice)'
          )
          .replace(/(?<![a-zA-Z0-9_-])\.youyu-desktop\b/g, 'html[data-theme="dark"].youyu-desktop');
      }
      return null;
    }
  };
}

await build({
  configFile: false,
  root: fileURLToPath(new URL('site/', root)),
  base: './',
  publicDir: false,
  plugins: [macDemoPlugin(), react()],
  define: {
    __YOUYU_APP_VERSION__: JSON.stringify(macVersion)
  },
  build: {
    outDir: fileURLToPath(new URL('docs/demo/', root)),
    emptyOutDir: true,
    manifest: 'entries.json',
    rollupOptions: {
      preserveEntrySignatures: 'strict',
      output: {
        manualChunks(id) {
          if (id.includes('node_modules')) return 'react';
          if (id.includes('/renderer/components/PetSprite') || id.includes('/renderer/pet/atlas')) return 'pet-sprite';
        }
      },
      input: {
        demo: fileURLToPath(new URL('site/index.html', root)),
        pet: fileURLToPath(new URL('site/pet.tsx', root))
      }
    }
  }
});
await writeFile(new URL('docs/demo/version.json', root), JSON.stringify({ version: macVersion }) + '\n');
const notices = await Promise.all(
  ['react', 'react-dom', 'scheduler'].map(async (name) => {
    const license = await readFile(new URL(`node_modules/${name}/LICENSE`, root), 'utf8');
    return `${name}\n${license.trim()}\n`;
  })
);
await writeFile(
  new URL('docs/demo/THIRD_PARTY_NOTICES.txt', root),
  [
    ...notices,
    'Liquid Glass UI\n' +
      (await readFile(new URL('src/renderer/desktop/liquid-glass/LICENSE', root), 'utf8')).trim() +
      '\n'
  ].join('\n')
);
await import('./sync-site-release.mjs');
