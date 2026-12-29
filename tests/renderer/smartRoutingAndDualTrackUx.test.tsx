// @vitest-environment jsdom
import { act } from 'react';
import type { AppSnapshot } from '../../src/shared/ipc';
import { createAppSnapshotStore } from '../../src/renderer/appSnapshotStore';
import { createOperationRunner } from '../../src/renderer/appOperationRunner';
import { usePreferenceChanges } from '../../src/renderer/hooks/usePreferenceChanges';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import { formatActionErrorDetail, parseActionError } from '../../src/shared/userFacingCopy';
import { Connections } from '../../src/renderer/pages/Connections';
import { EasyHome } from '../../src/renderer/pages/EasyHome';
import { NetworkTab } from '../../src/renderer/components/settings/NetworkTab';
import { SubscriptionTab } from '../../src/renderer/components/settings/SubscriptionTab';
import { buildTerminalProxyCommand } from '../../src/renderer/utils/dialogLightDismiss';
import { emptyActionMessage } from '../../src/renderer/actionMessages';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
const originalShowModal = HTMLDialogElement.prototype.showModal;
const originalClose = HTMLDialogElement.prototype.close;

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function showModal(this: HTMLDialogElement) {
    this.setAttribute('open', '');
  };
  HTMLDialogElement.prototype.close = function close(this: HTMLDialogElement) {
    this.removeAttribute('open');
    this.dispatchEvent(new Event('close'));
  };
});

afterEach(async () => {
  if (root) {
    await act(async () => root?.unmount());
    root = null;
  }
  document.body.innerHTML = '';
  HTMLDialogElement.prototype.showModal = originalShowModal;
  HTMLDialogElement.prototype.close = originalClose;
  delete (window as { youyu?: unknown }).youyu;
  vi.restoreAllMocks();
});

