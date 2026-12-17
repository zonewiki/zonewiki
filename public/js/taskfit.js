// A task app's header as it fits its width (tasks.js initTasksInstance): the
// filter field keeps room to type (ROOM) by giving up, in this order, what
// costs least: + New's label, Save as tab's words (an icon), the Order's
// words (an icon; its colour still says a sort is on), then the toolbar's
// place on the tabs' line (it takes a line of its own, where the first that
// fit come back). Tabs the line can't hold, but the one shown, go under
// More ▾ at its end, before the +. Measured, not set by the window's
// width: a list's column is as narrow on a wide screen as its words and
// tabs make it. Not on a phone (≤640px), whose header is laid out by
// tasks.css alone.

const ROOM_REM = 12;
// What the header gives up, tried in order until the field has its room
// (data-fit on .tasks-header, tasks.css).
const FITS = ['', 'label', 'label save', 'label save order',
  'wrap', 'wrap label', 'wrap label save', 'wrap label save order'];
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
const room = () => field.getBoundingClientRect().width;

const more = document.createElement('button');
more.type = 'button';
more.className = 'btn tasks-tabs-more';
more.textContent = 'More ▾';
more.title = 'The tabs that don’t fit here';
more.setAttribute('aria-haspopup', 'menu');
more.hidden = true;
tabsEl.after(more);
const folded = () => [...tabsEl.querySelectorAll('[data-folded]')];
more.addEventListener('click', () => {
  const tabs = folded();
  app.showMenu('Tabs', tabs.map((b, i) => [String(i), b.textContent.trim()]), key => tabs[Number(key)]?.click(), more);
});

// The tabs' line: the tabs, More ▾, the + (js/taskeditabs.js), the Open
// tab's Flat/Plan control and the gaps between them.
const gap = () => parseFloat(getComputedStyle(header).columnGap) || 0;
const after = el => (el && !el.hidden ? el.offsetWidth + gap() : 0);
const lineWidth = () => tabsEl.offsetWidth + after(more) + after(app.tabsPlus) + after(app.cutEl);
function foldTabs() {
  for (const b of folded()) delete b.dataset.folded;
  more.hidden = true;
  const width = header.clientWidth;
  const foldable = [...tabsEl.querySelectorAll('[data-view], [data-tab]')].filter(b => !b.classList.contains('active')).reverse();
  for (const b of foldable) {
    if (lineWidth() <= width) break;
    b.dataset.folded = '1';
    more.hidden = false;
  }
}

function fit() {
  if (phone.matches) {
    delete header.dataset.fit;
    for (const b of folded()) delete b.dataset.folded;
    more.hidden = true;
    return;
  }
  foldTabs();
  // A field not shown (Updates with few cards) needs no room.
  if (!box.getClientRects().length) { header.dataset.fit = ''; return; }
  const need = ROOM_REM * rem();
  for (const step of FITS) {
    header.dataset.fit = step;
    if (room() >= need) break;
  }
}

// Again when anything that takes or gives room changes: the width, a chip,
// the words typed (Save as tab comes and goes), the tab shown. A fit's own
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
field.addEventListener('input', refit);
phone.addEventListener('change', refit);
return {};
}
