(() => {
  const root = document.documentElement;
  const media = matchMedia('(prefers-color-scheme: dark)');
  const controls = document.querySelector('.themes');
  const options = [...controls.querySelectorAll('button')];
  let choice = root.dataset.theme || 'system';
  let timer;
  function apply(animate) {
    if (animate && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
      root.classList.add('is-theme-switching');
      clearTimeout(timer);
      timer = setTimeout(() => root.classList.remove('is-theme-switching'), 300);
    }
    const theme = choice === 'system' ? (media.matches ? 'dark' : 'light') : choice;
    root.dataset.theme = theme;
    document.querySelector('meta[name="color-scheme"]').content = choice === 'system' ? 'light dark' : theme;
    document.querySelector('meta[name="theme-color"]').content = theme === 'dark' ? '#15121d' : '#f4f1f9';
    controls.dataset.choice = choice;
    options[1].title = '跟随系统（当前为' + (media.matches ? '深色' : '浅色') + '）';
    options.forEach((button) => button.setAttribute('aria-pressed', String(choice === button.dataset.themeChoice)));
    document.dispatchEvent(new CustomEvent('youyu:theme-change', { detail: { theme } }));
  }
  controls.hidden = false;
  apply(false);
  for (const button of options)
    button.addEventListener('click', () => {
      choice = button.dataset.themeChoice;
      try {
        if (choice === 'system') localStorage.removeItem('youyu-site-theme');
        else localStorage.setItem('youyu-site-theme', choice);
      } catch {
        /* Keep this tab usable if storage is blocked. */
      }
      apply(true);
    });
  media.addEventListener('change', () => apply(choice === 'system'));
  function openSection() {
    const id = location.hash.slice(1);
    const section = document.getElementById(id);
    if (!(section instanceof HTMLDetailsElement)) return;
    const target = section.querySelector('.changelog-release:not([id])') ?? section;
    const group = target.parentElement.closest('details');
    if (group) group.open = true;
    target.open = true;
    if (group) {
      requestAnimationFrame(() => {
        if (location.hash.slice(1) === id) target.scrollIntoView({ behavior: 'instant' });
      });
    }
  }
  openSection();
  addEventListener('hashchange', openSection);
  const links = [...document.querySelectorAll('#site-nav a')];
  const targets = links.map((link) => document.getElementById(link.hash.slice(1)));
  if ('IntersectionObserver' in window) {
    const observer = new IntersectionObserver(
      () => {
        const active = targets.findLastIndex((el) => el.getBoundingClientRect().top <= innerHeight * 0.38);
        links.forEach((link, i) => {
          if (i === active) link.setAttribute('aria-current', 'location');
          else link.removeAttribute('aria-current');
        });
      },
      { rootMargin: '0px 0px -62% 0px' }
    );
    targets.forEach((el) => observer.observe(el));
  }
})();
