// @vitest-environment jsdom

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import { App } from '../../src/renderer/App';
import { emptyActionMessage } from '../../src/renderer/actionMessages';
import { resolveNodeFlagCode } from '../../src/renderer/components/FlagIcon';
import { NavIcon } from '../../src/renderer/desktop/NavIcon';
import { useAppShortcuts } from '../../src/renderer/hooks/useAppShortcuts';
import { buildRegionTabs, isStrategyGroupNode, sortNodes } from '../../src/renderer/desktop/NodeControls';
import { NodeList, resolveGridColumns } from '../../src/renderer/components/NodeList';
import { EasyHome } from '../../src/renderer/pages/EasyHome';
import { NodeSelect } from '../../src/renderer/pages/NodeSelect';
import { formatSubscriptionCompactText, formatSubscriptionInfo } from '../../src/renderer/utils/subscriptionInfo';
import type { ProxyNode } from '../../src/shared/ipc';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  root = undefined;
  document.body.replaceChildren();
  delete document.documentElement.dataset.platform;
  Object.defineProperty(window, 'youyu', { configurable: true, value: undefined });
  window.history.replaceState({}, '', '/');
  vi.unstubAllGlobals();
});

describe('subscription userinfo formatting', () => {
  const gib = 1024 ** 3;
  const now = Date.parse('2026-08-01T00:00:00.000Z');

  it('returns null when neither total nor expire is present', () => {
    expect(formatSubscriptionInfo(undefined, now)).toBeNull();
    expect(formatSubscriptionInfo({ upload: 100, download: 200 }, now)).toBeNull();
  });

  it('formats usage, percentage, near-limit, remaining days, and expiry boundaries', () => {
    const active = formatSubscriptionInfo(
      { upload: 20 * gib, download: 70 * gib, total: 100 * gib, expire: Math.floor(now / 1000) + 5 * 86400 },
      now
    );
    expect(active).toMatchObject({
      percent: 90,
      nearLimit: true,
      expiringSoon: true,
      expired: false,
      usageText: '90GB / 100GB',
      expireText: '剩余 5 天'
    });
    expect(formatSubscriptionCompactText(active!)).toBe('剩余 10GB / 100GB，剩余 5 天');

    const expired = formatSubscriptionInfo({ expire: Math.floor(now / 1000) - 60 }, now);
    expect(expired).toMatchObject({ expired: true, expireText: '已过期' });

    const farFuture = formatSubscriptionInfo(
      { expire: Math.floor(Date.parse('2027-06-15T00:00:00.000Z') / 1000) },
      now
    );
    expect(farFuture?.expireText).toBe('2027-06-15 到期');
  });
});

