// The task lists around the page (task_lists.html):
// the Tasks page's row (.tasks-places): My tasks, the Inbox and the
// pinned lists as pills, then More, a details holding the other lists and
// All tasks; and on every page the sidebar's lines under Tasks (.lists-rail) and
// the menu of all lists that the ⋯ under them opens. Where the sidebar shows its
// names beside the page the row hides.
// Here: More closes as a menu does and can be filtered by name; a list
// this browser hasn't shown before is marked new; the pins can be
// dragged into another order (across in the row, up and down in the sidebar);
// and the menu's pins.

// A list made while the page is open (New list… in the dialog that moves
// tasks to a list, js/taskselect.js) is in the row, the sidebar and the menu at
// once: they are drawn again and wired again (initRow).

import { drawnMenu, inTurn, putRows, rowsPin } from './chrome.js';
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

// What changes the pins or draws them again (an order, a pin in the menu, a list
// made here) goes one after another, so no answer is older than what is drawn;
// an order dropped while one of the others is on its way is put over its answer
// (putLists).
const turn = inTurn();

// Saves the pins' order refs, was being the one before. One save at a time,
// as two on the way could arrive the other way round: an order dropped
// meanwhile waits, the newest alone. A refused one goes back to the last
// saved, and says why.
let saving = false, waiting = null;
function savePinOrder(refs, was) {
  waiting = refs;
  if (saving) return;
  saving = true;
  turn(() => sendPinOrders(was));
}
async function sendPinOrders(saved) {
  while (waiting) {
    const sent = waiting;
    waiting = null;
    const body = new URLSearchParams();
    for (const ref of sent) body.append('list', ref);
    let why = '';
    try {
      const res = await sendWrite('/tasks/pin-order', { body, signal: AbortSignal.timeout(20000) });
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

let sizes = null;   // sees the row, the lines and the menu come and go: the window's width, the sidebar
let noteSeen = () => {};   // what shows now is seen (initRow)

const menu = document.querySelector('.spaces-menu[data-module="more-lists"]');
const dots = document.querySelector('.nav-more[data-of="more-lists"]');

function initRow() {
const nav = document.querySelector('.tasks-places');
const group = nav?.querySelector('.tasks-places-group');
const rail = document.querySelector('.lists-rail');
group?.addEventListener('scroll', fadeEnds, { passive: true });
fadeEnds();
const more = nav?.querySelector('.lists-more');
const items = more ? [...more.querySelectorAll('.lists-more-item[data-list]')] : [];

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

// Lists new to this browser. What it has shown is remembered by key
// (localStorage, zone_lists_seen); a list the user hasn't pinned that isn't among
// them was made since, by someone else or an assistant (one made here is
// pinned): "new" beside its name, in More, on its line and in the menu, and a dot
// on More and on the ⋯. Opening More, the menu or the list, or its line on
// the screen, makes it seen (the marks stay while the page does). The first
// visit knows them all.
const lists = menu ? [...menu.querySelectorAll('.spaces-menu-row')] : [];
if (lists.length) {
  const dotted = [more?.querySelector('summary'), dots].filter(Boolean);
  const pinned = new Set([...document.querySelectorAll(PINS.join())].map(a => a.dataset.place));
  const under = lists.map(row => row.dataset.row).filter(key => !pinned.has(key));
  const seen = readSeen() ?? new Set(under);
  for (const key of pinned) seen.add(key);
  // The list the page shows.
  const shown = document.querySelector('.sheet')?.dataset.shownList;
  if (shown) seen.add(shown);
  const fresh = new Set(under.filter(key => !seen.has(key)));
  for (const el of [...items, ...(rail?.querySelectorAll('.lists-rail-item') ?? []), ...lists]) {
    el.querySelector('.lists-more-new')?.remove();
    if (!fresh.has(el.dataset.place ?? el.dataset.row)) continue;
    const mark = document.createElement('span');
    mark.className = 'lists-more-new';
    mark.textContent = 'new';
    (el.querySelector('a') ?? el).append(mark);
  }
  writeSeen(seen);
  const unseen = new Set(fresh);
  const dot = () => { for (const b of dotted) b.classList.toggle('has-new', unseen.size > 0); };
  dot();
  noteSeen = () => {
    if (!unseen.size) return;
    const all = more?.open || !menu.hidden;
    for (const key of [...unseen]) if (all || shows(rail?.querySelector(`[data-place="${CSS.escape(key)}"]`))) { unseen.delete(key); seen.add(key); }
    writeSeen(seen);
    dot();
  };
  more?.addEventListener('toggle', noteSeen);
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
for (const el of [group, rail, menu]) if (el) sizes.observe(el);

wireDrag(nav, nav?.querySelector('.tasks-places-group'), PINS[0], false);
wireDrag(rail, rail?.querySelector('.lists-rail-pins'), PINS[1], true);
}
initRow();

// What the server drew after a pin (lists_drawn): the lines, the ⋯, the row of
// pills (or at the sheet's top, where a first list's goes) and the Pin in the
// list's ⋯ menu, each in the old one's place. The sidebar stays where it was
// scrolled to, the focus on the line it was on.
const PIN_FORM = 'form[action="/tasks/pin-list"]';
function putLists(drawn) {
  const box = document.querySelector('.sidebar'), top = box?.scrollTop;
  const line = document.activeElement?.closest('.lists-rail-item')?.dataset.place;
  for (const sel of ['.lists-rail', '.tasks-places', PIN_FORM]) {
    const fresh = drawn.querySelector(sel);
    if (!fresh) continue;
    const now = document.importNode(fresh, true), old = document.querySelector(sel);
    if (old) old.replaceWith(now);
    else if (sel === '.tasks-places') document.querySelector('.sheet')?.prepend(now);
  }
  if (waiting) orderPins(waiting);
  putRows(menu, drawn);
  if (dots) dots.hidden = !menu.querySelector('.spaces-menu-row');
  initRow();
  if (box) box.scrollTop = top;
  if (line) document.querySelector(`.lists-rail-item[data-place="${CSS.escape(line)}"]`)?.focus({ preventScroll: true });
}

// Pins the list ref (pin '1') or unpins it ('0'); the answer is what that
// changes here, by the view of the tasks the page shows.
const pinList = (ref, pin, signal) => sendWrite('/tasks/pin-list', { signal, body: new URLSearchParams({ list: ref, pin, drawn: '1',
  at: location.pathname, place: document.querySelector('.lists-rail [aria-current]')?.dataset.place ?? '' }) });
rowsPin(menu, (key, pin, signal) => pinList(key.slice('list:'.length), pin, signal), putLists, turn);

// A list made on this page is one this browser has shown, so it isn't marked
// new. It is pinned: asked for once more, that changes nothing and gives the
// lists with it. This page in sharing mode still, the answer no longer (another
// tab turned it off): the Inbox doesn't come onto the shared screen.
document.addEventListener('zone:list-made', e => {
  const ref = e.detail?.ref;
  if (!menu || !ref) return;
  const seen = readSeen();
  if (seen) { seen.add('list:' + ref); writeSeen(seen); }
  turn(async () => {
    try {
      const drawn = await drawnMenu(menu, await pinList(ref, '1', AbortSignal.timeout(20000)));
      if (drawn && (!sharingOn() || drawn.querySelector('.lists-drawn[data-sharing]'))) putLists(drawn);
    } catch (_) {}
  });
});
