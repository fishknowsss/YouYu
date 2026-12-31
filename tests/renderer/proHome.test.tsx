// @vitest-environment jsdom

import { act, useState } from 'react';
import { TrafficPage } from '../../src/renderer/pages/TrafficPage';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import { emptyActionMessage } from '../../src/renderer/actionMessages';
import { computeChartCeiling, HomeNetworkOverview } from '../../src/renderer/components/HomeNetworkOverview';
import {
  computeAdaptiveViewBox,
  GLOBAL_VIEW_BOX,
  projectGeo,
  WorldRouteMap
} from '../../src/renderer/components/WorldRouteMap';
import { formatBytes, formatTransferRate } from '../../src/renderer/desktop/updatePresentation';
import { CONNECTIONS_POLL_TIMEOUT_MS } from '../../src/renderer/hooks/useConnections';
import { EasyHome } from '../../src/renderer/pages/EasyHome';
import { validSubscriptionURL } from '../../src/shared/subscription';
import { PowerButton } from '../../src/renderer/desktop/PowerButton';
import { ProHome, type ProHomeProps } from '../../src/renderer/pages/ProHome';
import { evaluateSubscriptionBudget, formatSubscriptionInfo } from '../../src/renderer/utils/subscriptionInfo';
import type { ActiveConnection, AppSnapshot, ConnectionsSnapshot, RateSample } from '../../src/shared/ipc';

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

    const modeStrip = container.querySelector('.mode-strip');
    expect(modeStrip?.getAttribute('role')).toBe('group');
    expect(modeStrip?.getAttribute('aria-label')).toBe('代理模式');

    const modeButtons = [...container.querySelectorAll<HTMLButtonElement>('.mode-strip button')];
    expect(modeButtons.map((b) => b.textContent)).toEqual(['规则', '全局', '直连']);
    expect(modeButtons[0].getAttribute('aria-pressed')).toBe('true');
    expect(modeButtons[1].getAttribute('aria-pressed')).toBe('false');
    await act(async () => modeButtons[1].click());
    expect(onModeChange).toHaveBeenCalledWith('global');
  });

  it('ignores mode clicks while busy or when clicking the already active mode', async () => {
    const snapshot = await createBaseSnapshot({ mode: 'rule' });
    const onModeChange = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<ProHome {...createProHomeProps(snapshot, { busy: true, onModeChange })} />));
    const modeButtons = [...container.querySelectorAll<HTMLButtonElement>('.mode-strip button')];
    expect(modeButtons.every((b) => b.getAttribute('aria-disabled') === 'true')).toBe(true);
    await act(async () => modeButtons[2].click());
    expect(onModeChange).not.toHaveBeenCalled();

    await act(async () => root?.render(<ProHome {...createProHomeProps(snapshot, { busy: false, onModeChange })} />));
    await act(async () => modeButtons[0].click());
    expect(onModeChange).not.toHaveBeenCalled();
    await act(async () => modeButtons[2].click());
    expect(onModeChange).toHaveBeenCalledWith('direct');
  });

  it('retries a failed restore in either view even after removing the last source', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const snapshot = await createBaseSnapshot({
      status: 'failed',
      subscriptions: [],
      subscriptionUrl: ''
    });
    const props = createProHomeProps(snapshot);
    const onStop = vi.fn();
    const onStart = vi.fn();
    for (const View of [EasyHome, ProHome]) {
      await act(async () => root?.render(<View {...props} onStart={onStart} onStop={onStop} />));
      expect(container.querySelector('form')).toBeNull();
      await act(async () => container.querySelector<HTMLButtonElement>('.power-button, .easy-power-button')!.click());
    }
    expect(onStop).toHaveBeenCalledTimes(2);
    expect(onStart).not.toHaveBeenCalled();
  });

  it('accepts only a complete HTTPS subscription address without credentials or fragments', () => {
    expect(validSubscriptionURL('https://example.org/sub?key=123')).toBe(true);
    for (const value of ['http://example.org/sub', 'https://', 'https://user@example.org', 'https://example.org/#a']) {
      expect(validSubscriptionURL(value)).toBe(false);
    }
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
  it('ignores pointer fly-bys and keeps the route legend open across brief slips and pinning', async () => {
    vi.useFakeTimers();
    const snapshot = await createBaseSnapshot({
      status: 'running',
      mode: 'rule',
      strategy: 'manual',
      currentNode: '日本 01'
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<WorldRouteMap snapshot={snapshot} phase="running" />));
    const button = container.querySelector<HTMLButtonElement>('.route-legend button')!;
    const move = async (type: string, ms: number) =>
      act(async () => {
        button.dispatchEvent(new MouseEvent(type, { bubbles: true }));
        await vi.advanceTimersByTimeAsync(ms);
      });
    await move('pointerover', 40);
    await move('pointerout', 400);
    expect(button.getAttribute('aria-expanded')).toBe('false');
    await move('pointerover', 250);
    expect(button.getAttribute('aria-expanded')).toBe('true');
    await move('pointerout', 150);
    await move('pointerover', 400);
    expect(button.getAttribute('aria-expanded')).toBe('true');
    await act(async () => button.click());
    await move('pointerout', 500);
    expect(button.getAttribute('aria-expanded')).toBe('true');
    await act(async () => {
      document.body.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true }));
    });
    expect(button.getAttribute('aria-expanded')).toBe('false');
  });

  it('keeps long exits compact, copies the full address and separates DNS from the exit', async () => {
    const publicIP = '2001:db8:1234:5678:9abc:def0:1234:abcd';
    const base = await createBaseSnapshot({
      status: 'running',
      mode: 'rule',
      strategy: 'manual',
      network: { publicIP, dnsMode: '增强 DNS', dnsEndpoint: '127.0.0.1:11053' }
    });
    const writeText = vi.fn(async (_value: string) => {});
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const render = async (snapshot: AppSnapshot) =>
      act(async () => root?.render(<WorldRouteMap snapshot={snapshot} phase="running" />));
    await render(base);
    const button = container.querySelector<HTMLButtonElement>('.world-map-ip')!;
    expect(button.textContent).toContain('IPv6');
    expect(button.textContent).not.toContain(publicIP);
    await act(async () => button.click());
    const dialog = container.querySelector('dialog[open]')!;
    expect(dialog.textContent).toContain(base.network!.dnsEndpoint);
    expect(dialog.textContent).toContain(publicIP);
    await act(async () => dialog.querySelector<HTMLButtonElement>('button')!.click());
    expect(writeText).toHaveBeenCalledWith(publicIP);
    await render({ ...base, network: { publicIP: '203.0.113.14' } });
    expect(button.textContent).toBe('IPv4 203.0.113.14');
    await render({ ...base, mode: 'direct' });
    expect(container.textContent).not.toContain(publicIP);
    expect(button.textContent).toBe('直连');
  });

  it('computes global panorama when idle, regional zoom for nearby Asia hops, and corridor zoom for trans-continental hops', () => {
    const origin = projectGeo({ lon: 115.6, lat: 32.2 });
    const hk = projectGeo({ lon: 114.17, lat: 22.32 });
    const us = projectGeo({ lon: -121.89, lat: 37.34 });
    const de = projectGeo({ lon: 8.68, lat: 50.11 });

    const idleBox = computeAdaptiveViewBox(origin, hk, hk, false);
    expect(idleBox).toEqual(GLOBAL_VIEW_BOX);

    const hkBox = computeAdaptiveViewBox(origin, hk, { x: 256, y: 112 }, true, 2.0);
    const pixelsPerUnit = 182 / hkBox.h;
    expect((hk.y - origin.y) * pixelsPerUnit).toBeGreaterThan(74);
    expect((origin.y - hkBox.y) * pixelsPerUnit).toBeGreaterThan(34);
    expect((hkBox.y + hkBox.h - hk.y) * pixelsPerUnit).toBeGreaterThan(54);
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

  it('keeps codes visible and the badge independent of region, with no invented route for unknown exits', async () => {
    vi.stubGlobal('matchMedia', () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    const base = await createBaseSnapshot({
      status: 'running',
      currentNode: '日本 01',
      mode: 'rule',
      strategy: 'manual',
      nodeHealth: {
        nodeName: '日本 01',
        delayStatus: 'measured',
        delay: 62,
        availability: { status: 'measured', tone: 'success', totalCount: 15 }
      }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const render = async (region: string, colo?: string, mode: AppSnapshot['mode'] = 'rule') => {
      await act(async () =>
        root?.render(<WorldRouteMap phase="running" snapshot={{ ...base, network: { region, colo }, mode }} />)
      );
    };
    for (const [region, code] of [
      ['中国香港', 'HKG'],
      ['日本', 'JPN'],
      ['中国', 'CHN'],
      ['美国', 'USA'],
      ['阿根廷', 'ARG'],
      ['芬兰', 'FIN'],
      ['新西兰', 'NZL'],
      ['中国台湾', 'TWN']
    ]) {
      await render(region, 'NRT');
      expect(container.querySelector('.route-pin-origin text')?.textContent).toBe('CHN');
      expect(container.querySelector('.route-pin-dest text')?.textContent, region).toBe(code);
      expect(container.querySelector('.world-map-svg')?.getAttribute('aria-label')).toContain('固定参考起点');
      const badge = container.querySelector('.world-map-badge')!;
      expect(badge.textContent).toBe('62 ms优秀');
      expect(badge.querySelector('[aria-label="可用度 优秀"]')).toBeTruthy();
      expect(badge.querySelector('svg')).toBeNull();
      expect(container.querySelector('.world-map-plane')).toBeNull();
    }
    await render('未知地区', 'NRT');
    expect(container.querySelector('.route-map-flow')).toBeNull();
    expect(container.querySelector('.route-pin-dest')).toBeNull();
    await render('', undefined, 'direct');
    expect(container.querySelector('.route-pin-dest')).toBeNull();

    await act(async () =>
      root?.render(
        <WorldRouteMap
          phase="running"
          snapshot={{
            ...base,
            nodeHealth: {
              ...base.nodeHealth,
              delay: 72,
              delayUnstable: true,
              routeWarning: '当前线路抖动/超时偏高'
            }
          }}
        />
      )
    );
    const warningBadge = container.querySelector('.world-map-badge')!;
    expect(warningBadge.textContent).toContain('72 ms 抖动');
    expect(warningBadge.textContent).toContain('线路抖动');
    expect(warningBadge.querySelectorAll('.is-warning').length).toBeGreaterThanOrEqual(2);
  });

  it('interrupts an in-flight zoom and stops the plane on backgrounding', async () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    const frames = new Map<number, FrameRequestCallback>();
    let id = 0;
    vi.stubGlobal('requestAnimationFrame', (f: FrameRequestCallback) => {
      frames.set(++id, f);
      return id;
    });
    vi.stubGlobal('cancelAnimationFrame', (n: number) => frames.delete(n));
    const tick = async (t: number) =>
      act(async () => {
        const pending = Array.from(frames.values());
        frames.clear();
        pending.forEach((f) => f(t));
      });
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
    const base = await createBaseSnapshot({ status: 'running', mode: 'rule', strategy: 'manual' });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const render = async (region: string) =>
      act(async () => root?.render(<WorldRouteMap phase="running" snapshot={{ ...base, network: { region } }} />));
    try {
      await render('美国');
      await render('日本');
      await tick(0);
      await tick(110);
      const svg = container.querySelector('.world-map-svg') as SVGSVGElement;
      const intermediate = parseViewBox(svg);
      await render('德国');
      await tick(120);
      expect(parseViewBox(svg)).toEqual(intermediate);
      await tick(620);
      expect(container.querySelector('.route-pin-dest text')?.textContent).toBe('DEU');
      expect(container.querySelector('.world-map-plane')).toBeTruthy();
      const split = () =>
        act(async () =>
          root?.render(
            <WorldRouteMap
              phase="running"
              snapshot={{
                ...base,
                ruleProfile: 'ruleset',
                currentNode: '日本 01',
                network: {
                  region: '日本',
                  exits: [
                    { service: 'GitHub 下载', node: '新加坡 01' },
                    { service: 'AI 服务', node: '美国 01' },
                    { service: '其他', node: '美国 01' }
                  ]
                }
              }}
            />
          )
        );
      await split();
      await tick(640);
      await tick(1080);
      const flights = container.querySelectorAll('.world-map-plane');
      expect(flights).toHaveLength(6);
      for (const pair of container.querySelectorAll('.route-flights')) {
        const [outbound, inbound] = Array.from(pair.querySelectorAll('animateMotion'), (el) =>
          el
            .getAttribute('path')!
            .match(/-?[\d.]+/g)!
            .map(Number)
        );
        expect(inbound.slice(-2)).toEqual(outbound.slice(0, 2));
        expect(inbound.slice(0, 2)).toEqual(outbound.slice(-2));
      }
      await split();
      expect(container.querySelector('.world-map-plane')).toBe(flights[0]);
      hidden.mockReturnValue(true);
      await act(async () => {
        document.dispatchEvent(new Event('visibilitychange'));
      });
      expect(frames.size).toBe(0);
      expect(container.querySelector('.world-map-plane')).toBeNull();
      expect(container.querySelector('.route-pin-dest text')?.textContent).toBe('JPN');
    } finally {
      hidden.mockRestore();
    }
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

describe('HomeNetworkOverview live throughput', () => {
  const runtime = { activeConnections: 1, uploadTotal: 0, downloadTotal: 0, downloadPerSecond: 789 };
  const reading = (down: number, secondsAgo = 0): RateSample => ({ at: Date.now() - secondsAgo * 1000, down, up: 0 });

  async function mount(getThroughput: () => Promise<RateSample[]>) {
    vi.useFakeTimers();
    const snapshot = await createBaseSnapshot({ status: 'running', runtime });
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getThroughput } });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const home = <ProHome {...createProHomeProps(snapshot)} />;
    await act(async () => root?.render(home));
    return {
      home,
      down: () => container.querySelector('.is-down .telemetry-rate-value')?.textContent,
      peak: () => container.querySelector('.telemetry-scale')?.textContent,
      line: () => container.querySelector('.sparkline-down')?.getAttribute('d')
    };
  }

  async function advance(ms: number) {
    await act(async () => {
      await vi.advanceTimersByTimeAsync(ms);
    });
  }

  it('rounds byte rates, shares a compact axis unit and places samples by elapsed time', async () => {
    expect(formatBytes(339.32135728)).toBe('339B');
    expect(formatTransferRate(1023.8)).toBe('1.0KB/s');
    expect(formatTransferRate(6.2 * 1024 ** 2)).toBe('6.2MB/s');
    expect(formatTransferRate(999.99 * 1024 ** 2)).toBe('1000MB/s');
    expect(formatTransferRate(1023.8 * 1024 ** 2)).toBe('1.0GB/s');
    expect(formatBytes(3 * 1024 ** 4)).toBe('3.0TB');
    expect(computeChartCeiling(6.2 * 1024 ** 2)).toBe(8 * 1024 ** 2);
    expect(computeChartCeiling(11.4 * 1024 ** 2)).toBe(12 * 1024 ** 2);
    expect(computeChartCeiling(420 * 1024)).toBe(500 * 1024);
    const snapshot = await createBaseSnapshot({ status: 'running', runtime });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () =>
      root?.render(
        <HomeNetworkOverview
          snapshot={snapshot}
          phase="running"
          rateHistory={[
            { at: 1000, down: 180, up: 24 },
            { at: 31000, down: 339.32135728, up: 1.57 }
          ]}
        />
      )
    );
    const text = (selector: string) => [...container.querySelectorAll(selector)].map((el) => el.textContent);
    expect(text('.telemetry-rate-value')).toEqual(['339B/s', '2B/s']);
    expect(text('.telemetry-scale')).toEqual(['峰值 339B/s']);
    expect(text('.telemetry-y-tick')).toEqual(['400', '200', '0']);
    expect(text('.telemetry-unit')).toEqual(['B/s']);
    expect(text('.telemetry-rate-label')).toEqual(['下行', '上行']);
    const width = parseViewBox(container.querySelector('.telemetry-chart')).w;
    const path = container.querySelector('.sparkline-down')!.getAttribute('d')!;
    const starts = [...path.matchAll(/M([\d.]+)/g)].map((match) => Number(match[1]));
    expect(starts).toEqual([width / 2, width]);
  });

  it('expires failed reads after 60 seconds without resurrecting the snapshot speed', async () => {
    const read = vi.fn(async () => [reading(500)]);
    const { down, peak, line } = await mount(read);
    expect(down()).toBe('500B/s');
    read.mockRejectedValue(new Error('offline'));
    await advance(4000);
    expect(down()).toBe('0B/s');
    expect(peak()).toBe('峰值 500B/s');
    await advance(56000);
    expect([down(), peak(), line()]).toEqual(['0B/s', '峰值 0B/s', undefined]);
    read.mockImplementation(async () => [reading(32)]);
    await advance(1000);
    expect(down()).toBe('32B/s');
  });

  it('restores measured history on remount, including zeroes, without filling an actual sleep gap', async () => {
    const read = vi.fn(async () => [reading(42)]);
    const { home, down, peak, line } = await mount(read);
    await act(async () => root?.render(null));
    await advance(9000);
    expect(read).toHaveBeenCalledTimes(1);
    read.mockResolvedValueOnce([reading(42, 9), reading(56, 8), reading(93, 2), reading(40, 1), reading(0)]);
    await act(async () => root?.render(home));
    expect(down()).toBe('0B/s');
    expect(peak()).toBe('峰值 93B/s');
    expect(line()?.match(/M/g)).toHaveLength(2);
    expect(line()?.match(/C/g)).toHaveLength(3);
    read.mockResolvedValueOnce([]);
    await advance(1000);
    expect(line()).toBeUndefined();
    expect(peak()).toBe('峰值 0B/s');
  });

  it('repairs a transient controller failure from the core’s continuous samples', async () => {
    const read = vi.fn(async () => [reading(42)]);
    const { down, line } = await mount(read);
    read.mockRejectedValueOnce(new Error('offline'));
    await advance(1000);
    read.mockResolvedValueOnce([reading(42, 2), reading(120, 1), reading(65)]);
    await advance(1000);
    expect(down()).toBe('65B/s');
    expect(line()?.match(/M/g)).toHaveLength(1);
    expect(line()?.match(/C/g)).toHaveLength(2);
  });

  it('ages stalled reads without overlap and ignores a response from before suspension', async () => {
    let finish!: (stats: RateSample[]) => void;
    const read = vi.fn(async () => [reading(600)]);
    const { down, peak, line } = await mount(read);
    expect(down()).toBe('600B/s');
    read.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    await advance(5000);
    expect(down()).toBe('0B/s');
    expect(read).toHaveBeenCalledTimes(2);
    const hidden = vi.spyOn(document, 'hidden', 'get');
    try {
      hidden.mockReturnValue(true);
      await act(async () => {
        document.dispatchEvent(new Event('visibilitychange'));
      });
      await advance(60000);
      expect(read).toHaveBeenCalledTimes(2);
      hidden.mockReturnValue(false);
      read.mockImplementationOnce(async () => Array.from({ length: 60 }, (_, i) => reading(10 + i, 59 - i)));
      await act(async () => {
        document.dispatchEvent(new Event('visibilitychange'));
      });
      await act(async () => finish([reading(500000)]));
      expect(line()?.match(/C/g)).toHaveLength(59);
      expect(peak()).toBe('峰值 69B/s');
      expect(down()).toBe('69B/s');
    } finally {
      hidden.mockRestore();
    }
  });
});

describe('ProHome 2D traffic visualization, reversed subscription budget bar, and fixed-height summary', () => {
  const gib = 1024 ** 3;
  const now = Date.parse('2026-08-01T00:00:00.000Z');

  const pace = (dailyBytes: number) => ({ dailyBytes, elapsedSeconds: 86400, observedAt: now / 1000 });
  it('colors quota by unrounded remaining fraction alone and waits for provider readings', () => {
    for (const [remainingBytes, quotaTone] of [
      [100, 'success'],
      [50, 'success'],
      [49.99, 'warning'],
      [15.01, 'warning'],
      [15, 'danger'],
      [0.01, 'danger']
    ] as const) {
      for (const remainingDays of [undefined, 1, 29, 360]) {
        expect(evaluateSubscriptionBudget({ totalBytes: 100, remainingBytes, remainingDays })).toMatchObject({
          quotaTone,
          tone: 'neutral',
          statusLabel: '待估算'
        });
      }
    }
    expect(evaluateSubscriptionBudget({ totalBytes: 100, remainingBytes: 49.99 }).percentText).toBe('<50%');
    expect(evaluateSubscriptionBudget({ totalBytes: 100, remainingBytes: 15.01 }).percentText).toBe('>15%');
    expect(evaluateSubscriptionBudget({ totalBytes: 100, remainingBytes: 0, remainingDays: 12 })).toMatchObject({
      quotaTone: 'danger',
      tone: 'danger',
      statusLabel: '流量耗尽',
      remainingPercent: 0
    });
    expect(evaluateSubscriptionBudget({ totalBytes: 100, remainingBytes: 80, expired: true })).toMatchObject({
      quotaTone: 'success',
      tone: 'danger',
      statusLabel: '已过期',
      remainingPercent: 80
    });
    expect(evaluateSubscriptionBudget({ totalBytes: 100, remainingBytes: 60, pace: pace(3) }).tone).toBe('neutral');
  });

  it('compares provider deductions to the daily allowance independently of expiry and quota thresholds', () => {
    const assess = (dailyBytes: number, remainingBytes = 60, remainingDays = 30) =>
      evaluateSubscriptionBudget({
        totalBytes: 100,
        remainingBytes,
        remainingDays,
        pace: pace(dailyBytes)
      });
    expect(assess(0, 10, 1)).toMatchObject({ quotaTone: 'danger', tone: 'success', statusLabel: '余量充裕' });
    expect(assess(2.4)).toMatchObject({ tone: 'success', dailyAllowanceBytes: 2 });
    expect(assess(2.41)).toMatchObject({ tone: 'warning', statusLabel: '节奏偏快' });
    expect(assess(4)).toMatchObject({ quotaTone: 'success', tone: 'danger', statusLabel: '预计不足' });
    expect(assess(2, 80, 29)).toMatchObject({ quotaTone: 'success', tone: 'success' });
    expect(assess(4, 80, 29)).toMatchObject({ quotaTone: 'success', tone: 'warning' });
    expect(assess(8, 80, 29)).toMatchObject({ quotaTone: 'success', tone: 'danger' });
    expect(
      evaluateSubscriptionBudget({
        totalBytes: 100,
        remainingBytes: 60,
        remainingDays: 30,
        pace: { ...pace(6), elapsedSeconds: 86399 }
      })
    ).toMatchObject({ tone: 'neutral', statusLabel: '待估算' });
  });

  it('enriches subscription summary with remaining quota, remaining percent, and budget assessment', () => {
    const summary = formatSubscriptionInfo(
      { upload: 12.5 * gib, download: 30 * gib, total: 100 * gib, expire: Math.floor(now / 1000) + 18 * 86400 },
      now
    );
    expect(summary).toMatchObject({
      percent: 43,
      remainingPercent: 57,
      remainingBytes: 57.5 * gib,
      remainingText: '57.5GB',
      remainingQuotaText: '57.5GB / 100GB',
      remainingDays: 18,
      exhausted: false,
      budget: {
        quotaTone: 'success',
        tone: 'neutral',
        statusLabel: '待估算'
      }
    });

    const over = formatSubscriptionInfo({ upload: 60 * gib, download: 50 * gib, total: 100 * gib }, now);
    expect(over).toMatchObject({
      percent: 100,
      remainingPercent: 0,
      remainingBytes: 0,
      remainingText: '0B',
      remainingQuotaText: '0B / 100GB',
      exhausted: true,
      nearLimit: true,
      budget: {
        tone: 'danger',
        statusLabel: '流量耗尽'
      }
    });
  });

  it('recomputes the allowance and expiry at the next deadline without recoloring the remaining bar', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(now);
    const snapshot = await createBaseSnapshot({
      subscriptionUserinfo: { total: 100 * gib, download: 20 * gib, expire: now / 1000 + 86401 },
      subscriptionPace: pace(60 * gib)
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<ProHome {...createProHomeProps(snapshot)} />));
    const status = () => container.querySelector('.runtime-subscription-status')?.textContent;
    expect(status()).toBe('节奏偏快');
    await act(async () => {
      vi.advanceTimersByTime(1000);
    });
    expect(status()).toBe('余量充裕');
    vi.setSystemTime(now + 86401000);
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
    });
    expect(status()).toBe('已过期');
    expect(container.querySelector<HTMLElement>('.runtime-subscription')?.dataset.budgetTone).toBe('success');
  });

  it('loads daily records on demand, filters by calendar date, and respects the selected subscription', async () => {
    const snapshot = await createBaseSnapshot();
    const getTrafficHistory = vi.fn(async (scope: string) => ({
      today: '2026-12-31',
      subscriptionId: scope === 'current' ? snapshot.activeSubscriptionId : undefined,
      days: ['2026-12-31', '2026-12-25', '2026-12-24', '2026-11-30'].map((date) => ({
        date,
        upload: 1024,
        download: 3072
      }))
    }));
    const api = createDevYouYuApi({ preset: 'readme' });
    const getProxyUsage = vi.fn(api.getProxyUsage);
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getTrafficHistory, getProxyUsage } });
    const container = document.createElement('div');
    document.body.append(container);
    function UsageHarness() {
      const [all, onAll] = useState(false),
        [detail, setDetail] = useState(false);
      return detail ? (
        <TrafficPage snapshot={snapshot} all={all} onAll={onAll} />
      ) : (
        <ProHome
          {...createProHomeProps(snapshot, { allUsage: all, onAllUsage: onAll, onOpenUsage: () => setDetail(true) })}
        />
      );
    }
    root = createRoot(container);
    await act(async () => root?.render(<UsageHarness />));
    const tap = (selector: string) => act(async () => container.querySelector<HTMLButtonElement>(selector)!.click());
    const dates = () => [...container.querySelectorAll<HTMLTimeElement>('time')].map((item) => item.dateTime);
    const openHistory = () =>
      act(async () => {
        const view = container.querySelector<HTMLSelectElement>('.usage-view select')!;
        view.value = 'history';
        view.dispatchEvent(new Event('change', { bubbles: true }));
      });
    expect(getProxyUsage).not.toHaveBeenCalled();
    await tap('[aria-label="查看流量明细"]');
    expect(container.querySelector('dialog')).toBeNull();
    expect(getProxyUsage).toHaveBeenLastCalledWith(expect.objectContaining({ scope: 'current', period: 'week' }));
    expect(getTrafficHistory).not.toHaveBeenCalled();
    await tap('.usage-columns button:nth-last-child(2)');
    expect(container.querySelectorAll('.usage-columns button')).toHaveLength(24);
    expect(container.querySelector('.usage-period [aria-checked="true"]')?.textContent).toBe('按日');
    await tap('.usage-columns button:nth-child(15)');
    expect(getProxyUsage).toHaveBeenLastCalledWith(expect.objectContaining({ hour: 14 }));
    expect(container.querySelector('.usage-targets')?.textContent).toContain('api.openai.com');
    await tap('.usage-app:nth-child(2)');
    expect(container.querySelector('.usage-targets')?.textContent).toContain('storage.googleapis.com');
    await openHistory();
    expect(getTrafficHistory).toHaveBeenCalledExactlyOnceWith('current');
    expect(dates()).toEqual(['2026-12-31', '2026-12-25']);
    await tap('.history-range button:nth-of-type(2)');
    expect(dates()).toHaveLength(3);
    await tap('.history-range button:last-child');
    expect(dates()).toHaveLength(4);
    expect(getTrafficHistory).toHaveBeenCalledTimes(1);
    await tap('.history-dialog .settings-confirm-actions button');
    await tap('.usage-scope button:last-child');
    expect(getProxyUsage).toHaveBeenLastCalledWith(expect.objectContaining({ scope: 'all' }));
    await openHistory();
    expect(getTrafficHistory).toHaveBeenLastCalledWith('all');
  });

  it('draws proportional rings with independently rounded totals, directional shares and tiny nonzero values', async () => {
    const withTraffic = await createBaseSnapshot({ subscriptionTraffic: undefined });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<ProHome {...createProHomeProps(withTraffic)} />));

    const rows = [...container.querySelectorAll<HTMLElement>('.traffic-viz-row')];
    expect(rows.map((el) => el.dataset.trafficScope)).toEqual(['今日', '累计']);

    const todayRow = rows[0];
    expect(todayRow.textContent).toContain('9.8GB');
    expect(todayRow.textContent).toContain('↓ 8.6GB');
    expect(todayRow.textContent).toContain('↑ 1.2GB');
    function shares(row: HTMLElement) {
      return [...row.querySelectorAll('.traffic-viz-ratio')].map((item) => item.textContent);
    }
    expect(shares(todayRow)).toEqual(['88%', '12%']);
    for (const [i, expected] of [8.6 / 9.8, 86.7 / 99.1].entries()) {
      const arcs = [...rows[i].querySelectorAll('svg circle[stroke-dasharray]')].map((el) =>
        Number.parseFloat(el.getAttribute('stroke-dasharray')!)
      );
      expect(arcs).toHaveLength(2);
      expect(arcs[0] / (arcs[0] + arcs[1])).toBeCloseTo(expected, 6);
    }

    const totalRow = rows[1];
    expect(totalRow.textContent).toContain('99.1GB');
    expect(totalRow.textContent).toContain('↓ 86.7GB');
    expect(totalRow.textContent).toContain('↑ 12.4GB');
    expect(shares(totalRow)).toEqual(['87%', '13%']);
    const tiny = {
      ...withTraffic,
      traffic: { ...withTraffic.traffic, todayDownload: 1, todayUpload: 50000, totalDownload: 100, totalUpload: 0 }
    };
    await act(async () => root?.render(<ProHome {...createProHomeProps(tiny)} />));
    expect(shares(todayRow)).toEqual(['<1%', '>99%']);
    expect(shares(totalRow)).toEqual(['100%', '0%']);
    expect(totalRow.querySelectorAll('svg circle[stroke-dasharray]')).toHaveLength(1);

    const emptyTraffic = await createBaseSnapshot({
      subscriptionTraffic: undefined,
      traffic: {
        ...withTraffic.traffic,
        todayDownload: 0,
        todayUpload: 0,
        totalDownload: 0,
        totalUpload: 0
      }
    });
    await act(async () => root?.render(<ProHome {...createProHomeProps(emptyTraffic)} />));
    expect(container.querySelectorAll('.traffic-viz-down')).toHaveLength(0);
    expect(container.querySelectorAll('.traffic-viz-up')).toHaveLength(0);
    expect(container.querySelector('.traffic-viz-ratio')?.textContent).toBe('—');
  });

  it('renders reversed remaining-filled progress bar, three-tier budget tones, concise 最常/最长 labels, and fixed-height fallback summary when userinfo is absent', async () => {
    const withSub = await createBaseSnapshot({
      subscriptionPace: pace(3.5 * gib),
      subscriptionUserinfo: {
        upload: Math.round(6.4 * gib),
        download: Math.round(36.1 * gib),
        total: 100 * gib,
        expire: Math.floor(Date.now() / 1000) + 24 * 86400
      }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<ProHome {...createProHomeProps(withSub)} />));

    const nodeLabels = [...container.querySelectorAll('.node-usage-label')].map((el) => el.textContent);
    expect(nodeLabels).toEqual(['最常', '最长']);

    const subSection = container.querySelector<HTMLElement>('.runtime-subscription')!;
    expect(subSection).toBeTruthy();
    expect(subSection.dataset.subscriptionState).toBe('quota');
    expect(subSection.dataset.budgetTone).toBe('success');
    expect(subSection.querySelector<HTMLElement>('.runtime-subscription-status')?.dataset.budgetTone).toBe('warning');
    expect(subSection.querySelector('.runtime-subscription-status')?.textContent).toBe('节奏偏快');
    expect(subSection.querySelector('.subscription-quota-inline')?.textContent).toBe('剩余 57.5GB / 100GB');
    expect(subSection.textContent).toContain('剩余 57%');
    expect(subSection.textContent).toContain('剩余日均可用 2.4 GB');

    const progress = subSection.querySelector<HTMLProgressElement>('progress.runtime-subscription-progress')!;
    expect(progress).toBeTruthy();
    expect(progress.max).toBe(100);
    expect(progress.value).toBe(57);
    expect(progress.getAttribute('aria-label')).toBe('订阅剩余流量比例');

    const healthySnap = await createBaseSnapshot();
    await act(async () => root?.render(<ProHome {...createProHomeProps(healthySnap)} />));
    expect(subSection.dataset.budgetTone).toBe('success');
    expect(container.querySelector('.runtime-subscription-status')?.textContent).toBe('余量充裕');
    expect(container.querySelector<HTMLProgressElement>('progress.runtime-subscription-progress')?.value).toBe(72);
    expect(subSection.textContent).toContain('剩余日均可用 4 GB');

    // Severe pace alert while the quota bar still shows the middle tier.
    const dangerSnap = await createBaseSnapshot({
      subscriptionPace: pace(4 * gib),
      subscriptionUserinfo: {
        upload: 20 * gib,
        download: 50 * gib,
        total: 100 * gib,
        expire: Math.floor(Date.now() / 1000) + 20 * 86400
      }
    });
    await act(async () => root?.render(<ProHome {...createProHomeProps(dangerSnap)} />));
    expect(subSection.dataset.budgetTone).toBe('warning');
    expect(subSection.querySelector<HTMLElement>('.runtime-subscription-status')?.dataset.budgetTone).toBe('danger');
    expect(container.querySelector('.runtime-subscription-status')?.textContent).toBe('预计不足');
    expect(container.querySelector<HTMLProgressElement>('progress.runtime-subscription-progress')?.value).toBe(30);

    // No subscription userinfo -> keeps fixed-height .runtime-subscription container in summary mode
    const noSub = await createBaseSnapshot({ subscriptionUserinfo: undefined });
    await act(async () => root?.render(<ProHome {...createProHomeProps(noSub)} />));
    const summaryBand = container.querySelector<HTMLElement>('.runtime-subscription')!;
    expect(summaryBand).toBeTruthy();
    expect(summaryBand.dataset.subscriptionState).toBe('summary');
    expect(summaryBand.classList.contains('is-summary')).toBe(true);
    expect(summaryBand.querySelector('progress')).toBeNull();
    expect(summaryBand.textContent).toContain('主线路订阅');
    expect(summaryBand.textContent).toContain('无流量配额');
    expect(summaryBand.textContent).toContain('共 8 个节点');
    expect(container.querySelector('.runtime-panel')?.classList.contains('is-subscription-summary')).toBe(true);

    // Manual profile without quota -> shows 手动节点 summary cleanly in same fixed slot
    const manualSnap = await createBaseSnapshot({
      subscriptionUserinfo: undefined,
      activeSubscriptionId: 'demo-manual',
      nodes: []
    });
    await act(async () => root?.render(<ProHome {...createProHomeProps(manualSnap)} />));
    expect(container.querySelector('.runtime-subscription-status')?.textContent).toBe('手动节点');
    expect(container.querySelector('.runtime-subscription')?.textContent).toContain('自建备用节点');
    expect(container.querySelector('.runtime-subscription')?.textContent).toContain('共 2 个节点');

    // No subscription configured at all -> calm 未配置 summary in same fixed slot
    const unconfiguredSnap = await createBaseSnapshot({
      subscriptionUserinfo: undefined,
      subscriptionUrl: '',
      subscriptions: [],
      activeSubscriptionId: undefined,
      nodes: [],
      favoriteNodes: []
    });
    await act(async () => root?.render(<ProHome {...createProHomeProps(unconfiguredSnap)} />));
    expect(container.querySelector('.runtime-subscription-status')?.textContent).toBe('未配置');
    expect(container.querySelector('.runtime-subscription')?.textContent).toContain('尚未添加订阅');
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
      chains: ['Telegram', '日本线路'],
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
    },
    {
      id: 'c-3',
      host: 'openai.com',
      destinationPort: '443',
      network: 'tcp',
      rule: 'RULE-SET',
      rulePayload: 'proxy',
      chains: ['新加坡 01', '自动选择'],
      upload: 8 * 1024,
      download: 96 * 1024,
      start: new Date().toISOString()
    }
  ];

  it('recovers a stalled preview without applying a late result or fetching the full list', async () => {
    vi.useFakeTimers();
    const sample = { uploadTotal: 0, downloadTotal: 0, connections: sampleConnections, totalCount: 42 };
    let finish!: (snapshot: ConnectionsSnapshot) => void;
    const stalled = new Promise<ConnectionsSnapshot>((resolve) => {
      finish = resolve;
    });
    const getConnections = vi
      .fn<(view?: 'preview') => Promise<ConnectionsSnapshot>>()
      .mockReturnValueOnce(stalled)
      .mockResolvedValue(sample);
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections } });
    const snapshot = await createBaseSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<ProHome {...createProHomeProps(snapshot)} />));
    await act(async () => container.querySelector<HTMLButtonElement>('.pro-utility-trigger.is-connections')!.click());
    const panel = container.querySelector('.pro-connections-popover')!;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(CONNECTIONS_POLL_TIMEOUT_MS);
    });
    expect(panel.textContent).toContain('超时');
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });
    expect(getConnections.mock.calls).toEqual([['preview'], ['preview']]);
    expect(panel.textContent).toContain('42 条');
    await act(async () => finish({ ...sample, connections: [], totalCount: 0 }));
    expect(panel.textContent).toContain('api.github.com:443');
  });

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
    expect(getConnections).toHaveBeenCalledWith('preview');
    expect(connPopover.textContent).toContain('api.github.com:443');
    const exit = connPopover.querySelector('.pro-connection-exit');
    expect(exit?.textContent).toBe('Telegram');
    expect(exit?.getAttribute('title')).toBe('日本线路 → Telegram');
    expect(connPopover.textContent).toContain('bilibili.com:443');
    expect(connPopover.textContent).toContain('新加坡 01');

    const list = connPopover.querySelector('.pro-connections-list');
    getConnections.mockRejectedValueOnce(new Error('连接刷新超时'));
    const refreshed = { ...snapshot, subscriptionRevision: 2 };
    await act(async () =>
      root?.render(<ProHome {...createProHomeProps(refreshed, { onOpenConnections, onRepair })} />)
    );
    expect(connPopover.textContent).toContain('api.github.com:443');
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1550);
    });
    expect(getConnections).toHaveBeenCalledTimes(2);
    expect(connPopover.querySelector('.pro-connections-list')).toBe(list);
    expect(connPopover.textContent).toContain('api.github.com:443');
    expect(connPopover.textContent).toContain('刷新失败');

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

  it('retains slightly future-skewed throughput samples within +500ms without overflowing chart bounds and drops far-future outliers', async () => {
    vi.useFakeTimers();
    const baseNow = Date.parse('2026-12-26T00:00:00.000Z');
    vi.setSystemTime(baseNow);
    const snapshot = await createBaseSnapshot({ status: 'running' });
    const getThroughput = vi.fn(async (): Promise<RateSample[]> => [
      { at: baseNow - 1000, down: 400, up: 100 },
      { at: baseNow + 350, down: 920, up: 150 },
      { at: baseNow + 1500, down: 999999, up: 0 }
    ]);
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getThroughput } });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<ProHome {...createProHomeProps(snapshot)} />));

    // +350ms sample is retained (not silently dropped), while +1500ms outlier is discarded
    expect(container.querySelector('.is-down .telemetry-rate-value')?.textContent).toBe('920B/s');
    expect(container.querySelector('.telemetry-scale')?.textContent).toBe('峰值 920B/s');

    // Effective chart x coordinate stays clamped within viewBox width (<= 240)
    const width = parseViewBox(container.querySelector('.telemetry-chart')).w;
    const tipX = Number(container.querySelector('.is-down .sparkline-tip')?.getAttribute('cx'));
    expect(tipX).toBeLessThanOrEqual(width);
    expect(tipX).toBeGreaterThan(width - 2);
  });
});
