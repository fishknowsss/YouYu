// Injected only by the native development checker; never loaded by the product.
globalThis.__youyuNativeCheck = async function (expected) {
  const ensure = (condition, message) => {
    if (!condition) throw new Error(message);
  };
  const settle = () =>
    new Promise((resolve) => {
      if (document.visibilityState === 'hidden') {
        setTimeout(resolve, 24);
        return;
      }
      let done = false;
      const finish = () => {
        if (done) return;
        done = true;
        clearTimeout(fallback);
        resolve();
      };
      const fallback = setTimeout(finish, 80);
      requestAnimationFrame(() => requestAnimationFrame(finish));
    });
  const waitFor = (predicate) =>
    new Promise((resolve) => {
      if (predicate()) return resolve();
      const observer = new MutationObserver(() => {
        if (predicate()) {
          observer.disconnect();
          resolve();
        }
      });
      observer.observe(document.documentElement, {
        childList: true,
        subtree: true,
        attributes: true,
        characterData: true
      });
    });
  const ready = (selector) => waitFor(() => document.querySelector(selector));
  const selectors = {
    easy: '.easy-power-button',
    home: 'nav button',
    nodes: '.inventory-scroll, .list-panel',
    test: '.test-workspace',
    settings: '.settings-workspace',
    petPreview: '.pet-preview-card',
    pet: '.pet-sprite',
    notice: '.desktop-notice-root',
    registration: 'form'
  };
  window.__youyuCheckStep = 'selector';
  await ready(selectors[expected.page]);
  window.__youyuCheckStep = 'fonts';
  await document.fonts.ready;
  window.__youyuCheckStep = 'paint';
  await settle();
  window.__youyuCheckStep = 'bridge';
  const bridge = await window.mygo.call('Smoke.Ping');
  window.__youyuCheckStep = 'assertions';
  ensure(bridge === 'pong', 'JavaScript to Go bridge failed');
  ensure(!window.__youyuSmokeErrors?.length, `Page errors: ${window.__youyuSmokeErrors?.join('; ')}`);
  const layout = { width: innerWidth, height: innerHeight, bodyWidth: document.body.clientWidth };
  if (!['pet', 'notice'].includes(expected.page)) {
    const compact = document.documentElement.classList.contains('youyu-desktop') && expected.page === 'easy';
    ensure(
      innerWidth >= (compact ? 339 : 899) && innerHeight >= (compact ? 359 : 599),
      `Clipped CSS viewport: ${innerWidth}x${innerHeight}`
    );
    ensure(document.documentElement.scrollWidth <= innerWidth + 1, 'Horizontal page clipping');
    ensure(document.documentElement.scrollHeight <= innerHeight + 1, 'Vertical page clipping');
  }
  if (expected.page === 'easy') {
    const button = document.querySelector('.easy-power-button').getBoundingClientRect();
    ensure(Math.abs(button.x + button.width / 2 - innerWidth / 2) <= 2, 'Connection button is not centered');
    ensure(button.top >= 0 && button.bottom <= innerHeight, 'Connection button is clipped');
    layout.buttonCenter = button.x + button.width / 2;
  }
  const macWorkspace = document.documentElement.classList.contains('youyu-desktop');
  const headings = { home: '控制台', nodes: '节点', test: '测试', settings: '设置', petPreview: '桌宠预览' };
  const pageName = () => document.querySelector('h1')?.textContent;
  if (headings[expected.page]) {
    ensure(pageName() === headings[expected.page], `Wrong page: ${expected.page}`);
    ensure(document.querySelectorAll('nav button').length === 5, 'Missing navigation');
  }
  if (expected.page === 'home') {
    for (const [label, key] of [
      ['节点', 'nodes'],
      ['测试', 'test'],
      ['桌宠', 'petPreview'],
      ['设置', 'settings'],
      ['首页', 'home']
    ]) {
      [...document.querySelectorAll('nav button')].find((b) => b.textContent === label).click();
      await waitFor(() => pageName() === headings[key]);
      await settle();
    }
    const modeSwitch = macWorkspace
      ? document.querySelector('.mac-mode-button')
      : [...document.querySelectorAll('button')].find((b) => b.textContent === '返回小白');
    modeSwitch.click();
    await ready('.easy-power-button');
    await settle();
    for (const code of [
      'ArrowUp',
      'ArrowUp',
      'ArrowDown',
      'ArrowDown',
      'ArrowLeft',
      'ArrowRight',
      'ArrowLeft',
      'ArrowRight',
      'KeyB',
      'KeyA'
    ]) {
      window.dispatchEvent(new KeyboardEvent('keydown', { code, bubbles: true }));
    }
    await ready('nav button');
    await settle();
    layout.modeSwitchAndNavigation = true;
  }
  if (expected.page === 'nodes') {
    const button = [...document.querySelectorAll('button')].find(
      (b) => b.textContent.includes('香港 01') && !b.textContent.includes('测速')
    );
    ensure(button, 'Missing node');
    button.click();
    await settle();
    ensure((await window.youyu.getSnapshot()).currentNode === '香港 01', 'Mock node selection did not update');
  }
  if (expected.page === 'test') {
    const results = await window.youyu.testAllConnectivity();
    ensure(results.length === 15, 'Missing connectivity targets');
    await settle();
  }
  if (expected.page === 'petPreview') {
    const cards = [...document.querySelectorAll('.pet-preview-card')];
    ensure(cards.length === 24, 'Missing pet states');
    for (const card of cards) {
      card.click();
      await settle();
      ensure(card.getAttribute('aria-pressed') === 'true', 'Pet selection did not update');
      ensure(!card.querySelector('.pet-sprite-static'), 'Selected pet pose did not auto-play');
      ensure(
        card.querySelector('.mac-pet-name')?.textContent === card.getAttribute('aria-label'),
        'Pet card label missing'
      );
    }
    layout.petStates = cards.length;
  }
  if (['pet', 'petPreview'].includes(expected.page)) {
    const sprites = [...document.querySelectorAll('.pet-sprite')];
    const images = new Set(
      sprites.map((s) => getComputedStyle(s).backgroundImage.match(/url\(["']?(.*?)["']?\)/)?.[1])
    );
    for (const url of images) {
      ensure(url, 'Missing pet atlas URL');
      const image = new Image();
      image.src = url;
      await image.decode();
      ensure(image.naturalWidth > 0, 'Pet atlas did not decode');
    }
    layout.atlases = images.size;
  }
  if (expected.page === 'pet') {
    const sprite = document.querySelector('.pet-sprite');
    // Docked edge poses intentionally have one frame. Request an animated
    // action before asserting frame progression in the native controller.
    if (new URLSearchParams(location.search).get('native') === '1') {
      await window.youyu.wavePet();
      await waitFor(() => sprite.classList.contains('pet-sprite-wave'));
      await settle();
    }
    const first = getComputedStyle(sprite).backgroundPosition;
    await new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        observer.disconnect();
        reject(new Error('Pet animation did not advance'));
      }, 1500);
      const observer = new MutationObserver(() => {
        if (getComputedStyle(sprite).backgroundPosition !== first) {
          clearTimeout(timer);
          observer.disconnect();
          resolve();
        }
      });
      observer.observe(sprite, { attributes: true, attributeFilter: ['style', 'class'] });
    });
    layout.animationAdvanced = true;
  }
  if (expected.page === 'notice') {
    await waitFor(() => [...document.querySelectorAll('button')].some((b) => b.textContent === '知道了'));
    layout.noticeVisible = true;
  }
  ensure(!window.__youyuSmokeErrors?.length, `Interaction errors: ${window.__youyuSmokeErrors?.join('; ')}`);
  return { page: expected.page, bridge, ...layout };
};
