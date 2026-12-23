// A task app's header as it fits its width (tasks.js initTasksInstance): the
// toolbar stays on the tabs' line by giving up, in this order, what costs
// least: New task's words, then tabs, from the last on and never the one
// shown, which go under More ▾ at the line's end. Only where the tab shown is
// itself too long the toolbar takes a line of its own (wrap), where every tab
// the line holds is back. Measured, not set by the window's width: a list's
// column is as narrow on a wide screen as its words and tabs make it. Not on
// a phone (≤640px), whose header is laid out by tasks.css alone.

import { html, putHtml } from './html.js';
import { ICONS } from './icons.js';

const phone = matchMedia('(max-width: 640px)');

export function initTaskFit(app) {
const header = app.appEl?.querySelector('.tasks-header');
const tabsEl = app.tabsEl;
const toolbar = header?.querySelector('.tasks-toolbar');
if (!toolbar || !tabsEl) return {};

const more = document.createElement('button');
more.type = 'button';
more.className = 'btn tasks-tabs-more';
putHtml(more, html`More ${ICONS.caret}`);
more.title = 'The tabs that don’t fit here';
more.setAttribute('aria-haspopup', 'menu');
more.hidden = true;
tabsEl.after(more);
const folded = () => [...tabsEl.querySelectorAll('[data-folded]')];
more.addEventListener('click', () => {
  const tabs = folded();
  app.showMenu('Tabs', tabs.map((b, i) => [String(i), b.textContent.trim()]), key => tabs[Number(key)]?.click(), more);
});

// The tabs' line: the tabs, More ▾, the Open tab's Flat/Plan control and
// the gaps between them.
const gap = () => parseFloat(getComputedStyle(header).columnGap) || 0;
// Not offsetWidth: rounded widths say a line fits that is a fraction too long.
const width = el => el.getBoundingClientRect().width;
const after = el => (el && !el.hidden ? width(el) + gap() : 0);
const lineWidth = () => width(tabsEl) + after(more) + after(app.cutEl);
// The tabs that may fold: all but the one shown, the last first.
const foldable = () => [...tabsEl.querySelectorAll('[data-view], [data-tab]')].filter(b => !b.classList.contains('active')).reverse();
function unfold() {
  for (const b of folded()) delete b.dataset.folded;
  more.hidden = true;
}
function fold(b) {
  b.dataset.folded = '1';
  more.hidden = false;
}
// The toolbar beside the tabs (which Updates doesn't show).
const fits = () => !tabsEl.getClientRects().length || toolbar.getBoundingClientRect().top < tabsEl.getBoundingClientRect().bottom - 1;
// One line: the label goes, then tabs down to the one shown; the label is back
// where the folded tabs made its room.
function fitLine() {
  header.dataset.fit = '';
  if (fits()) return true;
  header.dataset.fit = 'label';
  if (fits()) return true;
  for (const b of foldable()) {
    fold(b);
    if (!fits()) continue;
    header.dataset.fit = '';
    if (!fits()) header.dataset.fit = 'label';
    return true;
  }
  return false;
}
// Two lines: the tabs' own holds what fits of them.
function fitWrapped() {
  header.dataset.fit = 'wrap';
  unfold();
  const line = width(header);
  for (const b of foldable()) {
    if (lineWidth() <= line) break;
    fold(b);
  }
}

function fit() {
  unfold();
  if (phone.matches) { delete header.dataset.fit; return; }
  if (!fitLine()) fitWrapped();
}

// Again when anything that takes or gives room changes: the width, the
// tab shown, a sort (the Order says its name), the fonts as they arrive. A
// fit's own changes end where they began, so the observers settle after one
// more.
let queued = false;
function refit() {
  if (queued) return;
  queued = true;
  requestAnimationFrame(() => { queued = false; fit(); });
}
const sizes = new ResizeObserver(refit);
for (const el of [header, tabsEl, app.cutEl, ...toolbar.children]) if (el) sizes.observe(el);
new MutationObserver(refit).observe(tabsEl, { subtree: true, attributeFilter: ['aria-selected'] });
phone.addEventListener('change', refit);
return {};
}
