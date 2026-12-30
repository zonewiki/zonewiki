// The task lists around the page (task_lists.html):
// the Tasks page's row (.tasks-places): My tasks, the Inbox and the
// pinned lists as pills, then More, a details holding the other lists and
// All tasks; and on every page the sidebar's lines under Lists (.lists-rail),
// the menu of the lists without one, and the section's edit mode. Where the sidebar shows its
// names beside the page the row hides.
// Here: More closes as a menu does and can be filtered by name; a list
// this browser hasn't shown before is marked new; the pinned pills can be
// dragged into another order; and what the edit mode (js/navedit.js) sends.

// A list made while the page is open (New list… in the dialog that moves
// tasks to a list, js/taskselect.js) is in the row, the sidebar and the menu at
// once: they are drawn again and wired again (initRow).

import { changes, editMode, pinForm, putParts, sectionParts } from './navedit.js';
import { sharingOn } from './sharing.js';
import { sendWrite } from './pagewrite.js';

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

// What a change of the pins draws again: the lines, what the section has beyond
// them, and on the Tasks page the row of pills.
const parts = () => ['.lists-rail', '.tasks-places', ...sectionParts('tasks')];
const pins = changes(parts, putLists);
function putLists(drawn) {
  const left = document.querySelector('.tasks-places-group')?.scrollLeft;
  // The row a first list brings goes at the sheet's top.
  const row = drawn.querySelector('.tasks-places');
  if (row && !document.querySelector('.tasks-places')) document.querySelector('.sheet')?.prepend(document.importNode(row, true));
  putParts(drawn, parts());
  const group = document.querySelector('.tasks-places-group');
  if (group && left) group.scrollLeft = left;
  initRow();
  editDrawn();
  // The box of the shown list's settings (js/tasksettings.js) follows.
  const box = /** @type {HTMLInputElement|null} */ (document.getElementById('list-pinned')), here = document.querySelector('.lists-rail [aria-current]');
  if (box && here) box.defaultChecked = here.classList.contains('lists-rail-place');
}

const refOf = key => key.slice('list:'.length);
// What each change of the pins sends with it, for the answer to be what it changes
// here, by the view of the tasks the page shows.
const atView = fields => pinForm({ drawn: '1', at: location.pathname,
  place: document.querySelector('.lists-rail [aria-current]')?.dataset.place ?? '', ...fields });
const pinList = (list, pin, shown = []) => sendWrite('/tasks/pin-list', atView({ list, pin, shown }));
const orderLists = (list, shown = []) => sendWrite('/tasks/pin-order', atView({ list, shown }));
const editDrawn = editMode('tasks', pins, {
  tick: (key, pin, shown) => pinList(refOf(key), pin, shown.map(refOf)),
  order: (keys, shown) => orderLists(keys.map(refOf), shown.map(refOf)),
});

// Dragging a pinned list's pill puts the pins in the new order, for who may pin
// (data-reorder on nav). With the mouse only: a finger scrolls and taps here.
function wireDrag(nav, group) {
  const pills = () => [...group.querySelectorAll('a.tasks-place[data-place^="list:"]')];
  if (!nav?.hasAttribute('data-reorder') || !group || pills().length < 2) return;
  const order = () => pills().map(a => refOf(a.dataset.place));
  let dragged = null, before = null, release = null, dropped = false;
  for (const a of pills()) {
    a.draggable = true;
    a.addEventListener('dragstart', e => {
      release = pins.hold();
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
      group.insertBefore(dragged, e.clientX < r.left + r.width / 2 ? a : a.nextSibling);
    });
    a.addEventListener('dragend', () => {
      a.classList.remove('is-dragging');
      dragged = null;
      const now = order(), moved = now.join('\n') !== before.join('\n');
      if (dropped && moved) pins.change(() => orderLists(now));
      release(!dropped && moved);          // let go outside: as it was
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
const line = 'a[data-place^="list:"]';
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
// pinned): "new" beside its name, in More, on its line or in the menu, and a dot
// on More and on the sidebar's last line. Opening More, the menu or the list, or its line on
// the screen, makes it seen (the marks stay while the page does). The first
// visit knows them all.
const lists = [...(rail?.querySelectorAll(line) ?? []), ...(menu?.querySelectorAll(line) ?? [])];
if (lists.length) {
  const dotted = [more?.querySelector('summary'), dots].filter(Boolean);
  const pinned = new Set(lists.filter(a => a.matches('.lists-rail-place')).map(a => a.dataset.place));
  const under = lists.map(a => a.dataset.place).filter(key => !pinned.has(key));
  const seen = readSeen() ?? new Set(under);
  for (const key of pinned) seen.add(key);
  // The list the page shows.
  const shown = document.querySelector('.sheet')?.dataset.shownList;
  if (shown) seen.add(shown);
  const fresh = new Set(under.filter(key => !seen.has(key)));
  for (const el of [...items, ...lists]) {
    el.querySelector('.lists-more-new')?.remove();
    if (!fresh.has(el.dataset.place)) continue;
    const mark = document.createElement('span');
    mark.className = 'lists-more-new';
    mark.textContent = 'new';
    el.append(mark);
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

wireDrag(nav, group);
}
initRow();

// A list made on this page is one this browser has shown, so it isn't marked
// new. It is pinned: asked for once more, that changes nothing and gives the
// lists with it. This page in sharing mode still, the answer no longer (another
// tab turned it off): the Inbox doesn't come onto the shared screen.
document.addEventListener('zone:list-made', e => {
  const ref = e.detail?.ref;
  if (!menu || !ref) return;
  const seen = readSeen();
  if (seen) { seen.add('list:' + ref); writeSeen(seen); }
  pins.change(() => pinList(ref, '1'),
    { quiet: true, wanted: drawn => !sharingOn() || !!drawn.querySelector('[data-drawn][data-sharing]') });
});