describe('sidebar nav icons and node controls', () => {
  it('renders a distinct globe path for the nodes nav icon matching the sidebar icon contract', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <div>
          <NavIcon page="nodes" />
          <NavIcon page="connections" />
          <NavIcon page="settings" />
        </div>
      )
    );

    const svgs = [...container.querySelectorAll<SVGSVGElement>('svg.mac-nav-icon')];
    expect(svgs).toHaveLength(3);
    for (const svg of svgs) {
      expect(svg.getAttribute('aria-hidden')).toBe('true');
      expect(svg.getAttribute('viewBox')).toBe('0 0 20 20');
      expect(svg.getAttribute('width')).toBe('18');
      expect(svg.getAttribute('height')).toBe('18');
      expect(svg.getAttribute('stroke-width')).toBe('1.55');
    }
    const [nodesPath, connectionsPath, settingsPath] = svgs.map((svg) => svg.querySelector('path')?.getAttribute('d'));
    expect(nodesPath).toBeTruthy();
    expect(nodesPath).not.toBe(connectionsPath);
    expect(nodesPath).not.toBe(settingsPath);
  });

  it('recognizes both 自动节点 and legacy 自动选择 as strategy group nodes', () => {
    expect(isStrategyGroupNode({ name: '自动节点' })).toBe(true);
    expect(isStrategyGroupNode({ name: '自动选择' })).toBe(true);
    expect(isStrategyGroupNode({ name: '香港 01' })).toBe(false);
    expect(resolveNodeFlagCode('自动节点')).toBeNull();
    expect(resolveNodeFlagCode('自动选择')).toBeNull();

    const nodes: ProxyNode[] = [
      { name: '自动节点', delay: 90 },
      { name: '香港 01', delay: 50 },
      { name: '日本 01', delay: 110, favorite: true },
      { name: '美国 01', delay: 80, favorite: true },
      { name: '新加坡 01', delay: 60 }
    ];

    expect(sortNodes(nodes, 'default').map((n) => n.name)).toEqual([
      '自动节点',
      '日本 01',
      '美国 01',
      '香港 01',
      '新加坡 01'
    ]);
    expect(sortNodes(nodes, 'delay').map((n) => n.name)).toEqual([
      '自动节点',
      '香港 01',
      '新加坡 01',
      '美国 01',
      '日本 01'
    ]);

    const tabs = buildRegionTabs(nodes);
    expect(tabs[0]).toEqual({ key: 'all', label: '全部', count: 4 });
    expect(tabs[1]).toEqual({ key: 'favorites', label: '已收藏', count: 2 });
  });

  it('hides subscription quota on NodeSelect, labels the auto button 自动节点, and wires dual icon actions', async () => {
    const baseSnapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const snapshot = {
      ...baseSnapshot,
      nodes: [
        ...baseSnapshot.nodes.map((node) => (node.name === '自动选择' ? { ...node, name: '自动节点' } : node)),
        { name: '韩国 首尔 01' },
        { name: '澳大利亚 01' }
      ]
    };
    const onSelect = vi.fn();
    const onStrategyChange = vi.fn();
    const onToggleFavorite = vi.fn();
    const onTestNode = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <NodeSelect
          snapshot={snapshot}
          busy={false}
          message=""
          testingAll={false}
          onSelect={onSelect}
          onStrategyChange={onStrategyChange}
          onToggleFavorite={onToggleFavorite}
          onTestNode={onTestNode}
          onTestAll={vi.fn()}
          onCancelTestAll={vi.fn()}
          onRefresh={vi.fn()}
        />
      )
    );

    // Subscription quota bar is completely removed from NodeSelect
    expect(container.querySelector('.subscription-quota-inline')).toBeNull();
    expect(container.textContent).not.toContain('42.5GB / 100GB');
    expect(container.querySelector('.node-policy-bar')).toBeNull();
    expect(container.querySelector('.inline-message')).toBeNull();
    expect(container.querySelector('.node-inline-toast')).toBeNull();

    // Auto strategy button is labeled 自动节点 (not 自动选点)
    const autoButton = container.querySelector<HTMLButtonElement>('.node-auto-button');
    expect(autoButton?.textContent).toBe('自动节点');
    expect(container.textContent).not.toContain('自动选点');
    await act(async () => autoButton?.click());
    expect(onStrategyChange).toHaveBeenCalledExactlyOnceWith('auto');

    // Header actions place search filter to the left of sort & layout toggles
    const headerChildren = [...(container.querySelector('.header-actions')?.children ?? [])];
    const filterIdx = headerChildren.findIndex((el) => el.classList.contains('node-filter'));
    const sortIdx = headerChildren.findIndex((el) => el.classList.contains('mac-node-sort'));
    const layoutIdx = headerChildren.findIndex((el) => el.classList.contains('node-layout-toggle'));
    expect(filterIdx).toBe(0);
    expect(sortIdx).toBeGreaterThan(filterIdx);
    expect(layoutIdx).toBeGreaterThan(sortIdx);

    // Duplicate 自动节点 strategy group row is filtered out from the node list (only the top toolbar button remains)
    const allRows = [...container.querySelectorAll<HTMLElement>('.node')];
    const autoRow = allRows.find((row) => row.textContent?.includes('自动节点'));
    expect(autoRow).toBeUndefined();

    // Star button sits at the far left of .node-lead and stops propagation so node is not switched
    const starBtn = container.querySelector<HTMLButtonElement>('button[aria-label="收藏 新加坡 01"]');
    expect(starBtn).toBeTruthy();
    expect(starBtn?.parentElement?.classList.contains('node-lead')).toBe(true);
    expect(starBtn?.nextElementSibling?.classList.contains('node-main')).toBe(true);
    await act(async () => starBtn?.click());
    expect(onToggleFavorite).toHaveBeenCalledWith('新加坡 01');
    expect(onSelect).not.toHaveBeenCalled();

    // Dual icon action buttons: unified delay + labeled bandwidth button with clear title, aria-label, and decorative SVG
    const sgRow = allRows.find((row) => row.textContent?.includes('新加坡 01'))!;
    const delayBtn = sgRow.querySelector<HTMLButtonElement>('.node-delay-btn')!;
    const bwBtn = sgRow.querySelector<HTMLButtonElement>('.node-bw-btn')!;
    expect(delayBtn.type).toBe('button');
    expect(bwBtn.type).toBe('button');
    expect(delayBtn.title).toBe('测试延迟');
    expect(bwBtn.title).toMatch(/^测试带宽.*10 MB/);
    expect(delayBtn.getAttribute('aria-label')).toMatch(/^测试 新加坡 01 延迟，当前 \d+ms$/);
    expect(bwBtn.getAttribute('aria-label')).toBe('测试 新加坡 01 带宽');
    expect(delayBtn.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    expect(bwBtn.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    expect(bwBtn.textContent).toBe('带宽');

    // Clicking the delay reading inside the delay button triggers single-node latency test without selecting node
    const delayValue = delayBtn.querySelector<HTMLElement>('.node-metric-value')!;
    expect(delayValue.textContent).toMatch(/^\d+ms$/);
    await act(async () => delayValue.click());
    expect(onTestNode).toHaveBeenCalledExactlyOnceWith('新加坡 01');
    expect(onSelect).not.toHaveBeenCalled();

    // Temporary feedback renders as non-layout overlay toast inside .list-panel
    await act(async () =>
      root?.render(
        <NodeSelect
          snapshot={snapshot}
          busy={false}
          message="已更新节点"
          testingAll={false}
          onSelect={onSelect}
          onStrategyChange={onStrategyChange}
          onToggleFavorite={onToggleFavorite}
          onTestNode={onTestNode}
          onTestAll={vi.fn()}
          onCancelTestAll={vi.fn()}
          onRefresh={vi.fn()}
        />
      )
    );
    const toast = container.querySelector<HTMLElement>('.list-panel .node-inline-toast[role="status"]');
    expect(toast?.textContent).toBe('已更新节点');
    expect(container.querySelector('.inline-message')).toBeNull();

    // Clicking 已收藏 tab filters to only favorited nodes (日本 01, 香港 01)
    const favTab = [...container.querySelectorAll<HTMLButtonElement>('.node-region-tabs button')].find((b) =>
      b.textContent?.includes('已收藏')
    );
    await act(async () => favTab?.click());
    expect(container.querySelectorAll('.node')).toHaveLength(2);
    expect(container.querySelectorAll('.node-favorite.is-favorite')).toHaveLength(2);

    expect(container.querySelector('.current-bandwidth')).toBeNull();
    const regionTabs = [...container.querySelectorAll<HTMLButtonElement>('.node-region-tabs button')];
    const krTab = regionTabs.find((tab) => tab.textContent?.startsWith('韩国'));
    expect(krTab?.textContent).toBe('韩国');
    await act(async () => krTab?.click());
    expect(container.querySelectorAll('.node')).toHaveLength(0);
    expect(favTab?.getAttribute('aria-pressed')).toBe('true');
    expect(krTab?.getAttribute('aria-pressed')).toBe('true');
    await act(async () => favTab?.click());
    expect(container.querySelectorAll('.node')).toHaveLength(1);
    expect(container.querySelector('.node-list')?.textContent).toContain('韩国 首尔 01');
    expect(resolveNodeFlagCode('韩国 首尔 01')).toBe('KR');

    const other = regionTabs.find((tab) => tab.textContent?.startsWith('其他'));
    expect(other).toBeTruthy();
    await act(async () => other?.click());
    expect(container.querySelectorAll('.node')).toHaveLength(1);
    expect(container.querySelector('.node-list')?.textContent).toContain('澳大利亚 01');
    expect(resolveNodeFlagCode('澳大利亚 01')).toBe('AU');
  });

  it('recognizes active manual node profiles in NodeSelect instead of showing 先保存订阅', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const manualStopped = {
      ...base,
      status: 'stopped' as const,
      nodes: [],
      subscriptionUrl: '',
      activeSubscriptionId: 'demo-manual'
    };
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <NodeSelect
          snapshot={manualStopped}
          busy={false}
          message=""
          testingAll={false}
          onSelect={vi.fn()}
          onTestNode={vi.fn()}
          onTestAll={vi.fn()}
          onCancelTestAll={vi.fn()}
          onRefresh={vi.fn()}
        />
      )
    );
    expect(container.textContent).toContain('启动后显示节点');
    expect(container.textContent).not.toContain('先保存订阅');
  });
});

