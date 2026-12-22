// A task app's header as it fits its width (tasks.js initTasksInstance): the
// filter field keeps room to type (ROOM) on the tabs' line by giving up, in
// this order, what costs least: + New's label, then tabs, from the last on
// and never the one shown, which go under More ▾ at the line's end, down
// to KEEP of them. Only then the toolbar takes a line of its own (wrap),
// where every tab the line holds is back. Measured, not set by the window's
// width: a list's column is as narrow on a wide screen as its words and
// tabs make it. Not on a phone (≤640px), whose header is laid out by
// tasks.css alone.

import { html, putHtml } from './html.js';
import { ICONS } from './icons.js';

const ROOM_REM = 12;
// Tabs that stay on the line before the toolbar leaves it.
const KEEP = 3;
const phone = matchMedia('(max-width: 640px)');

export function initTaskFit(app) {
const header = app.appEl?.querySelector('.tasks-header');
const field = app.filterSearch;
const tabsEl = app.tabsEl;
if (!header || !field || !tabsEl) return {};
const rem = () => parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;

// The width left to type in: the text input's own (in a chip field it
// shares its line with the chips, ×, Save as tab, and takes a line of its own
// only when less than its basis is left there).
const box = field.closest('div.chip-input') || field;
// The × and Save as tab keep their place while they are not there
// (tasks.css), and count as the field's room: the first letter typed
// changes no measure, so nothing in the header moves under it.
const room = () => field.getBoundingClientRect().width
  + [...box.querySelectorAll(':scope > .chip-input-clear, :scope > .chip-input-save')].reduce((w, b) => w + b.getBoundingClientRect().width, 0);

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
const toolbar = header.querySelector('.tasks-toolbar');
const gap = () => parseFloat(getComputedStyle(header).columnGap) || 0;
const after = el => (el && !el.hidden ? el.offsetWidth + gap() : 0);
const lineWidth = () => tabsEl.offsetWidth + after(more) + after(app.cutEl);
// The tabs that may fold: all but the one shown, the last first.
const foldable = () => [...tabsEl.querySelectorAll('[data-view], [data-tab]')].filter(b => !b.classList.contains('active')).reverse();
const shown = () => tabsEl.querySelectorAll('[data-view]:not([data-folded]), [data-tab]:not([data-folded])').length;
function unfold() {
  for (const b of folded()) delete b.dataset.folded;
  more.hidden = true;
}
function fold(b) {
  b.dataset.folded = '1';
  more.hidden = false;
}
// The toolbar beside the tabs, with the field's room: nothing more to give up.
const wrapped = () => !!toolbar && tabsEl.getClientRects().length > 0 && toolbar.getBoundingClientRect().top >= tabsEl.getBoundingClientRect().bottom - 1;
const fits = need => !wrapped() && room() >= need;
// One line: the label goes, then tabs down to KEEP; the label is back
// where the folded tabs made its room.
function fitLine(need) {
  header.dataset.fit = '';
  if (fits(need)) return true;
  header.dataset.fit = 'label';
  if (fits(need)) return true;
  for (const b of foldable()) {
    if (shown() <= KEEP) break;
    fold(b);
    if (!fits(need)) continue;
    header.dataset.fit = '';
    if (!fits(need)) header.dataset.fit = 'label';
    return true;
  }
  return false;
}
// Two lines: the tabs' own holds what fits of them, the toolbar's gives
// up the label where the field still lacks its room.
function foldOverflow() {
  unfold();
  const width = header.clientWidth;
  for (const b of foldable()) {
    if (lineWidth() <= width) break;
    fold(b);
  }
}
function fitWrapped(need) {
  header.dataset.fit = 'wrap';
  foldOverflow();
  if (room() < need) header.dataset.fit = 'wrap label';
}

function fit() {
  unfold();
  if (phone.matches) { delete header.dataset.fit; return; }
  // A field not shown (Updates with few cards) needs no room.
  if (!box.getClientRects().length) { header.dataset.fit = ''; foldOverflow(); return; }
  const need = ROOM_REM * rem();
  if (!fitLine(need)) fitWrapped(need);
}

// Again when anything that takes or gives room changes: the width, a chip,
// the words typed (Save as tab comes and goes), the tab shown, a sort (the
// Order says its name). A fit's own
// changes end where they began, so the observers settle after one more.
let queued = false;
function refit() {
  if (queued) return;
  queued = true;
  requestAnimationFrame(() => { queued = false; fit(); });
}
const sizes = new ResizeObserver(refit);
sizes.observe(header);
sizes.observe(box);
new MutationObserver(refit).observe(field.parentElement, { childList: true });
new MutationObserver(refit).observe(tabsEl, { subtree: true, attributeFilter: ['aria-selected'] });
if (app.sortSel) new MutationObserver(refit).observe(app.sortSel, { attributeFilter: ['class', 'hidden'] });
field.addEventListener('input', refit);
phone.addEventListener('change', refit);
return {};
}
