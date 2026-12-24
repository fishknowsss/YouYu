// @vitest-environment jsdom

import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import { emptyActionMessage } from '../../src/renderer/actionMessages';
import {
  computeChartCeiling,
  formatAxisRate,
  HomeNetworkOverview
} from '../../src/renderer/components/HomeNetworkOverview';
import {
  computeAdaptiveViewBox,
  GLOBAL_VIEW_BOX,
  projectGeo,
  WorldRouteMap
} from '../../src/renderer/components/WorldRouteMap';
import { PowerButton } from '../../src/renderer/desktop/PowerButton';
import { ProHome, type ProHomeProps } from '../../src/renderer/pages/ProHome';
import { formatSubscriptionInfo } from '../../src/renderer/utils/subscriptionInfo';
import type { ActiveConnection, AppSnapshot } from '../../src/shared/ipc';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  root = undefined;
  document.body.replaceChildren();
  Object.defineProperty(window, 'youyu', { configurable: true, value: undefined });
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function createBaseSnapshot(overrides: Partial<AppSnapshot> = {}): Promise<AppSnapshot> {
  const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
  return { ...base, ...overrides };
}

function createProHomeProps(snapshot: AppSnapshot, overrides: Partial<ProHomeProps> = {}): ProHomeProps {
  return {
    usageMode: 'advanced',
    snapshot,
    busy: false,
    message: emptyActionMessage,
    onQuickStart: vi.fn(),
    onStart: vi.fn(),
    onStop: vi.fn(),
    onRepair: vi.fn(),
    onModeChange: vi.fn(),
    onStrategyChange: vi.fn(),
    onOpenNodes: vi.fn(),
    onOpenConnections: vi.fn(),
    onUsageModeChange: vi.fn(),
    onInstallUpdate: vi.fn(),
    ...overrides
  };
}

function parseViewBox(svg: SVGSVGElement | null) {
  const raw = svg?.getAttribute('viewBox') ?? '';
  const [x, y, w, h] = raw.split(/\s+/).map(Number);
  return { x, y, w, h };
}

describe('ProHome top control bar and PowerButton transitions', () => {
  it('renders only the 3 clean top-bar blocks without status dots, phase pills, node-mode-toggle, or power-dot', async () => {
    const snapshot = await createBaseSnapshot();
    const onOpenNodes = vi.fn();
    const onModeChange = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<ProHome {...createProHomeProps(snapshot, { onOpenNodes, onModeChange })} />));

    expect(container.querySelector('.node-mode-toggle')).toBeNull();
    expect(container.querySelector('.pro-status-dot')).toBeNull();
    expect(container.querySelector('.connection-phase')).toBeNull();
    expect(container.querySelector('.power-dot')).toBeNull();

    const nodeTrigger = container.querySelector<HTMLButtonElement>('.pro-node-trigger');
    expect(nodeTrigger?.textContent).toContain(snapshot.currentNode);
    await act(async () => nodeTrigger?.click());
    expect(onOpenNodes).toHaveBeenCalledOnce();

    const modeButtons = [...container.querySelectorAll<HTMLButtonElement>('.mode-strip button')];
    expect(modeButtons.map((b) => b.textContent)).toEqual(['规则', '全局', '直连']);
    await act(async () => modeButtons[1].click());
    expect(onModeChange).toHaveBeenCalledWith('global');
  });

  it('animates PowerButton through starting -> just-connected micro-feedback -> steady running, and handles cancel & stopping', async () => {
    vi.useFakeTimers();
    const onStart = vi.fn();
    const onStop = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(<PowerButton status="stopped" busy={false} onStart={onStart} onStop={onStop} />)
    );
    const btn = container.querySelector<HTMLButtonElement>('.power-button')!;
    expect(btn.textContent).toBe('启动代理');
    expect(btn.querySelector('.power-dot')).toBeNull();
    expect(btn.querySelector('.power-start-icon')).toBeTruthy();

    await act(async () => btn.click());
    expect(onStart).toHaveBeenCalledOnce();

    // Starting loading state with spinner and cancel affordance
    await act(async () =>
      root?.render(<PowerButton status="stopped" busy operationKind="start" onStart={onStart} onStop={onStop} />)
    );
    expect(btn.getAttribute('aria-busy')).toBe('true');
    expect(btn.getAttribute('data-connection-phase')).toBe('starting');
    expect(btn.querySelector('.power-spinner')).toBeTruthy();
    expect(btn.textContent).toBe('取消连接');

    // Transition to running triggers brief connected micro-feedback
    await act(async () =>
      root?.render(<PowerButton status="running" busy={false} onStart={onStart} onStop={onStop} />)
    );
    expect(btn.getAttribute('data-connection-phase')).toBe('running');
    expect(btn.getAttribute('data-just-connected')).toBe('true');
    expect(btn.querySelector('.power-check')).toBeTruthy();
    expect(btn.textContent).toBe('已连接');

    // Settles gracefully into steady 停止代理
    await act(async () => {
      await vi.advanceTimersByTimeAsync(950);
    });
    expect(btn.getAttribute('data-just-connected')).toBeNull();
    expect(btn.querySelector('.power-stop-icon')).toBeTruthy();
    expect(btn.textContent).toBe('停止代理');

    // Stopping state shows spinner and 停止中
    await act(async () =>
      root?.render(<PowerButton status="running" busy operationKind="stop" onStart={onStart} onStop={onStop} />)
    );
    expect(btn.getAttribute('aria-busy')).toBe('true');
    expect(btn.getAttribute('data-connection-phase')).toBe('stopping');
    expect(btn.querySelector('.power-spinner')).toBeTruthy();
    expect(btn.textContent).toBe('停止中');
  });

  it('triggers connected micro-feedback on direct auto-start transition without flashing on initial running mount', async () => {
    vi.useFakeTimers();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    // Mounting already running must NOT flash just-connected
    await act(async () =>
      root?.render(<PowerButton status="running" busy={false} onStart={vi.fn()} onStop={vi.fn()} />)
    );
    const btn = container.querySelector<HTMLButtonElement>('.power-button')!;
    expect(btn.getAttribute('data-just-connected')).toBeNull();
    expect(btn.textContent).toBe('停止代理');

    // Auto-start transition stopped -> running triggers micro-feedback
    await act(async () =>
      root?.render(<PowerButton status="stopped" busy={false} onStart={vi.fn()} onStop={vi.fn()} />)
    );
    await act(async () =>
      root?.render(<PowerButton status="running" busy={false} onStart={vi.fn()} onStop={vi.fn()} />)
    );
    expect(btn.getAttribute('data-just-connected')).toBe('true');
    expect(btn.textContent).toBe('已连接');
  });
});

