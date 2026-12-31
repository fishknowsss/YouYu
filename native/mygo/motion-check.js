// A display-cadence probe for the isolated native window. It does not invoke
// connection, subscription, settings, system proxy or TUN actions.
const select = (selector, root = document) => {
  const found = root.querySelector(selector);
  if (!found) throw new Error('Missing motion target: ' + selector);
  return found;
};
const frame = () => new Promise((resolve) => requestAnimationFrame(resolve));
const startedAt = performance.now();
const rounded = (value) => Math.round(value * 10) / 10;
const box = (el) => {
  const rect = el.getBoundingClientRect();
  return [rect.left, rect.top, rect.width, rect.height].map(rounded);
};
const same = (a, b) => a.every((value, index) => Math.abs(value - b[index]) <= 0.5);
async function record(milliseconds, sample, trigger) {
  const start = await frame();
  const samples = [{ time: 0, ...sample() }];
  trigger?.();
  while (samples.at(-1).time < milliseconds) {
    const time = (await frame()) - start;
    samples.push({ time, ...sample() });
  }
  return samples;
}
function cadence(frames) {
  const gaps = frames
    .slice(1)
    .map((current, i) => current.time - frames[i].time)
    .sort((a, b) => a - b);
  return {
    frames: frames.length,
    median: rounded(gaps[Math.floor(gaps.length * 0.5)]),
    p95: rounded(gaps[Math.floor(gaps.length * 0.95)]),
    max: rounded(gaps.at(-1)),
    gapsOver34: gaps.filter((ms) => ms > 34).length
  };
}

const findings = [];
const reduce = matchMedia('(prefers-reduced-motion: reduce)').matches;
window.__youyuFrameProbeStep = 'baseline';
const output = { baseline: cadence(await record(320, () => ({}))), modes: [], segments: [], navigation: [] };
const mode = select('.mac-mode-button');
const getFrameLayout = () => {
  const chrome = mode.getBoundingClientRect();
  const banner = document.querySelector('.user-notice-layer.main .user-notice-banner')?.getBoundingClientRect();
  const main = select('.main-surface');
  const professional = !!document.querySelector('.advanced-shell');
  const drop = document.querySelector('.ink-head');
  const rect = drop?.getBoundingClientRect();
  const ink =
    rect && rect.width > 2 && Number(getComputedStyle(drop).opacity) > 0.5
      ? [rect.left + rect.width / 2 - innerWidth / 2, rect.top + rect.height / 2 - innerHeight / 2].map(rounded)
      : undefined;
  return {
    mode: professional ? 'advanced' : 'easy',
    ink,
    mask: getComputedStyle(select('.app-shell')).clipPath,
    view: [innerWidth, innerHeight],
    chrome: [innerWidth - chrome.right, chrome.top, chrome.width, chrome.height].map(rounded),
    banner: banner && [innerWidth - banner.right, banner.top, banner.width, banner.height].map(rounded),
    main: box(main),
    sidebar: professional ? box(select('.sidebar')) : undefined,
    connection: professional ? box(select('.connection-card')) : undefined,
    phase: document.documentElement.dataset.youyuTransition || '',
    labels: [...mode.querySelectorAll('span')].map((label) => Number(getComputedStyle(label).opacity)),
    opacity: Number(getComputedStyle(main).opacity),
    fish: professional ? undefined : Number(getComputedStyle(select('.easy-power-button')).opacity)
  };
};
for (const next of ['easy', 'advanced', 'easy', 'advanced']) {
  window.__youyuFrameProbeStep = 'window-' + next;
  const samples = await record(1030, getFrameLayout, () => mode.click());
  const first = samples[0],
    last = samples.at(-1);
  const pro = samples.filter((current) => current.mode === 'advanced' && current.mode !== first.mode);
  const firstPro = pro[0];
  const viewportChanges = samples.filter((value, index) => index && !same(value.view, samples[index - 1].view));
  if (last.mode !== next || last.phase) findings.push('mode did not settle: ' + next);
  if (samples.some((row) => !same(row.chrome, first.chrome) || (row.banner && !same(row.banner, first.banner))))
    findings.push('chrome moved relative to window: ' + next);
  if (samples.some((row) => row.opacity < 0.99)) findings.push('main surface faded: ' + next);
  if (
    firstPro &&
    pro.some(
      (row) =>
        !same(row.main, firstPro.main) ||
        !same(row.connection, firstPro.connection) ||
        !same(row.sidebar, firstPro.sidebar)
    )
  )
    findings.push('professional layout shifted after first frame');
  const firstResize = viewportChanges[0];
  if (firstResize && firstResize.fish != null && firstResize.fish > 0.18)
    findings.push('fish visible during resize: ' + next);
  if (next === 'easy' && !(last.fish > 0.98)) findings.push('fish not restored after collapse');
  const labelCrossfade = samples.some((row) => row.labels.every((opacity) => opacity > 0.05 && opacity < 0.95));
  if (!reduce && !labelCrossfade) findings.push('mode label did not crossfade: ' + next);
  const flight = samples.filter((row) => row.phase === next && row.ink);
  const revealSteps = new Set(samples.filter((row) => row.phase === next).map((row) => row.mask)).size;
  if (last.mask !== 'none' || (!reduce && revealSteps < 4)) findings.push('workspace reveal skipped or stuck: ' + next);
  if (!reduce && (flight.length < 4 || last.ink)) findings.push('ink flight missing or stuck: ' + next);
  const sign = next === 'easy' ? 1 : -1;
  const backtrack = [0, 1].map((axis) =>
    rounded(Math.max(0, ...flight.slice(1).map((row, i) => sign * (flight[i].ink[axis] - row.ink[axis]))))
  );
  output.modes.push({
    to: next,
    ...cadence(samples),
    viewportChanges: viewportChanges.length,
    labelCrossfade,
    inkFrames: flight.length,
    revealSteps,
    backtrack
  });
}
if (!reduce) {
  const original = getFrameLayout();
  for (const delay of [54, 242]) {
    window.__youyuFrameProbeStep = 'reverse-' + delay;
    await record(delay, getFrameLayout, () => mode.click());
    const end = (await record(990, getFrameLayout, () => mode.click())).at(-1);
    if (end.phase || end.ink || end.mask !== 'none' || end.mode !== original.mode || !same(original.view, end.view))
      findings.push('mode reversal left a partial window at ' + delay + ' ms');
  }
}
const banner = document.querySelector('.user-notice-layer.main .user-notice-confirm');
if (banner) {
  banner.click();
  await frame();
  await frame();
}

