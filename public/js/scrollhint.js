// ── A bar's sideways scroll, made visible ────────────────────────────────────
// A button bar that scrolls sideways with its scrollbar hidden (the
// formatting bar, the visual editor's toolbar; style.css) shows where more
// buttons are: at an edge with buttons beyond it, a fade over the bar's last
// sliver and an arrow, ‹ or ›; a tap on it scrolls the bar most of its width
// that way. Nothing shows at an edge the bar has reached, or on a bar that
// fits.
//
// The arrows are the bar's siblings, placed over its ends (position:
// absolute, from the bar's own box): inside the bar a sticky arrow could
// only stick within the bar's visible width, not across all it scrolls.
// They are hints, not controls: hidden from a screen reader and out of the
// Tab order, as every button is reached from the keyboard anyway (the bar's
// scroll-padding keeps a focused one clear of them). Pressing one doesn't
// take the focus, so the text keeps its caret and a phone its keyboard.
//
// scrollHint(bar) once the bar is in its place; the answer's remove() takes
// the arrows away with a bar that is taken out.

import { putHtml } from './html.js';
import { ICONS } from './icons.js';

export function scrollHint(bar) {
  const arrow = (side, sign, dir) => {
    const el = document.createElement('span');
    el.className = `scroll-hint scroll-hint-${side}`;
    el.setAttribute('aria-hidden', 'true');
    putHtml(el, sign);
    el.hidden = true;
    el.addEventListener('pointerdown', e => e.preventDefault());
    el.addEventListener('mousedown', e => e.preventDefault());
    el.addEventListener('click', () => bar.scrollBy({ left: dir * bar.clientWidth * 0.75, behavior: 'smooth' }));
    // A swipe or a sideways wheel that starts on it scrolls the bar, not
    // the page under it (touch-action: none, style.css): it covers the
    // bar's ends.
    el.addEventListener('wheel', e => {
      if (!e.deltaX) return;
      e.preventDefault();
      bar.scrollLeft += e.deltaX;
    }, { passive: false });
    let from = null;
    el.addEventListener('touchstart', e => { from = { x: e.touches[0].clientX, left: bar.scrollLeft }; }, { passive: true });
    el.addEventListener('touchmove', e => {
      if (from) bar.scrollLeft = from.left - (e.touches[0].clientX - from.x);
    }, { passive: true });
    el.addEventListener('touchend', () => { from = null; }, { passive: true });
    return el;
  };
  const start = arrow('start', ICONS.before, -1), end = arrow('end', ICONS.after, 1);
  bar.before(start);
  bar.after(end);

  function update() {
    const max = bar.scrollWidth - bar.clientWidth;
    const shown = bar.offsetParent !== null && max > 1;
    start.hidden = !shown || bar.scrollLeft <= 1;
    end.hidden = !shown || bar.scrollLeft >= max - 1;
    if (!shown) return;
    // Over the bar's ends: its box in the parent they share.
    for (const el of [start, end]) {
      el.style.top = `${bar.offsetTop}px`;
      el.style.height = `${bar.offsetHeight}px`;
    }
    start.style.left = `${bar.offsetLeft}px`;
    end.style.left = `${bar.offsetLeft + bar.offsetWidth}px`;
  }
  bar.addEventListener('scroll', update, { passive: true });
  // The bar's size and its parent's (the bar moved in it), and what it
  // holds (buttons shown or hidden, the bar itself hidden for the other
  // editor): before the next paint, so no frame shows them stale.
  const sized = new ResizeObserver(update);
  sized.observe(bar);
  if (bar.parentElement) sized.observe(bar.parentElement);
  const changed = new MutationObserver(update);
  changed.observe(bar, { attributes: true, attributeFilter: ['hidden', 'class'], childList: true, subtree: true });
  // A font that came in late widens the buttons without a change to them.
  document.fonts?.ready.then(update);
  update();

  return {
    remove() {
      sized.disconnect();
      changed.disconnect();
      start.remove();
      end.remove();
    },
  };
}

// ── A row of tabs that scrolls sideways ──────────────────────────────────────
// The settings' tabs (.admin-tabs) and a task list's (.view-tabs) where a
// phone is too narrow for them: the chosen one is brought into sight at the
// start, when another is chosen or grows (its menu's caret comes late), and
// when the row's width changes; an edge with tabs beyond it fades
// (.tabs-more-before, -after; style.css). No arrow: it would cover a tab.
export function scrollTabs(row) {
  const fade = () => {
    row.classList.toggle('tabs-more-before', row.scrollLeft > 1);
    row.classList.toggle('tabs-more-after', row.scrollLeft + row.clientWidth < row.scrollWidth - 1);
  };
  // By the row's own scroll: scrollIntoView could move the page too.
  const show = () => {
    const tab = row.querySelector('[aria-current], [aria-selected="true"]');
    if (tab) {
      const box = row.getBoundingClientRect(), at = tab.getBoundingClientRect();
      const clear = parseFloat(getComputedStyle(row).scrollPaddingInlineStart) || 0;
      const before = at.left - box.left - clear, after = at.right - box.right + clear;
      if (before < 0) row.scrollLeft += before;
      else if (after > 0) row.scrollLeft += Math.min(after, before);
    }
    fade();
  };
  row.addEventListener('scroll', fade, { passive: true });
  new ResizeObserver(show).observe(row);
  new MutationObserver(show).observe(row, { subtree: true, childList: true, attributeFilter: ['aria-selected', 'data-menu'] });
  document.fonts?.ready.then(show);
  show();
}
