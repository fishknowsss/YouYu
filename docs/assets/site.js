(() => {
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
  const getSiteTheme = () =>
    document.documentElement.dataset.theme === 'dark' ||
    (!document.documentElement.dataset.theme && window.matchMedia('(prefers-color-scheme: dark)').matches)
      ? 'dark'
      : 'light';

  const tip = document.querySelector('.framework-tip');
  const framework = tip.querySelector('.framework-link');
  const note = tip.querySelector('[role="tooltip"]');
  const header = document.querySelector('.header-shell');
  const noteBody = note.querySelector('.note-body');
  function placeNote() {
    if (note.hidden) return;
    const box = tip.getBoundingClientRect();
    const top = header.getBoundingClientRect().bottom + 10;
    const bottom = innerHeight - 12;
    const space = [box.left - 26, innerWidth - box.right - 26].find((n) => n >= 396);
    note.style.setProperty('--note-width', Math.min(516, Math.floor(space ?? 516)) + 'px');
    const width = note.offsetWidth;
    const left = box.left >= width + 26;
    const right = innerWidth - box.right >= width + 26;
    const above = box.top - top - 10,
      below = bottom - box.bottom - 10;
    if (left || right) {
      note.dataset.side = left ? 'left' : 'right';
      note.style.setProperty('--note-height', Math.max(110, bottom - top - 2) + 'px');
      note.style.left = (left ? -width - 12 : box.width + 12) + 'px';
      const h = note.offsetHeight;
      note.style.top = Math.max(top - box.top, Math.min((box.height - h) / 2, bottom - h - box.top)) + 'px';
    } else {
      const onTop = above >= noteBody.scrollHeight + 2 || above >= below;
      note.dataset.side = onTop ? 'above' : 'below';
      note.style.setProperty('--note-height', Math.max(110, (onTop ? above : below) - 2) + 'px');
      note.style.left =
        Math.max(14, Math.min(innerWidth - width - 14, box.left + box.width / 2 - width / 2)) - box.left + 'px';
      note.style.top = (onTop ? -note.offsetHeight - 10 : box.height + 10) + 'px';
    }
  }
  function showNote() {
    note.hidden = false;
    noteBody.scrollTop = 0;
    placeNote();
  }
  function hideNote() {
    note.hidden = true;
  }
  tip.addEventListener('pointerenter', (event) => {
    if (event.pointerType === 'mouse') showNote();
  });
  tip.addEventListener('pointerleave', hideNote);
  framework.addEventListener('focus', () => {
    if (framework.matches(':focus-visible')) showNote();
  });
  framework.addEventListener('blur', () => {
    if (!tip.matches(':hover')) hideNote();
  });
  window.addEventListener('resize', placeNote);
  window.addEventListener('scroll', placeNote, { passive: true });
  new ResizeObserver(placeNote).observe(note);
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') hideNote();
  });

  const screenshotsRev = document.querySelector('[data-screenshots-v]')?.dataset.screenshotsV || '';
  const screenshotUrl = (file) => `screenshots/mac/${file}${screenshotsRev ? `?v=${screenshotsRev}` : ''}`;

  const getModeAsset = (name) => {
    const dark = getSiteTheme() === 'dark';
    if (name === 'easy') {
      return {
        image: screenshotUrl(dark ? 'easy-dark.webp' : 'easy-light.webp'),
        alt: 'YouYu macOS 简洁视图，380×420 紧凑窗口，显示连接状态和当前节点',
        caption: '选好节点后，点一下就能连接或断开。'
      };
    }
    return {
      image: screenshotUrl(dark ? 'home-dark.webp' : 'home-light.webp'),
      alt: 'YouYu macOS 专业视图，显示当前节点、延迟、流量和诊断',
      caption: '在首页查看当前线路、网速和剩余流量。'
    };
  };

  const image = document.querySelector('#hero-image');
  const stage = document.querySelector('#hero-preview-stage');
  const caption = document.querySelector('#preview-caption');
  const petBackdrop = document.querySelector('#pet-backdrop-image');
  const controls = [...document.querySelectorAll('[data-mode]')];
  const switcher = document.querySelector('[data-mode-switcher]');
  const imageCache = new Map();
  let currentMode = 'advanced';
  let modeRequest = 0;
  let previewAnimations = [];

  function loadImage(source) {
    if (!imageCache.has(source)) {
      const ready = new Image();
      ready.src = source;
      imageCache.set(
        source,
        ready.decode().catch((error) => {
          imageCache.delete(source);
          throw error;
        })
      );
    }
    return imageCache.get(source);
  }
  function settlePreview() {
    previewAnimations.forEach((animation) => animation.cancel());
    previewAnimations = [];
    stage.querySelectorAll('.preview-outgoing').forEach((element) => element.remove());
  }
  async function showMode(name, animate, force = false) {
    const request = ++modeRequest;
    const mode = getModeAsset(name);
    if (name === currentMode && !force) {
      stage.removeAttribute('aria-busy');
      caption.textContent = mode.caption;
      document.dispatchEvent(new CustomEvent('youyu:preview-mode', { detail: { mode: name } }));
      return;
    }
    stage.setAttribute('aria-busy', 'true');
    try {
      await loadImage(mode.image);
    } catch {
      if (request === modeRequest) {
        stage.removeAttribute('aria-busy');
        caption.textContent = '预览图片暂时无法加载，请稍后重试。';
      }
      return;
    }
    if (request !== modeRequest) return;
    settlePreview();
    const outgoing = image.cloneNode();
    outgoing.removeAttribute('id');
    outgoing.removeAttribute('data-reveal');
    outgoing.removeAttribute('fetchpriority');
    outgoing.className = 'preview-outgoing';
    outgoing.alt = '';
    outgoing.setAttribute('aria-hidden', 'true');
    image.src = mode.image;
    image.alt = mode.alt;
    caption.textContent = mode.caption;
    currentMode = name;
    if (switcher) {
      switcher.dataset.instant = String(!animate || reducedMotion.matches);
      switcher.dataset.activeMode = name;
    }
    controls.forEach((button) => button.setAttribute('aria-pressed', String(button.dataset.mode === name)));
    document.dispatchEvent(new CustomEvent('youyu:preview-mode', { detail: { mode: name } }));
    stage.removeAttribute('aria-busy');
    if (!animate || reducedMotion.matches || document.hidden) return;
    stage.append(outgoing);
    const incomingAnimation = image.animate(
      [
        { opacity: 0.28, transform: 'scale(0.988)' },
        { opacity: 1, transform: 'none' }
      ],
      { duration: 300, easing: 'cubic-bezier(.22,1,.36,1)' }
    );
    const outgoingAnimation = outgoing.animate(
      [
        { opacity: 1, transform: 'none' },
        { opacity: 0, transform: 'scale(1.008)' }
      ],
      {
        duration: 210,
        fill: 'forwards',
        easing: 'ease-out'
      }
    );
    previewAnimations = [incomingAnimation, outgoingAnimation];
    await Promise.allSettled(previewAnimations.map((animation) => animation.finished));
    outgoing.remove();
  }
  function syncThemeImages(animate = false) {
    const dark = getSiteTheme() === 'dark';
    if (petBackdrop) petBackdrop.src = screenshotUrl(dark ? 'home-dark.webp' : 'home-light.webp');
    void showMode(currentMode, animate, true);
  }
  document.addEventListener('youyu:theme-change', () => syncThemeImages(true));
  syncThemeImages(false);

  document.querySelector('.preview-toolbar').hidden = false;
  for (const control of controls) {
    control.addEventListener('click', (event) => showMode(control.dataset.mode, event.detail > 0));
    for (const type of ['pointerenter', 'focus'])
      control.addEventListener(
        type,
        () => {
          loadImage(getModeAsset(control.dataset.mode).image).catch(() => {});
        },
        { once: true }
      );
    control.addEventListener('keydown', (event) => {
      let index = controls.indexOf(control);
      if (event.key === 'ArrowRight') index = (index + 1) % controls.length;
      else if (event.key === 'ArrowLeft') index = (index - 1 + controls.length) % controls.length;
      else if (event.key === 'Home') index = 0;
      else if (event.key === 'End') index = controls.length - 1;
      else return;
      event.preventDefault();
      controls[index].focus();
      showMode(controls[index].dataset.mode, false);
    });
  }

  if ('IntersectionObserver' in window) {
    const observer = new IntersectionObserver(
      (entries) => {
        const arrivals = entries.filter((entry) => entry.isIntersecting);
        arrivals.forEach((entry, index) => {
          if (!reducedMotion.matches) {
            entry.target.style.setProperty('--reveal-delay', `${Math.min(index, 3) * 50}ms`);
            entry.target.classList.add('has-arrived');
          }
          observer.unobserve(entry.target);
        });
      },
      { threshold: 0.1 }
    );
    document.querySelectorAll('[data-reveal]').forEach((element) => observer.observe(element));
  }

  const petStage = document.querySelector('.pet-stage');
  const petAtlas = petStage.dataset.spriteSrc;
  const pet = document.querySelector('.pet-character');
  const sprite = pet.querySelector('.pet-sprite');
  const petControls = [...document.querySelectorAll('[data-pet-action]')];
  const sleepButton = document.querySelector('[data-pet-action="sleep"]');
  const petStatus = document.querySelector('.pet-status');
  const petActions = {
    idle: { row: 0, frames: [0, 1, 5, 1], fps: 4, loop: true },
    wave: { row: 3, frames: [0, 1, 2, 3, 4, 5], fps: 7, loop: false },
    jump: { row: 4, frames: [0, 1, 2, 3, 4, 5], fps: 8, loop: false },
    walk: { row: 1, frames: [0, 1, 2, 3, 4, 5, 0, 1, 2, 3, 4, 5], fps: 9, loop: false },
    happy: { row: 8, frames: [4, 5, 4, 5, 4], fps: 4, loop: false },
    sleep: { row: 6, frames: [1, 2, 3], fps: 5, loop: false }
  };
  let petTimer;
  let petMove;
  let petRequest = 0;
  let petVisible = false;
  let petLoaded = false;
  let sleeping = false;
  function paintPet(action, frame) {
    sprite.style.backgroundPosition = `${(frame / 7) * 100}% ${(action.row / 8) * 100}%`;
  }
  function stopPet() {
    ++petRequest;
    clearTimeout(petTimer);
    petMove?.cancel();
    petControls.forEach((button) => button.classList.remove('is-active'));
    if (sleepButton) sleepButton.setAttribute('aria-pressed', String(sleeping));
    if (petLoaded) {
      paintPet(sleeping ? petActions.sleep : petActions.idle, sleeping ? petActions.sleep.frames.at(-1) : 0);
    }
  }
  async function playPet(name, automatic = false, animate = true) {
    const action = petActions[name] ?? petActions.idle;
    sleeping = name === 'sleep';
    stopPet();
    const request = petRequest;
    try {
      await loadImage(petAtlas);
    } catch {
      petStatus.hidden = false;
      petStatus.classList.add('is-error');
      petStatus.textContent = '桌宠动画暂时无法加载，请稍后重试。';
      return;
    }
    if (request !== petRequest || !petVisible || document.hidden) return;
    petLoaded = true;
    petStage.dataset.loaded = 'true';
    sprite.style.backgroundImage = `url("${petAtlas}")`;
    petStatus.hidden = true;
    petControls.forEach((button) => button.classList.toggle('is-active', button.dataset.petAction === name));
    if (reducedMotion.matches || !animate) {
      paintPet(action, action.frames.at(-1));
      return;
    }
    let index = 0;
    const tick = () => {
      paintPet(action, action.frames[index]);
      index++;
      if (index < action.frames.length) {
        petTimer = setTimeout(tick, 1000 / action.fps);
      } else if (action.loop && petVisible && !document.hidden) {
        index = 0;
        petTimer = setTimeout(tick, 1000 / action.fps);
      } else if (name !== 'sleep') {
        petTimer = setTimeout(
          () => {
            if (request === petRequest) void playPet('idle', true, true);
          },
          automatic ? 700 : 420
        );
      }
    };
    tick();
    if (name === 'walk') {
      petMove = sprite.animate(
        [{ transform: 'translateX(-14px)' }, { transform: 'translateX(18px)', offset: 0.65 }, { transform: 'none' }],
        { duration: 1320, easing: 'ease-in-out' }
      );
    } else if (name === 'jump') {
      petMove = sprite.animate(
        [{ transform: 'none' }, { transform: 'translateY(-22px) scale(1.03)', offset: 0.45 }, { transform: 'none' }],
        { duration: 680, easing: 'cubic-bezier(.22,1,.36,1)' }
      );
    }
  }
  pet.disabled = false;
  document.querySelector('.pet-controls').hidden = false;
  pet.addEventListener('click', (event) => playPet('wave', false, event.isTrusted));
  petControls.forEach((button) =>
    button.addEventListener('click', (event) =>
      playPet(button === sleepButton && sleeping ? 'idle' : button.dataset.petAction, false, event.isTrusted)
    )
  );
  if ('IntersectionObserver' in window) {
    let introduced = false;
    const petObserver = new IntersectionObserver(
      ([entry]) => {
        petVisible = entry.isIntersecting;
        if (!petVisible) {
          stopPet();
          return;
        }
        const introduce = !introduced && !reducedMotion.matches && !navigator.connection?.saveData;
        introduced = true;
        playPet(sleeping ? 'sleep' : introduce ? 'wave' : 'idle', introduce, introduce);
      },
      { threshold: 0.2 }
    );
    petObserver.observe(petStage);
  } else petVisible = true;
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) {
      settlePreview();
      stopPet();
    }
  });
  reducedMotion.addEventListener('change', () => {
    if (reducedMotion.matches) {
      settlePreview();
      stopPet();
      document.getAnimations().forEach((animation) => animation.cancel());
    }
  });

  const command = document.querySelector('.install-cmd');
  const code = command.querySelector('code');
  const feedback = document.querySelector('#copy-status');
  const hint = feedback.textContent;
  let copyTimer;
  command.addEventListener('click', async () => {
    let copied;
    try {
      await navigator.clipboard.writeText(code.textContent);
      copied = true;
    } catch {
      const selection = window.getSelection();
      selection?.selectAllChildren(code);
      try {
        copied = document.execCommand('copy');
      } catch {
        copied = false;
      }
      if (copied) selection?.removeAllRanges();
    }
    clearTimeout(copyTimer);
    feedback.textContent = copied ? '命令已复制' : '请选择命令手动复制';
    copyTimer = setTimeout(() => (feedback.textContent = hint), 2400);
  });
})();
