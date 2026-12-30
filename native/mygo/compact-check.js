const find = (selector) => document.querySelector(selector);
const frame = () => new Promise((resolve) => requestAnimationFrame(resolve));
const hit = (el) => {
  const r = el.getBoundingClientRect();
  return el.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2));
};
const settle = async () => {
  await frame();
  await Promise.all(
    find('.easy-board')
      .getAnimations({ subtree: true })
      .filter((a) => a.effect.getTiming().iterations !== Infinity)
      .map((a) => a.finished.catch(() => {}))
  );
  await frame();
};
const gear = find('.easy-gear');
if (!gear || !hit(gear)) return 'settings entry unavailable';
gear.click();
await frame();
gear.click();
await frame();
gear.click();
await settle();
const image = find('.easy-power-button img').getBoundingClientRect();
const mode = find('.mac-mode-button').getBoundingClientRect();
const caption = find('.easy-caption').getBoundingClientRect();
const frameInset =
  parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--mygo-titlebar-inset-right')) || 0;
if (
  !find('.easy-power-button').disabled ||
  image.top < 0 ||
  image.bottom > find('.mac-titlebar').getBoundingClientRect().bottom ||
  image.right > caption.left ||
  caption.right > innerWidth - frameInset ||
  !(mode.right <= image.left || caption.right <= mode.left)
)
  return 'title or native controls overlap';
if (!hit(gear) || ![...document.querySelectorAll('.easy-settings button')].every(hit))
  return 'settings action obscured';
document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
await settle();
const pill = find('.easy-status-capsule');
if (document.activeElement !== gear || !hit(pill)) return 'settings return lost focus';
pill.click();
await settle();
const list = find('.easy-choices');
const area = list.getBoundingClientRect();
const rows = [...list.querySelectorAll('.easy-choice')].filter((el) => {
  const box = el.getBoundingClientRect();
  return box.top >= area.top - 1 && box.bottom <= area.bottom + 1;
});
if (
  rows.length !== 7 ||
  area.bottom > innerHeight ||
  !hit(find('.easy-power-button')) ||
  !rows.every((row) => hit(row.querySelector('.easy-choose'))) ||
  list.children[0].childElementCount > 32
)
  return 'compact node window is clipped or unbounded';
if ([...list.querySelectorAll('.easy-delay')].some((b) => !b.disabled)) return 'offline testing enabled';
const next = rows.find((row) => row.textContent.includes('Local 002'))?.querySelector('.easy-choose');
if (!next) return 'missing offline choice';
next.click();
return true;
