// @vitest-environment jsdom

import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import { testPetApi } from './helpers/petApi';
import { PetApp } from '../../site/PetApp';
import { BandwidthResults, NodeBandwidth } from '../../src/renderer/desktop/NodeBandwidth';
import { NodeSelect } from '../../src/renderer/pages/NodeSelect';
import { PetPreviewPage } from '../../src/renderer/pages/PetPreviewPage';
import { resetConnectivityCacheForTests, TestPage } from '../../src/renderer/pages/TestPage';
import type { AppSnapshot, ConnectivityResult, ConnectivityServiceKey, OperationRequest } from '../../src/shared/ipc';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  root = undefined;
  document.body.replaceChildren();
  Object.defineProperty(window, 'youyu', { configurable: true, value: undefined });
  resetConnectivityCacheForTests();
});

describe('testing interactions', () => {
  it('preserves bandwidth while filtering and discards late replies from a replaced subscription', async () => {
    const probe = vi.fn().mockResolvedValueOnce({ mbps: 21 });
    const pending = deferred<{ mbps: number }>();
    probe.mockReturnValueOnce(pending.promise);
    Object.defineProperty(window, 'youyu', { configurable: true, value: { testNodeBandwidth: probe } });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const show = (revision: number, visible = true) =>
      act(async () =>
        root?.render(
          <BandwidthResults revision={revision}>
            {visible && <NodeBandwidth nodeName="节点 A" disabled={false} />}
            <NodeBandwidth nodeName="节点 B" disabled={false} />
          </BandwidthResults>
        )
      );
    const button = () => container.querySelector<HTMLButtonElement>('button')!;
    await show(1);
    await act(async () => button().click());
    expect(button().textContent).toBe('21.0M');
    await show(1, false);
    expect(button().textContent).toBe('带宽');
    await show(1);
    expect(button().textContent).toBe('21.0M');
    await act(async () => button().click());
    expect(button().disabled).toBe(true);
    await show(2);
    expect(button().disabled).toBe(false);
    await act(async () => pending.resolve({ mbps: 32 }));
    expect(button().textContent).toBe('带宽');
    expect(probe).toHaveBeenCalledTimes(2);
    expect(probe).toHaveBeenCalledWith('节点 A', 4);
  });

  it('exposes the connectivity grid with table, header, row-group, and cell semantics', async () => {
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
      expect(cells.at(-1)?.querySelector('button.test-retry')).not.toBeNull();
    }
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
    expect([...container.querySelectorAll<HTMLButtonElement>('.node-main')].every((button) => button.disabled)).toBe(
      true
    );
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

    await act(async () =>
      root?.render(
        <NodeSelect
          snapshot={snapshot}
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

    expect(container.querySelector('.node-test-progress')?.textContent).toContain('已测 2/3');
    const jpTab = [...container.querySelectorAll<HTMLButtonElement>('.node-region-tabs button')].find((button) =>
      button.textContent?.includes('日本')
    );
    await act(async () => jpTab?.click());
    expect(container.querySelectorAll('.node')).toHaveLength(1);

    const gridButton = container.querySelector<HTMLButtonElement>('button[aria-label="网格视图"]');
    await act(async () => gridButton?.click());
    expect(container.querySelector('.node-list')?.classList.contains('is-grid')).toBe(true);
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
    expect(findServiceRow(container, 'ChatGPT')?.querySelector('.test-status')?.textContent).toBe('未测');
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
      value: { testConnectivity, cancelOperation: vi.fn(async () => true) } as unknown as NonNullable<Window['youyu']>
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
    expect(findButton(container, '测全部')?.disabled).toBe(true);

    await act(async () => {
      pending.get('chatgpt')?.resolve(createConnectivityResult('chatgpt', 'ChatGPT', 73));
      await Promise.resolve();
    });
    expect(findServiceRow(container, 'ChatGPT')?.querySelector('.test-status')?.textContent).toBe('可用');
    expect(findServiceRow(container, 'Steam')?.querySelector('.test-status')?.textContent).toBe('测试中');

    await act(async () => {
      pending.get('steam')?.resolve(createConnectivityResult('steam', 'Steam', 91));
      await Promise.resolve();
    });
    expect(findServiceRow(container, 'Steam')?.querySelector('.test-status')?.textContent).toBe('可用');
    expect(container.querySelectorAll('.test-status.testing')).toHaveLength(0);
    expect(findButton(container, '测全部')?.disabled).toBe(false);
  });

  it('queries rule match offline on TestPage and renders matched rule and exit node', async () => {
    const snapshot = await createRunningSnapshot();
    const matchRule = vi.fn(async (query: string) => ({
      query,
      matched: true,
      ruleType: 'RULE-SET',
      rulePayload: 'AI',
      target: 'AI',
      exitNode: '🇹🇼 台湾 01 🎞',
      source: 'ruleset' as const,
      mode: 'rule' as const
    }));
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { matchRule } as unknown as NonNullable<Window['youyu']>
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<TestPage snapshot={snapshot} />));

    const input = container.querySelector<HTMLInputElement>('input[aria-label="规则查询"]')!;
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
    await act(async () => {
      setter?.call(input, 'openai.com');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    const submitBtn = container.querySelector<HTMLButtonElement>('.test-rule-submit')!;
    await act(async () => submitBtn.click());

    expect(matchRule).toHaveBeenCalledExactlyOnceWith('openai.com');
    const resultText = container.querySelector('.test-rule-result')?.textContent ?? '';
    expect(resultText).toContain('智能规则');
    expect(resultText).toContain('RULE-SET · AI');
    expect(resultText).toContain('台湾 01 🎞');
  });

  it('switches sub-policy groups on NodeSelect and resets to main group', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const onSelect = vi.fn();
    const onSelectGroupNode = vi.fn();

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
          onSelectGroupNode={onSelectGroupNode}
          onTestNode={() => undefined}
          onTestAll={() => undefined}
          onCancelTestAll={() => undefined}
          onRefresh={() => undefined}
        />
      )
    );

    const aiTab = [...container.querySelectorAll<HTMLButtonElement>('.node-policy-tabs button')].find((b) =>
      b.textContent?.includes('AI')
    );
    expect(aiTab).toBeTruthy();
    await act(async () => aiTab?.click());

    // Selecting a concrete node inside AI policy group calls onSelectGroupNode instead of onSelect
    const sgBtn = [...container.querySelectorAll<HTMLButtonElement>('.node-main')].find((b) =>
      b.textContent?.includes('新加坡 01')
    );
    await act(async () => sgBtn?.click());
    expect(onSelectGroupNode).toHaveBeenCalledWith('AI', '新加坡 01');
    expect(onSelect).not.toHaveBeenCalled();

    // Reset button restores defaultTarget via empty string
    const resetBtn = container.querySelector<HTMLButtonElement>('.node-policy-reset');
    expect(resetBtn?.textContent).toBe('跟随主组');
    await act(async () => resetBtn?.click());
    expect(onSelectGroupNode).toHaveBeenCalledWith('AI', '');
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
