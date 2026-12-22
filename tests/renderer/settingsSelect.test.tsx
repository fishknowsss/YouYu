// @vitest-environment jsdom

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SettingsSegmented, SettingsSwitch } from '../../src/renderer/desktop/SettingsControls';
import { isEditableShortcutTarget } from '../../src/renderer/hooks/useAppShortcuts';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

describe('SettingsSegmented and SettingsSwitch', () => {
  let root: Root | undefined;
  let container: HTMLDivElement | undefined;

  afterEach(async () => {
    await act(async () => root?.unmount());
    container?.remove();
    root = undefined;
    container = undefined;
  });

  it('commits a clicked choice, exposing a single tab stop per group', async () => {
    const onChange = vi.fn();
    await renderSelect(onChange);
    const options = Array.from(container!.querySelectorAll<HTMLButtonElement>('[role="radio"]'));
    expect(options.map((item) => item.tabIndex)).toEqual([-1, 0, -1]);
    expect(options[1].getAttribute('aria-checked')).toBe('true');
    await act(async () => options[2].click());
    expect(onChange).toHaveBeenCalledWith(24);
    expect(isEditableShortcutTarget(options[1])).toBe(true);
  });

  it('moves focus with selection, supports Home and End, and leaves unrelated keys alone', async () => {
    const onChange = vi.fn();
    await renderSelect(onChange);
    const options = Array.from(container!.querySelectorAll<HTMLButtonElement>('[role="radio"]'));
    options[1].focus();
    async function press(key: string) {
      await act(async () => {
        document.activeElement?.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
      });
    }
    await press('ArrowDown');
    expect(document.activeElement).toBe(options[2]);
    expect(onChange).toHaveBeenCalledWith(24);
    await press('Home');
    expect(document.activeElement).toBe(options[0]);
    await press('End');
    expect(document.activeElement).toBe(options[2]);
    await press('Escape');
    expect(onChange).toHaveBeenCalledTimes(3);
  });

  it('wraps binary segmented selection and blocks interaction while disabled', async () => {
    const onChange = vi.fn();
    await renderSelect(onChange);
    for (const disabled of [true, false]) {
      await act(async () =>
        root!.render(
          <SettingsSegmented
            label="监听端口模式"
            value="auto"
            options={[
              { value: 'auto', label: '自动' },
              { value: 'custom', label: '自定义' }
            ]}
            disabled={disabled}
            onChange={onChange}
          />
        )
      );
      const choices = container!.querySelectorAll<HTMLButtonElement>('[role="radio"]');
      await act(async () => {
        choices[0].dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
      });
      if (disabled) expect(onChange).not.toHaveBeenCalled();
      else {
        expect(onChange).toHaveBeenCalledWith('custom');
        expect(document.activeElement).toBe(choices[1]);
      }
    }
  });

  it('toggles SettingsSwitch with accessible role and respects disabled state', async () => {
    const onChange = vi.fn();
    container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root!.render(<SettingsSwitch label="系统代理" checked={true} disabled={false} onChange={onChange} />)
    );
    const toggle = container.querySelector<HTMLButtonElement>('button[role="switch"][aria-label="系统代理"]')!;
    expect(toggle.getAttribute('aria-checked')).toBe('true');
    await act(async () => toggle.click());
    expect(onChange).toHaveBeenCalledExactlyOnceWith(false);

    onChange.mockClear();
    await act(async () =>
      root!.render(<SettingsSwitch label="系统代理" checked={false} disabled={true} onChange={onChange} />)
    );
    await act(async () => toggle.click());
    expect(onChange).not.toHaveBeenCalled();
  });

  it('keeps combobox navigation out of the global usage-mode shortcut sequence', () => {
    const combobox = document.createElement('button');
    combobox.setAttribute('role', 'combobox');
    const listbox = document.createElement('div');
    listbox.setAttribute('role', 'listbox');
    const option = document.createElement('button');
    listbox.append(option);

    expect(isEditableShortcutTarget(combobox)).toBe(true);
    expect(isEditableShortcutTarget(option)).toBe(true);
    expect(isEditableShortcutTarget(document.createElement('button'))).toBe(false);
  });

  async function renderSelect(onChange: (value: number) => void) {
    container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () =>
      root?.render(
        <SettingsSegmented
          disabled={false}
          label="后台刷新"
          value={12}
          options={[
            { value: 6, label: '6 小时' },
            { value: 12, label: '12 小时' },
            { value: 24, label: '24 小时' }
          ]}
          onChange={onChange}
        />
      )
    );
  }
});
