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
  easy: ['简洁视图', '选好节点后，点一下就能连接或断开。', '点「专业视图」查看实时网速。', 'easy', 'easy', 'home'],
  advanced: [
    '连接概览',
    '飞机沿着线路往返。同一条线路上，去程和回程可以各有一架飞机。',
    '点地图右上角的线路数，查看各服务的出口。',
    'home',
    'advanced',
    'home'
  ],
  nodes: [
    '选一个合适的节点',
    '按地区筛选后，可以只测这些节点，再按延迟排序。',
    '点「网格视图」，试试单独测一个节点的带宽。',
    'nodes',
    'advanced',
    'nodes'
  ],
  connections: [
    '哪些应用在用代理？',
    '点列名排序，展开一条连接可以查看目标 IP、命中规则和出口节点。',
    '试试搜索应用名，单独断开一条连接。',
    'connections',
    'advanced',
    'connections'
  ],
  traffic: [
    '按应用查流量',
    '点一天，再选一个小时，看看哪些应用在用代理。',
    '选中 Codex，可以看到它访问的域名和各自的上传量。',
    'traffic',
    'advanced',
    'traffic'
  ],
  test: [
    '检查网站能否访问',
    '同一个节点，访问不同网站的速度也会不同。',
    '点「测全部」，展开结果看耗时和实际出口。',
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
    '网络与分流',
    '在「网络」里选「平滑」，换节点时可保留现有连接。',
    '在「高级」里选自动节点的优先地区。',
    'settings',
    'advanced',
    'settings'
  ]
};
const operations = {
  connect: ['已连接', '回到首页查看当前节点，或在「测试」里检查网站。'],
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
    document
      .querySelector('.tour-description')
      .animate([{ opacity: 0.45 }, { opacity: 1 }], { duration: 240, easing: 'cubic-bezier(.22,1,.36,1)' });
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
  if (ready && stage.classList.contains('zoomed'))
    viewport.scrollLeft = current === 'easy' ? Math.max(0, (stage.clientWidth - viewport.clientWidth) / 2) : 0;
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
for (const link of document.querySelectorAll('[data-try]')) {
  link.addEventListener('click', () => selectScene(link.dataset.try));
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
  url.searchParams.set('tab', 'network');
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
async function releasePet(pickup, menuPoint) {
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
    if (pickup?.cancelled) return;
    document.body.append(host);
    disposePet = petModule.mountPet(host, {
      running,
      origin: { x: rect.left + rect.width / 2, y: rect.top + rect.height / 2 },
      menuPoint,
      onReturn: returnPet
    });
    if (pickup) {
      disposePet.moveFromStage(pickup.dx, pickup.dy);
      if (pickup.ended) disposePet.dropFromStage();
    }
    petButton.textContent = '收回桌宠';
    petButton.setAttribute('aria-pressed', 'true');
    petStatus.hidden = false;
    petStatus.classList.remove('is-error');
    petStatus.textContent = '小鱿鱼已移到网页上。';
    document.querySelector('.pet-stage').classList.add('pet-away');
  } catch {
    host?.remove();
    petStatus.hidden = false;
    petStatus.classList.add('is-error');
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
let pickup;
petCharacter.addEventListener('dblclick', (event) => {
  event.preventDefault();
  if (!disposePet && !petLoading) void releasePet();
});
petCharacter.addEventListener('pointerdown', (event) => {
  if (event.button !== 0 || !event.isPrimary || petLoading || disposePet) return;
  pickup = { id: event.pointerId, x: event.clientX, y: event.clientY, dx: 0, dy: 0 };
  petCharacter.setPointerCapture(event.pointerId);
});
petCharacter.addEventListener('pointermove', (event) => {
  if (pickup?.id !== event.pointerId) return;
  pickup.dx = event.clientX - pickup.x;
  pickup.dy = event.clientY - pickup.y;
  if (!pickup.dragging) {
    if (Math.hypot(pickup.dx, pickup.dy) < 4) return;
    pickup.dragging = true;
    void releasePet(pickup);
  } else {
    disposePet?.moveFromStage(pickup.dx, pickup.dy);
  }
});
function finishPickup(event) {
  if (!pickup || (event.pointerId !== undefined && event.pointerId !== pickup.id)) return;
  pickup.ended = true;
  pickup.cancelled = event.type === 'pointercancel' || event.type === 'blur';
  if (pickup.dragging) disposePet?.dropFromStage();
  pickup = undefined;
}
for (const type of ['pointerup', 'pointercancel', 'lostpointercapture']) {
  petCharacter.addEventListener(type, finishPickup);
}
window.addEventListener('blur', finishPickup);
petCharacter.addEventListener('contextmenu', (event) => {
  event.preventDefault();
  if (!disposePet && !petLoading) void releasePet(undefined, { x: event.clientX, y: event.clientY });
});

const pace = document.querySelector('.pace-example');
if (pace) {
  const range = pace.querySelector('input');
  const amount = pace.querySelector('b');
  const status = pace.querySelector('strong');
  function previewPace() {
    const daily = range.valueAsNumber;
    amount.textContent = daily + ' GB';
    [status.dataset.level, status.textContent] =
      daily >= 8 ? ['low', '预计不足'] : daily > 4.8 ? ['fast', '节奏偏快'] : ['ok', '余量充裕'];
    range.setAttribute('aria-valuetext', amount.textContent + '，' + status.textContent);
  }
  range.addEventListener('input', previewPace);
  previewPace();
  pace.hidden = false;
}

const lessMotion = matchMedia('(prefers-reduced-motion: reduce)');
for (const film of document.querySelectorAll('.guide-film video')) {
  const toggle = film.nextElementSibling;
  let visible = false,
    manual = null;
  function controls() {
    const label = film.paused ? '播放演示' : '暂停演示';
    toggle.setAttribute('aria-label', label);
    toggle.title = label;
    toggle.querySelector('path').setAttribute('d', film.paused ? 'M6 4l10 6-10 6Z' : 'M7 5v10m6-10v10');
  }
  function sync() {
    const theme = getTheme();
    const src = film.dataset[theme];
    if (visible) film.poster = theme === 'dark' ? film.dataset.posterDark : film.dataset.posterLight;
    if (!visible || document.hidden || !(manual ?? !lessMotion.matches)) {
      film.pause();
      return;
    }
    if (film.getAttribute('src') !== src) film.src = src;
    film.play().catch(controls);
  }
  toggle.addEventListener('click', () => {
    manual = film.paused;
    sync();
  });
  film.addEventListener('play', controls);
  film.addEventListener('pause', controls);
  new IntersectionObserver(
    ([entry]) => {
      visible = entry.isIntersecting && entry.intersectionRatio >= 0.25;
      sync();
    },
    { threshold: [0, 0.25] }
  ).observe(film);
  document.addEventListener('youyu:theme-change', sync);
  document.addEventListener('visibilitychange', sync);
  lessMotion.addEventListener('change', () => {
    manual = null;
    sync();
  });
  controls();
  toggle.hidden = false;
}