describe('unified keyboard and native shortcuts', () => {
  it('handles Cmd/Ctrl+, Cmd/Ctrl+R, Cmd/Ctrl+1..6, input guards, and native youyu:shortcut events', async () => {
    document.documentElement.dataset.platform = 'darwin';
    const devApi = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await devApi.getSnapshot();
    const updateSubscription = vi.fn(async () => snapshot);
    const getConnections = vi.fn(async () => ({ uploadTotal: 0, downloadTotal: 0, connections: [] }));
    const api = {
      ...devApi,
      getSnapshot: vi.fn(async () => snapshot),
      onSnapshotUpdated: vi.fn(() => () => undefined),
      updateSubscription,
      getConnections
    };
    window.history.replaceState({}, '', '/?mode=easy');
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    // Cmd+3 enters advanced mode directly on Connections page
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: '3', metaKey: true, cancelable: true }));
    });
    expect(container.querySelector('.connections-workspace')).toBeTruthy();

    // Cmd+R refreshes subscription
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'r', metaKey: true, cancelable: true }));
    });
    expect(updateSubscription).toHaveBeenCalledTimes(1);

    // Editable input blocks Cmd+R and Cmd+1 but allows Cmd+,
    const searchInput = container.querySelector<HTMLInputElement>('.connections-search')!;
    await act(async () => {
      searchInput.focus();
      window.dispatchEvent(new CustomEvent('youyu:shortcut', { detail: 'refresh' }));
      window.dispatchEvent(new CustomEvent('youyu:shortcut', { detail: 'page:1' }));
      searchInput.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'r', metaKey: true, bubbles: true, cancelable: true })
      );
      searchInput.dispatchEvent(
        new KeyboardEvent('keydown', { key: '1', metaKey: true, bubbles: true, cancelable: true })
      );
    });
    expect(updateSubscription).toHaveBeenCalledTimes(1);
    expect(container.querySelector('.connections-workspace')).toBeTruthy();

    await act(async () => {
      searchInput.dispatchEvent(
        new KeyboardEvent('keydown', { key: ',', metaKey: true, bubbles: true, cancelable: true })
      );
    });
    expect(container.querySelector('.settings-workspace')).toBeTruthy();

    // Windows Ctrl+2 switches to Nodes page
    document.documentElement.dataset.platform = 'windows';
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: '2', ctrlKey: true, cancelable: true }));
    });
    expect(container.querySelector('.node-list')).toBeTruthy();

    // Native youyu:shortcut event navigates pages and triggers refresh
    await act(async () => {
      window.dispatchEvent(new CustomEvent('youyu:shortcut', { detail: 'page:4' }));
    });
    expect(container.querySelector('.test-workspace')).toBeTruthy();

    await act(async () => {
      window.dispatchEvent(new CustomEvent('youyu:shortcut', { detail: 'refresh' }));
    });
    expect(updateSubscription).toHaveBeenCalledTimes(2);
  });

  it('refreshes without connecting unless the user clicks start and update', async () => {
    const api = createDevYouYuApi();
    await api.saveSettings({ subscriptionUrl: 'https://example.com/sub' }, 'advanced-save');
    window.history.replaceState({}, '', '/?mode=advanced&page=nodes');
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    const dialog = document.createElement('dialog');
    document.body.append(dialog);
    dialog.open = true;
    await act(async () => {
      window.dispatchEvent(new Event('youyu:settings'));
      window.dispatchEvent(new CustomEvent('youyu:shortcut', { detail: 'refresh' }));
    });
    expect((await api.getSnapshot()).subscriptionRevision).toBe(0);
    dialog.remove();

    document.documentElement.dataset.platform = 'windows';
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'r', ctrlKey: true }));
    });
    expect(await api.getSnapshot()).toMatchObject({ status: 'stopped', subscriptionRevision: 1 });
    document.documentElement.dataset.platform = 'darwin';
    await act(async () => {
      window.dispatchEvent(new CustomEvent('youyu:shortcut', { detail: 'refresh' }));
    });
    expect(await api.getSnapshot()).toMatchObject({ status: 'stopped', subscriptionRevision: 2 });
    const start = [...container.querySelectorAll('button')].find((button) => button.textContent === '启动并更新');
    await act(async () => start!.click());
    expect(await api.getSnapshot()).toMatchObject({ status: 'running', subscriptionRevision: 3 });
  });

  it('triggers hideMain on Cmd/Ctrl+W even when focused inside an input', async () => {
    document.documentElement.dataset.platform = 'windows';
    const onHideMain = vi.fn();
    function ShortcutProbe() {
      useAppShortcuts({
        usageMode: 'advanced',
        busy: false,
        canRefreshSubscription: false,
        onPageChange: vi.fn(),
        onUsageModeChange: vi.fn(),
        onRefreshSubscription: vi.fn(),
        onHideMain
      });
      return <input aria-label="probe-input" />;
    }
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<ShortcutProbe />));

    const input = container.querySelector('input')!;
    await act(async () => {
      input.dispatchEvent(new KeyboardEvent('keydown', { key: 'w', ctrlKey: true, bubbles: true, cancelable: true }));
    });
    expect(onHideMain).toHaveBeenCalledOnce();
  });

  it('pauses all keyboard and native shortcuts when disabled is true', async () => {
    document.documentElement.dataset.platform = 'darwin';
    const onPageChange = vi.fn();
    const onUsageModeChange = vi.fn();
    const onRefreshSubscription = vi.fn();
    const onHideMain = vi.fn();
    function DisabledShortcutProbe() {
      useAppShortcuts({
        usageMode: 'advanced',
        busy: true,
        disabled: true,
        canRefreshSubscription: true,
        onPageChange,
        onUsageModeChange,
        onRefreshSubscription,
        onHideMain
      });
      return <div />;
    }
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<DisabledShortcutProbe />));

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: ',', metaKey: true, cancelable: true }));
      window.dispatchEvent(new KeyboardEvent('keydown', { key: '2', metaKey: true, cancelable: true }));
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'r', metaKey: true, cancelable: true }));
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'w', metaKey: true, cancelable: true }));
      window.dispatchEvent(new Event('youyu:settings'));
      window.dispatchEvent(new CustomEvent('youyu:shortcut', { detail: 'page:4' }));
    });

    expect(onPageChange).not.toHaveBeenCalled();
    expect(onUsageModeChange).not.toHaveBeenCalled();
    expect(onRefreshSubscription).not.toHaveBeenCalled();
    expect(onHideMain).not.toHaveBeenCalled();
  });
});