describe('WorldRouteMap adaptive zoom and proportional markers', () => {
  it('computes global panorama when idle, regional zoom for nearby Asia hops, and corridor zoom for trans-continental hops', () => {
    const origin = projectGeo({ lon: 115.6, lat: 32.2 });
    const hk = projectGeo({ lon: 114.17, lat: 22.32 });
    const us = projectGeo({ lon: -121.89, lat: 37.34 });
    const de = projectGeo({ lon: 8.68, lat: 50.11 });

    const idleBox = computeAdaptiveViewBox(origin, hk, hk, false);
    expect(idleBox).toEqual(GLOBAL_VIEW_BOX);

    const hkBox = computeAdaptiveViewBox(origin, hk, { x: 256, y: 112 }, true, 2.0);
    expect(hkBox.w).toBeGreaterThanOrEqual(210);
    expect(hkBox.w).toBeLessThan(320);
    expect(origin.x).toBeGreaterThanOrEqual(hkBox.x);
    expect(origin.x).toBeLessThanOrEqual(hkBox.x + hkBox.w);
    expect(hk.y).toBeGreaterThanOrEqual(hkBox.y);
    expect(hk.y).toBeLessThanOrEqual(hkBox.y + hkBox.h);

    const usBox = computeAdaptiveViewBox(origin, us, { x: 360, y: 55 }, true, 2.0);
    expect(usBox.w).toBeGreaterThan(hkBox.w);
    expect(usBox.w).toBeLessThan(GLOBAL_VIEW_BOX.w);
    expect(us.x).toBeLessThanOrEqual(usBox.x + usBox.w);

    const deBox = computeAdaptiveViewBox(origin, de, { x: 156, y: 40 }, true, 2.0);
    expect(deBox.w).toBeGreaterThan(hkBox.w);
    expect(deBox.w).toBeLessThan(GLOBAL_VIEW_BOX.w);
    expect(de.x).toBeGreaterThanOrEqual(deBox.x);
  });

  it('switches viewBox cleanly between East Asia, US corridor, and global panorama with proportional pin radii under reduced motion', async () => {
    vi.stubGlobal('matchMedia', () => ({
      matches: true,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn()
    }));

    const base = await createBaseSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    // Stopped -> full global panorama
    await act(async () => root?.render(<WorldRouteMap snapshot={{ ...base, status: 'stopped' }} phase="stopped" />));
    const panel = container.querySelector<HTMLElement>('.world-map-panel')!;
    const svg = container.querySelector<SVGSVGElement>('.world-map-svg')!;
    expect(panel.dataset.zoomMode).toBe('global');
    expect(parseViewBox(svg)).toEqual(GLOBAL_VIEW_BOX);
    const globalPinRadius = Number(container.querySelector('.route-pin-origin .route-pin-ring')?.getAttribute('r'));

    // Running to Japan -> regional zoom with proportionally scaled pins
    await act(async () =>
      root?.render(
        <WorldRouteMap
          snapshot={{ ...base, status: 'running', currentNode: '日本 01', network: { region: '日本', colo: 'NRT' } }}
          phase="running"
        />
      )
    );
    expect(panel.dataset.zoomMode).toBe('regional');
    const jpBox = parseViewBox(svg);
    expect(jpBox.w).toBeLessThan(340);
    const zoomedPinRadius = Number(container.querySelector('.route-pin-origin .route-pin-ring')?.getAttribute('r'));
    expect(zoomedPinRadius).toBeLessThan(globalPinRadius);
    expect(container.querySelector('.route-map-flow')?.getAttribute('vector-effect')).toBe('non-scaling-stroke');

    // Running to US West -> trans-Pacific corridor zoom
    await act(async () =>
      root?.render(
        <WorldRouteMap
          snapshot={{ ...base, status: 'running', currentNode: '美国 01', network: { region: '美国', colo: 'SJC' } }}
          phase="running"
        />
      )
    );
    const usBox = parseViewBox(svg);
    expect(usBox.w).toBeGreaterThan(jpBox.w);
    expect(usBox.w).toBeLessThan(GLOBAL_VIEW_BOX.w);

    // Back to stopped -> returns to full global panorama
    await act(async () => root?.render(<WorldRouteMap snapshot={{ ...base, status: 'stopped' }} phase="stopped" />));
    expect(panel.dataset.zoomMode).toBe('global');
    expect(parseViewBox(svg)).toEqual(GLOBAL_VIEW_BOX);
  });
});

