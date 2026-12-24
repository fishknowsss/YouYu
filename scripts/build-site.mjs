import { build } from 'vite';
import react from '@vitejs/plugin-react';
import { readFile, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

const root = new URL('../', import.meta.url);
import { published } from './publication.mjs';
const { macos: macVersion } = published;

const platformFontsVirtualId = 'virtual:youyu-platform-fonts';
const platformFontsResolvedId = '\0' + platformFontsVirtualId;

const sitePlatformFonts = {
  name: 'youyu-site-platform-fonts',
  resolveId(id) {
    if (id === platformFontsVirtualId) return platformFontsResolvedId;
  },
  load(id) {
    if (id === platformFontsResolvedId) return 'export {};\n';
  }
};

await build({
  configFile: false,
  root: fileURLToPath(new URL('site/', root)),
  base: './',
  publicDir: false,
  plugins: [sitePlatformFonts, react()],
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
const thirdPartySource = await readFile(new URL('resources/THIRD-PARTY-NOTICES.txt', root), 'utf8');
const fontNoticeMarker = 'Bundled fonts (SIL Open Font License 1.1)';
const fontNoticeIndex = thirdPartySource.indexOf(fontNoticeMarker);
if (fontNoticeIndex < 0) {
  throw new Error('Missing bundled font OFL section in resources/THIRD-PARTY-NOTICES.txt');
}
notices.push(thirdPartySource.slice(fontNoticeIndex).trim() + '\n');
await writeFile(new URL('docs/demo/THIRD_PARTY_NOTICES.txt', root), notices.join('\n'));
await import('./sync-site-release.mjs');
