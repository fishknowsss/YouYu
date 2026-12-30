// @vitest-environment jsdom

import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  formatConnectionTarget,
  isAIAutoAvoidanceConnection,
  isDirectConnection,
  resolveConnectionExit
} from '../../src/renderer/utils/connection';
import { createDevYouYuApi } from '../../site/demo-api';
import { quickScopes } from '../../src/renderer/components/connections/connectionRules';
import {
  Connections,
  deriveRuleInputForConnection,
  filterConnections,
  formatConnectionDuration,
  validateUserRuleInput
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
  it.each([
    ['Telegram', '日本线路'],
    ['YouYu AI', '日本组'],
    ['AI', 'AI 自动避坑', '自建线路'],
    ['日本 01', '自动选择', '节点选择'],
    ['日本 01', '自动节点', '节点选择'],
    ['DIRECT', '苹果服务'],
    ['直连', '香港组'],
    ['direct', '日本组'],
    ['东京 01', 'GLOBAL'],
    ['香港 01', 'YouYu 地区分流'],
    ['香港 01', 'YouYu GitHub 下载'],
    ['香港 01', 'YouYu AI'],
    ['香港 01', '直连']
  ])('keeps the first hop as exit for %s under %s', (...chains) => {
    const original = [...chains];
    expect(resolveConnectionExit(chains)).toEqual({ exit: original[0], fullChain: original.toReversed().join(' → ') });
    expect(isDirectConnection({ chains, rule: 'GEOIP' })).toBe(original[0] === 'DIRECT');
    expect(chains).toEqual(original);
  });

  it('keeps the actual exit when a node shares a service or policy name', () => {
    for (const exit of ['Telegram', 'Discord', 'PROXY', 'FINAL', '开发平台', '国际媒体', 'YouYu AI', 'AI', 'DIRECT']) {
      expect(resolveConnectionExit([exit, '主线路'])).toEqual({ exit, fullChain: `主线路 → ${exit}` });
    }
    expect(resolveConnectionExit([])).toEqual({ exit: '—', fullChain: '暂无出口信息' });
    expect(resolveConnectionExit([' DIRECT '])).toEqual({ exit: 'DIRECT', fullChain: 'DIRECT' });
    expect(isDirectConnection({ chains: [], rule: 'DIRECT' })).toBe(true);
  });

  it('only attributes an intermediate fallback to its parent AI selector', () => {
    const chains = ['香港 01', 'YouYu AI 自动避坑', 'YouYu AI'];
    expect(isAIAutoAvoidanceConnection({ chains })).toBe(true);
    expect(isAIAutoAvoidanceConnection({ chains: ['东京', 'AI 自动避坑', 'YouYu AI', '主线路'] })).toBe(true);
    expect(isAIAutoAvoidanceConnection({ chains: ['AI', 'AI 自动避坑', '主线路'] })).toBe(false);
    expect(isAIAutoAvoidanceConnection({ chains: ['香港 01', 'AI 自动避坑', '主线路'] })).toBe(false);
    expect(isAIAutoAvoidanceConnection({ chains: ['香港 01', 'YouYu AI'] })).toBe(false);
    expect(isAIAutoAvoidanceConnection({ chains: ['YouYu AI 自动避坑', '主线路'] })).toBe(false);
  });

  it('validates and normalizes manual custom rule inputs across all supported types', () => {
    expect(validateUserRuleInput({ type: 'DOMAIN-SUFFIX', value: ' *.Example.COM. ', action: 'DIRECT' })).toEqual({
      ok: true,
      input: { type: 'DOMAIN-SUFFIX', value: 'example.com', action: 'DIRECT' }
    });
    expect(validateUserRuleInput({ type: 'DOMAIN', value: 'API.GitHub.com.', action: 'PROXY' })).toEqual({
      ok: true,
      input: { type: 'DOMAIN', value: 'api.github.com', action: 'PROXY' }
    });
    expect(validateUserRuleInput({ type: 'PROCESS-NAME', value: ' Steam.exe ', action: 'REJECT' })).toEqual({
      ok: true,
      input: { type: 'PROCESS-NAME', value: 'Steam.exe', action: 'REJECT' }
    });

    expect(validateUserRuleInput({ type: 'DOMAIN-SUFFIX', value: '   ', action: 'DIRECT' })).toMatchObject({
      ok: false
    });
    expect(validateUserRuleInput({ type: 'DOMAIN-SUFFIX', value: 'bad domain.com', action: 'DIRECT' })).toMatchObject({
      ok: false
    });
    expect(validateUserRuleInput({ type: 'DOMAIN', value: '1.1.1.1', action: 'DIRECT' })).toMatchObject({
      ok: false
    });
    expect(validateUserRuleInput({ type: 'DOMAIN-SUFFIX', value: 'a.com,b.com', action: 'DIRECT' })).toMatchObject({
      ok: false
    });
    expect(validateUserRuleInput({ type: 'PROCESS-NAME', value: '/usr/bin/curl', action: 'PROXY' })).toMatchObject({
      ok: false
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
    expect(filterConnections(rows, 'all', '域名后缀')).toEqual([rows[0]]);
    expect(filterConnections(rows, 'all', '直连')).toEqual([rows[1]]);
    expect(formatConnectionTarget({ host: '', destinationIP: '2001:db8::2', destinationPort: '443' })).toBe(
      '[2001:db8::2]:443'
    );
  });

  it('never offers a process-wide shortcut for the proxy core itself', () => {
    const processRules = (process: string) =>
      quickScopes(
        {
          id: 'c1',
          host: 'www.example.org',
          destinationPort: '443',
          network: 'tcp',
          process,
          rule: 'MATCH',
          chains: [],
          upload: 0,
          download: 0,
          start: ''
        },
        'example.org'
      ).filter(({ input }) => input.type === 'PROCESS-NAME');
    for (const name of ['mihomo', 'MiHoMo.EXE']) expect(processRules(name)).toEqual([]);
    expect(processRules('Browser.exe')).toMatchObject([{ input: { value: 'Browser.exe' } }]);
  });

  it('limits a shortcut to one host or destination address, regardless of process', () => {
    expect(deriveRuleInputForConnection({ host: 'www.baidu.com', process: 'Safari' }, 'DIRECT')).toEqual({
      type: 'DOMAIN',
      value: 'www.baidu.com',
      action: 'DIRECT'
    });
    expect(deriveRuleInputForConnection({ host: 'api.github.com', process: 'Chrome' }, 'PROXY')).toEqual({
      type: 'DOMAIN',
      value: 'api.github.com',
      action: 'PROXY'
    });
    for (const process of ['Steam.exe', 'mihomo.exe', undefined]) {
      expect(deriveRuleInputForConnection({ host: '8.8.8.8', process }, 'REJECT')).toEqual({
        type: 'IP-CIDR',
        value: '8.8.8.8/32',
        action: 'REJECT'
      });
    }
    expect(deriveRuleInputForConnection({ host: '', destinationIP: '2001:db8::1' }, 'DIRECT')?.value).toBe(
      '2001:db8::1/128'
    );
    expect(deriveRuleInputForConnection({ host: '', process: 'Safari' }, 'DIRECT')).toBeNull();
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
            chains: ['YouYu AI', '日本组'],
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

    const row = container.querySelector('.connection-row');
    const exit = row?.querySelector('.conn-exit-pill');
    expect(exit?.textContent).toBe('YouYu AI');
    expect(exit?.getAttribute('title')).toBe('日本组 → YouYu AI');
    // Hidden -> immediately stops polling
    await act(async () => setDocumentHidden(true));
    await act(async () => vi.advanceTimersByTimeAsync(10_000));
    expect(getConnections).toHaveBeenCalledTimes(2);

    expect(container.querySelector('.connection-row')).toBe(row);
    // Visible again -> resumes immediately
    await act(async () => setDocumentHidden(false));
    expect(getConnections).toHaveBeenCalledTimes(3);
    expect(container.querySelector('.connection-row')).toBe(row);

    // Unmount -> stops all timers
    await act(async () => root?.unmount());
    root = undefined;
    await act(async () => vi.advanceTimersByTimeAsync(10_000));
    expect(getConnections).toHaveBeenCalledTimes(3);
  });

  it('samples counters per identity and resets rates on gaps, regressions, errors and reused connection IDs', async () => {
    vi.useFakeTimers();
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const base = (await createDevYouYuApi({ preset: 'readme' }).getConnections()).connections[0];
    const responses = [
      [10, 0, 0],
      [11, 600, 1474560],
      [12, 1200, 2949120],
      [13, 1800, 4423680],
      [14, 10, 20],
      [15, 610, 30],
      [1, 1210, 40],
      [2, 1810, 50],
      [3, 2410, 60],
      [4, 3010, 70]
    ];
    let index = 0;
    const getConnections = vi.fn(async (): Promise<ConnectionsSnapshot> => {
      const [n, upload, download] = responses[index];
      const start = index < 2 ? base.start : '2026-08-02T10:00:00Z';
      if (index++ === 8) throw new Error('读取失败');
      return { uploadTotal: n * 120, downloadTotal: n * 240, connections: [{ ...base, start, upload, download }] };
    });
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections } });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const tick = () => act(async () => vi.advanceTimersByTimeAsync(1200));
    const speed = () => container.querySelector('.conn-rate-cell')?.textContent;
    await act(async () => root?.render(<Connections snapshot={snapshot} />));
    expect(speed()).toBe('↓ —↑ —');
    await tick();
    expect(speed()).toBe('↓ 1.2MB/s↑ 500B/s');
    expect(container.querySelector('.connections-top-bar')?.textContent).not.toContain('B/s');
    expect(container.querySelector('.connections-top-bar .connections-search')).not.toBeNull();
    await tick();
    expect(speed()).toBe('↓ —↑ —');
    await tick();
    expect(speed()).toBe('↓ 1.2MB/s↑ 500B/s');
    await tick();
    expect(speed()).toBe('↓ —↑ —');
    await tick();
    expect(speed()).toBe('↓ 8B/s↑ 500B/s');
    await tick();
    expect(speed()).toBe('↓ —↑ —');
    vi.setSystemTime(Date.now() + 60000);
    await tick();
    expect(speed()).toBe('↓ —↑ —');
    await tick();
    expect(container.querySelectorAll('.connection-row')).toHaveLength(1);
    expect(speed()).toBe('↓ —↑ —');
    expect(container.querySelector('.connections-status')?.textContent).toContain('已保留上次结果');
    await tick();
    expect(speed()).toBe('↓ —↑ —');
    expect(container.querySelector('.connections-status')).toBeNull();
  });

  it('coalesces resume and remount reads and discards stale responses across sessions', async () => {
    vi.useFakeTimers();
    const api = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await api.getSnapshot();
    const stale = await api.getConnections();
    let finish!: (value: ConnectionsSnapshot) => void;
    const getConnections = vi
      .fn()
      .mockReturnValueOnce(
        new Promise<ConnectionsSnapshot>((resolve) => {
          finish = resolve;
        })
      )
      .mockResolvedValue({ connections: [], uploadTotal: 0, downloadTotal: 0 });
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections } });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const render = (revision: number) =>
      act(async () =>
        root?.render(
          <React.StrictMode>
            <Connections snapshot={{ ...snapshot, subscriptionRevision: revision }} />
          </React.StrictMode>
        )
      );
    await render(1);
    await act(async () => setDocumentHidden(true));
    await act(async () => setDocumentHidden(false));
    await act(async () => root?.render(null));
    await render(2);
    expect(getConnections).toHaveBeenCalledTimes(1);
    await act(async () => finish(stale));
    expect(getConnections).toHaveBeenCalledTimes(2);
    expect(container.querySelectorAll('.connection-row')).toHaveLength(0);
    await act(async () => vi.advanceTimersByTimeAsync(1200));
    expect(getConnections).toHaveBeenCalledTimes(3);
    await act(async () => {
      window.dispatchEvent(new Event('pagehide'));
    });
    await act(async () => vi.advanceTimersByTimeAsync(5000));
    expect(getConnections).toHaveBeenCalledTimes(3);
    await act(async () => {
      window.dispatchEvent(new Event('pageshow'));
    });
    expect(getConnections).toHaveBeenCalledTimes(4);
  });

  it('resumes after a stalled read outlives its page without briefly reporting an empty list', async () => {
    vi.useFakeTimers();
    setDocumentHidden(false);
    const api = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await api.getSnapshot();
    const getConnections = vi
      .fn()
      .mockReturnValueOnce(new Promise(() => {}))
      .mockResolvedValue(await api.getConnections());
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections } });
    const container = document.body.appendChild(document.createElement('div'));
    root = createRoot(container);
    const render = () => act(async () => root?.render(<Connections snapshot={snapshot} />));
    await render();
    await act(async () => root?.render(null));
    await render();
    expect(container.textContent).not.toContain('暂无活动连接');
    expect(getConnections).toHaveBeenCalledTimes(1);
    await act(async () => vi.advanceTimersByTimeAsync(3600));
    expect(getConnections).toHaveBeenCalledTimes(2);
    expect(container.querySelector('.connection-row')).not.toBeNull();
  });

  it('stably orders traffic ties, guards pointer releases and restores failed mutations', async () => {
    vi.useFakeTimers();
    const api = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await api.getSnapshot();
    const base = (await api.getConnections()).connections[0];
    const closeConnection = vi.fn(async () => false).mockRejectedValueOnce(new Error('未能断开'));
    const add = vi.fn(async () => false);
    const connections = ['c', 'a', 'b'].map((id) => ({
      ...base,
      id,
      host: id + '.example.com',
      download: id === 'b' ? 500 : 100,
      upload: 10
    }));
    // The second close reports an already missing connection. The next poll must start from a fresh frame.
    const frame = { connections, uploadTotal: 30, downloadTotal: 700 };
    const getConnections = vi
      .fn()
      .mockResolvedValueOnce({ ...frame, cursor: 'conn-before' })
      .mockResolvedValue({ ...frame, connections: connections.filter((row) => row.id !== 'b') });
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections, closeConnection } });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<Connections snapshot={snapshot} onAddUserRule={add} />));
    const rows = () =>
      [...container.querySelectorAll<HTMLElement>('.connection-row')].map((row) => row.dataset.connectionId);
    expect(rows()).toEqual(['b', 'a', 'c']);
    const close = [...container.querySelectorAll<HTMLButtonElement>('.conn-close-btn')];
    await act(async () => {
      close[0].dispatchEvent(new MouseEvent('pointerdown', { bubbles: true }));
      close[1].dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 }));
    });
    expect(closeConnection).not.toHaveBeenCalled();
    await act(async () => close[0].click());
    expect(closeConnection).toHaveBeenCalledExactlyOnceWith('b');
    expect(rows()).toEqual(['b', 'a', 'c']);
    expect(container.querySelector('.connections-status')?.classList.contains('is-error')).toBe(true);
    await act(async () => container.querySelector<HTMLButtonElement>('.conn-rule-btn')!.click());
    expect(add).toHaveBeenCalledOnce();
    expect(container.textContent).toContain('保存规则失败');
    expect(container.textContent).not.toContain('已设直连');
    await act(async () => container.querySelector<HTMLButtonElement>('.conn-close-btn')!.click());
    expect(closeConnection).toHaveBeenNthCalledWith(2, 'b');
    expect(rows()).toEqual(['a', 'c']);
    await act(async () => vi.advanceTimersByTimeAsync(1200));
    expect(getConnections).toHaveBeenCalledTimes(2);
    expect(getConnections).toHaveBeenLastCalledWith();
    expect(rows()).toEqual(['a', 'c']);
  });

  it('filters connections and supports single close and close-all', async () => {
    vi.useFakeTimers();
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    let connections: ActiveConnection[] = [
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
    ];
    const closeConnection = vi.fn(async (id: string) => {
      connections = connections.filter((row) => row.id !== id);
      return true;
    });
    const closeConnections = vi.fn(async () => {
      connections = [];
      return snapshot;
    });
    const getConnections = vi.fn(async (): Promise<ConnectionsSnapshot> => ({
      uploadTotal: 2048,
      downloadTotal: 8192,
      connections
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
    expect(container.querySelector('[aria-selected=true] .connections-subtab-count')?.textContent).toBe('1/2');

    const closeAllBtn = container.querySelector<HTMLButtonElement>('.connections-close-all')!;
    await act(async () => closeAllBtn.click());
    const dialog = container.querySelector<HTMLDialogElement>('.settings-confirm-dialog[open]')!;
    expect(dialog.textContent).toContain('2 条连接');
    expect(closeConnections).not.toHaveBeenCalled();
    await act(async () => dialog.querySelector<HTMLButtonElement>('button')!.click());
    expect(dialog.open).toBe(false);
    expect(closeConnections).not.toHaveBeenCalled();
    expect(container.querySelectorAll('tbody tr')).toHaveLength(1);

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

    await act(async () => vi.advanceTimersByTimeAsync(1200));
    expect(container.querySelectorAll('tbody tr')).toHaveLength(1);
    expect(container.textContent).not.toContain('chatgpt.com:443');

    // Close all
    await act(async () => closeAllBtn.click());
    await act(async () => dialog.querySelector<HTMLButtonElement>('.settings-confirm-danger')!.click());
    expect(closeConnections).toHaveBeenCalledOnce();
    expect(container.textContent).toContain('暂无活动连接');
    await act(async () => vi.advanceTimersByTimeAsync(1200));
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
    await act(async () => container.querySelector<HTMLButtonElement>('dialog[open] .settings-confirm-danger')!.click());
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
    const demo = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await demo.getSnapshot();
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
      'very-long-service-subdomain-159.example.com:443'
    );

    const pinned = initialRows[0].querySelector<HTMLButtonElement>('.conn-close-btn')!;
    await act(async () => pinned.focus());
    Object.defineProperty(wrap, 'clientHeight', { configurable: true, value: 440 });
    Object.defineProperty(wrap, 'scrollTop', { configurable: true, value: 44 * 100 });
    await act(async () => {
      wrap.dispatchEvent(new Event('scroll'));
    });

    const refreshed = await demo.updateSubscription();
    await act(async () => root?.render(<Connections snapshot={refreshed} />));
    expect(container.querySelector('.connections-table-wrap')?.scrollTop).toBe(44 * 100);
    const scrolledIds = [...container.querySelectorAll<HTMLTableRowElement>('tbody tr.connection-row')].map(
      (tr) => tr.dataset.connectionId
    );
    expect(scrolledIds).toContain('conn-59');
    expect(scrolledIds).not.toContain('conn-158');
    expect(document.activeElement).toBe(pinned);
    await act(async () => pinned.blur());
    expect(container.querySelector('[data-connection-id="conn-159"]')).toBeNull();
    await act(async () => root?.render(<Connections snapshot={{ ...refreshed, testEpoch: 1 }} />));
    expect(container.querySelector('.connections-table-wrap')?.scrollTop).toBe(0);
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
              { id: 'rule-proxy-openai', type: 'DOMAIN', value: 'api.openai.com', action: 'PROXY' }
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
      type: 'DOMAIN',
      value: 'api.openai.com',
      action: 'DIRECT'
    });

    // Switch to 自定义规则 sub-tab to manage and delete existing seed custom rule
    const rulesTab = [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) =>
      tab.textContent?.includes('自定义规则')
    )!;
    await act(async () => rulesTab.click());
    expect(rulesTab.getAttribute('aria-selected')).toBe('true');

    const removeSeedBtn = container.querySelector<HTMLButtonElement>('button[aria-label="删除规则 internal.corp"]');
    expect(removeSeedBtn).toBeTruthy();
    await act(async () => removeSeedBtn?.click());
    expect(onRemoveUserRule).not.toHaveBeenCalled();
    await act(async () =>
      container.querySelector<HTMLButtonElement>('[aria-label="确认删除规则 internal.corp"]')!.click()
    );
    expect(onRemoveUserRule).toHaveBeenCalledWith('demo-rule-seed-1');
  });

  it('supports accessible dual sub-tabs, custom rule creation/validation/deletion, and empty-state guidance', async () => {
    vi.useFakeTimers();
    setDocumentHidden(false);
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const getConnections = vi.fn(async (): Promise<ConnectionsSnapshot> => ({
      uploadTotal: 0,
      downloadTotal: 0,
      connections: []
    }));
    const onAddUserRule = vi.fn(async () => true);
    const onRemoveUserRule = vi.fn(async () => true);

    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections } });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    const renderWithRules = (rules = snapshot.userRules) =>
      act(async () =>
        root?.render(
          <Connections
            snapshot={{ ...snapshot, userRules: rules }}
            onAddUserRule={onAddUserRule}
            onRemoveUserRule={onRemoveUserRule}
          />
        )
      );

    await renderWithRules([]);

    const tablist = container.querySelector<HTMLElement>('[role="tablist"]')!;
    const tabs = [...tablist.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
    expect(tabs).toHaveLength(2);
    expect(tabs[0].textContent).toContain('活动连接');
    expect(tabs[1].textContent).toContain('自定义规则');
    expect(tabs[0].getAttribute('aria-selected')).toBe('true');
    expect(tabs[1].getAttribute('aria-selected')).toBe('false');

    const initialPanel = container.querySelector<HTMLElement>('[role="tabpanel"]')!;
    expect(tabs[0].getAttribute('aria-controls')).toBe(initialPanel.id);
    expect(initialPanel.getAttribute('aria-labelledby')).toBe(tabs[0].id);
    expect(getConnections).toHaveBeenCalledTimes(1);

    // ArrowRight switches focus and selection to 自定义规则 and pauses polling
    tabs[0].focus();
    await act(async () => {
      tabs[0].dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
    });
    expect(tabs[1].getAttribute('aria-selected')).toBe('true');
    expect(document.activeElement).toBe(tabs[1]);

    const rulesPanel = container.querySelector<HTMLElement>('[role="tabpanel"]')!;
    expect(tabs[1].getAttribute('aria-controls')).toBe(rulesPanel.id);
    expect(rulesPanel.getAttribute('aria-labelledby')).toBe(tabs[1].id);

    await act(async () => vi.advanceTimersByTimeAsync(3600));
    expect(getConnections).toHaveBeenCalledTimes(1);

    // Empty state explains next steps and offers a button back to 活动连接
    expect(container.textContent).toContain('暂无自定义规则');
    expect(container.textContent).toContain('查看活动连接');

    // Validation error on invalid domain
    const typeSelect = container.querySelector<HTMLButtonElement>('button[aria-label="规则类型"]')!;
    const valueInput = container.querySelector<HTMLInputElement>('input[aria-label="规则匹配值"]')!;
    const submitBtn = container.querySelector<HTMLButtonElement>('button.connections-rule-submit')!;
    const inputSetter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;

    await act(async () => {
      inputSetter?.call(valueInput, '192.168.1.1');
      valueInput.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => submitBtn.click());
    expect(onAddUserRule).not.toHaveBeenCalled();
    expect(valueInput.getAttribute('aria-invalid')).toBe('true');
    expect(container.querySelector('[role="alert"]')?.textContent).toContain('不支持 IP');

    // Valid PROCESS-NAME rule with REJECT action
    const rejectRadio = [...container.querySelectorAll<HTMLButtonElement>('button[role="radio"]')].find(
      (btn) => btn.textContent === '拦截'
    )!;
    await act(async () => typeSelect.click());
    await act(async () => {
      container.querySelector<HTMLButtonElement>('[role=option][value="PROCESS-NAME"]')!.click();
      inputSetter?.call(valueInput, 'AdApp.exe');
      valueInput.dispatchEvent(new Event('input', { bubbles: true }));
      rejectRadio.click();
    });
    expect(rejectRadio.getAttribute('aria-checked')).toBe('true');

    await act(async () => submitBtn.click());
    expect(onAddUserRule).toHaveBeenCalledWith({
      type: 'PROCESS-NAME',
      value: 'AdApp.exe',
      action: 'REJECT'
    });
    expect(valueInput.value).toBe('');

    // Render with populated rules list and test display + deletion
    await renderWithRules([
      { id: 'r-proc', type: 'PROCESS-NAME', value: 'AdApp.exe', action: 'REJECT' },
      { id: 'r-exact', type: 'DOMAIN', value: 'api.example.com', action: 'PROXY' }
    ]);
    expect(container.textContent).toContain('进程名');
    expect(container.textContent).toContain('PROCESS-NAME');
    expect(container.textContent).toContain('AdApp.exe');
    expect(container.textContent).toContain('精确域名');
    expect(container.textContent).toContain('api.example.com');

    const deleteExactBtn = container.querySelector<HTMLButtonElement>('button[aria-label="删除规则 api.example.com"]')!;
    await act(async () => deleteExactBtn.click());
    expect(document.activeElement).toBe(deleteExactBtn);
    await act(async () => valueInput.focus());
    expect(container.querySelector('[aria-label="确认删除规则 api.example.com"]')).toBeNull();
    expect(onRemoveUserRule).not.toHaveBeenCalled();
    await act(async () => deleteExactBtn.click());
    await act(async () =>
      container.querySelector<HTMLButtonElement>('[aria-label="确认删除规则 api.example.com"]')!.click()
    );
    expect(onRemoveUserRule).toHaveBeenCalledExactlyOnceWith('r-exact');

    // ArrowLeft navigates back to 活动连接 and resumes polling
    tabs[1].focus();
    await act(async () => {
      tabs[1].dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
    });
    expect(tabs[0].getAttribute('aria-selected')).toBe('true');
    expect(getConnections).toHaveBeenCalledTimes(2);
  });

  it('preserves previous connections with a gentle notice on poll timeout while running, and clears when stopped', async () => {
    vi.useFakeTimers();
    setDocumentHidden(false);
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const row: ActiveConnection = {
      id: 'persist-1',
      host: 'docs.example.com',
      destinationPort: '443',
      network: 'tcp',
      process: 'Chrome',
      rule: 'DOMAIN-SUFFIX',
      rulePayload: 'example.com',
      chains: ['日本 01', '节点选择'],
      upload: 512,
      download: 2048,
      start: new Date(Date.now() - 5000).toISOString()
    };

    const getConnections = vi
      .fn()
      .mockResolvedValueOnce({ uploadTotal: 512, downloadTotal: 2048, connections: [row] })
      .mockReturnValueOnce(new Promise<ConnectionsSnapshot>(() => undefined))
      .mockResolvedValueOnce({ uploadTotal: 1024, downloadTotal: 4096, connections: [row] });

    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections } });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Connections snapshot={snapshot} />));
    expect(container.querySelectorAll('.connection-row')).toHaveLength(1);
    expect(container.textContent).toContain('docs.example.com:443');

    // Trigger second poll and let it exceed CONNECTIONS_POLL_TIMEOUT_MS (3600ms)
    await act(async () => vi.advanceTimersByTimeAsync(1200));
    await act(async () => vi.advanceTimersByTimeAsync(3600));

    // Existing row stays rendered (no white-screen wipe) with a gentle non-error hint
    expect(container.querySelectorAll('.connection-row')).toHaveLength(1);
    const status = container.querySelector('.connections-status');
    expect(status?.textContent).toContain('刷新超时，已保留上次结果');
    expect(status?.classList.contains('is-error')).toBe(false);

    // Next poll recovers and clears notice
    await act(async () => vi.advanceTimersByTimeAsync(1200));
    expect(container.querySelectorAll('.connection-row')).toHaveLength(1);
    expect(container.querySelector('.connections-status')).toBeNull();

    // Stopping proxy clears the preserved snapshot back to stopped empty state
    await act(async () => root?.render(<Connections snapshot={{ ...snapshot, status: 'stopped' }} />));
    expect(container.querySelectorAll('.connection-row')).toHaveLength(0);
    expect(container.textContent).toContain('代理未启动');
  });

  it('shows empty error state when the very first connections fetch fails with no prior snapshot', async () => {
    vi.useFakeTimers();
    setDocumentHidden(false);
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const getConnections = vi.fn().mockRejectedValueOnce(new Error('核心未响应'));
    Object.defineProperty(window, 'youyu', { configurable: true, value: { getConnections } });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Connections snapshot={snapshot} />));
    expect(container.querySelectorAll('.connection-row')).toHaveLength(0);
    expect(container.textContent).toContain('读取连接失败');
    expect(container.querySelector('.connections-status')?.classList.contains('is-error')).toBe(true);
  });
});

