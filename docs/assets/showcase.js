const preview = document.querySelector('.hero-preview');
const stage = document.querySelector('#demo-stage');
const viewport = document.querySelector('.tour-viewport');
const start = document.querySelector('#demo-start');
const status = document.querySelector('#demo-status');
const image = document.querySelector('#tour-image');
const title = document.querySelector('#tour-title');
const description = document.querySelector('#tour-description');
const prompt = document.querySelector('#tour-prompt');
const scenesBar = document.querySelector('.tour-scenes');
const sceneButtons = [...document.querySelectorAll('[data-scene]')];
const getTheme = () =>
  document.documentElement.dataset.theme === 'dark' ||
  (!document.documentElement.dataset.theme && window.matchMedia('(prefers-color-scheme: dark)').matches)
    ? 'dark'
    : 'light';

// Create a continuous sliding liquid-glass pill thumb inside .tour-scenes.
let scenesThumb;
if (scenesBar) {
  scenesThumb = document.createElement('span');
  scenesThumb.className = 'tour-scenes-thumb';
  scenesThumb.setAttribute('aria-hidden', 'true');
  scenesBar.prepend(scenesThumb);
}

function positionSceneThumb(instant = false) {
  if (!scenesThumb || !scenesBar) return;
  const active = scenesBar.querySelector('[data-scene][aria-pressed="true"]');
  if (!active || active.offsetWidth === 0) return;
  scenesThumb.style.transition = instant ? 'none' : '';
  scenesThumb.style.width = `${active.offsetWidth}px`;
  scenesThumb.style.height = `${active.offsetHeight}px`;
  scenesThumb.style.transform = `translate3d(${active.offsetLeft}px, ${active.offsetTop}px, 0)`;
  scenesThumb.dataset.ready = 'true';
}

const scenes = {
  easy: [
    '日常，只需一个按钮',
    '紧凑 380×420 小窗居中呈现，打开即连，用完即停；切换专业模式一镜到底无缝展开。',
    '点击中央小鱿鱼体验连接，或点右上角进入专业模式。',
    'easy',
    'easy',
    'home'
  ],
  advanced: [
    '需要调整时，看得更清楚',
    '当前节点、延迟、代理模式、运行数据与错误诊断，全部汇聚在同一控制台。',
    '试试切换规则 / 全局 / 直连，或点击右上角顺滑切回小白模式。',
    'home',
    'advanced',
    'home'
  ],
  nodes: [
    '按延迟排序，一眼选最快',
    '支持默认 / 按延迟排序，自动标注最快可用节点，单项测速与带宽速测一应俱全。',
    '试试切换“按延迟”或点“带宽”体验真实节点交互。',
    'nodes',
    'advanced',
    'nodes'
  ],
  test: [
    '15 项服务，单屏直出结果',
    '涵盖 Steam、AI 服务与 t.co 短链，集中查看耗时、出口 IP 与实际策略链。',
    '点击“测全部”或单项“重测”，查看底部详情栏。',
    'test',
    'advanced',
    'test'
  ],
  settings: [
    '横向分段滑块，清晰顺手',
    '订阅、规则来源、后台刷新与 TUN 虚拟网卡集中管理，导出诊断与签名更新也在本页。',
    '试试滑动规则来源、刷新周期或 TUN 开关。',
    'settings',
    'advanced',
    'settings'
  ]
};
const operations = {
  connect: ['连接已启动', '当前节点、流量和连接状态会随启动结果实时更新，下方桌宠也会同步开心回应。'],
  stop: ['代理已停止', '日常用完即可停止；节点与模式选择都会自动保留。'],
  select: ['当前节点已切换', '首页与菜单栏会实时同步所选节点与延迟。'],
  speed: ['节点延迟与带宽测速', '这里使用固定示例结果；安装版会通过实际网络测速。'],
  auto: ['交给自动选择', '可以按策略自动选点，也可以随时回到手动选择。'],
  rule: ['按访问目标分流', '规则模式根据智能或机场规则决定代理或直连，适合日常使用。'],
  global: ['统一使用代理', '全局模式让全部流量经过选定的代理节点。'],
  direct: ['直接访问目标', '直连模式不经过代理节点。'],
  repair: ['清理网络设置', '安装版会停止代理并清理相关残留，帮助恢复网络。'],
  subscription: ['刷新订阅与节点', '安装版会根据订阅内容更新节点，演示使用示例节点。'],
  diagnostics: ['导出诊断，方便排查', '安装版会保存脱敏诊断文件；网页只演示操作反馈。'],
  update: ['在软件内检查更新', 'macOS 使用 Ed25519 签名独立更新源，一键校验安装。'],
  petPreview: ['24 种桌宠状态画廊', '选中任意卡片自动播放动态；向下滚动到桌宠区，还可以把小鱿鱼请出来玩。']
};
let current = 'advanced';
let frame;
let ready = false;
let timeout;
let running = true;
function sceneImage(slug) {
  return `screenshots/mac/${slug}-${getTheme()}.webp`;
}
function describe(headline, copy, next = '') {
  const changed = title.textContent !== headline;
  title.textContent = headline;
  description.textContent = copy;
  prompt.textContent = next;
  if (changed && !matchMedia('(prefers-reduced-motion: reduce)').matches && !document.hidden) {
    document
      .querySelector('.tour-description')
      .getAnimations()
      .forEach((animation) => animation.cancel());
    document.querySelector('.tour-description').animate(
      [
        { opacity: 0.35, transform: 'translateY(4px)' },
        { opacity: 1, transform: 'none' }
      ],
      { duration: 240, easing: 'cubic-bezier(.22,1,.36,1)' }
    );
  }
}
function markScene(key, instantThumb = false) {
  current = key;
  sceneButtons.forEach((button) => button.setAttribute('aria-pressed', String(button.dataset.scene === key)));
  positionSceneThumb(instantThumb);
  const scene = scenes[key];
  if (scene) {
    image.src = sceneImage(scene[3]);
    image.alt = `YouYu ${document.querySelector(`[data-scene="${key}"]`).textContent}实际界面`;
    describe(...scene.slice(0, 3));
  }
  if (ready) fitDemo();
}
function fitDemo() {
  if (!frame) return;
  frame.style.transform = `scale(${stage.clientWidth / 900})`;
  if (ready) viewport.scrollLeft = current === 'easy' ? Math.max(0, (stage.clientWidth - viewport.clientWidth) / 2) : 0;
}
new ResizeObserver(() => {
  fitDemo();
  positionSceneThumb(true);
}).observe(stage);
if (scenesBar) new ResizeObserver(() => positionSceneThumb(true)).observe(scenesBar);

