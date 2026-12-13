import { build } from 'vite';
import react from '@vitejs/plugin-react';
import { readFile, writeFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = new URL('../', import.meta.url);
const rootPath = fileURLToPath(root);
const { version } = JSON.parse(await readFile(new URL('package.json', root), 'utf8'));
const { version: macVersion } = JSON.parse(await readFile(new URL('native/mygo/product/version.json', root), 'utf8'));

function macDemoPlugin() {
  const materialAlias = resolve(rootPath, 'site/demo-mac-material.tsx').replaceAll('\\', '/');
  const titlebarAlias = resolve(rootPath, 'site/demo-mac-titlebar.tsx').replaceAll('\\', '/');
  const nativeDir = resolve(rootPath, 'native/mygo').replaceAll('\\', '/');

  return {
    name: 'youyu-site-mac-demo',
    enforce: 'pre',
    resolveId(source) {
      if (source === '../mac-material' || source === '../mac-material.tsx') return materialAlias;
      return null;
    },
    transform(code, id) {
      const normalized = id.replaceAll('\\', '/');
      if (normalized.endsWith('/native/mygo/mac-dark.css')) {
        // Scope macOS dark tokens to explicit [data-theme="dark"] so the website toggle works live.
        const body = code.replace(/^[\s\S]*?@media\s*\(prefers-color-scheme:\s*dark\)\s*\{/, '').replace(/\}\s*$/, '');
        return body
          .replace(
            /(?:html)?:is\(\.youyu-mac,\s*\.youyu-mac-notice\)/g,
            'html[data-theme="dark"]:is(.youyu-mac, .youyu-mac-notice)'
          )
          .replace(/(?<![a-zA-Z0-9_-])\.youyu-mac\b/g, 'html[data-theme="dark"].youyu-mac');
      }
      if (normalized.endsWith('/src/renderer/pages/TestPage.tsx')) {
        return code
          .replace(/\s*\{\s*key:\s*['"]pixverse['"][^}]*\},?\r?\n/, '\n')
          .replace(
            /(\{\s*key:\s*['"]cloudflare['"][^}]*\}),?\r?\n(\s*\];)/,
            "$1,\n  { key: 'tco' as ConnectivityServiceKey, name: 't.co 短链', url: 'https://t.co', category: 'special' }\n$2"
          )
          .replace("'先启动代理'", "'开启代理后可测各站点连通状态'");
      }
      if (normalized.endsWith('/src/renderer/pages/NodeSelect.tsx')) {
        return (
          `import { MacNodeSortToggle, sortMacNodes, useMacNodeSort } from '${nativeDir}/product/MacNodeControls.tsx';\n` +
          code
            .replace(
              "  const [filter, setFilter] = useState('');",
              "  const [nodeSort, setNodeSort] = useMacNodeSort();\n  const [filter] = useState('');"
            )
            .replace(/\s*<input\s+className="node-filter"[\s\S]*?\/>/, '')
            .replace(
              '        actions={\n          <>',
              '        actions={\n          <>\n            <MacNodeSortToggle sort={nodeSort} onChange={setNodeSort} />'
            )
            .replace('nodes={nodes}', 'nodes={sortMacNodes(nodes, nodeSort)}')
        );
      }
      if (normalized.endsWith('/src/renderer/components/NodeList.tsx')) {
        return (
          `import { MacNodeBandwidth } from '${nativeDir}/product/MacNodeBandwidth.tsx';\n` +
          `import { findFastestNodeName } from '${nativeDir}/product/MacNodeControls.tsx';\n` +
          code
            .replace(
              '  return (\n    <div className="node-list">',
              '  const fastestNodeName = findFastestNodeName(nodes);\n  return (\n    <div className="node-list">'
            )
            .replace(
              '          switching={switchingNode === node.name}',
              '          fastest={node.name === fastestNodeName}\n          switching={switchingNode === node.name}'
            )
            .replace('type NodeRowProps = ProxyNode & {', 'type NodeRowProps = ProxyNode & {\n  fastest: boolean;')
            .replace('  testState,\n  switching,', '  testState,\n  fastest,\n  switching,')
            .replace(
              '{active && <span className="node-current-mark">当前</span>}',
              '{active && <span className="node-current-mark">当前</span>}\n          {fastest && <span className="mac-node-fastest-mark">最快</span>}'
            )
            .replace(
              /<button\s+className="node-test"[\s\S]*?<\/button>/,
              (matched) =>
                `<div className="mac-node-actions">\n        ${matched}\n        <MacNodeBandwidth nodeName={name} disabled={testingBusy || switching} />\n      </div>`
            )
        );
      }
      if (normalized.endsWith('/src/renderer/components/AppShell.tsx')) {
        return (
          `import { MacNavIcon } from '${nativeDir}/product/NavIcon.tsx';\n` +
          code.replace('{item.label}', '<MacNavIcon page={item.key} />{item.label}')
        );
      }
      if (normalized.endsWith('/src/renderer/pages/Settings.tsx')) {
        return (
          `import { MacUpdateControl } from '${nativeDir}/product/UpdateControl.tsx';\n` +
          code
            .replace(
              "import { SettingsSelect } from '../components/SettingsSelect';",
              `import { MacSettingsSegmented as SettingsSelect, MacTunSegmented } from '${nativeDir}/product/MacSettingsControls.tsx';`
            )
            .replace(
              /<label className="network-route-toggle settings-route-toggle">[\s\S]*?<\/label>/,
              `<MacTunSegmented
              checked={tunEnabled}
              disabled={busy}
              onChange={(next) => {
                setSettingsDirty(true);
                setTunEnabled(next);
              }}
            />`
            )
            .replace('<UpdatePanel', '<MacUpdateControl')
        );
      }
      if (normalized.endsWith('/src/renderer/pages/Home.tsx')) {
        return code
          .replace(
            "import { PowerButton } from '../components/PowerButton';",
            `import { MacPowerButton } from '${nativeDir}/product/PowerButton.tsx';`
          )
          .replace('<PowerButton\n', '<MacPowerButton\n              busyLabel={props.busyLabel}\n')
          .replace(
            'className="secondary-button" onClick={() => props.onUsageModeChange(\'easy\')}',
            'className="secondary-button original-mode-return" onClick={() => props.onUsageModeChange(\'easy\')}'
          );
      }
      if (normalized.endsWith('/src/renderer/App.tsx')) {
        return (
          `import { DemoMacTitlebar } from '${titlebarAlias}';\n` +
          code
            .replace(
              `const PetPreviewPage = lazy(async () => {
  const module = await import('./pages/PetPreviewPage');
  return { default: module.PetPreviewPage };
});`,
              `import { MacPetPreviewPage as PetPreviewPage } from '${nativeDir}/product/MacPetPreviewPage.tsx';`
            )
            .replace(
              '      <AppShell',
              '      <DemoMacTitlebar usageMode={controller.usageMode} onModeChange={controller.changeUsageMode} onPageChange={controller.setPage} />\n      <AppShell'
            )
        );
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
    __YOUYU_APP_VERSION__: JSON.stringify(macVersion),
    __YOUYU_BUILD_CHANNEL__: JSON.stringify('standard'),
    __YOUYU_DISABLE_PET__: 'false'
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
await writeFile(new URL('docs/demo/version.json', root), JSON.stringify({ version }) + '\n');
const notices = await Promise.all(
  ['react', 'react-dom', 'scheduler'].map(async (name) => {
    const license = await readFile(new URL(`node_modules/${name}/LICENSE`, root), 'utf8');
    return `${name}\n${license.trim()}\n`;
  })
);
await writeFile(new URL('docs/demo/THIRD_PARTY_NOTICES.txt', root), notices.join('\n'));
await import('./sync-site-release.mjs');
