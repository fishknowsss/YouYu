// @vitest-environment jsdom

import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import {
  Connections,
  deriveRuleInputForConnection,
  filterConnections,
  formatConnectionDuration,
  isDirectConnection,
  resolveConnectionExit
} from '../../src/renderer/pages/Connections';
import type { ActiveConnection, ConnectionsSnapshot } from '../../src/shared/ipc';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;

function setDocumentHidden(hidden: boolean) {
  Object.defineProperty(document, 'hidden', { configurable: true, value: hidden });
  document.dispatchEvent(new Event('visibilitychange'));
}

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  root = undefined;
  document.body.replaceChildren();
  Object.defineProperty(window, 'youyu', { configurable: true, value: undefined });
  Reflect.deleteProperty(document, 'hidden');
  vi.useRealTimers();
});

describe('Connections helpers', () => {
  it('classifies proxy vs direct connections and resolves exit chain cleanly', () => {
    expect(isDirectConnection({ chains: ['DIRECT'], rule: 'GEOIP' })).toBe(true);
    expect(isDirectConnection({ chains: ['日本 01', '节点选择'], rule: 'DOMAIN-SUFFIX' })).toBe(false);
    expect(resolveConnectionExit(['日本 01', '自动选择', '节点选择'])).toEqual({
      exit: '日本 01',
      fullChain: '节点选择 → 自动选择 → 日本 01'
    });
    expect(resolveConnectionExit(['节点选择', '香港 01'])).toEqual({
      exit: '香港 01',
      fullChain: '节点选择 → 香港 01'
    });
  });

  it('formats elapsed durations and filters by destination and keyword', () => {
    const now = Date.parse('2026-08-02T10:00:00.000Z');
    expect(formatConnectionDuration('2026-08-02T09:59:42.000Z', now)).toBe('18s');
    expect(formatConnectionDuration('2026-08-02T09:56:55.000Z', now)).toBe('3m 05s');
    expect(formatConnectionDuration('2026-08-02T08:50:00.000Z', now)).toBe('1h 10m');

    const rows: ActiveConnection[] = [
      {
        id: 'c1',
        host: 'api.github.com',
        destinationPort: '443',
        network: 'tcp',
        process: 'Chrome',
        rule: 'DOMAIN-SUFFIX',
        rulePayload: 'github.com',
        chains: ['日本 01', '节点选择'],
        upload: 100,
        download: 200,
        start: '2026-08-02T09:59:00.000Z'
      },
      {
        id: 'c2',
        host: 'www.baidu.com',
        destinationPort: '443',
        network: 'tcp',
        process: 'Safari',
        rule: 'GEOIP',
        rulePayload: 'CN',
        chains: ['DIRECT'],
        upload: 10,
        download: 50,
        start: '2026-08-02T09:59:30.000Z'
      }
    ];
    expect(filterConnections(rows, 'proxy', '')).toHaveLength(1);
    expect(filterConnections(rows, 'direct', '')).toHaveLength(1);
    expect(filterConnections(rows, 'all', 'safari')).toHaveLength(1);
    expect(filterConnections(rows, 'all', '日本')).toHaveLength(1);
  });

  it('derives domain-suffix rules before process-name rules and skips raw IP hosts', () => {
    expect(deriveRuleInputForConnection({ host: 'www.baidu.com', process: 'Safari' }, 'DIRECT')).toEqual({
      type: 'DOMAIN-SUFFIX',
      value: 'baidu.com',
      action: 'DIRECT'
    });
    expect(deriveRuleInputForConnection({ host: 'api.github.com', process: 'Chrome' }, 'PROXY')).toEqual({
      type: 'DOMAIN-SUFFIX',
      value: 'api.github.com',
      action: 'PROXY'
    });
    expect(deriveRuleInputForConnection({ host: '8.8.8.8', process: 'Steam.exe' }, 'REJECT')).toEqual({
      type: 'PROCESS-NAME',
      value: 'Steam.exe',
      action: 'REJECT'
    });
    expect(deriveRuleInputForConnection({ host: '8.8.8.8', process: 'mihomo.exe' }, 'REJECT')).toBeNull();
    expect(deriveRuleInputForConnection({ host: '8.8.8.8', process: 'mihomo' }, 'DIRECT')).toBeNull();
    expect(deriveRuleInputForConnection({ host: '1.1.1.1' }, 'DIRECT')).toBeNull();
  });
});

