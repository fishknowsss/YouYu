import { build, createServer } from 'vite';
import { randomBytes } from 'node:crypto';
import react from '@vitejs/plugin-react';
import { mkdir, mkdtemp, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { join, relative } from 'node:path';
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

const demo = fileURLToPath(new URL('docs/demo/', root));
const check = process.argv.includes('--check');

const options = {
  configFile: false,
  root: fileURLToPath(new URL('site/', root)),
  publicDir: false,
  plugins: [sitePlatformFonts, react()],
  define: { __YOUYU_APP_VERSION__: JSON.stringify(macVersion) }
};

async function serve() {
  const nonce = randomBytes(18).toString('base64');
  const server = await createServer({
    ...options,
    envFile: false,
    optimizeDeps: { entries: ['index.html'] },
    html: { cspNonce: nonce },
    plugins: [
      ...options.plugins,
      {
        name: 'youyu-local-demo',
        transformIndexHtml(html) {
          return html
            .replace("script-src 'self'", `script-src 'self' 'nonce-${nonce}'`)
            .replace("connect-src 'none'", "connect-src 'self' ws://127.0.0.1:*");
        }
      }
    ],
    server: {
      host: '127.0.0.1',
      cors: false,
      fs: {
        allow: [
          'site',
          'src',
          'node_modules',
          'native/mygo/internal/biz/connectivity.json',
          'native/mygo/internal/biz/region-catalog.json'
        ].map((path) => fileURLToPath(new URL(path, root)))
      }
    }
  });
  await server.listen();
  server.printUrls();
}

async function buildDemo(outDir) {
  await build({
    ...options,
    base: './',
    build: {
      outDir,
      emptyOutDir: true,
      manifest: 'entries.json',
      rollupOptions: {
        preserveEntrySignatures: 'strict',
        output: {
          manualChunks(id) {
            if (/\/node_modules\/tldts(?:-core)?\//.test(id)) return 'domain';
            if (id.includes('node_modules')) return 'react';
            if (id.includes('/renderer/components/PetSprite') || id.includes('/renderer/pet/atlas'))
              return 'pet-sprite';
          }
        },
        input: {
          demo: fileURLToPath(new URL('site/index.html', root)),
          pet: fileURLToPath(new URL('site/pet.tsx', root))
        }
      }
    }
  });
  await writeFile(join(outDir, 'version.json'), JSON.stringify({ version: macVersion }) + '\n');
  const notices = await Promise.all(
    ['react', 'react-dom', 'scheduler', 'tldts', 'tldts-core'].map(async (name) => {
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
  await writeFile(join(outDir, 'THIRD_PARTY_NOTICES.txt'), notices.join('\n'));
}

async function files(dir) {
  const entries = await readdir(dir, { recursive: true, withFileTypes: true });
  if (entries.some((item) => !item.isDirectory() && !item.isFile())) throw new Error('演示目录包含非常规文件');
  return new Set(
    entries
      .filter((item) => !item.isDirectory() && item.name !== '.DS_Store')
      .map((item) => relative(dir, join(item.parentPath, item.name)))
  );
}

if (process.argv.includes('--serve')) {
  await serve();
} else if (check) {
  const cache = fileURLToPath(new URL('.cache/', root));
  await mkdir(cache, { recursive: true });
  const stage = await mkdtemp(join(cache, 'site-'));
  try {
    await buildDemo(stage);
    const [expected, actual] = await Promise.all([files(stage), files(demo)]);
    const stale = [];
    for (const name of new Set([...expected, ...actual])) {
      if (
        !expected.has(name) ||
        !actual.has(name) ||
        !(await readFile(join(stage, name))).equals(await readFile(join(demo, name)))
      )
        stale.push(name);
    }
    if (stale.length) throw new Error('官网演示与源码不一致，请运行 npm run site:build\n' + stale.join('\n'));
    console.log('Verified', expected.size, 'demo files');
  } finally {
    await rm(stage, { recursive: true, force: true });
  }
} else {
  await buildDemo(demo);
  await import('./sync-site-release.mjs');
}
