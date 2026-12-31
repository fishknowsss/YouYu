// @vitest-environment jsdom

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import { testPetApi } from './helpers/petApi';
import { PetApp } from '../../site/PetApp';
import { HomeNetworkOverview } from '../../src/renderer/components/HomeNetworkOverview';
import { BandwidthResults, CurrentBandwidth, NodeBandwidth } from '../../src/renderer/desktop/NodeBandwidth';
import { NodeSelect } from '../../src/renderer/pages/NodeSelect';
import { PetPreviewPage } from '../../src/renderer/pages/PetPreviewPage';
import {
  resetConnectivityCacheForTests,
  TestPage,
  useConnectivityCacheLifecycle
} from '../../src/renderer/pages/TestPage';
import type { AppSnapshot, ConnectivityResult, ConnectivityServiceKey, OperationRequest } from '../../src/shared/ipc';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  root = undefined;
  document.body.replaceChildren();
  localStorage.clear();
  Object.defineProperty(window, 'youyu', { configurable: true, value: undefined });
  resetConnectivityCacheForTests();
});

describe('testing interactions', () => {
  it('restores an active site batch and named bandwidth from the desktop after the window is replaced', async () => {
    const snapshot = await createRunningSnapshot();
    const cancelOperation = vi.fn(async (_id: string) => true);
    const testAllConnectivity = vi.fn(() => new Promise<ConnectivityResult[]>(() => {}));
    let active = false;
    const getTestSession = vi.fn(async (kind: string) =>
      kind === 'bandwidth'
        ? { bandwidth: { '日本 01': { nodeName: '日本 01', mbps: 23 } } }
        : active
          ? {
              running: [{ requestId: 'recovered', target: '', startedAt: Date.now() }],
              sites: [createConnectivityResult('steam', 'Steam', 83)]
            }
          : {}
    );
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { getTestSession, testAllConnectivity, cancelOperation, testNodeBandwidth: vi.fn() }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const show = () =>
      act(async () =>
        root?.render(
          <BandwidthResults snapshot={snapshot}>
            <TestPage snapshot={snapshot} />
            <NodeBandwidth nodeName="日本 01" disabled={false} />
          </BandwidthResults>
        )
      );
    await show();
    await act(async () => container.querySelector<HTMLButtonElement>('.test-workspace .wide-button')!.click());
    active = true;
    await act(async () => {
      window.dispatchEvent(new Event('pagehide'));
      root?.render(null);
    });
    expect(cancelOperation).not.toHaveBeenCalled();
    await show();
    expect(container.querySelector('.node-bw-btn')?.textContent).toContain('23.0 Mbps');
    expect(findServiceRow(container, 'Steam')?.querySelector('.test-number')?.textContent).toBe('83 ms');
    const stop = container.querySelector<HTMLButtonElement>('.test-workspace .wide-button')!;
    expect(stop.textContent).toBe('停止');
    await act(async () => stop.click());
    expect(cancelOperation).toHaveBeenCalledWith('recovered');
    expect(testAllConnectivity).toHaveBeenCalledOnce();
  });

  it('keeps tests through a missing live node list and discards earlier sessions on a real route change', async () => {
    const snapshot = { ...(await createRunningSnapshot()), testEpoch: 0 };
    const state = {
      sites: [createConnectivityResult('steam', 'Steam', 82)],
      bandwidth: { '日本 01': { nodeName: '日本 01', mbps: 24 } }
    };
    let session: object = state;
    const pending = deferred<{ nodeName: string; mbps: number }>();
    const cancelOperation = vi.fn(async () => true);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { getTestSession: async () => session, testNodeBandwidth: () => pending.promise, cancelOperation }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const render = (value: AppSnapshot) =>
      act(async () =>
        root?.render(
          <BandwidthResults snapshot={value}>
            <TestPage snapshot={value} />
            <NodeBandwidth nodeName="日本 01" disabled={false} />
          </BandwidthResults>
        )
      );
    const site = () => findServiceRow(container, 'Steam')?.querySelector('.test-number')?.textContent;
    const speed = () => container.querySelector('.node-bw-btn')?.textContent;
    const current = () => container.querySelector<HTMLButtonElement>('.current-bandwidth')!;
    await render(snapshot);
    expect(site()).toBe('82 ms');
    expect(speed()).toBe('24.0 Mbps');
    await act(async () => current().click());
    session = {};
    await render({
      ...snapshot,
      subscriptionRevision: 1,
      nodes: [],
      nodeListUnavailable: true,
      currentNode: '自动节点'
    });
    await render(snapshot);
    expect(cancelOperation).not.toHaveBeenCalled();
    await act(async () => pending.resolve({ nodeName: '香港 01', mbps: 37 }));
    expect(current().textContent).toBe('37.0 Mbps');
    expect(container.querySelector('.test-header-node')?.textContent).toContain(snapshot.currentNode);
    expect(site()).toBe('82 ms');
    expect(speed()).toBe('24.0 Mbps');
    await render({ ...snapshot, routeEpoch: 1 });
    expect(current().textContent).toBe('测带宽');
    expect(site()).toBe('-');
    expect(speed()).toBe('24.0 Mbps');
    session = { routeEpoch: 1 };
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
    });
    expect(site()).toBe('-');
    expect(speed()).toBe('带宽');
    session = state;
    await render({ ...snapshot, testEpoch: 3, routeEpoch: 6 });
    expect(site()).toBe('-');
    expect(speed()).toBe('带宽');
  });

  it('freezes a combined region, favorites and search task while views and filters change', async () => {
    const snapshot: AppSnapshot = {
      ...(await createRunningSnapshot()),
      nodes: [
        { name: '日本 A', favorite: true, delay: 92 },
        { name: '日本 B', favorite: true, delay: 99 },
        { name: '日本 AC' },
        { name: '香港 A', favorite: true }
      ]
    };
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const onTestAll = vi.fn();
    const cancel = vi.fn();
    const noop = () => {};
    const render = (started = false) =>
      act(async () =>
        root?.render(
          <NodeSelect
            snapshot={
              started
                ? { ...snapshot, nodes: [{ ...snapshot.nodes[0], testState: 'testing' }, ...snapshot.nodes.slice(1)] }
                : snapshot
            }
            testingAll={started ? { baseline: snapshot.nodes, targets: new Set(['日本 A']) } : false}
            busy={false}
            message=""
            onSelect={noop}
            onToggleFavorite={noop}
            onTestNode={noop}
            onTestAll={onTestAll}
            onCancelTestAll={cancel}
            onRefresh={noop}
          />
        )
      );
    await render();
    await act(async () => findButton(container, '已收藏')?.click());
    await act(async () => findButton(container, '日本')?.click());
    await act(async () => {
      const input = container.querySelector('input')!;
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(input, 'A');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    expect(container.querySelectorAll('.node')).toHaveLength(1);
    const run = container.querySelector<HTMLButtonElement>('.wide-button')!;
    expect(run.textContent).toBe('测速 1');
    await act(async () => run.click());
    expect(onTestAll).toHaveBeenCalledExactlyOnceWith(['日本 A']);
    await render(true);
    await act(async () => findButton(container, '香港')?.click());
    expect(container.querySelector('.node-list')?.textContent).toContain('香港 A');
    expect(container.querySelector('.node-test-progress')?.textContent).toBe('已测 0/1');
    await act(async () => run.click());
    expect(cancel).toHaveBeenCalledOnce();
    await render();
    await act(async () => container.querySelector<HTMLButtonElement>('.node-batch-all')?.click());
    expect(onTestAll).toHaveBeenLastCalledWith();
  });

  it('shows dated offline readings and lets a stopped profile preselect without starting', async () => {
    const api = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await api.stop();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const next = vi.fn((name: string) => api.selectNode(name));
    const start = vi.fn();
    await act(async () =>
      root?.render(
        <NodeSelect
          snapshot={snapshot}
          testingAll={false}
          busy={false}
          message=""
          onSelect={next}
          onTestNode={vi.fn()}
          onTestAll={vi.fn()}
          onCancelTestAll={vi.fn()}
          onRefresh={start}
        />
      )
    );
    expect(container.querySelector('.node-delay-btn .node-metric-time')?.textContent).toMatch(
      /\d{2}\/\d{2} \d{2}:\d{2}/
    );
    expect(container.querySelector('.node-current-mark')?.textContent).toBe('预选');
    await act(async () => container.querySelector<HTMLButtonElement>('.node-main:not([aria-pressed="true"])')?.click());
    expect(next).toHaveBeenCalledOnce();
    expect(start).not.toHaveBeenCalled();
    expect((await api.getSnapshot()).status).toBe('stopped');
    expect(container.querySelector('.node-batch-actions .wide-button:enabled')).toBeNull();
  });

  it('preserves bandwidth while filtering, renders icon-first Mbps readings, and discards late replies', async () => {
    const snapshot = await createRunningSnapshot();
    const cancelOperation = vi.fn(async (_id: string) => true);
    const pending = deferred<{ mbps: number }>();
    const probe = vi
      .fn()
      .mockResolvedValueOnce({ mbps: 21 })
      .mockReturnValueOnce(pending.promise)
      .mockResolvedValueOnce({ mbps: 196.4 })
      .mockResolvedValueOnce({ error: '代理未启动' });
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { testNodeBandwidth: probe, cancelOperation }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const show = (revision: number, visible = true) =>
      act(async () =>
        root?.render(
          <BandwidthResults snapshot={{ ...snapshot, subscriptionRevision: revision }}>
            {visible && <NodeBandwidth nodeName="节点 A" disabled={false} />}
            <NodeBandwidth nodeName="节点 B" disabled={false} />
          </BandwidthResults>
        )
      );
    const button = () => container.querySelector<HTMLButtonElement>('button')!;
    await show(1);
    expect(button().type).toBe('button');
    expect(button().title).toMatch(/^测试带宽，最多下载 10 MB 正文/);
    expect(button().getAttribute('aria-label')).toBe('测试 节点 A 带宽');
    expect(button().querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    expect(button().textContent).toBe('带宽');

    await act(async () => button().click());
    expect(button().textContent).toBe('21.0 Mbps');
    expect(button().getAttribute('aria-label')).toBe('测试 节点 A 带宽，当前 21.0 Mbps');
    await show(1, false);
    expect(button().textContent).toBe('带宽');
    expect(button().getAttribute('aria-label')).toBe('测试 节点 B 带宽');
    await show(1);
    expect(button().textContent).toBe('21.0 Mbps');
    await act(async () => button().click());
    expect(button().disabled).toBe(false);
    expect(button().title).toContain('取消');
    expect(container.querySelectorAll('button')[1].disabled).toBe(true);
    expect(button().getAttribute('aria-busy')).toBe('true');
    expect(button().classList.contains('is-testing')).toBe(true);
    await show(2);
    expect(cancelOperation).toHaveBeenCalledExactlyOnceWith(probe.mock.calls[1][2].requestId);
    expect(button().disabled).toBe(false);
    await act(async () => pending.resolve({ mbps: 32 }));
    expect(button().textContent).toBe('带宽');

    await act(async () => button().click());
    expect(button().textContent).toBe('196 Mbps');
    expect(button().classList.contains('is-fast')).toBe(true);

    await act(async () => button().click());
    expect(button().textContent).toBe('未启动');
    expect(button().classList.contains('is-failed')).toBe(true);
    expect(button().title).toContain('代理未启动');

    expect(probe).toHaveBeenCalledTimes(4);
    expect(probe).toHaveBeenCalledWith('节点 A', 4, expect.objectContaining({ requestId: expect.any(String) }));
  });

  it('shares outbound results and one cancellable operation across pages without guessing an automatic route', async () => {
    const base = await createRunningSnapshot();
    const automatic: AppSnapshot = { ...base, strategy: 'load-balance', mode: 'rule' };
    const pending = deferred<{ nodeName: string; mbps: number; shortSample: boolean }>();
    const cancelled = deferred<{ nodeName: string; mbps: number }>();
    const probe = vi
      .fn()
      .mockReturnValueOnce(pending.promise)
      .mockReturnValueOnce(cancelled.promise)
      .mockResolvedValueOnce({ nodeName: 'DIRECT', mbps: 0.04 })
      .mockResolvedValueOnce({ nodeName: 'DIRECT', mbps: 123499 })
      .mockRejectedValueOnce(new Error('测速超时'));
    const cancelOperation = vi.fn(async (_id: string) => true);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { testNodeBandwidth: probe, cancelOperation }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const show = (snapshot: AppSnapshot, testPage = false) =>
      act(async () =>
        root?.render(
          <BandwidthResults snapshot={snapshot}>
            {testPage ? (
              <TestPage snapshot={snapshot} />
            ) : (
              <>
                <HomeNetworkOverview snapshot={snapshot} phase="running" rateHistory={[]} />
                {base.nodes.map((node) => (
                  <NodeBandwidth key={node.name} nodeName={node.name} disabled={false} />
                ))}
              </>
            )}
          </BandwidthResults>
        )
      );
    const current = () => container.querySelector<HTMLButtonElement>('.current-bandwidth')!;
    const result = () => container.querySelector('.telemetry-header [role="status"]')?.textContent;
    const row = (index: number) => container.querySelectorAll<HTMLButtonElement>('.node-bw-btn')[index];
    await show(automatic, true);
    await act(async () => {
      current().click();
      current().click();
    });
    expect(probe).toHaveBeenCalledExactlyOnceWith(null, 4, expect.objectContaining({ requestId: expect.any(String) }));
    await show(automatic);
    expect(current().getAttribute('aria-busy')).toBe('true');
    expect(current().getAttribute('aria-label')).toContain('取消');
    expect(current().textContent).toBe('');
    expect(current().querySelector('svg')).toBeTruthy();
    expect(result()).toMatch(/s$/);
    expect(row(0).getAttribute('aria-busy')).toBeNull();
    expect(row(1).disabled).toBe(true);
    await act(async () => pending.resolve({ nodeName: '香港 01', mbps: 1030, shortSample: true }));
    expect(current().textContent).toBe('');
    expect(result()).toBe('1.0 Gbps');
    expect(current().title).toContain('香港 01');
    expect(current().title).toContain('采样较短');
    expect(row(0).textContent).toBe('带宽');
    expect(row(1).textContent).toBe('1.0 Gbps');
    await show(automatic, true);
    expect(current().textContent).toBe('1.0 Gbps');
    await show({ ...automatic, strategy: 'auto' });
    expect(current().getAttribute('aria-label')).toBe('测试 当前线路 带宽');
    expect(current().textContent).toBe('');
    expect(result()).toBe('');
    expect(row(1).textContent).toBe('1.0 Gbps');
    await act(async () => row(0).click());
    await show({ ...automatic, strategy: 'auto' }, true);
    expect(current().title).toContain('日本 01');
    await act(async () => {
      current().click();
      current().click();
    });
    expect(cancelOperation).toHaveBeenCalledExactlyOnceWith(probe.mock.calls[1][2].requestId);
    await show({ ...automatic, strategy: 'auto' });
    expect(current().disabled).toBe(true);
    expect(result()).toBe('取消中');
    await act(async () => cancelled.resolve({ nodeName: '日本 01', mbps: 50 }));
    await show({ ...automatic, mode: 'direct' });
    expect(row(0).textContent).toBe('带宽');
    await act(async () => current().click());
    expect(result()).toBe('<0.1 Mbps');
    expect(current().getAttribute('aria-label')).toContain('直连');
    await act(async () => current().click());
    expect(result()).toBe('123 Gbps');
    await act(async () => current().click());
    expect(result()).toBe('失败');
    expect(current().title).toContain('测速超时');
    expect(row(1).textContent).toBe('1.0 Gbps');
    await show({ ...automatic, activeSubscriptionId: 'different' });
    expect(row(1).textContent).toBe('带宽');
    expect(current().getAttribute('aria-label')).toBe('测试 当前线路 带宽');
    expect(current().textContent).toBe('');
    expect(result()).toBe('');
  });

  it('keeps named readings when selecting another node and replaces stale manual-route results on failure', async () => {
    const base: AppSnapshot = { ...(await createRunningSnapshot()), strategy: 'manual', mode: 'rule' };
    const probe = vi
      .fn()
      .mockResolvedValueOnce({ nodeName: '日本 01', mbps: 47 })
      .mockRejectedValueOnce(new Error('连接失败'))
      .mockResolvedValueOnce({ nodeName: '日本 01', mbps: 22 });
    Object.defineProperty(window, 'youyu', { configurable: true, value: { testNodeBandwidth: probe } });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const show = (currentNode: string) =>
      act(async () => {
        const snapshot = { ...base, currentNode };
        root?.render(
          <BandwidthResults snapshot={snapshot}>
            <CurrentBandwidth snapshot={snapshot} />
            <NodeBandwidth nodeName="日本 01" disabled={false} />
          </BandwidthResults>
        );
      });
    await show('日本 01');
    const current = container.querySelector<HTMLButtonElement>('.current-bandwidth')!;
    const row = container.querySelector<HTMLButtonElement>('.node-bw-btn')!;
    await act(async () => row.click());
    expect(current.textContent).toBe('47.0 Mbps');
    await show('香港 01');
    expect(current.textContent).toBe('测带宽');
    expect(row.textContent).toBe('47.0 Mbps');
    await show('日本 01');
    expect(current.textContent).toBe('47.0 Mbps');
    await act(async () => current.click());
    expect(current.textContent).toBe('失败');
    expect(row.textContent).toBe('失败');
    await act(async () => row.click());
    expect(current.textContent).toBe('22.0 Mbps');
    await act(async () => {
      window.dispatchEvent(new Event('pagehide'));
    });
    expect(current.textContent).toBe('测带宽');
    expect(row.textContent).toBe('带宽');
  });

  it('cancels and forgets an isolated node probe on row replacement without a provider', async () => {
    const pending = deferred<{ mbps: number }>();
    const probe = vi.fn().mockReturnValueOnce(pending.promise).mockResolvedValueOnce({ mbps: 3.2 });
    const cancelOperation = vi.fn(async (_id: string) => true);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { testNodeBandwidth: probe, cancelOperation }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const show = (name: string) => act(async () => root?.render(<NodeBandwidth nodeName={name} disabled={false} />));
    await show('A');
    const button = container.querySelector<HTMLButtonElement>('button')!;
    await act(async () => button.click());
    await show('B');
    expect(cancelOperation).toHaveBeenCalledExactlyOnceWith(probe.mock.calls[0][2].requestId);
    await act(async () => button.click());
    expect(button.textContent).toBe('3.2 Mbps');
    await act(async () => pending.resolve({ mbps: 20 }));
    expect(button.textContent).toBe('3.2 Mbps');
  });

  it('exposes the connectivity grid with table semantics, dash untested cells, and borderless refresh icon buttons', async () => {
    const snapshot = await createRunningSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<TestPage snapshot={snapshot} />));

    const table = container.querySelector<HTMLElement>('[role="table"]');
    const rowGroups = [...(table?.children ?? [])].filter((element) => element.getAttribute('role') === 'rowgroup');
    const columnHeaders = table?.querySelectorAll('[role="columnheader"]');
    const dataRows = rowGroups[1]?.querySelectorAll<HTMLElement>(':scope > [role="row"]') ?? [];

    expect(rowGroups).toHaveLength(2);
    expect(columnHeaders).toHaveLength(8);
    expect(dataRows.length).toBeGreaterThan(0);
    for (const row of dataRows) {
      const cells = [...row.children].filter((element) => element.getAttribute('role') === 'cell');
      expect(cells).toHaveLength(8);
      const serviceName = cells[0]?.textContent ?? '';
      expect(cells[2]?.textContent).toBe('-');
      expect(cells[2]?.getAttribute('aria-label')).toBe('未测');
      expect(cells[3]?.textContent).toBe('-');
      expect(cells[4]?.textContent).toBe('-');
      expect(cells[5]?.textContent).toBe('-');
      expect(cells[6]?.textContent).toBe('-');
      const retryBtn = cells.at(-1)?.querySelector<HTMLButtonElement>('button.test-retry.test-retry-icon');
      expect(retryBtn).not.toBeNull();
      expect(retryBtn?.type).toBe('button');
      expect(retryBtn?.textContent).toBe('');
      expect(retryBtn?.title).toBe('重新测试');
      expect(retryBtn?.getAttribute('aria-label')).toBe(`重新测试 ${serviceName}`);
      expect(retryBtn?.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    }
    expect(container.querySelector('.route-test-body')?.textContent).not.toContain('未测');
    expect(container.querySelector('.route-test-body')?.textContent).not.toContain('重测');
  });

  it('keeps node selection clickable while the all-node speed test is running', async () => {
    const snapshot = await createRunningSnapshot();
    const onSelect = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <NodeSelect
          snapshot={snapshot}
          busy
          message="测速中"
          testingAll
          onSelect={onSelect}
          onTestNode={() => undefined}
          onTestAll={() => undefined}
          onCancelTestAll={() => undefined}
          onRefresh={() => undefined}
        />
      )
    );

    const nodeButton = container.querySelector<HTMLButtonElement>('.node-main');
    expect(nodeButton?.disabled).toBe(false);
    expect(nodeButton?.getAttribute('aria-pressed')).toBe('true');
    expect(nodeButton?.textContent).toContain('当前');
    expect(container.querySelectorAll('.node-main[aria-pressed="true"]')).toHaveLength(1);
    nodeButton?.focus();
    await act(async () => nodeButton?.click());
    expect(onSelect).toHaveBeenCalledWith('日本 01');
    expect(container.querySelector<HTMLButtonElement>('.node-test')?.disabled).toBe(true);

    await act(async () =>
      root?.render(
        <NodeSelect
          snapshot={snapshot}
          busy
          message="切换中"
          testingAll
          switchingNode="日本 01"
          onSelect={onSelect}
          onTestNode={() => undefined}
          onTestAll={() => undefined}
          onCancelTestAll={() => undefined}
          onRefresh={() => undefined}
        />
      )
    );
    expect(document.activeElement).toBe(nodeButton);
    expect(nodeButton?.getAttribute('aria-busy')).toBe('true');
    expect(nodeButton?.getAttribute('aria-disabled')).toBe('true');
    await act(async () => {
      for (const button of container.querySelectorAll<HTMLButtonElement>('.node-main')) {
        if (button !== nodeButton) expect(button.disabled).toBe(true);
        button.click();
      }
    });
    expect(onSelect).toHaveBeenCalledTimes(1);
  });

  it('exposes the selected connectivity row to assistive technology', async () => {
    const snapshot = await createRunningSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<TestPage snapshot={snapshot} />));

    const rows = [...container.querySelectorAll<HTMLElement>('.route-test-row')];
    expect(rows[0]?.getAttribute('aria-selected')).toBe('true');
    expect(rows.slice(1).every((row) => row.getAttribute('aria-selected') === 'false')).toBe(true);

    await act(async () => rows[1]?.click());
    expect(rows[0]?.getAttribute('aria-selected')).toBe('false');
    expect(rows[1]?.getAttribute('aria-selected')).toBe('true');

    const aiFilter = findButton(container, 'AI');
    await act(async () => aiFilter?.click());
    const filteredRows = [...container.querySelectorAll<HTMLElement>('.route-test-row')];
    expect(filteredRows.length).toBeGreaterThan(0);
    expect(filteredRows.length).toBeLessThan(rows.length);
  });

  it('filters nodes by region, toggles grid layout, and shows speed-test progress', async () => {
    const base = await createRunningSnapshot();
    const snapshot: AppSnapshot = {
      ...base,
      nodes: [
        { name: '自动选择', delay: 90 },
        { name: '日本 01', active: true, delay: 86, testState: 'tested' },
        { name: '香港 01', delay: 112, testState: 'testing' },
        { name: '美国 01', delay: 184, testState: 'failed' }
      ]
    };
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    const show = (profile: string) =>
      act(async () =>
        root?.render(
          <NodeSelect
            key={profile}
            snapshot={{ ...snapshot, activeSubscriptionId: profile }}
            busy
            message=""
            testingAll
            onSelect={() => undefined}
            onTestNode={() => undefined}
            onTestAll={() => undefined}
            onCancelTestAll={() => undefined}
            onRefresh={() => undefined}
          />
        )
      );

    await show('one');
    expect(container.querySelector('.node-test-progress')?.textContent).toContain('已测 2/3');
    const testingDelayBtn = [...container.querySelectorAll<HTMLElement>('.node')]
      .find((row) => row.textContent?.includes('香港 01'))
      ?.querySelector<HTMLButtonElement>('.node-delay-btn');
    expect(testingDelayBtn?.classList.contains('is-testing')).toBe(true);
    expect(testingDelayBtn?.getAttribute('aria-busy')).toBe('true');

    const failedDelayBtn = [...container.querySelectorAll<HTMLElement>('.node')]
      .find((row) => row.textContent?.includes('美国 01'))
      ?.querySelector<HTMLButtonElement>('.node-delay-btn');
    expect(failedDelayBtn?.classList.contains('is-failed')).toBe(true);
    expect(failedDelayBtn?.textContent).toBe('不可用');

    const jpTab = [...container.querySelectorAll<HTMLButtonElement>('.node-region-tabs button')].find((button) =>
      button.textContent?.includes('日本')
    );
    await act(async () => jpTab?.click());
    expect(container.querySelectorAll('.node')).toHaveLength(1);

    const gridButton = container.querySelector<HTMLButtonElement>('button[aria-label="网格视图"]');
    await act(async () => gridButton?.click());
    expect(container.querySelector('.node-list')?.classList.contains('is-grid')).toBe(true);
    await show('two');
    expect(container.querySelectorAll('.node')).toHaveLength(3);
    await show('one');
    expect(container.querySelectorAll('.node')).toHaveLength(1);
    expect(container.querySelector('.node')?.textContent).toContain('日本 01');
    await act(async () => container.querySelector<HTMLButtonElement>('button[title="定位当前节点"]')!.click());
    expect(container.querySelectorAll('.node')).toHaveLength(3);
  });

  it('marks the selected pet state without exposing a redundant header interaction', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<PetPreviewPage />));

    const cards = [...container.querySelectorAll<HTMLButtonElement>('.pet-preview-card')];
    expect(cards[0]?.getAttribute('aria-pressed')).toBe('true');
    expect(cards.slice(1).every((card) => card.getAttribute('aria-pressed') === 'false')).toBe(true);

    await act(async () => cards[1]?.click());
    expect(cards[0]?.getAttribute('aria-pressed')).toBe('false');
    expect(cards[1]?.getAttribute('aria-pressed')).toBe('true');
    expect(findButton(container, '挥手')).toBeUndefined();
    expect(container.querySelector('.header-actions')).toBeNull();
  });

  it('keeps the website pet focusable and activates its primary action from the keyboard', async () => {
    const api = testPetApi();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<PetApp api={api} />));

    const pet = container.querySelector<HTMLButtonElement>('.pet-hit-target')!;
    pet.focus();
    expect(document.activeElement).toBe(pet);
    expect(pet.getAttribute('aria-keyshortcuts')).toBe('Enter Space');
    await act(async () => pet.click());
    expect(api.wavePet).toHaveBeenCalledOnce();
  });

  it('stops an all-site test, cancels in-flight probes, and does not start more work', async () => {
    const snapshot = await createRunningSnapshot();
    const pending = new Map<string, (error: Error) => void>();
    let publish: ((result: ConnectivityResult) => void) | undefined;
    const testAllConnectivity = vi.fn(
      (request?: OperationRequest, onProgress?: (result: ConnectivityResult) => void) =>
        new Promise<never>((_resolve, reject) => {
          publish = onProgress;
          if (request) pending.set(request.requestId, reject);
        })
    );
    const cancelOperation = vi.fn(async (requestId: string) => {
      pending.get(requestId)?.(new Error('operation canceled'));
      return true;
    });
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { testAllConnectivity, cancelOperation } as unknown as NonNullable<Window['youyu']>
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<TestPage snapshot={snapshot} />));
    const startButton = findButton(container, '测全部');
    await act(async () => {
      startButton?.click();
      await Promise.resolve();
    });

    expect(testAllConnectivity).toHaveBeenCalledTimes(1);
    await act(async () => publish?.(createConnectivityResult('steam', 'Steam', 83)));
    expect(findServiceRow(container, 'Steam')?.querySelector('.test-status')?.textContent).toBe('可用');
    expect(container.querySelectorAll('.test-status.testing')).toHaveLength(14);
    const stopButton = findButton(container, '停止');
    expect(stopButton?.disabled).toBe(false);

    await act(async () => {
      stopButton?.click();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(cancelOperation).toHaveBeenCalledTimes(1);
    expect(testAllConnectivity).toHaveBeenCalledTimes(1);
    expect(cancelOperation).toHaveBeenCalledWith(testAllConnectivity.mock.calls[0][0]?.requestId);
    await act(async () => publish?.(createConnectivityResult('chatgpt', 'ChatGPT', 42)));
    expect(findServiceRow(container, 'ChatGPT')?.querySelector('.test-status')?.textContent).toBe('-');
    expect(container.querySelectorAll('.test-status.testing')).toHaveLength(0);
    expect(findButton(container, '测全部')?.disabled).toBe(false);
  });

  it('keeps different single-service retries independently owned until both complete', async () => {
    const snapshot = await createRunningSnapshot();
    const pending = new Map<ConnectivityServiceKey, ReturnType<typeof deferred<ConnectivityResult>>>();
    const testConnectivity = vi.fn((key: ConnectivityServiceKey) => {
      const operation = deferred<ConnectivityResult>();
      pending.set(key, operation);
      return operation.promise;
    });
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        testConnectivity,
        testAllConnectivity: vi.fn(async () => []),
        cancelOperation: vi.fn(async () => true)
      } as unknown as NonNullable<Window['youyu']>
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<TestPage snapshot={snapshot} />));
    const steamRetry = findServiceRetryButton(container, 'Steam');
    const chatGptRetry = findServiceRetryButton(container, 'ChatGPT');
    await act(async () => {
      steamRetry?.click();
      chatGptRetry?.click();
      await Promise.resolve();
    });

    expect(testConnectivity.mock.calls.map(([key]) => key)).toEqual(['steam', 'chatgpt']);
    expect(findServiceRow(container, 'Steam')?.querySelector('.test-status')?.textContent).toBe('测试中');
    expect(findServiceRow(container, 'ChatGPT')?.querySelector('.test-status')?.textContent).toBe('测试中');
    expect(steamRetry?.classList.contains('is-spinning')).toBe(true);
    expect(steamRetry?.getAttribute('aria-busy')).toBe('true');
    expect(steamRetry?.getAttribute('aria-label')).toBe('取消测试 Steam');
    expect(steamRetry?.disabled).toBe(false);
    expect(chatGptRetry?.classList.contains('is-spinning')).toBe(true);
    expect(findButton(container, '测全部')?.disabled).toBe(true);

    await act(async () => {
      pending.get('chatgpt')?.resolve(createConnectivityResult('chatgpt', 'ChatGPT', 73));
      await Promise.resolve();
    });
    expect(findServiceRow(container, 'ChatGPT')?.querySelector('.test-status')?.textContent).toBe('可用');
    expect(chatGptRetry?.classList.contains('is-spinning')).toBe(false);
    expect(findServiceRow(container, 'Steam')?.querySelector('.test-status')?.textContent).toBe('测试中');
    expect(steamRetry?.classList.contains('is-spinning')).toBe(true);

    await act(async () => {
      pending.get('steam')?.resolve(createConnectivityResult('steam', 'Steam', 91));
      await Promise.resolve();
    });
    expect(findServiceRow(container, 'Steam')?.querySelector('.test-status')?.textContent).toBe('可用');
    expect(steamRetry?.classList.contains('is-spinning')).toBe(false);
    expect(steamRetry?.getAttribute('aria-label')).toBe('重新测试 Steam');
    expect(container.querySelectorAll('.test-status.testing')).toHaveLength(0);
    expect(findButton(container, '测全部')?.disabled).toBe(false);
  });

  it('drops old progress and duplicate replies when a new batch starts and isolates cancelled single probes', async () => {
    const snapshot = await createRunningSnapshot();
    const lateSingle = deferred<ConnectivityResult>();
    const firstBatch = deferred<ConnectivityResult[]>();
    const secondBatch = deferred<ConnectivityResult[]>();
    const testConnectivity = vi
      .fn()
      .mockReturnValueOnce(lateSingle.promise)
      .mockResolvedValueOnce(createConnectivityResult('steam', 'Steam', 21));
    const testAllConnectivity = vi
      .fn()
      .mockReturnValueOnce(firstBatch.promise)
      .mockReturnValueOnce(secondBatch.promise);
    const cancelOperation = vi.fn(async (_id: string) => true);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { testConnectivity, testAllConnectivity, cancelOperation }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<TestPage snapshot={snapshot} />));
    const steam = findServiceRetryButton(container, 'Steam')!;
    const all = findButton(container, '测全部')!;
    const steamTiming = () => findServiceRow(container, 'Steam')?.querySelector('.test-number')?.textContent;
    const progress = () => container.querySelector('.test-progress')?.textContent;
    await act(async () => {
      steam.click();
      steam.click();
      all.click();
    });
    expect(testConnectivity).toHaveBeenCalledOnce();
    expect(testAllConnectivity).not.toHaveBeenCalled();
    await act(async () => steam.click());
    expect(cancelOperation).toHaveBeenCalledExactlyOnceWith(testConnectivity.mock.calls[0][1].requestId);
    await act(async () => steam.click());
    await act(async () => lateSingle.resolve(createConnectivityResult('steam', 'Steam', 600)));
    expect(steamTiming()).toBe('21 ms');
    await act(async () => {
      all.click();
      all.click();
      steam.click();
    });
    expect(testAllConnectivity).toHaveBeenCalledOnce();
    expect(testConnectivity).toHaveBeenCalledTimes(2);
    expect(progress()).toBe('已测 0/15');
    expect(steamTiming()).toBe('-');
    expect(findButton(container, '复制摘要')?.disabled).toBe(true);
    const publish1 = testAllConnectivity.mock.calls[0][1];
    await act(async () => publish1(createConnectivityResult('steam', 'Steam', 12)));
    expect(progress()).toBe('已测 1/15');
    await act(async () => all.click());
    expect(steamTiming()).toBe('12 ms');
    await act(async () => all.click());
    expect(progress()).toBe('已测 0/15');
    const publish2 = testAllConnectivity.mock.calls[1][1];
    await act(async () => {
      publish2(createConnectivityResult('steam', 'Steam', 55));
      publish2(createConnectivityResult('steam', 'Steam', 56));
      publish1(createConnectivityResult('chatgpt', 'ChatGPT', 66));
      firstBatch.resolve([createConnectivityResult('steam', 'Steam', 12)]);
    });
    expect(progress()).toBe('已测 1/15');
    expect(steamTiming()).toBe('55 ms');
    await act(async () =>
      secondBatch.resolve([
        createConnectivityResult('steam', 'Steam', 57),
        createConnectivityResult('chatgpt', 'ChatGPT', 99)
      ])
    );
    expect(steamTiming()).toBe('55 ms');
    expect(findServiceRow(container, 'ChatGPT')?.querySelector('.test-number')?.textContent).toBe('99 ms');
    expect(container.querySelectorAll('.test-status.testing')).toHaveLength(0);
    expect(all.disabled).toBe(false);
  });

  it('cancels in-flight sites when suspended, changing routes or leaving the page, with no late results', async () => {
    const base = await createRunningSnapshot();
    const pending = deferred<ConnectivityResult>();
    const testConnectivity = vi.fn().mockReturnValue(pending.promise);
    const cancelOperation = vi.fn(async (_id: string) => true);
    Object.defineProperty(window, 'youyu', { configurable: true, value: { testConnectivity, cancelOperation } });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const show = (snapshot: AppSnapshot) => act(async () => root?.render(<TestPage snapshot={snapshot} />));
    const start = () => act(async () => findServiceRetryButton(container, 'Steam')!.click());
    await show(base);
    await start();
    await act(async () => {
      window.dispatchEvent(new Event('pagehide'));
    });
    await start();
    await show({ ...base, currentNode: '香港 01' });
    await start();
    await act(async () => root?.render(null));
    expect(cancelOperation.mock.calls.map((args) => args[0])).toEqual(
      testConnectivity.mock.calls.map((args) => args[1].requestId)
    );
    await act(async () => pending.resolve(createConnectivityResult('steam', 'Steam', 100)));
    await show(base);
    expect(container.querySelectorAll('.test-status.untested')).toHaveLength(15);
  });

  it('preserves finished sites across pages but clears them on off-page suspension or source changes', async () => {
    const base = await createRunningSnapshot();
    const testConnectivity = vi.fn(async () => createConnectivityResult('steam', 'Steam', 91));
    Object.defineProperty(window, 'youyu', { configurable: true, value: { testConnectivity } });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    function Workspace({ snapshot, visible }: { snapshot: AppSnapshot; visible: boolean }) {
      useConnectivityCacheLifecycle(snapshot);
      return visible ? <TestPage snapshot={snapshot} /> : null;
    }
    const show = (visible: boolean, snapshot = base) =>
      act(async () => root?.render(<Workspace visible={visible} snapshot={snapshot} />));
    const measure = () => act(async () => findServiceRetryButton(container, 'Steam')!.click());
    const steam = () => findServiceRow(container, 'Steam')?.querySelector('.test-number')?.textContent;
    await show(true);
    await measure();
    await show(false);
    await show(true);
    expect(steam()).toBe('91 ms');
    await show(false);
    await act(async () => {
      window.dispatchEvent(new Event('pagehide'));
    });
    await show(true);
    expect(steam()).toBe('-');
    await measure();
    await show(false, { ...base, subscriptionUrl: 'https://example.com/new' });
    await show(true);
    expect(steam()).toBe('-');
  });

  it('can cancel a single delay probe during a switch without starting another probe', async () => {
    const snapshot = await createRunningSnapshot();
    snapshot.nodes = [{ name: 'A', testState: 'testing' }, { name: 'B' }];
    const onTestNode = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const noop = () => undefined;
    await act(async () =>
      root?.render(
        <NodeSelect
          snapshot={snapshot}
          busy
          testingAll={false}
          switchingNode="A"
          message=""
          onSelect={noop}
          onTestNode={onTestNode}
          onTestAll={noop}
          onCancelTestAll={noop}
          onRefresh={noop}
        />
      )
    );
    const cancel = container.querySelector<HTMLButtonElement>('[aria-label="取消测试 A 延迟"]');
    expect(cancel?.disabled).toBe(false);
    await act(async () =>
      container.querySelectorAll<HTMLButtonElement>('.node-test').forEach((button) => button.click())
    );
    expect(onTestNode).toHaveBeenCalledExactlyOnceWith('A');
  });

  it('exposes all 15 connectivity rows and an individual retry action for each site', async () => {
    const snapshot = await createRunningSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<TestPage snapshot={snapshot} />));

    const rows = [...container.querySelectorAll('.route-test-row')];
    expect(rows).toHaveLength(15);
    expect(rows.every((row) => row.querySelector('button.test-retry[aria-label]'))).toBe(true);
  });

  it('renders NodeSelect without policy group tabs and selects concrete nodes directly', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const onSelect = vi.fn();

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <NodeSelect
          snapshot={base}
          busy={false}
          message=""
          testingAll={false}
          onSelect={onSelect}
          onTestNode={() => undefined}
          onTestAll={() => undefined}
          onCancelTestAll={() => undefined}
          onRefresh={() => undefined}
        />
      )
    );

    expect(container.querySelector('.node-policy-bar')).toBeNull();
    expect(container.querySelector('.node-policy-tabs')).toBeNull();

    const sgBtn = [...container.querySelectorAll<HTMLButtonElement>('.node-main')].find((b) =>
      b.textContent?.includes('新加坡 01')
    );
    expect(sgBtn).toBeTruthy();
    await act(async () => sgBtn?.click());
    expect(onSelect).toHaveBeenCalledExactlyOnceWith('新加坡 01');
  });

  it('renders unstable dual-source node delay as warning state and excludes YouTube 送中 from available count', async () => {
    const base = await createRunningSnapshot();
    const snapshot: AppSnapshot = {
      ...base,
      nodes: [
        { name: '日本 01', active: true, delay: 48, unstable: true, testState: 'tested' },
        { name: '香港 01', delay: 90, testState: 'tested' }
      ]
    };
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
          onSelect={() => undefined}
          onTestNode={() => undefined}
          onTestAll={() => undefined}
          onCancelTestAll={() => undefined}
          onRefresh={() => undefined}
        />
      )
    );
    const unstableBtn = [...container.querySelectorAll<HTMLElement>('.node')]
      .find((row) => row.textContent?.includes('日本 01'))
      ?.querySelector<HTMLButtonElement>('.node-delay-btn');
    expect(unstableBtn?.textContent).toBe('~48ms');
    expect(unstableBtn?.classList.contains('is-unstable')).toBe(true);
    expect(unstableBtn?.classList.contains('is-ok')).toBe(true);
    expect(unstableBtn?.classList.contains('is-good')).toBe(false);

    const testConnectivity = vi.fn(async (): Promise<ConnectivityResult> => ({
      key: 'youtube',
      name: 'YouTube',
      url: 'https://www.youtube.com/premium',
      category: 'global',
      status: 'blocked',
      statusText: '已送中',
      reachability: 'blocked',
      region: '中国',
      httpCode: 200,
      timings: { totalMs: 145 }
    }));
    Object.defineProperty(window, 'youyu', { configurable: true, value: { testConnectivity } });
    await act(async () => root?.render(<TestPage snapshot={snapshot} />));
    await act(async () => findServiceRetryButton(container, 'YouTube')?.click());
    const ytRow = findServiceRow(container, 'YouTube');
    expect(ytRow?.querySelector('.test-status')?.textContent).toBe('已送中');
    expect(ytRow?.querySelector('.test-region')?.textContent).toBe('中国');
    expect(container.querySelector('.test-summary-item.available strong')?.textContent).toBe('0');
    expect(container.querySelector('.test-summary-item.failed strong')?.textContent).toBe('1');
  });
});

