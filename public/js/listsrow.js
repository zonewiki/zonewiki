// The Tasks page's lists, in two forms of the same entries:
// the row (.tasks-places in tasks_page.html): My tasks, the Inbox and the
// pinned lists as pills, then More, a details holding the other lists and
// All tasks; and the sidebar's lines under Tasks (.lists-rail): every list a
// line, the pins after the views, the others folded under
// More lists. Where the sidebar shows them beside the page the row hides.
// Here: More closes as a menu does; both can be filtered by name; a list
// this browser hasn't shown before is marked new; and the pins can be
// dragged into another order (across in the row, up and down in the sidebar).
// And Pin lists, the list the pin at the heading Tasks opens.

// A list made while the page is open (New list… in the dialog that moves
// tasks to a list, js/taskselect.js) is in the row and the sidebar at once:
// they are asked for again and wired again (initRow).

import { rowsPin } from './chrome.js';
import { sharingOn } from './sharing.js';
import { sendWrite, whyNot } from './pagewrite.js';
import { showToast } from './util.js';

const KEY = 'zone_lists_seen';
const readSeen = () => {
  try { const v = JSON.parse(localStorage.getItem(KEY)); return Array.isArray(v) ? new Set(v) : null; } catch (_) { return null; }
};
const writeSeen = seen => { try { localStorage.setItem(KEY, JSON.stringify([...seen])); } catch (_) {} };

// A click elsewhere closes More.
document.addEventListener('click', e => {
  const more = document.querySelector('.tasks-places .lists-more');
  if (more?.open && !more.contains(e.target)) more.open = false;
});

// Which of the two shows, both or neither only the stylesheet knows.
const shows = el => !!el && el.getClientRects().length > 0;

