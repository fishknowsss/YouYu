import { useCallback, type RefObject } from 'react';

export function useScrollRef<T extends HTMLElement>(ref: RefObject<T | null>) {
  return useCallback(
    (view: T | null) => {
      ref.current = view;
      const detach = scrollViewport(view);
      return () => {
        ref.current = null;
        detach?.();
      };
    },
    [ref]
  );
}

// A sibling keeps the thumb outside the virtualized content and the accessibility tree.
export function scrollViewport(view: HTMLElement | null) {
  if (!view || typeof ResizeObserver === 'undefined') return;
  const rail = document.createElement('div');
  const thumb = document.createElement('div');
  rail.className = 'scroll-rail';
  rail.setAttribute('aria-hidden', 'true');
  rail.hidden = true;
  rail.append(thumb);
  view.after(rail);
  view.dataset.overlayScroll = '';

  const events = new AbortController();
  const { signal } = events;
  const passive = { passive: true, signal };
  const outside = view.matches('.node-list') ? 10 : view.matches('[role=listbox]') ? 5 : 0;
  let range = 0,
    travel = 0,
    frame = 0,
    timer = 0,
    intentUntil = 0;
  let drag: { id: number; y: number; scroll: number; ratio: number } | undefined;

  const draw = () => {
    if (!range || rail.hidden) return;
    const progress = Math.max(0, Math.min(1, view.scrollTop / range));
    thumb.style.transform = `translateY(${progress * travel}px)`;
  };
  function reveal() {
    clearTimeout(timer);
    if (!rail.classList.contains('visible')) rail.classList.add('visible');
    if (!drag) timer = window.setTimeout(() => rail.classList.remove('visible'), 700);
  }
  function release() {
    if (!drag) return;
    const { id } = drag;
    drag = undefined;
    if (rail.hasPointerCapture(id)) rail.releasePointerCapture(id);
    rail.classList.remove('dragging');
    reveal();
  }
  const measure = () => {
    cancelAnimationFrame(frame);
    frame = 0;
    const height = view.clientHeight;
    const content = view.scrollHeight;
    range = content - height;
    const hide = height < 48 || range <= 1 || getComputedStyle(view).overflowY === 'hidden';
    if (rail.hidden !== hide) rail.hidden = hide;
    if (hide) {
      release();
      intentUntil = 0;
      clearTimeout(timer);
      rail.classList.remove('visible');
      return;
    }
    const header = view.querySelector('thead')?.offsetHeight ?? 0;
    const inset = height > 150 ? 9 : 5;
    const length = height - header - inset * 2;
    const size = Math.min(length - 2, Math.max(26, (length * (height - header)) / (content - header)));
    const left = view.offsetLeft + view.offsetWidth + outside;
    const top = view.offsetTop + view.clientTop + header + inset;
    travel = length - size;
    rail.style.left = left + 'px';
    rail.style.top = top + 'px';
    rail.style.height = length + 'px';
    thumb.style.height = size + 'px';
    draw();
  };
  const queue = () => {
    if (!frame) frame = requestAnimationFrame(measure);
  };
  // A change in log tail or a restored list position should not wake the thumb.
  const mark = () => {
    intentUntil = performance.now() + 320;
  };
  view.addEventListener('wheel', mark, passive);
  view.addEventListener('touchmove', mark, passive);
  view.addEventListener(
    'keydown',
    (e) => {
      if (['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' '].includes(e.key)) mark();
    },
    passive
  );
  view.addEventListener(
    'scroll',
    () => {
      draw();
      if (drag || performance.now() < intentUntil) {
        mark();
        reveal();
      }
    },
    passive
  );
  rail.addEventListener(
    'wheel',
    (e) => {
      if (e.ctrlKey) return;
      e.preventDefault();
      mark();
      view.scrollTop += e.deltaY * (e.deltaMode === 1 ? 20 : e.deltaMode === 2 ? view.clientHeight : 1);
    },
    { signal, passive: false }
  );
  rail.addEventListener('pointerleave', reveal, { signal });
  rail.addEventListener(
    'pointerdown',
    (e) => {
      if (e.button !== 0 || drag || travel <= 0) return;
      e.preventDefault();
      e.stopPropagation();
      const bounds = rail.getBoundingClientRect();
      const scale = rail.clientHeight / bounds.height;
      if (e.target === rail)
        view.scrollTop = (((e.clientY - bounds.top) * scale - thumb.offsetHeight / 2) * range) / travel;
      rail.setPointerCapture(e.pointerId);
      drag = { id: e.pointerId, y: e.clientY, scroll: view.scrollTop, ratio: (scale * range) / travel };
      rail.classList.add('dragging');
      reveal();
    },
    { signal }
  );
  rail.addEventListener(
    'pointermove',
    (e) => {
      if (drag?.id === e.pointerId) view.scrollTop = drag.scroll + (e.clientY - drag.y) * drag.ratio;
    },
    { signal }
  );
  rail.addEventListener('pointerup', release, { signal });
  rail.addEventListener('pointercancel', release, { signal });
  rail.addEventListener('lostpointercapture', release, { signal });
  window.addEventListener('blur', release, { signal });

  const resize = new ResizeObserver(measure);
  resize.observe(view);
  resize.observe(view.parentElement!);
  const content = view.querySelector(':scope > :is(table, .node-window-content, [role=listbox] > div)');
  if (content) resize.observe(content);
  const changes = new MutationObserver(queue);
  changes.observe(view, {
    childList: true,
    subtree: !content,
    attributes: true,
    attributeFilter: ['class', 'hidden', 'open']
  });
  view.addEventListener('input', queue, passive);
  return () => {
    events.abort();
    changes.disconnect();
    resize.disconnect();
    cancelAnimationFrame(frame);
    clearTimeout(timer);
    rail.remove();
    delete view.dataset.overlayScroll;
  };
}