describe('2A AI routing & dual-track UX refinements', () => {
  it('renders EasyHome connected status capsule, hover hint, two-tier error, and clipboard quick-start without dialog', async () => {
    const devApi = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await devApi.getSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    const onQuickStart = vi.fn();
    await act(async () =>
      root?.render(
        <EasyHome
          usageMode="easy"
          snapshot={snapshot}
          busy={false}
          message={{ tone: 'error', text: '连接代理失败', detail: '请先检查订阅地址或点击修复' }}
          onQuickStart={onQuickStart}
          onStart={vi.fn()}
          onStop={vi.fn()}
          onRepair={vi.fn()}
          onModeChange={vi.fn()}
          onOpenNodes={vi.fn()}
          onUsageModeChange={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    expect(container.querySelector('dialog')).toBeNull();
    const capsule = container.querySelector('.easy-status-capsule');
    expect(capsule?.textContent).toContain(snapshot.currentNode);
    expect(capsule?.textContent).toContain('规则');
    expect(container.querySelector('.easy-error-detail')?.textContent).toContain('检查订阅地址');

    const powerBtn = container.querySelector<HTMLButtonElement>('.easy-power-button')!;
    await act(async () => {
      powerBtn.focus();
    });
    expect(container.querySelector('.easy-hover-hint')?.classList.contains('is-visible')).toBe(true);
    expect(container.querySelector('.easy-hover-hint')?.textContent).toBe('点击断开');

    // Onboarding clipboard auto-detect
    const emptySnapshot = {
      ...snapshot,
      status: 'stopped' as const,
      subscriptionUrl: '',
      subscriptions: [],
      activeSubscriptionId: undefined
    };
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { readText: vi.fn(async () => 'https://example.com/clip-sub') }
    });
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
          onUsageModeChange={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );
    const clipBtn = container.querySelector<HTMLButtonElement>('.easy-clipboard-btn')!;
    await act(async () => clipBtn.click());
    expect(onQuickStart).toHaveBeenCalledExactlyOnceWith('https://example.com/clip-sub');
  });

  it('supports sortable connection headers, AI avoidance pill, native detail dialog, and 6 custom rule types', async () => {
    const devApi = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await devApi.getSnapshot();
    const rows = [
      {
        id: 'c-ai',
        host: 'api.openai.com',
        destinationIP: '104.18.7.192',
        destinationPort: '443',
        network: 'tcp',
        type: 'HTTPS',
        process: 'Cursor',
        rule: 'RULE-SET',
        rulePayload: 'openai',
        chains: ['美国 01', 'AI 自动避坑', 'AI'],
        upload: 500,
        download: 50_000,
        start: new Date(Date.now() - 30_000).toISOString()
      },
      {
        id: 'c-gh',
        host: 'github.com',
        destinationIP: '140.82.113.4',
        destinationPort: '443',
        network: 'tcp',
        type: 'HTTPS',
        process: 'git',
        rule: 'MATCH',
        rulePayload: '',
        chains: ['YouYu AI 自动避坑', '主线路'],
        upload: 100,
        download: 1_000,
        start: new Date(Date.now() - 5_000).toISOString()
      }
    ];
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getConnections: vi.fn(async () => ({ uploadTotal: 600, downloadTotal: 51_000, connections: rows }))
      }
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const onAddUserRule = vi.fn(async () => true);

    await act(async () => root?.render(<Connections snapshot={snapshot} onAddUserRule={onAddUserRule} />));

    // AI auto-avoidance badge renders on AI fallback connection
    expect(container.querySelector('.conn-exit-pill.is-ai-auto .conn-ai-badge')?.textContent).toBe('AI避坑');
    const manual = container.querySelector('[data-connection-id="c-gh"] .conn-exit-pill')!;
    expect(manual.querySelector('.conn-ai-badge')).toBeNull();
    expect(manual.textContent).toContain('YouYu AI 自动避坑');
    expect(manual.getAttribute('title')).toBe('主线路 → YouYu AI 自动避坑');

    // Click target header to sort ascending / descending
    const targetSortBtn = container.querySelector<HTMLButtonElement>('th.col-target .conn-sort-btn')!;
    await act(async () => targetSortBtn.click());
    expect(container.querySelector('th.col-target')?.getAttribute('aria-sort')).toBe('ascending');
    expect(container.querySelectorAll<HTMLTableRowElement>('tbody tr.connection-row')[0].dataset.connectionId).toBe(
      'c-ai'
    );

    await act(async () => targetSortBtn.click());
    expect(container.querySelector('th.col-target')?.getAttribute('aria-sort')).toBe('descending');
    expect(container.querySelectorAll<HTMLTableRowElement>('tbody tr.connection-row')[0].dataset.connectionId).toBe(
      'c-gh'
    );

    // Click target trigger to open native detail dialog
    const targetTrigger = container.querySelector<HTMLButtonElement>(
      '[data-connection-id="c-ai"] .conn-target-trigger'
    )!;
    await act(async () => targetTrigger.click());
    const dialog = container.querySelector<HTMLDialogElement>('dialog.conn-detail-dialog')!;
    expect(dialog.hasAttribute('open')).toBe(true);
    expect(dialog.textContent).toContain('api.openai.com:443');
    expect(dialog.textContent).toContain('104.18.7.192');
    expect(dialog.textContent).toContain('AI 避坑 → 美国 01');

    // Switch to Custom Rules tab and verify all 6 rule types exist
    const rulesTab = container.querySelectorAll<HTMLButtonElement>('button[role="tab"]')[1];
    await act(async () => rulesTab.click());
    await act(async () => container.querySelector<HTMLButtonElement>('.connections-rule-select')!.click());
    const options = [...container.querySelectorAll<HTMLButtonElement>('[role=option]')].map((opt) => opt.value);
    expect(options).toEqual(['DOMAIN-SUFFIX', 'DOMAIN', 'DOMAIN-KEYWORD', 'IP-CIDR', 'PROCESS-NAME', 'PROCESS-PATH']);
  });

  it('generates platform terminal commands with NO_PROXY and filters cached logs before testing rules', async () => {
    expect(buildTerminalProxyCommand(17890, 'darwin')).toBe(buildTerminalProxyCommand(17890, 'macos'));
    expect(buildTerminalProxyCommand(17890, 'Win32')).toBe(buildTerminalProxyCommand(17890, 'windows'));
    expect(buildTerminalProxyCommand(17890, 'macos')).toContain('export http_proxy=http://127.0.0.1:17890');
    expect(buildTerminalProxyCommand(17890, 'macos')).toContain('NO_PROXY=127.0.0.1,localhost,::1');
    const vars = Object.fromEntries(
      buildTerminalProxyCommand(17890, 'darwin')
        .split(' ')
        .slice(1)
        .map((v) => v.split('='))
    );
    for (const key of ['HTTP_PROXY', 'HTTPS_PROXY', 'NO_PROXY', 'ALL_PROXY']) {
      expect(vars[key]).toBeTruthy();
      expect(vars[key]).toBe(vars[key.toLowerCase()]);
    }
    expect(buildTerminalProxyCommand(17890, 'windows')).toContain('$env:HTTP_PROXY="http://127.0.0.1:17890"');
    expect(buildTerminalProxyCommand(17890, 'windows')).toContain('$env:NO_PROXY="127.0.0.1,localhost,::1"');

    const devApi = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await devApi.getSnapshot();
    const testRuleMatch = vi.fn(async () => ({
      target: 'chatgpt.com',
      matched: true,
      ruleType: 'RULE-SET',
      rulePayload: 'openai',
      targetGroup: 'AI',
      finalOutbound: '美国 01',
      chain: ['AI', 'AI 自动避坑', '美国 01'],
      source: 'ruleset' as const,
      note: 'AI 避坑生效'
    }));
    const getKernelLogs = vi.fn(async () => ({
      level: 'warning' as const,
      entries: ['error', 'warning', 'info', 'debug'].map((level, seq) => ({
        level,
        seq: seq + 1,
        at: '11:00:00',
        message: 'log ' + level
      }))
    }));
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { testRuleMatch, getKernelLogs, setKernelLogLevel: vi.fn(async (l: string) => l) }
    });
    const writeText = vi.fn(async (_text: string) => undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const onSave = vi.fn();

    await act(async () =>
      root?.render(
        <NetworkTab
          snapshot={snapshot}
          busy={false}
          message={emptyActionMessage}
          onSave={onSave}
          onRepair={vi.fn()}
          onExportDiagnostics={vi.fn()}
        />
      )
    );

    const copyCmdBtn = container.querySelector<HTMLButtonElement>('.settings-inline-terminal-copy')!;
    await act(async () => copyCmdBtn.click());
    expect(writeText).toHaveBeenCalledOnce();
    expect(writeText.mock.calls[0][0]).toContain('NO_PROXY');

    const ipv6Switch = container.querySelector<HTMLButtonElement>('.settings-group button[aria-label="IPv6 支持"]')!;
    await act(async () => ipv6Switch.click());
    expect(onSave).toHaveBeenCalledWith({ ipv6Enabled: true });
    const dnsSwitch = container.querySelector<HTMLButtonElement>('.settings-group button[aria-label="增强 DNS"]')!;
    await act(async () => dnsSwitch.click());
    expect(onSave).toHaveBeenCalledWith({ dnsEnhanced: !snapshot.features.dnsEnhanced });
    // Open KernelToolsDialog, switch to rule matcher tab, and submit test
    const toolsBtn = container.querySelector<HTMLButtonElement>('.settings-action-tools')!;
    await act(async () => toolsBtn.click());
    const toolsDialog = container.querySelector<HTMLDialogElement>('dialog.kernel-tools-dialog')!;
    expect(toolsDialog.hasAttribute('open')).toBe(true);
    const levels = toolsDialog.querySelectorAll<HTMLButtonElement>('.kernel-logs-levels button');
    const lines = () => [...toolsDialog.querySelectorAll('.kernel-log-lvl')].map((el) => el.textContent);
    expect(lines()).toEqual(['ERROR', 'WARNING']);
    await act(async () => levels[1].click());
    expect(lines()).toEqual(['ERROR', 'WARNING', 'INFO']);
    await act(async () => levels[2].click());
    expect(lines()).toEqual(['ERROR', 'WARNING', 'INFO', 'DEBUG']);
    await act(async () => levels[0].click());
    expect(lines()).toEqual(['ERROR', 'WARNING']);
    const ruleTab = toolsDialog.querySelectorAll<HTMLButtonElement>('button[role="tab"]')[0];
    await act(async () => ruleTab.click());
    const presetBtn = toolsDialog.querySelector<HTMLButtonElement>('.rule-matcher-presets button')!;
    await act(async () => presetBtn.click());
    const form = toolsDialog.querySelector<HTMLFormElement>('.rule-matcher-form')!;
    await act(async () => {
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(testRuleMatch).toHaveBeenCalledWith({ target: 'chatgpt.com' });
    expect(toolsDialog.textContent).toContain('AI → AI 自动避坑 → 美国 01');
    await act(async () => {
      const inputs = form.querySelectorAll('input');
      for (const [i, value] of ['', 'Steam.exe'].entries()) {
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(inputs[i], value);
        inputs[i].dispatchEvent(new Event('input', { bubbles: true }));
      }
    });
    await act(async () => form.requestSubmit());
    expect(testRuleMatch).toHaveBeenLastCalledWith({ target: '', process: 'Steam.exe' });
  });

  it('restores the active local draft only after confirmation and resets confirmation when the version changes', async () => {
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    snapshot.status = 'stopped';
    snapshot.activeSubscriptionId = 'local';
    snapshot.subscriptions = [{ id: 'local', kind: 'yaml', name: 'local' }];
    const onRestoreProfile = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const render = (pending: boolean) =>
      act(async () =>
        root?.render(
          <SubscriptionTab
            snapshot={{ ...snapshot, subscriptionDiff: { added: [], removed: [], pending, canRestore: true } }}
            busy={false}
            onSave={vi.fn()}
            onRestoreProfile={onRestoreProfile}
          />
        )
      );
    const click = async (label: string) => {
      const btn = Array.from(container.querySelectorAll('button')).find((el) => el.textContent === label);
      expect(btn).toBeDefined();
      await act(async () => btn!.click());
    };
    await render(true);
    await click('待验证');
    await click('恢复上版');
    expect(container.querySelector('dialog[open] [role=status]')).toBeTruthy();
    await render(false);
    expect(container.querySelector('dialog[open]')).toBeNull();
    expect(onRestoreProfile).not.toHaveBeenCalled();
    await render(true);
    await click('待验证');
    await click('恢复上版');
    await click('确认恢复');
    expect(onRestoreProfile).toHaveBeenCalledExactlyOnceWith('local');
    expect(container.querySelector('dialog[open]')).toBeNull();
  });

  it('requires explicit confirmation for local/HTTP URL subscriptions and supports local YAML mode', async () => {
    const devApi = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await devApi.getSnapshot();
    const onSaveProfile = vi.fn(async () => true);

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <SubscriptionTab
          snapshot={snapshot}
          busy={false}
          focusNonce={1}
          onSave={vi.fn()}
          onSaveProfile={onSaveProfile}
        />
      )
    );

    const nameInput = container.querySelector<HTMLInputElement>('input[name="subscription-name"]')!;
    const urlInput = container.querySelector<HTMLInputElement>('input[name="subscription-url"]')!;
    const setInputValue = (el: HTMLInputElement, value: string) => {
      const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
      setter?.call(el, value);
      el.dispatchEvent(new Event('input', { bubbles: true }));
    };

    await act(async () => {
      setInputValue(nameInput, '本机转换');
      setInputValue(urlInput, 'http://127.0.0.1:25500/sub');
    });

    const checkbox = container.querySelector<HTMLInputElement>('.subscription-local-confirm input[type="checkbox"]')!;
    expect(checkbox).toBeTruthy();
    expect(checkbox.checked).toBe(false);

    // Submitting without checkbox blocks save
    const form = container.querySelector<HTMLFormElement>('.subscription-editor')!;
    await act(async () => {
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(onSaveProfile).not.toHaveBeenCalled();
    expect(container.querySelector('.subscription-editor-error')?.textContent).toContain('确认框');

    // Checking the box permits save with allowLocal: true
    await act(async () => checkbox.click());
    await act(async () => {
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(onSaveProfile).toHaveBeenCalledWith(
      expect.objectContaining({
        name: '本机转换',
        kind: 'url',
        url: 'http://127.0.0.1:25500/sub',
        allowLocal: true
      })
    );
  });

  it('produces two-tier error title + actionable detail in userFacingCopy', () => {
    const parsed = parseActionError(new Error('dial tcp 1.2.3.4:443: i/o timeout'));
    expect(parsed.title).toBeTruthy();
    expect(parsed.detail).toBeTruthy();
    expect(formatActionErrorDetail('HTTP 403 Forbidden')).toContain('403');
  });
});

it('discards rule replies after route, process and dialog changes without discarding traffic-only results', async () => {
  const api = createDevYouYuApi({ preset: 'readme' });
  const snapshot = await api.getSnapshot();
  const first = await api.testRuleMatch({ target: 'chatgpt.com' });
  let release!: () => void;
  const testRuleMatch = vi.spyOn(api, 'testRuleMatch').mockResolvedValue({ ...first, chain: ['当前线路'] });
  function delayNext() {
    testRuleMatch.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          release = () => resolve({ ...first, chain: ['旧线路'] });
        })
    );
  }
  Object.defineProperty(window, 'youyu', { configurable: true, value: api });
  const container = document.createElement('div');
  document.body.append(container);
  root = createRoot(container);
  const render = (patch: Partial<AppSnapshot> = {}) =>
    act(async () => root?.render(<Connections snapshot={{ ...snapshot, ...patch }} />));
  const click = (selector: string) => act(async () => container.querySelector<HTMLButtonElement>(selector)!.click());
  const submit = () => click('.rule-matcher-form button[type=submit]');
  const chain = () => container.querySelector('.rule-matcher-chain')?.textContent;
  await render();
  await act(async () => container.querySelectorAll<HTMLButtonElement>('button[role=tab]')[1].click());
  await click('.connections-rule-test-btn');
  await click('.rule-matcher-presets button');
  await submit();
  expect(chain()).toBe('当前线路');
  await render({ runtime: { ...snapshot.runtime, uploadTotal: 1200 } });
  expect(chain()).toBe('当前线路');
  await render({ routeEpoch: 23 });
  expect(chain()).toBeUndefined();
  delayNext();
  await submit();
  await render({ routeEpoch: 24 });
  await submit();
  await act(async () => release());
  expect(chain()).toBe('当前线路');
  await act(async () => {
    const process = container.querySelector<HTMLInputElement>('.rule-matcher-process')!;
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(process, 'Chrome');
    process.dispatchEvent(new Event('input', { bubbles: true }));
  });
  expect(chain()).toBeUndefined();
  delayNext();
  await submit();
  await click('[aria-label="关闭排障工具"]');
  await click('.connections-rule-test-btn');
  await act(async () => release());
  expect(chain()).toBeUndefined();
  await submit();
  expect(chain()).toBe('当前线路');
  await render({ routeEpoch: 24, currentNode: '新节点' });
  expect(chain()).toBeUndefined();
});

