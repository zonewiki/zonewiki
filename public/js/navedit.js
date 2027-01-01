// Choosing the sidebar's lines, the same for the spaces and for the lists
// (js/listsrow.js). The menu of a section's heading (modules.html more_menus) has
// those that aren't pinned, each with a pin. Its Edit puts a row for each pinned
// one in the place of the section's lines (nav_more): unticked it is pinned no
// more, and the rows can be dragged into another order. Each change is saved at
// once, and what the server draws after it takes the place of what the page has
// (changes); a row keeps its place until the menu, or edit mode, closes (keepRows, dropKept).

import { covered, showToast } from './util.js';
import { sendWrite, whyNot } from './pagewrite.js';

// A section's changes of its pins, sent one after another. parts: what an answer
// draws again, by selectors that find it in the page as in the answer; put:
// puts those there. An answer is drawn only once nothing done since is still on
// its way or being dragged, so none is older than what it draws over; a change
// that wasn't saved gives back what was drawn last, and says why.
/** @param {() => string[]} parts @param {(drawn: Document) => void} put */
export function changes(parts, put) {
  let last = Promise.resolve(), open = 0, again = false;
  /** @type {Document|null} */
  let drawn = null;
  // Something is being changed: until the function it gives is called nothing
  // is drawn; with true, what was drawn last is put back then.
  const hold = () => {
    if (!drawn) {
      drawn = document.implementation.createHTMLDocument();
      for (const sel of parts()) {
        const el = document.querySelector(sel);
        if (el) boxFor(drawn, el).append(drawn.importNode(el, true));
      }
      // The ticks as the server drew them: a copy has the one just clicked.
      drawn.querySelectorAll('input').forEach(input => { input.checked = input.defaultChecked; });
    }
    open++;
    return (undo = false) => {
      again ||= undo;
      if (--open || !again) return;
      again = false;
      put(drawn);
    };
  };
  // Sends a change: send is given the keys ticked before it, and gives the
  // server's answer. wanted: whether an answer is one to draw.
  /** @param {(ticked: string[]) => Promise<Response>} send */
  const change = (send, { quiet = false, wanted = () => true } = {}) => {
    const release = hold();
    last = last.then(async () => {
      let why = '';
      try {
        const res = await send(ticked(drawn));
        const now = res.ok && new DOMParser().parseFromString(await res.clone().text(), 'text/html');
        if (!now || !now.querySelector('[data-drawn]')) why = await whyNot(res, "Can't tell whether that was saved");
        else if (wanted(now)) drawn = now;
      } catch (_) { why = "Can't tell whether that was saved: no answer from Zonewiki"; }
      if (why && !quiet) showToast(why);
      release(true);
    });
  };
  return { hold, change };
}

// What a change of the pins sends: fields, each a value or several; one without
// an answer in 20 seconds holds up the next no more.
/** @param {Record<string, string|string[]>} fields */
export function pinForm(fields) {
  const body = new URLSearchParams();
  for (const [name, values] of Object.entries(fields)) for (const value of [values].flat()) body.append(name, value);
  return { body, signal: AbortSignal.timeout(20000) };
}

// Where a copy of el goes in doc, so that its section's selectors find it.
function boxFor(doc, el) {
  const key = el.closest('.nav-section')?.dataset.section;
  if (!key) return doc.body;
  let box = doc.querySelector(`.nav-section[data-section="${key}"]`);
  if (!box) {
    box = doc.createElement('div');
    box.className = 'nav-section';
    box.setAttribute('data-section', key);
    doc.body.append(box);
  }
  return box;
}

const ticked = root => [...root.querySelectorAll('.nav-edit-row:not([data-fixed]):has(input[checked])')].map(row => row.dataset.row);

// What a change of the pins of the section key draws again, in either section.
export const sectionParts = key => {
  const at = `.nav-section[data-section="${key}"]`, of = key === 'tasks' ? 'lists' : key;
  return [`${at} .nav-dots`, `${at} .nav-unread`, `${at} .nav-edit-rows`,
    `.nav-edit-btn[data-of="${of}"]`, `.spaces-menu[data-module="more-${of}"] .spaces-menu-rows`];
};

