// The sidebar's edit mode (modules.html nav_more), the same for the spaces and
// for the lists (js/listsrow.js): Edit in the menu of a section's heading puts a
// row for each in the place of its lines; a tick pins it, the ticked ones can be
// dragged into another order, and each change is saved at once. What the
// server draws after it takes the place of what the page has (changes).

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

const ticked = root => [...root.querySelectorAll('.nav-edit-row:has(input[checked])')].map(row => row.dataset.row);

// What a change of the pins of the section key draws again, in either section.
export const sectionParts = key => {
  const at = `.nav-section[data-section="${key}"]`, of = key === 'tasks' ? 'lists' : key;
  return [`${at} .nav-dots`, `${at} .nav-unread`, `${at} .nav-more`, `${at} .nav-edit-rows`,
    `.nav-edit-btn[data-of="${of}"]`, `.spaces-menu[data-module="more-${of}"] .spaces-menu-rows`];
};

// Puts what drawn has of parts in their places. What opens a menu stays the
// element it is; the sidebar stays where it was scrolled to, the focus on the
// row or the line it was on.
/** @param {Document} drawn @param {string[]} parts */
export function putParts(drawn, parts) {
  const sidebar = document.querySelector('.sidebar'), top = sidebar?.scrollTop;
  const had = document.activeElement, on = had?.closest('.nav-edit-row, .lists-rail-item, .nav-space');
  for (const sel of parts) {
    const now = drawn.querySelector(sel), was = document.querySelector(sel);
    if (!now || !was) continue;
    const copy = document.importNode(now, true);
    if (!was.matches('.nav-dots, .nav-more, .nav-edit-btn')) { was.replaceWith(copy); continue; }
    was.hidden = copy.hidden;
    if (copy.hasAttribute('aria-label')) was.setAttribute('aria-label', copy.getAttribute('aria-label'));
    was.replaceChildren(...copy.childNodes);
  }
  document.querySelectorAll('.spaces-menu .spaces-menu-filter, .nav-edit .spaces-menu-filter').forEach(find => find.dispatchEvent(new Event('input')));
  if (sidebar) sidebar.scrollTop = top;
  if (!on || on.isConnected) return;
  const to = on.matches('.nav-edit-row') ? `.nav-edit-row[data-row="${CSS.escape(on.dataset.row)}"] ${had.localName}`
    : on.matches('.lists-rail-item') ? `.lists-rail-item[data-place="${CSS.escape(on.dataset.place)}"]` : `.nav-space[href="${CSS.escape(on.getAttribute('href'))}"]`;
  document.querySelector(to)?.focus({ preventScroll: true });
}

// Ends the edit mode that is open: one at a time, so that Esc has one to end.
/** @type {(() => void)|null} */
let leave = null;

// The edit mode of the section key: tick(row's key, '1' or '0', the keys ticked
// before) and order(the ticked keys in their new order, those before) send a
// change and give its answer. Gives settle, to be called once an answer is drawn.
/** @param {string} key @param {ReturnType<typeof changes>} pins
 *  @param {{tick: (key: string, pin: string, shown: string[]) => Promise<Response>, order: (keys: string[], shown: string[]) => Promise<Response>}} send */
export function editMode(key, pins, send) {
  const section = document.querySelector(`.nav-section[data-section="${key}"]`);
  const box = section?.querySelector('.nav-edit');
  const button = document.querySelector(`.nav-edit-btn[data-of="${key === 'tasks' ? 'lists' : key}"]`);
  if (!box || !button) return () => {};
  const sidebar = section.closest('.sidebar'), find = box.querySelector('input[type="search"]');
  const rows = () => [...box.querySelectorAll('.nav-edit-row')];
  const editing = () => section.classList.contains('is-editing');

  const filter = () => {
    const q = find.value.trim().toLowerCase().replace(/^#/, '');
    rows().forEach(row => { row.hidden = !row.textContent.toLowerCase().includes(q); });
    box.classList.toggle('is-found', q !== '');   // some rows are out of sight: no order to drag them into
    const line = box.querySelector('.nav-edit-sep');
    if (line) line.hidden = [...box.querySelectorAll('.nav-edit-half')].some(half => !half.querySelector('.nav-edit-row:not([hidden])'));
  };
  find.addEventListener('input', filter);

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
    find.value = '';
    filter();
    window.addEventListener('keydown', onKey, true);
    find.focus({ preventScroll: true });
    section.scrollIntoView({ block: 'nearest' });
    requestAnimationFrame(gone);   // out of sight before it was ever drawn: no change of size tells
  }
  function done(refocus) {
    dragging?.(false);
    if (leave === leaveThis) leave = null;
    section.classList.remove('is-editing');
    box.hidden = true;
    window.removeEventListener('keydown', onKey, true);
    if (refocus) section.querySelector('.nav-dots')?.focus({ preventScroll: true });
  }
  button.addEventListener('click', start);
  box.querySelector('.nav-edit-done').addEventListener('click', () => done(true));
  // The section folded, the sidebar collapsed or closed: edit mode is over.
  new ResizeObserver(gone).observe(box);

  box.addEventListener('change', e => {
    const row = e.target.closest('.nav-edit-row');
    if (row) pins.change(shown => send.tick(row.dataset.row, e.target.checked ? '1' : '0', shown));
  });

  // The ticked rows beside row in its half, in their order.
  const beside = row => [...row.parentElement.children].filter(el => el.querySelector('.nav-edit-handle'));
  const keys = () => rows().filter(row => row.querySelector('.nav-edit-handle')).map(row => row.dataset.row);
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
    const stops = [find, ...rows().filter(r => !r.hidden).map(r => r.querySelector('input'))];
    stops[(stops.indexOf(row ? row.querySelector('input') : find) + by + stops.length) % stops.length].focus();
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
const spaceParts = () => [`${SPACES} .nav-spaces[data-of="private"]`, `${SPACES} .nav-sep`, `${SPACES} .nav-spaces[data-of="spaces"]`, ...sectionParts('spaces')];
const spacePins = changes(spaceParts, drawn => { putParts(drawn, spaceParts()); spacesDrawn(); });
const atView = fields => pinForm({ at: location.pathname, ...fields });
const spacesDrawn = editMode('spaces', spacePins, {
  tick: (space, pin, shown) => sendWrite('/api/pin-space', atView({ space, pin, shown })),
  order: (space, shown) => sendWrite('/api/pin-space-order', atView({ space, shown })),
});
