// Run in the disposable window with a live loopback connection. Hold only
// the first request so the intermediate frames are observable even on fast disks.
const frame = () => new Promise((resolve) => requestAnimationFrame(resolve));
const find = (selector) => document.querySelector(selector);
find('.settings-tabs button').click();
await frame();
const api = window.youyu;
const initial = (await api.getSnapshot()).features;
const toggle = find('[role="switch"][aria-label="启动时自动连接"]');
const other = find('[role="switch"][aria-label="桌面宠物"]');
const panel = find('.settings-panel');
const stable = [
  find('#root'),
  find('.main-surface'),
  panel,
  ...panel.querySelectorAll('button, .mac-seg-thumb')
].filter((node) => node.getClientRects().length);
const sample = () =>
  stable.map((node) => {
    if (!node.isConnected) return null;
    const style = getComputedStyle(node);
    const r = node.getBoundingClientRect();
    return [
      style.opacity,
      style.visibility,
      r.x,
      r.y,
      r.width,
      r.height,
      node === toggle || node === other ? '' : style.backgroundColor
    ];
  });
const baseline = JSON.stringify(sample());
const expected = (control, checked) => control.getAttribute('aria-checked') === String(checked);
const check = () => {
  if (baseline !== JSON.stringify(sample()) || find('.settings-top-status')) throw Error('Unrelated controls changed');
};
let release;
const gate = new Promise((resolve) => {
  release = resolve;
});
let calls = 0;
const delayed = {
  ...api,
  async saveSettings(...args) {
    if (++calls === 1) await gate;
    return api.saveSettings(...args);
  }
};
const replace = (value) => Object.defineProperty(window, 'youyu', { configurable: true, value });
replace(delayed);
try {
  toggle.focus();
  toggle.click();
  await frame();
  check();
  if (!expected(toggle, !initial.autoConnectOnLaunch) || !toggle.hasAttribute('aria-busy')) return 'first frame missed';
  other.click();
  await frame();
  if (!expected(other, !initial.desktopPetEnabled)) return 'independent edit blocked';
  toggle.click();
  await frame();
  if (!expected(toggle, initial.autoConnectOnLaunch) || calls !== 1) return 'reversal missed';
  release();
  const start = performance.now();
  do {
    await frame();
    check();
    if (!expected(toggle, initial.autoConnectOnLaunch) || !expected(other, !initial.desktopPetEnabled))
      return 'stale reply replaced a newer edit';
    if (performance.now() - start > 6000) return 'writes did not finish';
  } while (panel.querySelector('[aria-busy="true"]') || performance.now() - start < 1250);
  if (document.activeElement !== toggle) return 'focus lost';
  const saved = (await api.getSnapshot()).features;
  if (
    saved.autoConnectOnLaunch !== initial.autoConnectOnLaunch ||
    saved.desktopPetEnabled === initial.desktopPetEnabled
  )
    return 'saved values disagree';
  other.click();
  do {
    await frame();
    check();
  } while (other.hasAttribute('aria-busy'));
  return (await api.getSnapshot()).features.desktopPetEnabled === initial.desktopPetEnabled;
} finally {
  release();
  replace(api);
}
