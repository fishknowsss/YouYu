import assert from 'node:assert/strict';

export async function checkSite(cdp, origin, waitForDemoReady) {
  const send = (method, params) => cdp.send(method, params);
  const evaluate = async (expression) => {
    const { result, exceptionDetails } = await send('Runtime.evaluate', {
      expression,
      returnByValue: true,
      awaitPromise: true
    });
    if (exceptionDetails) throw new Error(exceptionDetails.exception?.description || expression);
    return result.value;
  };
  const wait = (expression, details = "''") =>
    evaluate(`(async () => {
    const end = performance.now() + 5000;
    while (!(${expression})) {
      if (performance.now() > end) throw new Error(${JSON.stringify(expression)} + (${details}));
      await new Promise(requestAnimationFrame);
    }
  })()`);
  const visit = async (path) => {
    const loaded = cdp.once('Page.loadEventFired');
    await send('Page.navigate', { url: origin + path });
    await loaded;
  };
  const mouse = (type, x, y, buttons = 0) =>
    send('Input.dispatchMouseEvent', {
      type,
      x,
      y,
      buttons,
      button: type === 'mouseMoved' && !buttons ? 'none' : 'left',
      clickCount: type === 'mouseMoved' ? 0 : 1
    });
  const key = async (key, windowsVirtualKeyCode) => {
    for (const type of ['keyDown', 'keyUp'])
      await send('Input.dispatchKeyEvent', {
        type,
        key,
        code: key,
        text: key === 'Enter' && type === 'keyDown' ? '\r' : '',
        windowsVirtualKeyCode
      });
  };
  await send('Page.enable');
  await send('Emulation.setDeviceMetricsOverride', { width: 900, height: 600, deviceScaleFactor: 1, mobile: false });
  for (const theme of ['light', 'dark']) {
    await visit('/demo/index.html?mode=advanced&page=home&theme=' + theme);
    await waitForDemoReady(cdp, { mode: 'advanced' });
    const active = 'document.querySelector(\'.nav-list [aria-current="page"]\')';
    const { x, y, width, height } = await evaluate(active + '.getBoundingClientRect().toJSON()');
    await mouse('mouseMoved', x + width / 2, y + height / 2);
    await wait(active + '.matches(":hover")');
    await evaluate(
      `Promise.allSettled(${active}.getAnimations().filter(a=>Number.isFinite(a.effect.getComputedTiming().endTime)).map(a=>a.finished))`
    );
    const shot = await send('Page.captureScreenshot', { format: 'png', clip: { x, y, width, height, scale: 1 } });
    const ratio = await evaluate(`(async()=>{
      const img=new Image();
      img.src="data:image/png;base64,${shot.data}";
      await img.decode();
      const ctx=document.createElement('canvas').getContext('2d');
      ctx.canvas.width=img.width; ctx.canvas.height=img.height;
      ctx.drawImage(img,0,0);
      const l = (x,y) => {
        const [r,g,b]=Array.from(ctx.getImageData(x,y,1,1).data, c=>c/255).map(c=>c<=0.04045?c/12.92:((c+0.055)/1.055)**2.4);
        return 0.05+r*0.2126+g*0.7152+b*0.0722;
      };
      const bg=l(Math.floor(img.width*0.85),Math.floor(img.height/2));
      ctx.fillStyle=getComputedStyle(${active}).color;
      ctx.fillRect(0,0,1,1);
      return Math.max(bg/l(0,0),l(0,0)/bg);
    })()`);
    console.log(theme, 'sidebar hover contrast', ratio);
    assert.ok(ratio >= 4.5);
    await evaluate('document.querySelector(".pro-utility-trigger.is-connections").click()');
    await wait('document.querySelector(".pro-popover-link")?.offsetWidth');
    assert.ok(
      await evaluate(`(() => {
      const actions=document.querySelector('.pro-connections-popover .pro-popover-actions');
      const [link,close]=[...actions.querySelectorAll('button')];
      const r=link.getBoundingClientRect();
      return Math.abs(r.height-close.getBoundingClientRect().height)<=1 && link.scrollWidth<=link.clientWidth+1 &&
        document.elementFromPoint(r.x+r.width/2,r.y+r.height/2)?.closest('button')===link;
    })()`),
      'popover action must fit and receive input'
    );
    await evaluate('document.querySelector(".pro-popover-link").click()');
    await wait('document.querySelector(".connections-table-wrap")');
    const scroll = await evaluate(`(() => {
      const view = document.querySelector('.connections-table-wrap');
      const table = view.querySelector('table');
      const before = table.getBoundingClientRect();
      const extra = document.createElement('div');
      extra.style.height = view.clientHeight + 'px';
      extra.style.flexShrink = '0';
      view.append(extra);
      view.scrollTop = 32;
      const frame = view.getBoundingClientRect(), after = table.getBoundingClientRect();
      return { scrolled: view.scrollTop, shift: after.x - before.x, resize: after.width - before.width,
        left: after.left-frame.left, right: frame.right-after.right };
    })()`);
    assert.equal(scroll.scrolled, 32);
    assert.equal(scroll.shift, 0);
    assert.equal(scroll.resize, 0);
    assert.equal(scroll.left, 0);
    assert.equal(scroll.right, 0);
    const view = 'document.querySelector(".connections-table-wrap")';
    const rail = view + '.nextElementSibling';
    const thumb = rail + '.firstElementChild';
    const opacity = 'Number(getComputedStyle(' + thumb + ', "::before").opacity)';
    await wait(rail + '?.offsetHeight > 0');
    await mouse('mouseMoved', 450, 220);
    assert.equal(await evaluate(opacity), 0);
    const handle = await evaluate(thumb + '.getBoundingClientRect().toJSON()');
    const cx = handle.x + handle.width / 2;
    const cy = handle.y + handle.height / 2;
    await mouse('mouseMoved', cx, cy);
    await wait(opacity + ' > 0.5');
    await mouse('mousePressed', cx, cy, 1);
    await mouse('mouseMoved', cx - 45, cy + 50, 1);
    await mouse('mouseReleased', cx - 45, cy + 50);
    await wait(view + '.scrollTop > 32');
    await wait(opacity + ' === 0');
    await evaluate(view + '.lastElementChild.remove()');
    await wait(rail + '.hidden');
  }
  await visit('/demo/index.html?mode=easy');
  await waitForDemoReady(cdp, { mode: 'easy' });
  await evaluate(`(async()=>{
    const s=await window.youyu.getSnapshot();
    for(const p of s.subscriptions) await window.youyu.deleteSubscriptionProfile(p.id);
    document.querySelector('.easy-power-button').click();
  })()`);
  await wait('document.querySelector(".easy-clipboard-btn")?.offsetWidth');
  if (process.env.RUNNER_ENVIRONMENT === 'github-hosted' && process.platform === 'linux') {
    await send('Browser.grantPermissions', { origin, permissions: ['clipboardReadWrite', 'clipboardSanitizedWrite'] });
    await evaluate('navigator.clipboard.writeText("https://sub.invalid/test-only")');
    const rect = await evaluate('document.querySelector(".easy-clipboard-btn").getBoundingClientRect().toJSON()');
    for (const type of ['mousePressed', 'mouseReleased'])
      await mouse(type, rect.x + rect.width / 2, rect.y + rect.height / 2, type === 'mousePressed' ? 1 : 0);
    await wait('(await window.youyu.getSnapshot()).subscriptionUrl === "https://sub.invalid/test-only"');
    console.log('Clipboard import passed in hosted Chromium');
  }
  await visit('/index.html');
  await evaluate('document.fonts.ready.then(()=>true)');
  const heroLayout = () =>
    evaluate(`['.hero-actions', '.hero-preview', '#features'].map(q => {
    const {x,y,width,height} = document.querySelector(q).getBoundingClientRect();
    return [x,y,width,height];
  })`);
  const heroBefore = await heroLayout();
  const tip = await evaluate('document.querySelector(".framework-link").getBoundingClientRect().toJSON()');
  const note = 'document.querySelector("#framework-note")';
  await mouse('mouseMoved', tip.x + 5, tip.y + 5);
  await wait(note + '?.offsetWidth');
  for (let i = 0; i < 2; i++) {
    await mouse('mousePressed', tip.x + 5, tip.y + 5, 1);
    await mouse('mouseReleased', tip.x + 5, tip.y + 5);
    assert.ok(await evaluate(note + '.offsetWidth'), 'Clicking must not toggle the hover note');
  }
  const bubble = await evaluate(note + '.getBoundingClientRect().toJSON()');
  assert.deepEqual(await heroLayout(), heroBefore, 'Hovering over MyGo must not move the page');
  assert.ok(
    bubble.left >= 0 && bubble.right <= 900 && bubble.top >= 0 && bubble.bottom <= 600,
    'Note went outside the viewport'
  );
  await mouse('mouseMoved', bubble.x + bubble.width / 2, bubble.y + bubble.height / 2);
  assert.ok(await evaluate(note + '.offsetWidth'));
  await mouse('mouseMoved', 2, 2);
  await wait(note + '.hidden');
  await evaluate('document.querySelector("#features").scrollIntoView({behavior:"instant"})');
  await wait(
    'document.querySelector(".tour-stage.is-interactive iframe")?.contentDocument?.querySelector(".advanced-shell")',
    `(() => {
      const stage = document.querySelector('#demo-stage');
      const frame = stage?.querySelector('iframe');
      const doc = frame?.contentDocument;
      return ' ' + JSON.stringify({
        top: stage && Math.round(stage.getBoundingClientRect().top),
        frame: !!frame,
        document: doc?.readyState,
        root: !!doc?.getElementById('root'),
        advanced: !!doc?.querySelector('.advanced-shell'),
        interactive: stage?.classList.contains('is-interactive')
      });
    })()`
  );
  await wait(
    'Math.round(document.querySelector("#features").getBoundingClientRect().top) === parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop)'
  );
  const shift = await evaluate(`(async () => {
    const demo = document.querySelector('.demo-frame');
    const start = demo.getBoundingClientRect();
    let max = 0;
    for (const next of ['nodes', 'easy', 'advanced']) {
      document.querySelector('[data-scene="' + next + '"]').click();
      const until = performance.now() + 300;
      do {
        await new Promise(requestAnimationFrame);
        const { top, height } = demo.getBoundingClientRect();
        max = Math.max(max, Math.abs(start.top - top), Math.abs(start.height - height));
      } while (performance.now() < until);
    }
    return max;
  })()`);
  assert.ok(shift < 1, 'The entire demo moved by ' + shift + 'px');
  await evaluate('document.querySelector("#companion").scrollIntoView({behavior:"instant"})');
  await wait('document.querySelector("[data-release-pet]")?.offsetWidth');
  await evaluate('document.querySelector("[data-release-pet]").focus()');
  await key('Enter', 13);
  const pet = 'document.querySelector("#pet-layer")?.shadowRoot?.querySelector(".pet-hit-target")';
  await wait(pet + '?.offsetWidth');
  const box = () => evaluate(pet + '.getBoundingClientRect().toJSON()');
  const before = await box();
  const x = before.x + before.width / 2,
    y = before.y + before.height / 2;
  await mouse('mouseMoved', x, y);
  await mouse('mousePressed', x, y, 1);
  await mouse('mouseMoved', x - 65, y - 25, 1);
  await wait(pet + '.getBoundingClientRect().x < ' + (before.x - 40));
  await mouse('mouseReleased', x - 65, y - 25);
  await key('Escape', 27);
  await wait('!document.querySelector("#pet-layer") && document.activeElement.matches("[data-release-pet]")');
  await evaluate('document.querySelector(".pet-character").scrollIntoView({block:"center",behavior:"instant"})');
  await evaluate('Promise.allSettled(document.querySelector(".pet-stage").getAnimations().map(a=>a.finished))');
  const poster = await evaluate('document.querySelector(".pet-character").getBoundingClientRect().toJSON()');
  const px = poster.x + poster.width / 2,
    py = poster.y + poster.height / 2;
  await mouse('mouseMoved', px, py);
  await mouse('mousePressed', px, py, 1);
  await mouse('mouseMoved', px - 64, py - 36, 1);
  await wait(pet + '?.offsetWidth');
  await mouse('mouseMoved', px - 132, py - 60, 1);
  await mouse('mouseReleased', px - 132, py - 60);
  const dropped = await box();
  const mx = dropped.x + dropped.width / 2,
    my = dropped.y + dropped.height / 2;
  assert.ok(Math.abs(mx - (px - 132)) < 2, 'The first drag must stay under the pointer');
  for (const type of ['mousePressed', 'mouseReleased'])
    await send('Input.dispatchMouseEvent', {
      type,
      x: mx,
      y: my,
      button: 'right',
      buttons: type === 'mousePressed' ? 2 : 0,
      clickCount: 1
    });
  const menu = 'document.querySelector("#pet-layer").shadowRoot.querySelector(".pet-menu")';
  await wait(menu + '?.offsetWidth');
  await evaluate('Promise.allSettled(' + menu + '.getAnimations().map(a=>a.finished))');
  const bounds = await evaluate(menu + '.getBoundingClientRect().toJSON()');
  assert.ok(bounds.top >= 0 && bounds.bottom <= 600 && bounds.left >= 0 && bounds.right <= 900);
  assert.ok(
    Math.min(Math.abs(bounds.left - mx), Math.abs(bounds.right - mx)) < 8 &&
      Math.min(Math.abs(bounds.top - my), Math.abs(bounds.bottom - my)) < 8,
    'Menu must open at the pointer'
  );
  await key('Escape', 27);
  await wait('!' + menu);
  await key('Escape', 27);
  await wait('!document.querySelector("#pet-layer")');
  await visit('/demo/index.html?trial=1');
  await wait('document.querySelector("#trial-pet")?.shadowRoot?.querySelector(".pet-hit-target")?.offsetWidth');
  const hit = await evaluate(
    'document.querySelector("#trial-pet").shadowRoot.querySelector(".pet-hit-target").getBoundingClientRect().toJSON()'
  );
  for (const type of ['mousePressed', 'mouseReleased'])
    await send('Input.dispatchMouseEvent', {
      type,
      x: hit.x + hit.width / 2,
      y: hit.y + hit.height / 2,
      button: 'right',
      buttons: type === 'mousePressed' ? 2 : 0,
      clickCount: 1
    });
  await wait('document.querySelector(".quick-stop")');
  const initialNode = await evaluate('(async()=> (await window.youyu.getSnapshot()).currentNode)()');
  await evaluate('document.querySelector("[aria-controls=quick-nodes]").click()');
  await wait('document.querySelector(".quick-menu.in-nodes")');
  assert.ok(
    await evaluate(`(() => {
    const home = document.querySelector('.quick-page');
    const list = document.querySelector('.quick-scroll');
    list.scrollTop = list.scrollHeight;
    const navigable = list.scrollHeight <= list.clientHeight || list.scrollTop > 0;
    list.scrollTop = 0;
    return navigable && home.scrollHeight <= home.clientHeight && list.clientWidth === list.offsetWidth;
  })()`),
    'The main menu should fit and the node list must scroll without a gutter'
  );
  await evaluate('document.querySelector(".quick-node[aria-pressed=false]").click()');
  await wait(
    '!document.querySelector(".quick-menu.in-nodes") && (await window.youyu.getSnapshot()).currentNode !== ' +
      JSON.stringify(initialNode)
  );
  await wait(
    'document.querySelector(".pro-node-trigger").innerText.includes((await window.youyu.getSnapshot()).currentNode)'
  );
  const track = await evaluate('document.querySelector(".quick-track").getBoundingClientRect().toJSON()');
  const yTrack = track.y + track.height / 2;
  await mouse('mousePressed', track.x + track.width / 6, yTrack, 1);
  await mouse('mouseMoved', track.x + track.width / 2, yTrack, 1);
  assert.equal(await evaluate('(async()=> (await window.youyu.getSnapshot()).mode)()'), 'rule');
  await mouse('mouseReleased', track.x + track.width / 2, yTrack);
  await wait(
    '(await window.youyu.getSnapshot()).mode==="global" && document.querySelector(".mode-strip .active").innerText===document.querySelector(".quick-track .picked").innerText'
  );
  await evaluate('document.querySelector(".quick-stop").click()');
  await wait('!document.querySelector(".quick-stop") && (await window.youyu.getSnapshot()).status==="stopped"');
  await key('Escape', 27);
  await wait('!document.querySelector(".quick-menu")');
  console.log('Trial pet shared the node, slider commit and connection state with the dashboard');
  console.log('Demo frame stability, keyboard, drag from preview, menu placement and dismissal passed');
}
