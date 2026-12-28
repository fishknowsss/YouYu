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
  easy: ['简洁视图', '选好节点后，点一下就能连接或断开。', '想看网速？点「专业视图」。', 'easy', 'easy', 'home'],
  advanced: [
    '连接概览',
    '地图显示当前节点和其他服务的出口。',
    '点地图右上角的线路数，看看各条线路用在哪。',
    'home',
    'advanced',
    'home'
  ],
  nodes: [
    '选一个合适的节点',
    '可以按地区找节点，也可以只看收藏。',
    '点「网格视图」，试试单独测一个节点的带宽。',
    'nodes',
    'advanced',
    'nodes'
  ],
  connections: [
    '哪些应用在用代理？',
    '列表里能看到应用正在访问的网站和所用线路。',
    '点一个域名，看看它为什么走这条线路。',
    'connections',
    'advanced',
    'connections'
  ],
  test: [
    '检查网站能否访问',
    '查看网站能否连通、用了多久。',
    '点“测全部”，再选中一行查看线路。',
    'test',
    'advanced',
    'test'
  ],
  petPreview: [
    '桌宠的 24 种动作',
    '从挥手到打盹，小鱿鱼会随操作改变姿势。',
    '点一个动作，看看它的反应。',
    'pet',
    'advanced',
    'petPreview'
  ],
  settings: [
    '按自己的习惯设置',
    '在「网络」里选平滑或立即切换节点。',
    '在「高级」里选自动节点的优先地区。',
    'settings',
    'advanced',
    'settings'
  ]
};
const operations = {
  connect: ['已连接', '回到首页查看当前节点，或在“测试”里检查网站。'],
  stop: ['代理已停止', '再次连接会保留你的节点和模式选择。'],
  select: ['已切换节点', '回到首页可以看到新节点的延迟。'],
  speed: ['测速结果', '点击数值可以重新测速。'],
  auto: ['自动节点', '你也可以随时手动选择节点。'],
  rule: ['规则模式', '根据访问目标选择直连或代理。'],
  global: ['全局模式', '已接管的流量通过代理。'],
  direct: ['直连模式', '直接访问目标。'],
  repair: ['网络修复', '应用会检查当前连接，保留你手动更改的系统代理设置。'],
  test: ['连通性测试', '点开一行，可以查看各阶段的耗时。'],
  connections: ['已更新连接', '按域名或应用名搜索连接。'],
  favorite: ['已更新收藏', '星标收藏的节点会在列表和托盘菜单中置顶。'],
  settings: ['已保存设置', '这里的修改只在演示中生效。'],
  subscription: ['更新订阅', '在应用中重新获取最新的节点列表。'],
  diagnostics: ['导出诊断', '在桌面应用里可以保存报告，分享前可取消勾选「包含连接详情」。'],
  update: ['检查更新', '有新版本时，可在「设置」里下载安装。']
};
let current = 'advanced';
let frame;
let ready = false;
let timeout;
let running = true;
const screenshotsRev = preview?.dataset.screenshotsV || '';
function sceneImage(slug) {
  return `screenshots/mac/${slug}-${getTheme()}.webp${screenshotsRev ? `?v=${screenshotsRev}` : ''}`;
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
    image.alt = `YouYu ${document.querySelector(`[data-scene="${key}"]`).textContent}界面预览`;
    describe(...scene.slice(0, 3));
  }
  if (ready) fitDemo();
}
let lastStageWidth = 0;
function fitDemo() {
  if (!frame) return;
  const width = stage.clientWidth;
  if (width <= 0) return;
  lastStageWidth = width;
  const scale = Math.max(0.1, width / 900);
  frame.style.transform = `scale(${scale})`;
  // Match the scaled 900x600 demo frame exactly without adding dead space on narrow screens.
  stage.style.blockSize = `${Math.round(600 * scale)}px`;
  if (ready) viewport.scrollLeft = current === 'easy' ? Math.max(0, (stage.clientWidth - viewport.clientWidth) / 2) : 0;
}
new ResizeObserver(() => {
  const width = stage.clientWidth;
  if (width > 0 && width !== lastStageWidth) {
    fitDemo();
  }
  positionSceneThumb(true);
}).observe(stage);
if (scenesBar) new ResizeObserver(() => positionSceneThumb(true)).observe(scenesBar);

const zoom = document.querySelector('.tour-mobile-hint');
zoom.hidden = false;
zoom.addEventListener('click', () => {
  const large = stage.classList.toggle('zoomed');
  zoom.setAttribute('aria-pressed', String(large));
  zoom.textContent = large ? '还原' : '放大';
  fitDemo();
});

function selectScene(key) {
  if (key !== current && ready && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
    frame.getAnimations().forEach((a) => a.cancel());
    frame.animate(
      [
        { opacity: 0.76, translate: '0 4px' },
        { opacity: 1, translate: 'none' }
      ],
      { duration: 260, easing: 'ease-out' }
    );
  }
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
  lastStageWidth = 0;
  stage.classList.remove('is-interactive', 'is-loading');
  stage.style.removeProperty('block-size');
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
  frame.title = 'YouYu 交互演示';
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
    !['ready', 'scene', 'operation', 'runtime'].includes(event.data.type)
  )
    return;
  if (event.data.type === 'runtime') {
    running = event.data.running;
    disposePet?.setRunning(running);
    return;
  }
  if (event.data.type === 'ready') {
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
    return;
  }
  const { key } = event.data;
  if (event.data.type === 'scene') {
    if (Object.hasOwn(scenes, key)) markScene(key);
  } else if (event.data.type === 'operation') {
    if (Object.hasOwn(operations, key)) describe(...operations[key]);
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
    petStatus.textContent = '拖动小鱿鱼，试试把它放在屏幕边缘。';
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