describe('Connections page polling and actions', () => {
  it('polls strictly on demand while visible and running, stopping when hidden, stopped, or unmounted', async () => {
    vi.useFakeTimers();
    setDocumentHidden(false);
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    let tick = 0;
    const getConnections = vi.fn(async (): Promise<ConnectionsSnapshot> => {
      tick += 1;
      return {
        uploadTotal: tick * 1000,
        downloadTotal: tick * 5000,
        connections: [
          {
            id: 'conn-1',
            host: 'api.github.com',
            destinationPort: '443',
            network: 'tcp',
            process: 'Chrome',
            rule: 'DOMAIN-SUFFIX',
            rulePayload: 'github.com',
            chains: ['日本 01', '节点选择'],
            upload: tick * 1000,
            download: tick * 5000,
            start: new Date(Date.now() - 10_000).toISOString()
          }
        ]
      };
    });
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections } });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    // Stopped -> zero polling and empty state prompt
    await act(async () => root?.render(<Connections snapshot={{ ...snapshot, status: 'stopped' }} />));
    await act(async () => vi.advanceTimersByTimeAsync(5000));
    expect(getConnections).not.toHaveBeenCalled();
    expect(container.textContent).toContain('代理未启动');

    // Running -> immediate fetch + 1200ms interval
    await act(async () => root?.render(<Connections snapshot={snapshot} />));
    expect(getConnections).toHaveBeenCalledTimes(1);
    await act(async () => vi.advanceTimersByTimeAsync(1200));
    expect(getConnections).toHaveBeenCalledTimes(2);
    expect(container.textContent).toContain('api.github.com:443');
    expect(container.textContent).toContain('Chrome');

    // Hidden -> immediately stops polling
    await act(async () => setDocumentHidden(true));
    await act(async () => vi.advanceTimersByTimeAsync(10_000));
    expect(getConnections).toHaveBeenCalledTimes(2);

    // Visible again -> resumes immediately
    await act(async () => setDocumentHidden(false));
    expect(getConnections).toHaveBeenCalledTimes(3);

    // Unmount -> stops all timers
    await act(async () => root?.unmount());
    root = undefined;
    await act(async () => vi.advanceTimersByTimeAsync(10_000));
    expect(getConnections).toHaveBeenCalledTimes(3);
  });

  it('filters connections and supports single close and close-all', async () => {
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const closeConnection = vi.fn(async () => true);
    const closeConnections = vi.fn(async () => snapshot);
    const getConnections = vi.fn(async (): Promise<ConnectionsSnapshot> => ({
      uploadTotal: 2048,
      downloadTotal: 8192,
      connections: [
        {
          id: 'p1',
          host: 'chatgpt.com',
          destinationPort: '443',
          network: 'tcp',
          process: 'Chrome',
          rule: 'DOMAIN-SUFFIX',
          rulePayload: 'chatgpt.com',
          chains: ['日本 01', '节点选择'],
          upload: 1024,
          download: 4096,
          start: new Date(Date.now() - 30_000).toISOString()
        },
        {
          id: 'd1',
          host: 'www.baidu.com',
          destinationPort: '443',
          network: 'tcp',
          process: 'Safari',
          rule: 'GEOIP',
          rulePayload: 'CN',
          chains: ['DIRECT'],
          upload: 1024,
          download: 4096,
          start: new Date(Date.now() - 20_000).toISOString()
        }
      ]
    }));
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { getConnections, closeConnection, closeConnections }
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Connections snapshot={snapshot} />));
    expect(container.querySelectorAll('tbody tr')).toHaveLength(2);

    // Filter to direct
    const directBtn = [...container.querySelectorAll<HTMLButtonElement>('.connections-filter-tabs button')].find(
      (b) => b.textContent === '直连'
    );
    await act(async () => directBtn?.click());
    expect(container.querySelectorAll('tbody tr')).toHaveLength(1);
    expect(container.textContent).toContain('www.baidu.com:443');

    // Search miss shows empty state with clear button
    const search = container.querySelector<HTMLInputElement>('.connections-search')!;
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
    await act(async () => {
      setter?.call(search, 'nonexistent-host');
      search.dispatchEvent(new Event('input', { bubbles: true }));
    });
    expect(container.textContent).toContain('没有匹配的连接');
    const clearBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent === '清除筛选'
    );
    await act(async () => clearBtn?.click());
    expect(container.querySelectorAll('tbody tr')).toHaveLength(2);

    // Close single connection removes row immediately
    const closeOne = container.querySelector<HTMLButtonElement>('button[aria-label="断开 chatgpt.com:443"]');
    await act(async () => closeOne?.click());
    expect(closeConnection).toHaveBeenCalledWith('p1');
    expect(container.querySelectorAll('tbody tr')).toHaveLength(1);

    // Close all
    const closeAllBtn = container.querySelector<HTMLButtonElement>('.connections-close-all');
    await act(async () => closeAllBtn?.click());
    expect(closeConnections).toHaveBeenCalledOnce();
    expect(container.textContent).toContain('暂无活动连接');
  });

  it('prevents stale in-flight polls from flashing back closed connections via mutationEpoch', async () => {
    vi.useFakeTimers();
    setDocumentHidden(false);
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();

    const makeConn = (id: string, host: string): ActiveConnection => ({
      id,
      host,
      destinationPort: '443',
      network: 'tcp',
      process: 'Chrome',
      rule: 'DOMAIN-SUFFIX',
      rulePayload: host,
      chains: ['日本 01', '节点选择'],
      upload: 512,
      download: 1024,
      start: new Date(Date.now() - 10_000).toISOString()
    });

    const initialList = [makeConn('c1', 'alpha.example.com'), makeConn('c2', 'beta.example.com')];
    let resolveStaleSinglePoll: ((value: ConnectionsSnapshot) => void) | undefined;
    let resolveStaleAllPoll: ((value: ConnectionsSnapshot) => void) | undefined;
    let pollCount = 0;

    const getConnections = vi.fn((): Promise<ConnectionsSnapshot> => {
      pollCount += 1;
      if (pollCount === 1) {
        return Promise.resolve({ uploadTotal: 1024, downloadTotal: 2048, connections: initialList });
      }
      if (pollCount === 2) {
        return new Promise<ConnectionsSnapshot>((resolve) => {
          resolveStaleSinglePoll = resolve;
        });
      }
      return new Promise<ConnectionsSnapshot>((resolve) => {
        resolveStaleAllPoll = resolve;
      });
    });
    const closeConnection = vi.fn(async () => true);
    const closeConnections = vi.fn(async () => snapshot);

    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { getConnections, closeConnection, closeConnections }
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Connections snapshot={snapshot} />));
    expect(container.querySelectorAll('tbody tr.connection-row')).toHaveLength(2);

    // Trigger poll #2 so it is in-flight before closing c1
    await act(async () => vi.advanceTimersByTimeAsync(1200));
    expect(getConnections).toHaveBeenCalledTimes(2);
    expect(resolveStaleSinglePoll).toBeTypeOf('function');

    // Close c1 while poll #2 is in flight
    const closeOne = container.querySelector<HTMLButtonElement>('button[aria-label="断开 alpha.example.com:443"]')!;
    await act(async () => closeOne.click());
    expect(container.querySelectorAll('tbody tr.connection-row')).toHaveLength(1);

    // Resolve stale poll #2 that still includes c1 -> must be discarded!
    await act(async () => {
      resolveStaleSinglePoll?.({ uploadTotal: 2048, downloadTotal: 4096, connections: initialList });
      await Promise.resolve();
    });
    expect(container.querySelectorAll('tbody tr.connection-row')).toHaveLength(1);
    expect(container.textContent).not.toContain('alpha.example.com:443');
    expect(container.textContent).toContain('beta.example.com:443');

    // Trigger poll #3 so it is in-flight before closing all
    await act(async () => vi.advanceTimersByTimeAsync(1200));
    expect(getConnections).toHaveBeenCalledTimes(3);
    expect(resolveStaleAllPoll).toBeTypeOf('function');

    // Close all while poll #3 is in flight
    const closeAllBtn = container.querySelector<HTMLButtonElement>('.connections-close-all')!;
    await act(async () => closeAllBtn.click());
    expect(container.textContent).toContain('暂无活动连接');

    // Resolve stale poll #3 -> must NOT repopulate closed rows
    await act(async () => {
      resolveStaleAllPoll?.({ uploadTotal: 4096, downloadTotal: 8192, connections: initialList });
      await Promise.resolve();
    });
    expect(container.textContent).toContain('暂无活动连接');
    expect(container.querySelectorAll('tbody tr.connection-row')).toHaveLength(0);
  });

  it('virtualizes large connection lists with fixed-height spacers, scroll updates, and truncation titles', async () => {
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const total = 160;
    const many: ActiveConnection[] = Array.from({ length: total }, (_, index) => ({
      id: `conn-${index}`,
      host: `very-long-service-subdomain-${index}.example.com`,
      destinationPort: '443',
      network: 'tcp',
      process: `ProcessName-${index}`,
      rule: 'DOMAIN-SUFFIX',
      rulePayload: `service-${index}.example.com`,
      chains: ['日本 01', '节点选择'],
      upload: 1024 * (index + 1),
      download: 2048 * (index + 1),
      start: new Date(Date.now() - 10_000).toISOString()
    }));

    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getConnections: vi.fn(async () => ({ uploadTotal: 100_000, downloadTotal: 200_000, connections: many }))
      }
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Connections snapshot={snapshot} />));

    const wrap = container.querySelector<HTMLDivElement>('.connections-table-wrap')!;
    expect(wrap.classList.contains('is-windowed')).toBe(true);
    const initialRows = container.querySelectorAll<HTMLTableRowElement>('tbody tr.connection-row');
    expect(initialRows.length).toBeGreaterThan(0);
    expect(initialRows.length).toBeLessThan(total);
    expect(container.querySelectorAll('tbody tr.connections-spacer').length).toBeGreaterThan(0);
    expect(initialRows[0].querySelector('.conn-target-cell strong')?.getAttribute('title')).toBe(
      'very-long-service-subdomain-0.example.com:443'
    );

    // Scroll deep into the list and verify window shifts cleanly
    Object.defineProperty(wrap, 'clientHeight', { configurable: true, value: 440 });
    Object.defineProperty(wrap, 'scrollTop', { configurable: true, value: 44 * 100 });
    await act(async () => {
      wrap.dispatchEvent(new Event('scroll'));
    });

    const scrolledIds = [...container.querySelectorAll<HTMLTableRowElement>('tbody tr.connection-row')].map(
      (tr) => tr.dataset.connectionId
    );
    expect(scrolledIds).toContain('conn-100');
    expect(scrolledIds).not.toContain('conn-0');
  });

  it('supports one-click custom rule creation from connection rows and rule chip deletion', async () => {
    const devApi = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await devApi.getSnapshot();
    const onAddUserRule = vi.fn(async () => true);
    const onRemoveUserRule = vi.fn(async () => true);

    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getConnections: vi.fn(async (): Promise<ConnectionsSnapshot> => ({
          uploadTotal: 1024,
          downloadTotal: 4096,
          connections: [
            {
              id: 'r1',
              host: 'api.openai.com',
              destinationPort: '443',
              network: 'tcp',
              process: 'Chrome',
              rule: 'MATCH',
              chains: ['日本 01', '节点选择'],
              upload: 512,
              download: 2048,
              start: new Date(Date.now() - 10_000).toISOString()
            }
          ]
        }))
      }
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <Connections
          snapshot={{
            ...snapshot,
            userRules: [
              ...(snapshot.userRules ?? []),
              { id: 'rule-proxy-openai', type: 'DOMAIN-SUFFIX', value: 'api.openai.com', action: 'PROXY' }
            ]
          }}
          onAddUserRule={onAddUserRule}
          onRemoveUserRule={onRemoveUserRule}
        />
      )
    );

    const directRuleBtn = container.querySelector<HTMLButtonElement>('button[aria-label="将 api.openai.com 设为直连"]');
    const proxyRuleBtn = container.querySelector<HTMLButtonElement>('button[aria-label="将 api.openai.com 设为代理"]');
    const rejectRuleBtn = container.querySelector<HTMLButtonElement>('button[aria-label="将 api.openai.com 设为拦截"]');
    const closeBtn = container.querySelector<HTMLButtonElement>('button[aria-label="断开 api.openai.com:443"]');

    expect(directRuleBtn).toBeTruthy();
    expect(proxyRuleBtn).toBeTruthy();
    expect(rejectRuleBtn).toBeTruthy();
    expect(closeBtn).toBeTruthy();

    // All 4 row actions use unified 16x16 inline SVG icons with tooltips & no text labels
    for (const btn of [directRuleBtn!, proxyRuleBtn!, rejectRuleBtn!, closeBtn!]) {
      expect(btn.textContent?.trim()).toBe('');
      expect(btn.getAttribute('title')).toBeTruthy();
      const svg = btn.querySelector('svg');
      expect(svg?.getAttribute('viewBox')).toBe('0 0 16 16');
      expect(svg?.getAttribute('aria-hidden')).toBe('true');
    }

    // Active rule highlight & aria-pressed state reflect matched user rule
    expect(proxyRuleBtn?.classList.contains('is-active')).toBe(true);
    expect(proxyRuleBtn?.getAttribute('aria-pressed')).toBe('true');
    expect(directRuleBtn?.classList.contains('is-active')).toBe(false);
    expect(directRuleBtn?.getAttribute('aria-pressed')).toBe('false');

    await act(async () => directRuleBtn?.click());
    expect(onAddUserRule).toHaveBeenCalledWith({
      type: 'DOMAIN-SUFFIX',
      value: 'api.openai.com',
      action: 'DIRECT'
    });

    // Existing seed custom rule from readme preset can be removed cleanly
    const removeSeedBtn = container.querySelector<HTMLButtonElement>('button[aria-label="删除规则 internal.corp"]');
    expect(removeSeedBtn).toBeTruthy();
    await act(async () => removeSeedBtn?.click());
    expect(onRemoveUserRule).toHaveBeenCalledWith('demo-rule-seed-1');
  });
});