// The rows that show in was, an open menu's or edit mode's, and that now, what
// takes its place, has no more, stay where they are: a list just pinned in the
// menu, one just unticked in edit mode, so that none moves from under the pointer
// and a slip is put right on the spot. Not where now has nothing to pin with
// (sharing mode, turned on in another tab).
function keepRows(was, now) {
  if (!was.getClientRects().length || was.closest('[data-all]') || !now.hasAttribute('data-pins')) return;
  now.dataset.manyNext = String(now.hasAttribute('data-many-left'));
  now.toggleAttribute('data-many-left', was.hasAttribute('data-many-left'));
  const halves = now.querySelectorAll('.nav-half');
  was.querySelectorAll('.nav-half').forEach((half, i) => {
    /** @type {HTMLElement|null} */
    let before = null;
    for (const row of half.querySelectorAll('[data-row]')) {
      let here = rowOf(now, row.dataset.row);
      if (!here) {
        here = /** @type {HTMLElement} */ (row.cloneNode(true));
        here.dataset.kept = '';
        here.querySelector('.spaces-menu-pin')?.setAttribute('aria-checked', 'true');
        const tick = here.querySelector('input');
        if (tick) tick.checked = tick.defaultChecked = false;   // the copy has what was clicked, too
        here.querySelector('.nav-edit-handle')?.remove();
        if (before) before.after(here); else halves[i].prepend(here);
      }
      before = here;
    }
  });
}
// Those rows go, and the find field is there by how many are left, as drawn.
function dropKept(box) {
  box.querySelectorAll('[data-kept]').forEach(row => row.remove());
  box.querySelectorAll('[data-many-next]').forEach(rows => {
    rows.toggleAttribute('data-many-left', rows.dataset.manyNext === 'true');
    delete rows.dataset.manyNext;
  });
}
const rowOf = (box, key) => box?.querySelector(`[data-row="${CSS.escape(key)}"]`);

// Puts what drawn has of parts in their places. What opens a menu stays the
// element it is; the sidebar stays where it was scrolled to, the focus on the
// row or the line it was on.
/** @param {Document} drawn @param {string[]} parts */
export function putParts(drawn, parts) {
  const sidebar = document.querySelector('.sidebar'), top = sidebar?.scrollTop;
  const had = document.activeElement, on = had?.closest('[data-row], .lists-rail-item, .nav-space');
  const rows = on?.closest('.nav-edit-rows') ? '.nav-edit-rows' : '.spaces-menu-rows';
  for (const sel of parts) {
    const now = drawn.querySelector(sel), was = document.querySelector(sel);
    if (!now || !was) continue;
    const copy = document.importNode(now, true);
    if (was.matches('.nav-edit-rows, .spaces-menu-rows')) keepRows(was, copy);
    if (!was.matches('.nav-dots, .nav-edit-btn')) { was.replaceWith(copy); continue; }
    for (const name of ['hidden', 'data-left', 'aria-label', 'title']) {
      if (copy.hasAttribute(name)) was.setAttribute(name, copy.getAttribute(name)); else was.removeAttribute(name);
    }
  }
  document.querySelectorAll('.spaces-menu .spaces-menu-filter').forEach(find => find.dispatchEvent(new Event('input')));
  if (sidebar) sidebar.scrollTop = top;
  if (!on || on.isConnected) return;
  const to = on.dataset.row ? `${rows} [data-row="${CSS.escape(on.dataset.row)}"] ${had.localName}`
    : on.matches('.lists-rail-item') ? `.lists-rail-item[data-place="${CSS.escape(on.dataset.place)}"]` : `.nav-space[href="${CSS.escape(on.getAttribute('href'))}"]`;
  document.querySelector(to)?.focus({ preventScroll: true });
}

// Ends the edit mode that is open: one at a time, so that Esc has one to end.
/** @type {(() => void)|null} */
let leave = null;