// A find field over a set of list links (with many lists): the lists whose
// name has what is typed; a group's word (Your lists, Other lists) goes
// with its last list; Enter opens the first. Returns apply, to clear.
function wireFilter(filter, items, box, headSel) {
  const apply = () => {
    const q = filter.value.trim().toLowerCase().replace(/^#/, '');
    for (const a of items) a.hidden = q !== '' && !a.dataset.list.toLowerCase().includes(q);
    for (const head of box.querySelectorAll(headSel)) {
      let el = head.nextElementSibling, any = false;
      for (; el && !el.matches(headSel); el = el.nextElementSibling) {
        if (el.matches('[data-list]')) any = any || !el.hidden;
      }
      head.hidden = !any;
    }
  };
  filter.addEventListener('input', apply);
  filter.addEventListener('keydown', e => {
    if (e.key !== 'Enter') return;
    const first = items.find(a => !a.hidden);
    if (first && filter.value.trim() !== '') { e.preventDefault(); first.click(); }
  });
  return apply;
}

// The pins' entries, in the row and in the sidebar's lines.
const PINS = ['.tasks-places-group a.tasks-place[data-place^="list:"]', '.lists-rail-pins a.lists-rail-item[data-place^="list:"]'];
const pinRef = a => a.dataset.place.slice('list:'.length);

// The pins in the order of refs, in both; one refs doesn't name stays last.
function orderPins(refs) {
  const at = a => { const i = refs.indexOf(pinRef(a)); return i < 0 ? refs.length : i; };
  for (const sel of PINS) {
    const pins = [...document.querySelectorAll(sel)];
    const anchor = pins.at(-1)?.nextSibling ?? null;
    for (const a of pins.sort((x, y) => at(x) - at(y))) a.parentElement.insertBefore(a, anchor);
  }
}

// Saves the pins' order refs, was being the one before. One save at a time,
// as two on the way could arrive the other way round: an order dropped
// meanwhile waits, the newest alone. A refused one goes back to the last
// saved, and says why.
let saving = false, waiting = null;
async function savePinOrder(refs, was) {
  waiting = refs;
  if (saving) return;
  saving = true;
  let saved = was;
  while (waiting) {
    const sent = waiting;
    waiting = null;
    const body = new URLSearchParams();
    for (const ref of sent) body.append('list', ref);
    let why = '';
    try {
      const res = await sendWrite('/tasks/pin-order', { body });
      if (!res.ok) why = await whyNot(res, 'Order not saved');
    } catch (_) { why = 'Order not saved: no answer from Zonewiki'; }
    if (!why) saved = sent;
    else if (!waiting) { orderPins(saved); showToast(why); }
  }
  saving = false;
}

// Dragging a pinned list's entry puts the pins in the new order
// (POST /tasks/pin-order), for who may pin (data-reorder on nav). With the
// mouse only: a finger scrolls and taps here. The other copy follows.
// vertical: the sidebar's lines, else the row's pills.
function wireDrag(nav, group, sel, vertical) {
  if (!nav?.hasAttribute('data-reorder') || !group) return;
  const pins = () => [...group.querySelectorAll(sel)];
  const order = () => pins().map(pinRef);
  let dragged = null, before = null, dropped = false;
  if (pins().length < 2) return;
  for (const a of pins()) {
    a.draggable = true;
    a.addEventListener('dragstart', e => {
      dragged = a; before = order(); dropped = false;
      e.dataTransfer.effectAllowed = 'move';
      e.dataTransfer.setData('text/plain', a.dataset.place);
      a.classList.add('is-dragging');
    });
    a.addEventListener('dragover', e => {
      if (!dragged) return;
      e.preventDefault();
      if (dragged === a) return;
      const r = a.getBoundingClientRect();
      const first = vertical ? e.clientY < r.top + r.height / 2 : e.clientX < r.left + r.width / 2;
      group.insertBefore(dragged, first ? a : a.nextSibling);
    });
    a.addEventListener('dragend', () => {
      a.classList.remove('is-dragging');
      const now = order(), was = before;
      dragged = null;
      if (!dropped) { orderPins(was); return; }          // let go outside: as it was
      if (now.join('\n') === was.join('\n')) return;
      orderPins(now);
      savePinOrder(now, was);
    });
  }
  group.addEventListener('dragover', e => { if (dragged) e.preventDefault(); });
  group.addEventListener('drop', e => { if (dragged) { e.preventDefault(); dropped = true; } });
}

// The row is one line that scrolls sideways when its pills don't fit: an
// end with pills out of sight that way fades (.more-before, .more-after).
function fadeEnds() {
  const nav = document.querySelector('.tasks-places');
  const group = nav?.querySelector('.tasks-places-group');
  if (!group) return;
  const room = group.scrollWidth - group.clientWidth;
  nav.classList.toggle('more-before', group.scrollLeft > 1);
  nav.classList.toggle('more-after', group.scrollLeft < room - 1);
}
window.addEventListener('resize', fadeEnds);
document.fonts?.ready.then(fadeEnds);

let sizes = null;   // sees the row and the lines come and go: the window's width, the sidebar

function initRow() {
const nav = document.querySelector('.tasks-places');
const group = nav?.querySelector('.tasks-places-group');
const rail = document.querySelector('.lists-rail');
group?.addEventListener('scroll', fadeEnds, { passive: true });
fadeEnds();
const more = nav?.querySelector('.lists-more');
const items = more ? [...more.querySelectorAll('.lists-more-item[data-list]')] : [];
const railItems = rail ? [...rail.querySelectorAll('.lists-rail-item[data-list]')] : [];

if (more) {
  const button = more.querySelector('summary');
  const filter = more.querySelector('.lists-more-filter');
  const panel = more.querySelector('.lists-more-panel');

  // The panel hangs under More, kept inside the row (on a phone it is the
  // row's width: tasks.css). The row places it, since the pills' line
  // scrolls; More is brought into view first.
  const phone = matchMedia('(max-width: 640px)');
  more.addEventListener('toggle', () => {
    if (!more.open || !panel) return;
    button.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    panel.style.left = '';
    if (phone.matches) return;
    const row = nav.getBoundingClientRect();
    const x = button.getBoundingClientRect().left - row.left;
    panel.style.left = Math.max(0, Math.min(x, row.width - panel.offsetWidth)) + 'px';
  });

  // Escape closes it.
  more.addEventListener('keydown', e => {
    if (e.key !== 'Escape' || !more.open) return;
    e.preventDefault();
    e.stopPropagation();
    more.open = false;
    button.focus();
  });

  // The filter (with many lists); All tasks stays.
  if (filter) {
    const apply = wireFilter(filter, items, more, '.lists-more-head');
    more.addEventListener('toggle', () => {
      if (!more.open) return;
      filter.value = '';
      apply();
      filter.focus();
    });
  }
}
const railFilter = rail?.querySelector('.lists-rail-filter');
const railMore = rail?.querySelector('details.lists-rail-rest');
if (railFilter) {
  const apply = wireFilter(railFilter, railItems, railMore, '.lists-rail-head');
  // Esc empties it first; the next is the page's, or the sidebar's open over it.
  railFilter.addEventListener('keydown', e => {
    if (e.key !== 'Escape' || railFilter.value === '') return;
    e.preventDefault();
    e.stopPropagation();
    railFilter.value = '';
    apply();
  });
}

// Lists new to this browser. What it has shown is remembered by key
// (localStorage, zone_lists_seen); a list under More that isn't among
// them was made since, by someone else or an assistant (one made here is
// pinned, and so a pill): "new" beside its name, in More and in the
// sidebar, and a dot on More and More lists. Opening More or the list, or its
// line in the sidebar on the screen, makes it seen (the marks stay while the
// page does). The first visit knows them all.
let noteSeen = () => {};
if (more) {
  const buttons = [more, railMore].map(el => el?.querySelector('summary')).filter(Boolean);
  const pills = [...nav.querySelectorAll('a.tasks-place[data-place^="list:"]')].map(a => a.dataset.place);
  const under = items.map(a => a.dataset.place);
  let seen = readSeen();
  if (!seen) seen = new Set(under);
  for (const key of pills) seen.add(key);
  // The list the page shows.
  const shown = nav.closest('.sheet')?.dataset.shownList;
  if (shown) seen.add(shown);
  const fresh = new Set(under.filter(key => !seen.has(key)));
  for (const a of [...items, ...railItems]) {
    if (!fresh.has(a.dataset.place)) continue;
    const mark = document.createElement('span');
    mark.className = 'lists-more-new';
    mark.textContent = 'new';
    a.append(mark);
  }
  writeSeen(seen);
  let unseen = fresh.size > 0;
  for (const b of buttons) b.classList.toggle('has-new', unseen);
  noteSeen = () => {
    if (!unseen || !(more.open || (railMore?.open && shows(railMore.querySelector('summary'))))) return;
    unseen = false;
    for (const key of under) seen.add(key);
    writeSeen(seen);
    for (const b of buttons) b.classList.remove('has-new');
  };
  for (const d of [more, railMore]) d?.addEventListener('toggle', noteSeen);
}

// The current pill and the current line in view when the row, or the lines,
// come to show; each scrolls its own box, never the page.
let rowShown = false, railShown = false;
const look = () => {
  const row = shows(group), lines = shows(rail);
  const pill = row && !rowShown && group.querySelector('[aria-current]');
  if (pill) {
    const p = pill.getBoundingClientRect(), g = group.getBoundingClientRect();
    if (p.right > g.right) group.scrollLeft += Math.ceil(p.right - g.right) + 3;   // its border and padding
  }
  const line = lines && !railShown && rail.querySelector('[aria-current]');
  if (line) {
    const box = rail.closest('.sidebar'), b = box.getBoundingClientRect(), l = line.getBoundingClientRect();
    if (l.bottom > b.bottom - 32) box.scrollTop += l.top - b.top - b.height / 2;
  }
  rowShown = row; railShown = lines;
  noteSeen();
};
look();
sizes?.disconnect();
sizes = new ResizeObserver(look);
for (const el of [group, rail]) if (el) sizes.observe(el);

wireDrag(nav, nav?.querySelector('.tasks-places-group'), PINS[0], false);
wireDrag(rail, rail?.querySelector('.lists-rail-pins'), PINS[1], true);
}
initRow();

// The Tasks page as the server draws it now, null where it doesn't; and its row
// and the sidebar's lines put in the old ones' places (or at the sheet's top and
// under Tasks, where a first list's go), More lists open as it was, its find field
// with what is typed and the focus. 404: no list
// has the name in the address (any more); the page is the Tasks page all the
// same. This page in sharing mode still, the answer no longer (another tab
// turned it off): the Inbox doesn't come onto the shared screen.
async function drawnNow(signal) {
  const res = await fetch(location.href, { headers: { Accept: 'text/html' }, signal });
  if (!res.ok && res.status !== 404) return null;
  const doc = new DOMParser().parseFromString(await res.text(), 'text/html');
  return sharingOn() && !doc.documentElement.classList.contains('sharing') ? null : doc;
}
function putLists(doc) {
  const swap = (sel, into) => {
    const fresh = doc.querySelector(sel);
    if (!fresh) return;
    const now = document.importNode(fresh, true);
    const old = document.querySelector(sel);
    if (old) old.replaceWith(now);
    else if (into) document.querySelector(into)?.prepend(now);
  };
  const folded = () => document.querySelector('details.lists-rail-rest');
  const was = folded(), open = was?.open;
  const find = () => document.querySelector('.lists-rail-filter');
  const typed = find(), typing = !!typed && typed === document.activeElement;
  swap('.tasks-places', '.sheet');
  swap('.lists-rail', '.nav-lists');
  swap(PIN_FORM);
  if (was && folded()) folded().open = open;
  initRow();
  const field = find();
  if (!typed || !field) return;
  field.value = typed.value;
  field.dispatchEvent(new Event('input'));
  if (!typing) return;
  field.focus({ preventScroll: true });
  field.setSelectionRange(typed.selectionStart, typed.selectionEnd);
}

// Pin lists: a row is a list's Pin or Unpin, as in the list's ⋯ menu, whose
// form (PIN_FORM) shows what it does next. The write leads to the list, a page
// not asked for (it would count as the view last shown): what is drawn is this
// page, which says whether the pin was kept; where it can't be read, nothing
// does (a redirect to the sign-in page looks the same). The sidebar stays where
// it was scrolled to. The pin that opens it shows where there is a list.
const PIN_FORM = 'form[action="/tasks/pin-list"]';
const PIN_LISTS = '.spaces-menu[data-module="pin-lists"]';
const pinLists = document.querySelector(PIN_LISTS);
const showPin = () => {
  const pin = document.querySelector('.nav-section[data-section="tasks"] > .nav-pin');
  if (pin) pin.hidden = !pinLists?.querySelector('.spaces-menu-pin');
};
showPin();
// The rows as doc has them, a list made or deleted elsewhere too; one that stays
// is the same element, so it keeps the focus.
const putRows = doc => {
  const fresh = [...doc.querySelectorAll(`${PIN_LISTS} .spaces-menu-pin`)];
  const rows = new Map([...pinLists.querySelectorAll('.spaces-menu-pin')].map(row => [row.dataset.pin, row]));
  let next = null;
  for (const now of fresh.reverse()) {
    const row = rows.get(now.dataset.pin);
    rows.delete(now.dataset.pin);
    if (row) row.setAttribute('aria-checked', now.getAttribute('aria-checked'));
    else pinLists.insertBefore(now, next);
    next = row ?? now;
  }
  rows.forEach(row => row.remove());
  pinLists.querySelector('.spaces-menu-filter').dispatchEvent(new Event('input'));
  showPin();
};
rowsPin(pinLists, async (key, pin, signal) => {
  const body = new URLSearchParams({ list: key.slice('list:'.length), pin });
  const res = await sendWrite('/tasks/pin-list', { body, signal, redirect: 'manual' });
  if (res.status === 404) return 'There is no such list among yours.';
  const sent = res.type === 'opaqueredirect';
  if (!res.ok && !sent) return res;
  const doc = await drawnNow(signal).catch(() => null);
  if (!doc?.querySelector(PIN_LISTS)) return sent ? 'Reload the page to see whether the pin was saved.' : res;
  const box = document.querySelector('.sidebar'), top = box.scrollTop;
  putLists(doc);
  box.scrollTop = top;
  putRows(doc);
  return doc;
});

// A list made on this page is one this browser has shown, so it isn't marked
// new; it is in the row, the sidebar's lines and Pin lists at once.
document.addEventListener('zone:list-made', async e => {
  if (location.pathname !== '/tasks') return;
  const seen = readSeen();
  if (seen && e.detail?.ref) { seen.add('list:' + e.detail.ref); writeSeen(seen); }
  try {
    const doc = await drawnNow();
    if (!doc) return;
    putLists(doc);
    if (pinLists) putRows(doc);
  } catch (_) {}
});
