// @vitest-environment jsdom

import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import {
  Connections,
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
});