function selectScene(key) {
  markScene(key);
  if (ready) {
    frame.contentWindow.postMessage(
      { source: 'youyu-site', type: 'scene', mode: scenes[key][4], page: scenes[key][5] },
      location.origin
    );
  } else {
    loadDemo();
  }
}
sceneButtons.forEach((button) => {
  button.addEventListener('click', () => selectScene(button.dataset.scene));
});
if (scenesBar) {
  scenesBar.hidden = false;
  requestAnimationFrame(() => positionSceneThumb(true));
}
document.querySelector('.preview-link')?.addEventListener('click', () => {
  const mode = document.querySelector('[data-mode][aria-pressed="true"]')?.dataset.mode || 'advanced';
  selectScene(mode);
});
function syncDemoTheme() {
  const theme = getTheme();
  if (!ready && scenes[current]) image.src = sceneImage(scenes[current][3]);
  if (frame?.contentWindow) {
    frame.contentWindow.postMessage({ source: 'youyu-site', type: 'theme', theme }, location.origin);
  }
}
document.addEventListener('youyu:theme-change', syncDemoTheme);

function resetDemo() {
  clearTimeout(timeout);
  frame?.remove();
  frame = undefined;
  ready = false;
  stage.classList.remove('is-interactive', 'is-loading');
  stage.removeAttribute('aria-busy');
  start.hidden = false;
  start.disabled = false;
  status.hidden = true;
}
function loadDemo() {
  if (frame) return;
  start.hidden = true;
  start.disabled = true;
  status.hidden = false;
  stage.classList.add('is-loading');
  stage.setAttribute('aria-busy', 'true');
  frame = document.createElement('iframe');
  frame.title = 'YouYu macOS 液态玻璃软件交互演示';
  frame.setAttribute('sandbox', 'allow-scripts allow-same-origin');
  frame.referrerPolicy = 'no-referrer';
  const url = new URL(start.dataset.demoSrc, location.href);
  url.searchParams.set('mode', scenes[current][4]);
  url.searchParams.set('page', scenes[current][5]);
  url.searchParams.set('theme', getTheme());
  frame.src = url.href;
  frame.className = 'demo-frame';
  frame.hidden = true;
  stage.append(frame);
  fitDemo();
  timeout = setTimeout(() => {
    if (ready) return;
    resetDemo();
    describe('演示暂时无法加载', '可以稍后重试，也可以继续浏览界面与下载。');
  }, 12000);
}
start.addEventListener('click', loadDemo);
if ('IntersectionObserver' in window) {
  const observer = new IntersectionObserver(
    ([entry]) => {
      if (!entry.isIntersecting) return;
      observer.disconnect();
      loadDemo();
    },
    { rootMargin: '260px 0px' }
  );
  observer.observe(document.querySelector('.tour-window'));
} else loadDemo();
window.addEventListener('message', (event) => {
  if (
    !frame ||
    event.source !== frame.contentWindow ||
    event.origin !== location.origin ||
    event.data?.source !== 'youyu-demo' ||
    !['feature', 'runtime'].includes(event.data.type)
  )
    return;
  if (event.data.type === 'runtime') {
    running = event.data.running;
    disposePet?.setRunning(running);
    return;
  }
  const { key } = event.data;
  if (key === 'ready') {
    ready = true;
    clearTimeout(timeout);
    frame.hidden = false;
    stage.classList.add('is-interactive');
    stage.classList.remove('is-loading');
    stage.removeAttribute('aria-busy');
    start.hidden = true;
    status.hidden = true;
    syncDemoTheme();
    selectScene(current);
  } else if (Object.hasOwn(scenes, key)) {
    markScene(key);
  } else if (Object.hasOwn(operations, key)) {
    describe(...operations[key]);
  }
});