// The edit mode of the section key, and the pins in its menu: tick(row's key, '1' or '0', the keys ticked
// before) and order(the ticked keys in their new order, those before) send a
// change and give its answer. Gives settle, to be called once an answer is drawn.
/** @param {string} key @param {ReturnType<typeof changes>} pins
 *  @param {{tick: (key: string, pin: string, shown: string[]) => Promise<Response>, order: (keys: string[], shown: string[]) => Promise<Response>}} send */
export function editMode(key, pins, send) {
  const section = document.querySelector(`.nav-section[data-section="${key}"]`);
  const box = section?.querySelector('.nav-edit');
  const button = document.querySelector(`.nav-edit-btn[data-of="${key === 'tasks' ? 'lists' : key}"]`);
  if (!box || !button) return () => {};
  const sidebar = section.closest('.sidebar');
  const rows = () => [...box.querySelectorAll('.nav-edit-row')];
  const editing = () => section.classList.contains('is-editing');

  // Esc leaves edit mode, before the sidebar open over the page has the key;
  // what has the focus elsewhere keeps its own, and so does what lies over it.
  const onKey = e => {
    if (e.key !== 'Escape' || covered()) return;
    if (!sidebar.contains(document.activeElement) && document.activeElement !== document.body) return;
    e.preventDefault();
    e.stopPropagation();
    if (dragging) dragging(false);
    else done(true);
  };
  const leaveThis = () => done(false);
  const gone = () => { if (editing() && !box.getClientRects().length) done(false); };
  function start() {
    leave?.();
    leave = leaveThis;
    section.classList.add('is-editing');
    box.hidden = false;
    window.addEventListener('keydown', onKey, true);
    box.querySelector('input')?.focus({ preventScroll: true });
    section.scrollIntoView({ block: 'nearest' });
    requestAnimationFrame(gone);   // out of sight before it was ever drawn: no change of size tells
  }
  function done(refocus) {
    dragging?.(false);
    if (leave === leaveThis) leave = null;
    section.classList.remove('is-editing');
    box.hidden = true;
    dropKept(box);
    window.removeEventListener('keydown', onKey, true);
    if (refocus) section.querySelector('.nav-dots')?.focus({ preventScroll: true });
  }
  button.addEventListener('click', start);
  box.querySelector('.nav-edit-done').addEventListener('click', () => done(true));
  // The section folded, the sidebar collapsed or closed: edit mode is over.
  new ResizeObserver(gone).observe(box);

  // One ticked again goes where it stands, not last. One with a place of its own
  // (data-fixed: All tasks) is in no order.
  box.addEventListener('change', e => {
    const row = e.target.closest('.nav-edit-row'), on = e.target.checked;
    if (!row) return;
    pins.change(shown => send.tick(row.dataset.row, on ? '1' : '0', shown));
    const now = keys();
    if (on && !('fixed' in row.dataset)) pins.change(shown => send.order(now, shown));
  });

  // A row's pin in the menu: it says so at once. Enter held pins once.
  const menu = button.closest('.spaces-menu'), pinOf = e => e.target.closest('.spaces-menu-pin');
  menu.addEventListener('click', e => {
    const pin = pinOf(e);
    if (!pin) return;
    const on = pin.getAttribute('aria-checked') !== 'true', { row } = pin.closest('[data-row]').dataset;
    pins.change(shown => send.tick(row, on ? '1' : '0', shown));
    pin.setAttribute('aria-checked', String(on));
  });
  menu.addEventListener('keydown', e => { if (e.key === 'Enter' && e.repeat && pinOf(e)) e.preventDefault(); });
  new MutationObserver(() => { if (menu.hidden) dropKept(menu); }).observe(menu, { attributeFilter: ['hidden'] });

  // The rows of row's half, one just unticked too, in their order.
  const beside = row => [...row.parentElement.children].filter(el => !('fixed' in /** @type {HTMLElement} */ (el).dataset));
  const keys = () => rows().filter(row => !('fixed' in row.dataset) && row.querySelector('input').checked).map(row => row.dataset.row);
  // Puts row one place on (by: 1 or -1): the other goes past it, so that it
  // keeps the pointer and the focus. Whether there was one.
  function step(row, by) {
    const all = beside(row), other = all[all.indexOf(row) + by];
    if (other) row[by > 0 ? 'before' : 'after'](other);
    return !!other;
  }

  // ↑ and ↓ go through the rows; on a handle they move its row.
  box.addEventListener('keydown', e => {
    const by = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!by || e.ctrlKey || e.metaKey || e.altKey) return;
    e.preventDefault();
    const row = e.target.closest('.nav-edit-row');
    if (row && e.target.closest('.nav-edit-handle')) {
      const release = pins.hold();
      if (step(row, by)) {
        const now = keys();
        pins.change(shown => send.order(now, shown));
        row.scrollIntoView({ block: 'nearest' });
      }
      release();
      return;
    }
    const stops = rows().map(r => r.querySelector('input'));
    if (!stops.length) return;
    stops[(stops.indexOf(row ? row.querySelector('input') : stops[by > 0 ? stops.length - 1 : 0]) + by + stops.length) % stops.length].focus();
  });

  // Dragging a row by its handle, with the mouse or a finger. dragging(keep) ends
  // it: the order saved, or as it was.
  /** @type {((keep: boolean) => void)|null} */
  let dragging = null;
  box.addEventListener('pointerdown', e => {
    const handle = e.target.closest('.nav-edit-handle');
    if (!handle || dragging || e.button) return;
    const row = handle.closest('.nav-edit-row'), was = keys(), release = pins.hold();
    let y = e.clientY, frame = 0;
    const middle = el => { const r = el.getBoundingClientRect(); return r.top + r.height / 2; };
    // Once a frame, as at the sidebar's edge it scrolls under a finger that rests.
    const follow = () => {
      const b = sidebar.getBoundingClientRect(), head = box.querySelector('.nav-edit-top').getBoundingClientRect().bottom;
      sidebar.scrollTop += y < Math.max(b.top, head) + 16 ? -6 : y > b.bottom - 32 ? 6 : 0;
      const all = beside(row), at = all.indexOf(row);
      if (all[at - 1] && y < middle(all[at - 1])) step(row, -1);
      else if (all[at + 1] && y > middle(all[at + 1])) step(row, 1);
      frame = requestAnimationFrame(follow);
    };
    const move = m => { if (m.pointerId === e.pointerId) y = m.clientY; };
    const up = m => { if (m.pointerId === e.pointerId) dragging?.(m.type === 'pointerup'); };
    dragging = keep => {
      dragging = null;
      cancelAnimationFrame(frame);
      for (const [type, fn] of ends) document.removeEventListener(type, fn);
      row.classList.remove('is-dragging');
      const now = keys(), moved = now.join('\n') !== was.join('\n');
      if (keep && moved) pins.change(shown => send.order(now, shown));
      release(!keep && moved);
    };
    /** @type {[string, (m: PointerEvent) => void][]} */
    const ends = [['pointermove', move], ['pointerup', up], ['pointercancel', up]];
    for (const [type, fn] of ends) document.addEventListener(type, fn);
    row.classList.add('is-dragging');
    try { handle.setPointerCapture(e.pointerId); } catch (_) { /* gone already */ }
    frame = requestAnimationFrame(follow);
  });

  // An answer without rows (sharing mode, turned on in another tab) ends it.
  return () => { if (editing() && !rows().length) done(false); };
}

// ── The spaces ───────────────────────────────────────────────────────────────
const SPACES = '.nav-section[data-section="spaces"]';
const spaceParts = () => [`${SPACES} .nav-spaces[data-of="private"]`, `${SPACES} .nav-spaces[data-of="spaces"]`, ...sectionParts('spaces')];
const spacePins = changes(spaceParts, drawn => { putParts(drawn, spaceParts()); spacesDrawn(); });
const atView = fields => pinForm({ at: location.pathname, ...fields });
const spacesDrawn = editMode('spaces', spacePins, {
  tick: (space, pin, shown) => sendWrite('/api/pin-space', atView({ space, pin, shown })),
  order: (space, shown) => sendWrite('/api/pin-space-order', atView({ space, shown })),
});