it('updates open detail with a delta, exposes narrow and broad ranges and removes a retired connection', async () => {
  vi.useFakeTimers();
  setDocumentHidden(false);
  const demo = createDevYouYuApi({ preset: 'readme' });
  const snapshot = await demo.getSnapshot();
  const [a, b] = (await demo.getConnections()).connections;
  const first = { ...a, host: 'cdn.a.example.co.uk' };
  const getConnections = vi
    .fn()
    .mockResolvedValueOnce({ cursor: 'conn-001', connections: [first, b], uploadTotal: 10, downloadTotal: 20 })
    .mockResolvedValueOnce({
      cursor: 'conn-002',
      basedOn: 'conn-001',
      connections: [],
      counters: [{ id: a.id, up: a.upload + 512, down: a.download + 1024 }],
      totalCount: 1,
      uploadTotal: 522,
      downloadTotal: 1044
    })
    .mockResolvedValueOnce({ connections: [b], totalCount: 1, uploadTotal: 522, downloadTotal: 1044 });
  const getRuleDomain = vi.fn(async () => 'example.co.uk');
  const closeConnection = vi.fn();
  Object.defineProperty(window, 'youyu', {
    configurable: true,
    value: { getConnections, getRuleDomain, closeConnection }
  });
  const container = document.createElement('div');
  document.body.append(container);
  root = createRoot(container);
  await act(async () => root?.render(<Connections snapshot={snapshot} />));
  const action = container.querySelector<HTMLButtonElement>(
    '.connection-row[data-connection-id="' + a.id + '"] .conn-rule-btn'
  )!;
  await act(async () => {
    action.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
  });
  const refreshed = await demo.updateSubscription();
  await act(async () => root?.render(<Connections snapshot={refreshed} />));
  expect(container.querySelector('.conn-detail-dialog[open]')).toBeTruthy();
  await act(async () => container.querySelector<HTMLButtonElement>('.conn-rule-scope .choice-trigger')!.click());
  expect([...container.querySelectorAll<HTMLButtonElement>('[role=option]')].map((item) => item.value)).toEqual([
    'DOMAIN:cdn.a.example.co.uk',
    'DOMAIN-SUFFIX:cdn.a.example.co.uk',
    'DOMAIN-SUFFIX:example.co.uk',
    'IP-CIDR:' + first.destinationIP + '/32',
    'PROCESS-NAME:' + first.process?.toLowerCase()
  ]);
  await act(async () => vi.advanceTimersByTimeAsync(1200));
  expect(getConnections).toHaveBeenLastCalledWith('conn-001');
  expect(container.querySelectorAll('.connection-row')).toHaveLength(1);
  expect(container.querySelector('.conn-detail-dialog[open]')).toBeTruthy();
  await act(async () => vi.advanceTimersByTimeAsync(1200));
  expect(container.querySelector('.conn-detail-dialog[open]')).toBeNull();
  expect(container.textContent).not.toContain(first.host);
  expect(closeConnection).not.toHaveBeenCalled();
});