describe('NodeList virtualization and EasyHome zero-subscription onboarding', () => {
  it('virtualizes both grid and list node views, preserves active node, and sets single-line title tooltips', async () => {
    expect(resolveGridColumns(0)).toBe(2);
    expect(resolveGridColumns(560)).toBe(2);
    expect(resolveGridColumns(840)).toBe(3);

    const nodes: ProxyNode[] = Array.from({ length: 180 }, (_, index) => ({
      name: `超长节点名称演示线路-${String(index).padStart(3, '0')}-IPLC-Premium`,
      delay: 40 + (index % 200),
      active: index === 150
    }));

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    // Grid layout virtualization
    await act(async () =>
      root?.render(
        <NodeList
          nodes={nodes}
          layout="grid"
          selectionBusy={false}
          testingBusy={false}
          onSelect={vi.fn()}
          onTestNode={vi.fn()}
        />
      )
    );

    const gridList = container.querySelector<HTMLDivElement>('.node-list')!;
    expect(gridList.classList.contains('is-grid')).toBe(true);
    expect(gridList.classList.contains('windowed')).toBe(true);
    const mountedGridNodes = container.querySelectorAll('.node');
    expect(mountedGridNodes.length).toBeGreaterThan(0);
    expect(mountedGridNodes.length).toBeLessThan(nodes.length);
    expect(container.querySelectorAll('.node-window-spacer').length).toBeGreaterThan(0);
    expect(gridList.scrollTop).toBeGreaterThan(0);
    expect(container.textContent).toContain(nodes[149].name);
    // Active node (#150) stays mounted and every node name exposes full text via title
    expect(container.querySelector('.node.active .node-name-text')?.getAttribute('title')).toBe(nodes[150].name);
    expect(mountedGridNodes[0].querySelector('.node-name-text')?.getAttribute('title')).toBe(nodes[0].name);

    // Scroll grid down -> mounts middle rows cleanly
    Object.defineProperty(gridList, 'clientWidth', { configurable: true, value: 840 });
    Object.defineProperty(gridList, 'clientHeight', { configurable: true, value: 450 });
    Object.defineProperty(gridList, 'scrollTop', { configurable: true, writable: true, value: 90 * 30 });
    await act(async () => {
      gridList.dispatchEvent(new Event('scroll'));
    });
    const scrolledNames = [...container.querySelectorAll('.node-name-text')].map((el) => el.textContent);
    expect(scrolledNames).toContain(nodes[90].name);
    expect(scrolledNames).not.toContain(nodes[10].name);

    // List layout virtualization also caps mounted DOM
    await act(async () =>
      root?.render(
        <NodeList
          nodes={nodes}
          layout="list"
          selectionBusy={false}
          testingBusy={false}
          onSelect={vi.fn()}
          onTestNode={vi.fn()}
        />
      )
    );
    const listEl = container.querySelector<HTMLDivElement>('.node-list')!;
    expect(listEl.classList.contains('is-grid')).toBe(false);
    expect([...listEl.querySelectorAll('.node-name-text')].map((el) => el.textContent)).toContain(nodes[90].name);
    expect(listEl.classList.contains('windowed')).toBe(true);
    expect(container.querySelectorAll('.node').length).toBeLessThan(nodes.length);
  });

  it('renders lightweight zero-subscription onboarding in EasyHome with validation and direct save-and-connect', async () => {
    const emptySnapshot = await createDevYouYuApi().getSnapshot();
    const onQuickStart = vi.fn();
    const onOpenSubscription = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <EasyHome
          usageMode="easy"
          snapshot={emptySnapshot}
          busy={false}
          message={emptyActionMessage}
          onQuickStart={onQuickStart}
          onStart={vi.fn()}
          onStop={vi.fn()}
          onRepair={vi.fn()}
          onModeChange={vi.fn()}
          onOpenNodes={vi.fn()}
          onOpenSubscription={onOpenSubscription}
          onUsageModeChange={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    expect(container.querySelector('.easy-board')?.classList.contains('is-onboarding')).toBe(true);
    expect(container.textContent).toContain('添加订阅后即可连接');
    const submitBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '保存并连接'
    )!;
    expect(submitBtn).toBeTruthy();

    // Empty submit shows inline validation error without calling onQuickStart
    await act(async () => submitBtn.click());
    expect(onQuickStart).not.toHaveBeenCalled();
    expect(container.querySelector('.easy-onboarding-error')?.textContent).toContain('请粘贴订阅地址');

    // Invalid URL rejected inline
    const urlInput = container.querySelector<HTMLInputElement>('input[name="easy-subscription-url"]')!;
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
    await act(async () => {
      setter?.call(urlInput, 'not-a-valid-url');
      urlInput.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => submitBtn.click());
    expect(onQuickStart).not.toHaveBeenCalled();
    expect(container.querySelector('.easy-onboarding-error')?.textContent).toContain('请填写有效的 HTTPS 订阅地址');

    // Valid URL triggers direct save-and-connect via onQuickStart
    await act(async () => {
      setter?.call(urlInput, '  https://example.com/my-sub  ');
      urlInput.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => submitBtn.click());
    expect(onQuickStart).toHaveBeenCalledExactlyOnceWith('https://example.com/my-sub');

    // Secondary action opens manual node paste editor
    const pasteBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '粘贴节点'
    )!;
    await act(async () => pasteBtn.click());
    expect(onOpenSubscription).toHaveBeenCalledExactlyOnceWith('manual');

    // Once subscription is present, onboarding card hides cleanly
    await act(async () =>
      root?.render(
        <EasyHome
          usageMode="easy"
          snapshot={{ ...emptySnapshot, subscriptionUrl: 'https://example.com/my-sub' }}
          busy={false}
          message={emptyActionMessage}
          onQuickStart={onQuickStart}
          onStart={vi.fn()}
          onStop={vi.fn()}
          onRepair={vi.fn()}
          onModeChange={vi.fn()}
          onOpenNodes={vi.fn()}
          onOpenSubscription={onOpenSubscription}
          onUsageModeChange={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );
    expect(container.querySelector('.easy-onboarding-card')).toBeNull();
    expect(container.querySelector('.easy-connection-feedback')).toBeTruthy();
  });
});