it('serializes both AI exit fields with other edits and keeps the latest queued choice', async () => {
  const api = createDevYouYuApi({ preset: 'readme' });
  const snapshot = await api.getSnapshot();
  const store = createAppSnapshotStore(snapshot, vi.fn());
  store.mount();
  const runner = createOperationRunner({
    getApi: () => api,
    snapshotStore: store,
    setBusy: vi.fn(),
    setBusyLabel: vi.fn(),
    setMessage: vi.fn(),
    defaultTimeoutMs: 2000
  });
  const sink = vi.fn();
  let release!: () => void;
  const save = vi.spyOn(api, 'saveSettings').mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        release = () => resolve(snapshot);
      })
  );
  const container = document.createElement('div');
  root = createRoot(container);
  function Controls() {
    const { saveSettings, pending } = usePreferenceChanges(runner, store, sink, sink);
    return (
      <>
        <button
          onClick={() => {
            saveSettings({ autoFailover: false });
            saveSettings({ aiExit: 'fixed', aiNode: '甲' });
            saveSettings({ aiExit: 'follow' });
            saveSettings({ aiNode: '乙', aiExit: 'fixed' });
          }}
        >
          apply
        </button>
        <output>
          {pending?.aiExit}
          {pending?.aiNode}
        </output>
      </>
    );
  }
  await act(async () => root?.render(<Controls />));
  await act(async () => container.querySelector('button')!.click());
  expect(save).toHaveBeenCalledOnce();
  expect(container.querySelector('output')!.textContent).toBe('fixed乙');
  await act(async () => release());
  expect(save.mock.calls.map(([settings]) => settings)).toEqual([
    { autoFailover: false },
    { aiExit: 'fixed', aiNode: '乙' }
  ]);
  expect(container.querySelector('output')!.textContent).toBe('');
  expect(store.getSnapshot().features.aiNode).toBe('乙');
});
