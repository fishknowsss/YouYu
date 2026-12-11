import product from './product/version.json';
import { defineConfig } from 'vite';
import { resolve } from 'node:path';
import type { Declaration } from 'postcss';
import { loadRendererBuildDefinition } from '../../scripts/renderer-vite-config';

const root = resolve(import.meta.dirname, '../..');
const shared = loadRendererBuildDefinition(root);
const materialImport = "import { MacMaterial } from '/native/mygo/mac-material.tsx';\n";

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
            "import { MacNodeSortToggle, sortMacNodes, useMacNodeSort } from '/native/mygo/product/MacNodeControls.tsx';\n" +
            code
              .replace(
                '  const [filter, setFilter] = useState(\'\');',
                '  const [nodeSort, setNodeSort] = useMacNodeSort();\n  const [filter] = useState(\'\');'
              )
              .replace(
                /\s*<input\s+className="node-filter"[\s\S]*?\/>/,
                ''
              )
              .replace(
                '        actions={\n          <>',
                '        actions={\n          <>\n            <MacNodeSortToggle sort={nodeSort} onChange={setNodeSort} />'
              )
              .replace('nodes={nodes}', 'nodes={sortMacNodes(nodes, nodeSort)}')
          );
        }
        if (id === resolve(root, 'src/renderer/components/NodeList.tsx')) {
          return (
            "import { MacNodeBandwidth } from '/native/mygo/product/MacNodeBandwidth.tsx';\n" +
            "import { findFastestNodeName } from '/native/mygo/product/MacNodeControls.tsx';\n" +
            code
              .replace(
                '  return (\n    <div className="node-list">',
                '  const fastestNodeName = findFastestNodeName(nodes);\n  return (\n    <div className="node-list">'
              )
              .replace(
                '          switching={switchingNode === node.name}',
                '          fastest={node.name === fastestNodeName}\n          switching={switchingNode === node.name}'
              )
              .replace(
                'type NodeRowProps = ProxyNode & {',
                'type NodeRowProps = ProxyNode & {\n  fastest: boolean;'
              )
              .replace(
                '  testState,\n  switching,',
                '  testState,\n  fastest,\n  switching,'
              )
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
        if (id === resolve(root, 'src/renderer/components/AppShell.tsx')) {
          return (
            materialImport + "import {MacNavIcon} from '/native/mygo/product/NavIcon.tsx';\n" +
            code
              .replace('aria-label="页面">', 'aria-label="页面"><MacMaterial kind="selection" />')
              .replace('{item.label}', '<MacNavIcon page={item.key} />{item.label}')
          );
        }
        if (id === resolve(root, 'src/renderer/pages/Settings.tsx')) {
          code = code
            .replace(
              "import { SettingsSelect } from '../components/SettingsSelect';",
              "import { MacSettingsSegmented as SettingsSelect, MacTunSegmented } from '/native/mygo/product/MacSettingsControls.tsx';"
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
            "import {MacUpdateControl} from '/native/mygo/product/UpdateControl.tsx';\n" +
            code.replace('<UpdatePanel', '<MacUpdateControl')
          );
        }
        if (id === resolve(root, 'src/renderer/pages/Home.tsx')) {
          return materialImport + code
            .replace("import { PowerButton } from '../components/PowerButton';",
              "import { MacPowerButton } from '/native/mygo/product/PowerButton';")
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
          return materialImport + "import { MacTitlebar } from '/native/mygo/mac-shell.tsx';\n" + code
            .replace(`const PetPreviewPage = lazy(async () => {
  const module = await import('./pages/PetPreviewPage');
  return { default: module.PetPreviewPage };
});`, "import { MacPetPreviewPage as PetPreviewPage } from '/native/mygo/product/MacPetPreviewPage.tsx';")
            .replace('      <AppShell', '      <MacTitlebar usageMode={controller.usageMode} onModeChange={controller.changeUsageMode} />\n      <AppShell')
            .replace('className="registration-dialog" aria-busy={busy} onKeyDown={trapFocus}>',
              'className="registration-dialog" data-youyu-floating="" aria-busy={busy} onKeyDown={trapFocus}><MacMaterial kind="floating" />');
        }
        if (id === resolve(root, 'src/renderer/appPageActions.ts')) {
          return `import { setDesktopUsageMode } from '/native/mygo/mac-shell.tsx';\n${code}`.replace(
            'dependencies.setUsageMode(next);',
            'setDesktopUsageMode(next, () => dependencies.setUsageMode(next));'
          );
        }
        if (id === resolve(root, 'src/renderer/main.tsx')) {
          if (process.env.NODE_ENV === 'production') {
            code =
              "import {ServiceState} from '/native/mygo/product/ServiceState.tsx';\n" +
              code.replace('return <App />;', 'return <ServiceState><App /></ServiceState>;');
          }
          return "import { mountMacRenderer } from '/native/mygo/mac-bootstrap';\n" + code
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