describe('HomeNetworkOverview numeric throughput axes', () => {
  it('computes clean rounded chart ceilings and axis labels', () => {
    expect(computeChartCeiling(0)).toBe(100 * 1024);
    expect(formatAxisRate(0)).toBe('0');
    expect(formatAxisRate(computeChartCeiling(6.2 * 1024 ** 2))).toBe('8 MB/s');
    expect(formatAxisRate(computeChartCeiling(6.2 * 1024 ** 2) / 2)).toBe('4 MB/s');
    expect(formatAxisRate(computeChartCeiling(11.4 * 1024 ** 2))).toBe('12 MB/s');
    expect(formatAxisRate(computeChartCeiling(420 * 1024))).toBe('500 KB/s');
  });

  it('renders Y-axis 100%/50%/0 ticks, horizontal reference lines, and X-axis time ticks without duplicate connections button', async () => {
    const snapshot = await createBaseSnapshot({
      status: 'running',
      runtime: {
        activeConnections: 9,
        downloadTotal: 1024 ** 2,
        uploadTotal: 512 * 1024,
        downloadPerSecond: 6.2 * 1024 ** 2,
        uploadPerSecond: 1.1 * 1024 ** 2
      }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <HomeNetworkOverview
          snapshot={snapshot}
          phase="running"
          rateHistory={[
            { down: 3.1 * 1024 ** 2, up: 400 * 1024 },
            { down: 6.2 * 1024 ** 2, up: 1.1 * 1024 ** 2 }
          ]}
        />
      )
    );

    const yTicks = [...container.querySelectorAll('.telemetry-y-tick')].map((el) => el.textContent);
    expect(yTicks).toEqual(['8 MB/s', '4 MB/s', '0']);

    const xTicks = [...container.querySelectorAll('.telemetry-x-axis span')].map((el) => el.textContent);
    expect(xTicks).toEqual(['-60s', '-30s', '现在']);

    expect(container.querySelectorAll('.telemetry-chart line')).toHaveLength(3);
    expect(container.querySelector('.telemetry-connections-button')).toBeNull();
  });
});