it('restores an existing process rule on undo even when the observed casing differs', async () => {
  const demo = createDevYouYuApi({ preset: 'readme' });
  const snapshot = await demo.getSnapshot();
  const [first] = (await demo.getConnections()).connections;
  const original = { id: 'browser', type: 'PROCESS-NAME' as const, value: 'Chrome.exe', action: 'DIRECT' as const };
  snapshot.userRules = [original];
  const addUserRule = vi.fn(async (rule: typeof original) => ({ ...snapshot, userRules: [{ ...original, ...rule }] }));
  const removeUserRule = vi.fn();
  const getConnections = async () => ({
    connections: [{ ...first, process: 'chrome.exe' }],
    uploadTotal: 10,
    downloadTotal: 20
  });
  Object.defineProperty(window, 'youyu', {
    configurable: true,
    value: { addUserRule, removeUserRule, getConnections }
  });
  const container = document.createElement('div');
  document.body.append(container);
  root = createRoot(container);
  await act(async () => root?.render(<Connections snapshot={snapshot} />));
  await act(async () => {
    container
      .querySelector('.conn-rule-btn')!
      .dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
  });
  await act(async () => container.querySelector<HTMLButtonElement>('.conn-rule-scope .choice-trigger')!.click());
  await act(async () =>
    container.querySelector<HTMLButtonElement>('[role=option][value="PROCESS-NAME:chrome.exe"]')!.click()
  );
  await act(async () =>
    [...container.querySelectorAll<HTMLButtonElement>('.conn-detail-actions button')]
      .find((b) => b.textContent === '设为代理')!
      .click()
  );
  expect(addUserRule).toHaveBeenCalledWith({ type: 'PROCESS-NAME', value: 'chrome.exe', action: 'PROXY' });
  await act(async () => container.querySelector<HTMLButtonElement>('.connections-status button')!.click());
  expect(addUserRule).toHaveBeenLastCalledWith({ type: 'PROCESS-NAME', value: 'Chrome.exe', action: 'DIRECT' });
  expect(removeUserRule).not.toHaveBeenCalled();
});