let petModule;
let disposePet;
let petLoading = false;
const petButton = document.querySelector('[data-release-pet]');
const petStatus = document.querySelector('.pet-status');
function returnPet() {
  disposePet?.();
  disposePet = undefined;
  petButton.textContent = '请它出来';
  petButton.setAttribute('aria-pressed', 'false');
  petButton.focus({ preventScroll: true });
  petStatus.textContent = '桌宠已回到展示区。';
  petStatus.hidden = false;
  document.querySelector('.pet-stage').classList.remove('pet-away');
}
async function releasePet() {
  if (disposePet) {
    returnPet();
    return;
  }
  if (petLoading) return;
  petLoading = true;
  petButton.disabled = true;
  let host;
  try {
    petModule ??= await import(new URL(preview.dataset.petSrc, location.href).href);
    const rect = document.querySelector('.pet-character').getBoundingClientRect();
    host = document.createElement('div');
    host.id = 'pet-layer';
    document.body.append(host);
    disposePet = petModule.mountPet(host, {
      running,
      origin: { x: rect.left - 12, y: rect.top - 12 },
      onReturn: returnPet
    });
    petButton.textContent = '收回桌宠';
    petButton.setAttribute('aria-pressed', 'true');
    petStatus.hidden = false;
    petStatus.textContent =
      '拖动到屏幕任意位置松手可原地停留，靠近四边自动吸附贴边或顶栏倒睡；右键打开菜单，Esc 顺滑收回。';
    document.querySelector('.pet-stage').classList.add('pet-away');
  } catch {
    host?.remove();
    petStatus.hidden = false;
    petStatus.textContent = '桌宠暂时无法加载，请稍后重试。';
    petModule = undefined;
  } finally {
    petLoading = false;
    petButton.disabled = false;
  }
}
petButton.hidden = false;
petButton.addEventListener('click', () => void releasePet());
const petCharacter = document.querySelector('.pet-character');
let activationTimer;
let activationPointer;
let suppressClickUntil = 0;
function cancelActivation() {
  clearTimeout(activationTimer);
  activationPointer = undefined;
}
function activatePet() {
  if (!disposePet && !petLoading) void releasePet();
}
petCharacter.addEventListener('dblclick', (event) => {
  event.preventDefault();
  cancelActivation();
  activatePet();
});
petCharacter.addEventListener('pointerdown', (event) => {
  if (event.button !== 0) return;
  cancelActivation();
  activationPointer = { x: event.clientX, y: event.clientY };
  activationTimer = setTimeout(() => {
    suppressClickUntil = performance.now() + 1000;
    cancelActivation();
    activatePet();
  }, 600);
});
petCharacter.addEventListener('pointermove', (event) => {
  if (activationPointer && Math.hypot(event.clientX - activationPointer.x, event.clientY - activationPointer.y) > 7)
    cancelActivation();
});
for (const type of ['pointerup', 'pointercancel', 'pointerleave'])
  petCharacter.addEventListener(type, cancelActivation);
petCharacter.addEventListener('contextmenu', (event) => event.preventDefault());
petCharacter.addEventListener(
  'click',
  (event) => {
    if (performance.now() < suppressClickUntil) {
      event.preventDefault();
      event.stopImmediatePropagation();
    }
  },
  true
);