describe('ProHome traffic stats, subscription visualization, and concise node usage', () => {
  it('enriches subscription summary with remaining quota and exhausted state', () => {
    const gib = 1024 ** 3;
    const now = Date.parse('2026-08-01T00:00:00.000Z');
    const summary = formatSubscriptionInfo(
      { upload: 12.5 * gib, download: 30 * gib, total: 100 * gib, expire: Math.floor(now / 1000) + 18 * 86400 },
      now
    );
    expect(summary).toMatchObject({
      percent: 43,
      remainingBytes: 57.5 * gib,
      remainingText: '57.5GB',
      remainingDays: 18,
      exhausted: false
    });

    const over = formatSubscriptionInfo({ upload: 60 * gib, download: 50 * gib, total: 100 * gib }, now);
    expect(over).toMatchObject({
      percent: 100,
      remainingBytes: 0,
      remainingText: '0B',
      exhausted: true,
      nearLimit: true
    });
  });

  it('renders subscription plan progress bar when userinfo exists, collapses completely when absent, and uses concise 最常/最长 labels', async () => {
    const withSub = await createBaseSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<ProHome {...createProHomeProps(withSub)} />));

    const nodeLabels = [...container.querySelectorAll('.node-usage-label')].map((el) => el.textContent);
    expect(nodeLabels).toEqual(['最常', '最长']);

    const subSection = container.querySelector('.runtime-subscription');
    expect(subSection).toBeTruthy();
    expect(subSection?.querySelector('.subscription-quota-inline')?.textContent).toContain('42.5GB / 100GB');
    expect(subSection?.textContent).toContain('剩余 57.5GB');
    const progressbar = subSection?.querySelector('[role="progressbar"]');
    expect(progressbar?.getAttribute('aria-valuenow')).toBe('43');

    // Warning tone when near limit / expiring soon
    const gib = 1024 ** 3;
    const nearLimitSnap = await createBaseSnapshot({
      subscriptionUserinfo: {
        upload: 20 * gib,
        download: 70 * gib,
        total: 100 * gib,
        expire: Math.floor(Date.now() / 1000) + 4 * 86400
      }
    });
    await act(async () => root?.render(<ProHome {...createProHomeProps(nearLimitSnap)} />));
    expect(container.querySelector('.runtime-subscription')?.classList.contains('is-warning')).toBe(true);

    // No subscription userinfo -> collapses gracefully with zero blank block
    const noSub = await createBaseSnapshot({ subscriptionUserinfo: undefined });
    await act(async () => root?.render(<ProHome {...createProHomeProps(noSub)} />));
    expect(container.querySelector('.runtime-subscription')).toBeNull();
    expect(container.querySelector('.runtime-panel')?.classList.contains('has-subscription')).toBe(false);
  });
});