const strip = select('.mode-strip');
const power = select('.connection-actions .power-button');
const buttons = [...strip.querySelectorAll('button')];
const across = () => {
  const surface = select('.mac-material', strip);
  const style = getComputedStyle(surface);
  const left = box(surface)[0];
  return {
    x: left,
    width: box(surface)[2],
    strip: box(strip),
    power: box(power),
    text: power.textContent.trim(),
    active: buttons.findIndex((b) => b.getAttribute('aria-pressed') === 'true'),
    ripple: getComputedStyle(
      buttons.find((b) => b.classList.contains('active')),
      '::before'
    ).content,
    on: style.visibility === 'visible' && Number(style.opacity) > 0.99
  };
};
for (const index of [0, 1, 2, 0, 2, 1, 0]) {
  if (across().active === index) continue;
  window.__youyuFrameProbeStep = 'segment-' + index;
  const rows = await record(380, across, () => buttons[index].click());
  const first = rows[0],
    last = rows.at(-1);
  const moves = new Set(rows.map((row) => row.x)).size;
  const low = Math.min(first.x, last.x),
    high = Math.max(first.x, last.x);
  const target = buttons[index].getBoundingClientRect().left;
  if (last.active !== index || Math.abs(last.x - target) > 2) findings.push('segment did not align: ' + index);
  if (!reduce && moves < 5) findings.push('segment snapped without intermediate frames: ' + index);
  if (
    rows.some(
      (row) =>
        !same(row.strip, first.strip) ||
        !same(row.power, first.power) ||
        row.text !== first.text ||
        Math.abs(row.width - first.width) > 0.5 ||
        !row.on ||
        row.ripple !== 'none' ||
        row.x < low - 0.5 ||
        row.x > high + 0.5
    )
  )
    findings.push('segment flashed, overshot, rescaled or shifted the power row: ' + index);
  output.segments.push({ to: buttons[index].textContent.trim(), ...cadence(rows), positions: moves });
}

