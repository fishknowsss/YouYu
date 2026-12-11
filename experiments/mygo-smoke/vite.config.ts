import product from './product/version.json';
import { defineConfig } from 'vite';
import { resolve } from 'node:path';
import type { Declaration } from 'postcss';
import { loadRendererBuildDefinition } from '../../scripts/renderer-vite-config';

const root = resolve(import.meta.dirname, '../..');
const shared = loadRendererBuildDefinition(root);
const materialImport = "import { MacMaterial } from '/experiments/mygo-smoke/mac-material.tsx';\n";

export default defineConfig({
  root,
  build: { target: 'safari17', outDir: resolve(import.meta.dirname, '.cache/web'), emptyOutDir: true },
  ...shared.renderer,
  define: { ...shared.renderer.define, __YOUYU_APP_VERSION__: JSON.stringify(product.version) },
  plugins: [
    {
      name: 'youyu-native-development-bridge',
      enforce: 'pre',
      transformIndexHtml: {
        order: 'pre',
        handler: (html) => html.replace('<head>', '<head>\n    <meta name="color-scheme" content="light dark" />')
      },
      transform(code, id) {
        if (id === resolve(root, 'src/renderer/pages/TestPage.tsx')) {
          return code
            .replace(/\s*\{\s*key:\s*['"]pixverse['"][^}]*\},?\r?\n/, '\n')
            .replace(
              /(\{\s*key:\s*['"]cloudflare['"][^}]*\}),?\r?\n(\s*\];)/,
              "$1,\n  { key: 'tco' as ConnectivityServiceKey, name: 't.co 短链', url: 'https://t.co', category: 'special' }\n$2"
            )
            .replace("'先启动代理'", "'开启代理后可测各站点连通状态'");
        }
        if (id === resolve(root, 'src/renderer/pages/NodeSelect.tsx')) {
          return (
            "import { MacNodeSortToggle, sortMacNodes, useMacNodeSort } from '/experiments/mygo-smoke/product/MacNodeControls.tsx';\n" +
            code
              .replace(
                '  const emptyText = snapshot.subscriptionUrl',
                '  const [nodeSort, setNodeSort] = useMacNodeSort();\n  const emptyText = snapshot.subscriptionUrl'
              )
              .replace(
                '        actions={\n          <>',
                '        actions={\n          <>\n            <MacNodeSortToggle sort={nodeSort} onChange={setNodeSort} />'
              )
              .replace('nodes={snapshot.nodes}', 'nodes={sortMacNodes(snapshot.nodes, nodeSort)}')
          );
        }
        if (id === resolve(root, 'src/renderer/components/NodeList.tsx')) {
          return (
            "import { MacNodeBandwidth } from '/experiments/mygo-smoke/product/MacNodeBandwidth.tsx';\n" +
            "import { findFastestNodeName } from '/experiments/mygo-smoke/product/MacNodeControls.tsx';\n" +
            code
              .replace(
                '  return (\n    <div className="node-list">',
                '  const fastestNodeName = findFastestNodeName(nodes);\n  return (\n    <div className="node-list">'
              )
              .replace(
                '{node.active && <span className="node-current-mark">当前</span>}',
                '{node.active && <span className="node-current-mark">当前</span>}\n                {node.name === fastestNodeName && <span className="mac-node-fastest-mark">最快</span>}'
              )
              .replace(
                /<button\s+className="node-test"[\s\S]*?<\/button>/,
                (matched) =>
                  `<div className="mac-node-actions">\n              ${matched}\n              <MacNodeBandwidth nodeName={node.name} disabled={testingBusy || switching} />\n            </div>`
              )
          );
        }
        if (id === resolve(root, 'src/renderer/components/AppShell.tsx')) {
          return (
            materialImport + "import {MacNavIcon} from '/experiments/mygo-smoke/product/NavIcon.tsx';\n" +
            code
              .replace('aria-label="页面">', 'aria-label="页面"><MacMaterial kind="selection" />')
              .replace('{item.label}', '<MacNavIcon page={item.key} />{item.label}')
          );
        }
        if (id === resolve(root, 'src/renderer/pages/Settings.tsx')) {
          code = code
            .replace(
              "import { SettingsSelect } from '../components/SettingsSelect';",
              "import { MacSettingsSegmented as SettingsSelect, MacTunSegmented } from '/experiments/mygo-smoke/product/MacSettingsControls.tsx';"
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
            .replace('订阅 · {formatManagedConfigState(snapshot)}', '订阅（{formatManagedConfigState(snapshot)}）')
            .replaceAll('规则来源 · 只读', '规则来源（只读）')
            .replace('} · 只读', '}，只读');
          if (process.env.NODE_ENV !== 'production') return code;
          return (
            "import {MacUpdateControl} from '/experiments/mygo-smoke/product/UpdateControl.tsx';\n" +
            code.replace('<UpdatePanel', '<MacUpdateControl')
          );
        }
        if (id === resolve(root, 'src/renderer/pages/Home.tsx')) {
          return materialImport + code
            .replace("import { PowerButton } from '../components/PowerButton';",
              "import { MacPowerButton } from '/experiments/mygo-smoke/product/PowerButton';")
            .replace('<PowerButton\n', '<MacPowerButton\n              busyLabel={props.busyLabel}\n')
            .replace(/const connectionPhase: EasyConnectionPhase = [\s\S]*?;(?=\n  const boardClassName)/,
              "const connectionPhase: EasyConnectionPhase = starting ? 'starting' : stopping ? 'stopping' : failed ? 'failed' : running ? 'running' : 'stopped';")
            .replace('className={powerButtonClassName}', 'className={powerButtonClassName} data-connection-phase={connectionPhase}')
            .replace('disabled={props.busy}\n                onClick={props.onOpenNodes}',
              'aria-disabled={props.busy || undefined}\n                onClick={() => { if (!props.busy) props.onOpenNodes(); }}')
            .replace("disabled={props.busy}\n                onClick={() => props.onStrategyChange('auto')}",
              "aria-disabled={props.busy || undefined}\n                onClick={() => { if (!props.busy) props.onStrategyChange('auto'); }}")
            .replace('disabled={props.busy}\n                onClick={() => props.onModeChange(mode.key)}',
              'aria-disabled={props.busy || undefined}\n                onClick={() => { if (!props.busy && props.snapshot.mode !== mode.key) props.onModeChange(mode.key); }}')
            .replace('className="secondary-button" onClick={() => props.onUsageModeChange(\'easy\')}', 'className="secondary-button original-mode-return" onClick={() => props.onUsageModeChange(\'easy\')}')
            .replace('<div className="connection-card">', '<div className="connection-card"><MacMaterial kind="panel" />')
            .replace('aria-label="节点方式">', 'aria-label="节点方式"><MacMaterial kind="selection" />')
            .replace('aria-label="代理模式">', 'aria-label="代理模式"><MacMaterial kind="selection" />')
            .replace('className="easy-info-notice" role="status" aria-live="polite" aria-atomic="true">', 'className="easy-info-notice" data-youyu-floating="" role="status" aria-live="polite" aria-atomic="true"><MacMaterial kind="floating" />')
            .replace('className="easy-error-notice" role="alert" aria-atomic="true">', 'className="easy-error-notice" data-youyu-floating="" role="alert" aria-atomic="true"><MacMaterial kind="floating" />')
            .replace('aria-busy={active}\n    >', 'aria-busy={active} data-youyu-floating="">\n      <MacMaterial kind="floating" />');
        }
        if (id === resolve(root, 'src/renderer/components/SettingsSelect.tsx')) {
          return materialImport + code
            .replace('onClick={() => {\n            setActiveIndex(selectedIndex);',
              'onClick={() => {\n            triggerRef.current?.focus({ preventScroll: true });\n            setActiveIndex(selectedIndex);')
            .replace('<span id={valueId}', '<MacMaterial kind="control" /><span id={valueId}')
            .replace('className="settings-select-listbox" role="listbox" aria-labelledby={labelId}>',
              'className="settings-select-listbox" data-youyu-floating="" role="listbox" aria-labelledby={labelId}><MacMaterial kind="floating" />');
        }
        if (id === resolve(root, 'src/renderer/components/UserNoticeBanner.tsx')) {
          return materialImport + code
            .replace('aria-describedby="user-notice-message"', 'aria-describedby="user-notice-message" data-youyu-floating=""')
            .replace('<span className="user-notice-mark"', '{variant === \'desktop\' && <MacMaterial kind="panel" />}<span className="user-notice-mark"');
        }
        if (id === resolve(root, 'src/renderer/App.tsx')) {
          return materialImport + "import { MacTitlebar } from '/experiments/mygo-smoke/mac-shell.tsx';\n" + code
            .replace(`const PetPreviewPage = lazy(async () => {
  const module = await import('./pages/PetPreviewPage');
  return { default: module.PetPreviewPage };
});`, "import { MacPetPreviewPage as PetPreviewPage } from '/experiments/mygo-smoke/product/MacPetPreviewPage.tsx';")
            .replace('      <AppShell', '      <MacTitlebar usageMode={controller.usageMode} onModeChange={controller.changeUsageMode} />\n      <AppShell')
            .replace('className="registration-dialog" aria-busy={busy} onKeyDown={trapFocus}>',
              'className="registration-dialog" data-youyu-floating="" aria-busy={busy} onKeyDown={trapFocus}><MacMaterial kind="floating" />');
        }
        if (id === resolve(root, 'src/renderer/appPageActions.ts')) {
          return `import { setDesktopUsageMode } from '/experiments/mygo-smoke/mac-shell.tsx';\n${code}`.replace(
            'dependencies.setUsageMode(next);',
            'setDesktopUsageMode(next, () => dependencies.setUsageMode(next));'
          );
        }
        if (id === resolve(root, 'src/renderer/main.tsx')) {
          if (process.env.NODE_ENV === 'production') {
            code =
              "import {ServiceState} from '/experiments/mygo-smoke/product/ServiceState.tsx';\n" +
              code.replace('return <App />;', 'return <ServiceState><App /></ServiceState>;');
          }
          return "import { mountMacRenderer } from '/experiments/mygo-smoke/mac-bootstrap';\n" + code
            .replace("import { createRoot } from 'react-dom/client';\n", '')
            .replace('installDevApiFallback();\n', '')
            .replace("createRoot(document.getElementById('root') as HTMLElement).render(",
              'mountMacRenderer(() => {\n  installDevApiFallback();\n  return (')
            .replace('</React.StrictMode>\n);', '</React.StrictMode>\n  );\n});');
        }
      }
    },
    ...shared.renderer.plugins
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