describe('ProHome in-place upward popovers for Active Connections and Diagnostics', () => {
  const sampleConnections: ActiveConnection[] = [
    {
      id: 'c-1',
      host: 'api.github.com',
      destinationPort: '443',
      network: 'tcp',
      process: 'git',
      rule: 'RULE-SET',
      rulePayload: 'proxy',
      chains: ['自动选择', '日本 01'],
      upload: 24 * 1024,
      download: 420 * 1024,
      start: new Date().toISOString()
    },
    {
      id: 'c-2',
      host: 'bilibili.com',
      destinationPort: '443',
      network: 'tcp',
      rule: 'RULE-SET',
      rulePayload: 'direct',
      chains: ['DIRECT'],
      upload: 12 * 1024,
      download: 180 * 1024,
      start: new Date().toISOString()
    }
  ];

  it('opens Active Connections popover in place with live polling, switches cleanly to Diagnostics, and dismisses via Escape/outside/close', async () => {
    vi.useFakeTimers();
    const getConnections = vi.fn(async () => ({
      uploadTotal: 36 * 1024,
      downloadTotal: 600 * 1024,
      connections: sampleConnections
    }));
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections } });

    const snapshot = await createBaseSnapshot({
      diagnostics: {
        logs: ['2026-08-01 10:00:00 内核启动完成'],
        logCount: 1,
        errorCount: 2,
        lastError: 'DNS 探测超时'
      }
    });
    const onOpenConnections = vi.fn();
    const onRepair = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<ProHome {...createProHomeProps(snapshot, { onOpenConnections, onRepair })} />));

    const connTrigger = container.querySelector<HTMLButtonElement>('.pro-utility-trigger.is-connections')!;
    const diagTrigger = container.querySelector<HTMLButtonElement>('.pro-utility-trigger.is-diagnostics')!;
    const connPopover = container.querySelector<HTMLElement>('.pro-connections-popover')!;
    const diagPopover = container.querySelector<HTMLElement>('.pro-diagnostics-popover')!;

    // Both start closed; diagnostics trigger highlights issue without auto-opening over layout
    expect(connPopover.hidden).toBe(true);
    expect(diagPopover.hidden).toBe(true);
    expect(connPopover.hasAttribute('data-youyu-floating')).toBe(true);
    expect(diagPopover.hasAttribute('data-youyu-floating')).toBe(true);
    expect(diagTrigger.classList.contains('has-issue')).toBe(true);
    expect(getConnections).not.toHaveBeenCalled();

    // Open Active Connections popover -> does NOT navigate away, fetches immediately & polls every 1.5s
    await act(async () => {
      connTrigger.click();
      await Promise.resolve();
    });
    expect(onOpenConnections).not.toHaveBeenCalled();
    expect(connPopover.hidden).toBe(false);
    expect(connTrigger.getAttribute('aria-expanded')).toBe('true');
    expect(getConnections).toHaveBeenCalledTimes(1);
    expect(connPopover.textContent).toContain('api.github.com:443');
    expect(connPopover.textContent).toContain('日本 01');
    expect(connPopover.textContent).toContain('bilibili.com:443');

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1550);
    });
    expect(getConnections).toHaveBeenCalledTimes(2);

    // Opening Diagnostics closes Active Connections and stops connections polling
    await act(async () => diagTrigger.click());
    expect(connPopover.hidden).toBe(true);
    expect(diagPopover.hidden).toBe(false);
    expect(diagPopover.textContent).toContain('内核启动完成');
    expect(diagPopover.textContent).toContain('DNS 探测超时');

    await act(async () => {
      await vi.advanceTimersByTimeAsync(3200);
    });
    expect(getConnections).toHaveBeenCalledTimes(2);

    // One-click repair inside Diagnostics popover
    const repairBtn = diagPopover.querySelector<HTMLButtonElement>('.diagnostics-repair')!;
    expect(repairBtn.textContent).toBe('一键修复');
    await act(async () => repairBtn.click());
    expect(onRepair).toHaveBeenCalledOnce();

    // Escape closes popover and returns focus cleanly to trigger
    await act(async () => {
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', cancelable: true }));
    });
    expect(diagPopover.hidden).toBe(true);
    expect(document.activeElement).toBe(diagTrigger);

    // Reopen Connections, click 查看全部 -> closes popover and invokes onOpenConnections
    await act(async () => {
      connTrigger.click();
      await Promise.resolve();
    });
    expect(connPopover.hidden).toBe(false);
    const openAllBtn = connPopover.querySelector<HTMLButtonElement>('.pro-popover-link')!;
    expect(openAllBtn.textContent).toBe('查看全部');
    await act(async () => openAllBtn.click());
    expect(connPopover.hidden).toBe(true);
    expect(onOpenConnections).toHaveBeenCalledOnce();

    // Outside click dismisses open popover
    await act(async () => diagTrigger.click());
    expect(diagPopover.hidden).toBe(false);
    await act(async () => {
      document.body.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
    });
    expect(diagPopover.hidden).toBe(true);
  });

  it('shows graceful disconnected state in Active Connections popover when proxy is stopped', async () => {
    const getConnections = vi.fn();
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections } });
    const stoppedSnap = await createBaseSnapshot({ status: 'stopped' });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<ProHome {...createProHomeProps(stoppedSnap)} />));

    const connTrigger = container.querySelector<HTMLButtonElement>('.pro-utility-trigger.is-connections')!;
    await act(async () => connTrigger.click());

    const connPopover = container.querySelector<HTMLElement>('.pro-connections-popover')!;
    expect(connPopover.hidden).toBe(false);
    expect(connPopover.textContent).toContain('代理未启动');
    expect(getConnections).not.toHaveBeenCalled();

    // Close button closes and restores focus
    const closeBtn = connPopover.querySelector<HTMLButtonElement>('.pro-popover-close')!;
    await act(async () => closeBtn.click());
    expect(connPopover.hidden).toBe(true);
    expect(document.activeElement).toBe(connTrigger);
  });
});