async function createRunningSnapshot(): Promise<AppSnapshot> {
  const snapshot = await createDevYouYuApi().getSnapshot();
  return {
    ...snapshot,
    status: 'running',
    currentNode: '日本 01',
    nodes: [
      { name: '日本 01', active: true, delay: 86, testState: 'testing' },
      { name: '香港 01', active: false, delay: 112, testState: 'testing' }
    ]
  };
}

function findButton(container: HTMLElement, text: string): HTMLButtonElement | undefined {
  return [...container.querySelectorAll<HTMLButtonElement>('button')].find((button) => button.textContent === text);
}

function findServiceRow(container: HTMLElement, name: string): HTMLElement | undefined {
  return [...container.querySelectorAll<HTMLElement>('.route-test-row')].find(
    (row) => row.querySelector('.test-service-name')?.textContent === name
  );
}

function findServiceRetryButton(container: HTMLElement, name: string): HTMLButtonElement | undefined {
  return findServiceRow(container, name)?.querySelector<HTMLButtonElement>('.test-retry') ?? undefined;
}

function createConnectivityResult(key: ConnectivityServiceKey, name: string, totalMs: number): ConnectivityResult {
  return {
    key,
    name,
    url: `https://${key}.example.com`,
    status: 'available',
    statusText: '可用',
    reachability: 'ok',
    checkedAt: '2026-08-01T08:00:00.000Z',
    timings: { totalMs }
  };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((promiseResolve, promiseReject) => {
    resolve = promiseResolve;
    reject = promiseReject;
  });
  return { promise, resolve, reject };
}