const nav = select('.nav-list');
const navButtons = [...nav.querySelectorAll('button')];
if (navButtons.length !== 7) findings.push('expected 7 sidebar navigation items, got ' + navButtons.length);
const readNavigation = () => {
  const plate = select('.mac-material', nav);
  const style = getComputedStyle(plate);
  return {
    active: navButtons.findIndex((button) => button.getAttribute('aria-current') === 'page'),
    y: box(plate)[1],
    rail: box(nav),
    workspace: box(select('.main-surface')),
    chrome: box(mode),
    title: document.querySelector('.workspace-header h1')?.textContent,
    visible: style.visibility === 'visible' && Number(style.opacity) > 0.99
  };
};
for (const [index, title] of [
  [1, '节点'],
  [2, '测试'],
  [3, '流量'],
  [4, '连接'],
  [5, '桌宠预览'],
  [6, '设置'],
  [0, '控制台']
]) {
  window.__youyuFrameProbeStep = 'navigation-' + title;
  if (index === 5) {
    const hover = await record(160, readNavigation, () => navButtons[index].focus());
    output.petFocus = cadence(hover);
    if (document.activeElement !== navButtons[index] || hover.some((row) => row.active !== 4 || !row.visible))
      findings.push('pet preview focus changed the active page');
  }
  const rows = await record(320, readNavigation, () => navButtons[index].click());
  const first = rows[0],
    last = rows.at(-1);
  const positions = new Set(rows.map((row) => row.y)).size;
  if (
    last.active !== index ||
    last.title !== title ||
    Math.abs(last.y - box(navButtons[index])[1]) > 2 ||
    (!reduce && positions < 5) ||
    rows.some(
      (row) =>
        !row.title ||
        !row.visible ||
        !same(row.rail, first.rail) ||
        !same(row.workspace, first.workspace) ||
        !same(row.chrome, first.chrome)
    )
  )
    findings.push('sidebar selection did not settle or shifted the frame: ' + title);
  output.navigation.push({ to: title, ...cadence(rows), positions });
}

const viewport = select('.main-surface').getBoundingClientRect();
const fits = (selector) => {
  const bounds = select(selector).getBoundingClientRect();
  return (
    bounds.top >= viewport.top - 1 &&
    bounds.bottom <= viewport.bottom + 1 &&
    bounds.left >= viewport.left - 1 &&
    bounds.right <= viewport.right + 1
  );
};
const noOverflow = (selector) => {
  const element = select(selector);
  return element.scrollHeight <= element.clientHeight + 2 && element.scrollWidth <= element.clientWidth + 2;
};
if (
  ![
    '.connection-card',
    '.route-map-panel',
    '.network-info-panel',
    '.runtime-panel',
    '.pro-utility-bar',
    '.pro-utility-trigger.is-diagnostics'
  ].every(fits) ||
  ![
    '.advanced-board',
    '.route-map-panel',
    '.network-info-panel',
    '.runtime-panel',
    '.runtime-traffic-section',
    '.runtime-nodes-section'
  ].every(noOverflow)
)
  findings.push('home content exceeded the native viewport');

window.__youyuFrameProbeStep = 'pet-and-settings';
navButtons[5].click();
await frame();
await frame();
const pets = [...document.querySelectorAll('.pet-preview-card')];
if (
  pets.length !== 24 ||
  !fits('.pet-preview-grid') ||
  !noOverflow('.pet-preview-grid') ||
  new Set(pets.map((pet) => box(pet)[0])).size !== 6 ||
  new Set(pets.map((pet) => box(pet)[1])).size !== 4
)
  findings.push('pet preview did not render a 6x4 single-screen grid');
if (
  pets[0].getAttribute('aria-pressed') !== 'true' ||
  !!pets[0].querySelector('.pet-sprite-static') !== (reduce || document.hidden)
)
  findings.push('first pet pose did not auto-play by default');
pets.at(-1).click();
await frame();
if (
  pets.at(-1).getAttribute('aria-pressed') !== 'true' ||
  !!pets.at(-1).querySelector('.pet-sprite-static') !== (reduce || document.hidden)
)
  findings.push('last pet pose did not switch active animation');

navButtons[6].click();
await frame();
await frame();
const settingsTabs = [...document.querySelectorAll('.settings-tabs button[role="tab"]')];
const tabLabels = settingsTabs.slice(0, 3).map((tab) => tab.textContent.trim());
if (tabLabels.join(',') !== '常规,订阅,网络') {
  findings.push('unexpected settings tabs: ' + tabLabels.join(','));
} else {
  settingsTabs[0].click();
  await frame();
  await frame();
  if (
    !['.settings-panel', '.settings-tabs', '.settings-general-tab', '.settings-update-footer'].every(fits) ||
    !['.settings-panel', '.settings-tab-body'].every(noOverflow)
  )
    findings.push('settings general tab exceeded the native viewport');

  settingsTabs[1].click();
  await frame();
  await frame();
  const subPanel = select('.settings-panel');
  if (
    !['.settings-panel', '.settings-tab-body', '.settings-subscription-tab'].every(fits) ||
    subPanel.scrollWidth > subPanel.clientWidth + 2
  )
    findings.push('settings subscription tab exceeded the native viewport');

  settingsTabs[2].click();
  await frame();
  await frame();
  if (
    !['.settings-panel', '.settings-network-tab', '.settings-diagnostics-bar'].every(fits) ||
    !['.settings-panel', '.settings-tab-body'].every(noOverflow)
  )
    findings.push('settings network tab exceeded the native viewport');

  settingsTabs[0].click();
  await frame();
  await frame();
}

return { ...output, findings, reducedMotion: reduce, durationMs: rounded(performance.now() - startedAt) };
