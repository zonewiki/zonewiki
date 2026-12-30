import { sendWrite, whyNot } from './pagewrite.js';
import { buttonMenu, showToast, whileUsed } from './util.js';

// A line said once after a move (templates/folder.html, view.html, edit.html):
// the parameters that brought it (data-said, parted by spaces) leave the
// address, so a reload or a copied link says it no more, nor names a place.
// Before the trail's record below, which keeps the address.
for (const line of document.querySelectorAll('[data-said]')) {
  const url = new URL(location.href);
  for (const name of line.dataset.said.split(' ')) url.searchParams.delete(name);
  history.replaceState(null, '', url);
}

// ── Navigation trail ─────────────────────────────────────────────────────────

// The trail is kept for the browser's tab (sessionStorage), with whom it is
// of (the body's data-user; '' for no one signed in): who signs in next in
// that tab starts a trail of their own, and never gets the pages, nor their
// titles, of the one before, which may be in a space they aren't in.
const TRAIL_KEY = 'zoneHistory';
export function readTrail() {
  try {
    const t = JSON.parse(sessionStorage.getItem(TRAIL_KEY) || 'null');
    return t && t.who === (document.body.dataset.user || '') && Array.isArray(t.pages) ? t.pages : [];
  } catch (_) { return []; }
}
function writeTrail(pages) {
  try { sessionStorage.setItem(TRAIL_KEY, JSON.stringify({ who: document.body.dataset.user || '', pages })); } catch (_) {}
}

// Each view with a name for it (the breadcrumb's data-slug) is added to the
// trail, the last six; visiting one already in it moves it to the end. The
// breadcrumb itself shows where the view is, not the trail.
(function () {
  const bc = document.querySelector('.breadcrumb[data-slug]');
  const slug = bc?.dataset.slug;
  if (!slug) return;
  const hist = readTrail().filter(p => p.slug !== slug);
  hist.push({ slug, title: bc.dataset.title, sign: bc.dataset.sign, url: window.location.pathname + window.location.search });
  writeTrail(hist.slice(-6));
}());

// ── A narrow breadcrumb ──────────────────────────────────────────────────────
// Where the row has no room for every name whole (a deep folder, a phone),
// the folders in the middle leave it, the outermost first, and a "…" stands
// in their place, until every name left shows whole or at least MIN_CRUMB
// wide. The first crumb (the place, or the main space), the nearest folder
// and the page stay. Again whenever the row's width changes.

(function () {
  const MIN_CRUMB = 72;
  for (const bc of document.querySelectorAll('.breadcrumb')) {
    const crumbs = [...bc.querySelectorAll(':scope > .breadcrumb-sep + :not(.breadcrumb-right)')];
    // The folders the view is in (.crumb-folder: a folder view's own is the
    // last crumb), but the nearest; never the page or what follows it.
    const middle = crumbs.filter(el => el.classList.contains('crumb-folder') && el !== crumbs.at(-1)).slice(0, -1);
    if (!middle.length) continue;
    const more = document.createElement('span');
    more.className = 'crumb-more';
    more.textContent = '…';
    more.setAttribute('aria-hidden', 'true');   // says nothing a reader could use
    const sep = middle[0].previousElementSibling.cloneNode(true);
    middle[0].before(more, sep);
    const cramped = () => crumbs.some(el => el.offsetParent && el.scrollWidth > el.clientWidth && el.clientWidth < MIN_CRUMB);
    // A folder goes with the separator after it.
    const setOff = (el, off) => {
      el.classList.toggle('crumb-off', off);
      el.nextElementSibling.classList.toggle('crumb-off', off);
    };
    const fit = () => {
      more.hidden = sep.hidden = true;
      middle.forEach(el => setOff(el, false));
      for (const el of middle) {
        if (!cramped()) break;
        setOff(el, true);
        more.hidden = sep.hidden = false;
      }
    };
    let width = null;
    new ResizeObserver(([entry]) => {
      if (entry.contentRect.width !== width) fit();
      width = entry.contentRect.width;
    }).observe(bc);
  }
}());

// ── Backlinks chip ───────────────────────────────────────────────────────────
// The "← N" chip lists the linking pages on hover and jumps to the Backlinks
// section when clicked. Touch has no hover, so there a tap toggles the list
// instead of scrolling the page down; a tap anywhere else closes it.

(function () {
  document.addEventListener('click', e => {
    const open = document.querySelector('.breadcrumb-right.bl-open');
    const chip = e.target.closest('.bl-count');
    if (chip && matchMedia('(hover: none)').matches) {
      e.preventDefault();
      chip.parentElement.classList.toggle('bl-open');
      return;
    }
    if (open && !e.target.closest('.bl-tooltip')) open.classList.remove('bl-open');
  });
}());

// ── Side column: the section being read ──────────────────────────────────────
// On big screens a page's table of contents is in the right column (railToc
// in go/internal/web/views.go, templates/partials/page.html); it marks the section whose heading was scrolled past
// last, and at the end of the page the last one that came into view. The
// editor's list changes as its text does: it hands its entries over
// (followToc, js/edittoc.js), each a link and where its heading is in the
// window (null: not shown).

let tocEntries = [...document.querySelectorAll('.rail-toc a[href^="#"]')].map(a => {
  const h = document.getElementById(decodeURIComponent(a.hash.slice(1)));
  // A heading in a folded section has no box: it counts as not reached.
  return [a, () => (h?.getClientRects().length ? h.getBoundingClientRect().top : null)];
});
let tocQueued = false;
function markToc() {
  tocQueued = false;
  if (!tocEntries.length) return;
  const atEnd = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 2;
  // 120px down, or below the bars where they take more (the markdown
  // editor's: a heading the TOC scrolled to is there).
  const room = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;
  const line = atEnd ? window.innerHeight : Math.max(120, room + 2);
  let current = 0;
  tocEntries.forEach(([, top], i) => { const t = top(); if (t !== null && t < line) current = i; });
  tocEntries.forEach(([a], i) => {
    a.classList.toggle('active', i === current);
    if (i === current) a.setAttribute('aria-current', 'location');
    else a.removeAttribute('aria-current');
  });
  // A long TOC scrolls in its box: keep the marked entry in view (by
  // scrolling the box only, never the page).
  const a = tocEntries[current][0], box = a.closest('.rail-toc');
  if (box && box.scrollHeight > box.clientHeight) {
    const top = a.getBoundingClientRect().top - box.getBoundingClientRect().top + box.scrollTop, margin = 32;
    if (top < box.scrollTop + margin) box.scrollTop = top - margin;
    else if (top + a.offsetHeight > box.scrollTop + box.clientHeight - margin)
      box.scrollTop = top + a.offsetHeight - box.clientHeight + margin;
  }
}
const queueToc = () => { if (!tocQueued) { tocQueued = true; requestAnimationFrame(markToc); } };
window.addEventListener('scroll', queueToc, { passive: true });
window.addEventListener('resize', queueToc);
markToc();

export function followToc(entries) {
  tocEntries = entries;
  queueToc();
}

// ── On this page, as a menu ──────────────────────────────────────────────────
// Where the column doesn't show (a narrower window, the editor's preview in
// its place) the button On this page, or on a phone the entry in the page's
// ⋯ (js/pagemenu.js), opens the column itself over the page (.rail.open;
// style.css), its links left out: one list, marked and kept as in the column.
// It is no role=menu: its items are links. The focus goes to the section
// being read; ↑/↓ and Tab move, and Tab past an end, Esc and a click outside
// give it back. A choice goes there and closes it, and so does whatever takes
// the focus elsewhere, changes the window's or the page's column's width (the
// button moves), or starts a presentation.

const tocButton = document.querySelector('.toc-btn');
const rail = document.getElementById('page-rail');
const tocBackdrop = document.querySelector('.toc-backdrop');
let tocOpener = null;   // what opened it, while it is open
let tocWidths = '';     // widthsNow() then
const widthsNow = () => `${window.innerWidth} ${document.querySelector('.page-col').offsetWidth}`;

export function openToc(opener) {
  tocOpener = opener;
  tocWidths = widthsNow();
  const r = opener.getBoundingClientRect();
  rail.style.setProperty('--toc-top', `${r.bottom + 4}px`);
  rail.style.setProperty('--toc-right', `${Math.max(4, document.documentElement.clientWidth - r.right)}px`);
  rail.classList.add('open');
  rail.tabIndex = -1;
  tocBackdrop.hidden = false;
  tocButton.setAttribute('aria-expanded', 'true');
  rail.dispatchEvent(new Event('zone:toc-open'));   // the editor's list is made now (js/edittoc.js)
  markToc();
  window.addEventListener('keydown', onTocKey, true);
  document.addEventListener('focusin', onTocFocus);
  (rail.querySelector('.rail-toc:not([hidden]) a.active') || rail).focus({ preventScroll: true });
}

function closeToc(refocus) {
  if (!tocOpener) return;
  const opener = tocOpener;
  tocOpener = null;
  window.removeEventListener('keydown', onTocKey, true);
  document.removeEventListener('focusin', onTocFocus);
  rail.classList.remove('open');
  rail.removeAttribute('tabindex');
  tocBackdrop.hidden = true;
  tocButton.setAttribute('aria-expanded', 'false');
  if (refocus) opener.focus({ preventScroll: true });
}

// On the window in the capture phase: before the page's other keys.
function onTocKey(e) {
  if (!['Escape', 'Tab', 'ArrowDown', 'ArrowUp'].includes(e.key)) return;
  e.stopPropagation();
  // Asked for at each key: the editor's list changes with its text.
  const links = [...rail.querySelectorAll('a')].filter(a => a.getClientRects().length);
  const at = links.indexOf(document.activeElement);
  if (e.key === 'Escape') {
    e.preventDefault();
    closeToc(true);
  } else if (e.key === 'Tab') {
    // Past the end the browser goes on from the button; before the start, to it.
    if (e.shiftKey ? at > 0 : at < links.length - 1) return;
    if (e.shiftKey) e.preventDefault();
    closeToc(true);
  } else {
    e.preventDefault();
    const next = e.key === 'ArrowDown' ? at + 1 : Math.max(at, 0) - 1;
    links.at(next % links.length)?.focus();
  }
}

function onTocFocus(e) {
  if (!rail.contains(e.target)) closeToc(false);
}

if (tocButton) {
  tocButton.hidden = false;
  document.querySelector('.page-menu .toc-item')?.removeAttribute('hidden');
  tocButton.addEventListener('click', () => openToc(tocButton));
  tocBackdrop.addEventListener('click', () => closeToc(true));
  rail.addEventListener('click', e => { if (e.target.closest('a')) closeToc(false); });
  // Only the widths count: a phone's window changes its height as its address
  // bar goes, the page's column as the text grows. F2 changes the column's,
  // or in a wide window only takes the button away, as the right column is back.
  const onSize = () => {
    if (tocOpener && (widthsNow() !== tocWidths || !tocOpener.getClientRects().length)) closeToc(true);
  };
  window.addEventListener('resize', onSize);
  const sizes = new ResizeObserver(onSize);
  sizes.observe(tocButton);
  sizes.observe(document.querySelector('.page-col'));
  // The key p clicks it too. The focus doesn't go to the button, which Space
  // would press under the slides.
  document.getElementById('present-btn')?.addEventListener('click', () => closeToc(false));
  // A browser that keeps the page shows it again as it was.
  window.addEventListener('pagehide', () => closeToc(false));
}

// "Back to top" under the column's TOC, once the page has scrolled a
// screen down.
(function () {
  const link = document.querySelector('.rail-top');
  if (!link) return;
  const update = () => { link.hidden = window.scrollY < window.innerHeight; };
  window.addEventListener('scroll', update, { passive: true });
  update();
  link.addEventListener('click', e => {
    e.preventDefault();
    const smooth = !matchMedia('(prefers-reduced-motion: reduce)').matches;
    window.scrollTo({ top: 0, behavior: smooth ? 'smooth' : 'auto' });
    if (location.hash) history.replaceState(null, '', location.pathname + location.search);
  });
}());

// The column's two boxes scroll on their own
// where they have more than their room; a fade at the top or bottom edge
// (.rail-more-above/-below) says there is more. Looked at again when the box
// changes size: the window, its content (the editor's list), its neighbour.
(function () {
  const update = box => {
    box.classList.toggle('rail-more-above', box.scrollTop > 1);
    box.classList.toggle('rail-more-below', box.scrollTop + box.clientHeight < box.scrollHeight - 1);
  };
  const sizes = new ResizeObserver(entries => entries.forEach(e => update(e.target)));
  document.querySelectorAll('.rail-toc, .rail-links').forEach(box => {
    box.addEventListener('scroll', () => update(box), { passive: true });
    sizes.observe(box);
  });
}());

// A page's sheet is as wide as other views' (style.css, Side columns) unless
// something on it needs more room: a table, code block or image wider than
// the text. Then .sheet-wide gives it a wider sheet beside the column, so the
// wide thing stays on the white. Measured with the room it would have (the
// class on, then off again if nothing needs it), first before the page is
// painted (layout.html loads this script with blocking="render"; where a
// browser doesn't know that, the column moves once on load), again when the
// window or the page's content changes size (an image loading, a section
// unfolding). Once wide it stays so while the page is open: folding the
// section with the wide thing doesn't move the column under the reader. A
// table that can't be as narrow as the sheet it got, or as the list item or
// quote it is in, scrolls in itself (.table-scrolls), at any width.
// The visual editor's sheet goes by the same rule (js/editor.js).
const bigWindow = matchMedia('(min-width: 78.75em)');   // the right column's (style.css, Side columns)

// Whether something straight in text (a .page-content on the sheet) is wider
// than the text.
export function widerThanText(text) {
  const limit = text.clientWidth + 1;
  return [...text.querySelectorAll(':scope > :is(pre, table, p.img-block)')].some(el => el.offsetWidth > limit);
}

// The rule for col, a sheet: a function that sets its width for the window
// as it is, asking needed() (the wider sheet on) until it was once.
export function sheetWidth(col, needed) {
  let wide = false;
  return () => {
    col.classList.toggle('sheet-wide', bigWindow.matches);
    if (bigWindow.matches && !wide) {
      wide = needed();
      col.classList.toggle('sheet-wide', wide);
    }
  };
}

(function () {
  const col = document.querySelector('.page-grid > .page-col');
  const text = col && col.querySelector(':scope > .page-content');
  if (!text) return;
  const roomIn = el => {
    const style = getComputedStyle(el);
    return el.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight) + 1;
  };
  const fitSheet = sheetWidth(col, () => widerThanText(text));
  let queued = false;
  const update = () => {
    queued = false;
    const tables = [...text.querySelectorAll('table')];
    tables.forEach(t => t.classList.remove('table-scrolls'));
    fitSheet();
    // One straight on the page may be as wide as the sheet (style.css).
    tables.filter(t => t.offsetWidth > roomIn(t.parentElement === text ? col : t.parentElement))
      .forEach(t => t.classList.add('table-scrolls'));
  };
  const queue = () => { if (!queued) { queued = true; requestAnimationFrame(update); } };
  update();
  bigWindow.addEventListener('change', queue);
  new ResizeObserver(queue).observe(text);
}());

// ── Modules ─────────────────────────────────────────────────────────────────
// The sidebar and the phone's bottom bar link to the
// modules; the server marks the current one (aria-current). The Tasks
// links carry the counts of tasks due and in Focus.

// The server renders the counts into the page (no change of width after it
// has painted); refreshDueBadge keeps them current: every minute, when the
// tab comes back, and after tasks writes (tasks.js). The task list
// switcher's places (.tasks-place, and their lines in the sidebar,
// .lists-rail-place) carry counts too, refreshed with them.
const tasksLinks = document.querySelectorAll('.module-link[data-module="tasks"]');
// Where else their counts stand: the heading of the sidebar's Tasks, and its
// first line where that is All tasks (task_lists.html lists_rail).
const tasksHeading = document.querySelector('.nav-section[data-section="tasks"] > .sidebar-heading');
const allTasksLine = () => document.querySelector('.lists-rail-all:has(.module-counts)');
// (Both asked for at each refresh: a pin or a list made on the page draws the
// lines and the row again, js/listsrow.js.)
const placesNow = () => document.querySelectorAll('.tasks-place[data-place], .lists-rail-place[data-place]');

function showCount(el, n) {
  const text = n > 0 ? String(n) : '';
  if (el && el.textContent !== text) el.textContent = text;
  if (el) el.hidden = !(n > 0);
}

// The answer's Zone-Tasks header is a word that changes with every write to
// the lists the page holds (pageScopes), not with one elsewhere. The page keeps the word of the tasks it holds
// (<body data-tasks-word>, set where they are loaded: js/taskdata.js). When
// the minute's own asking (poll) finds another word, someone changed a task
// since: the page's task lists are told (zone:tasks-changed; tasks.js loads
// them again when idle). A refresh after this page's own write only takes
// note of the word. While a list says that some tasks couldn't be read
// (.tasks-part), the poll tells them each time: a file that can be read again
// is the same file, and leaves the word as it is.
// What the page's task lists hold, for the word: their lists' refs, ","
// between; '' when one of them holds more than a list (My tasks, All tasks,
// a tag's view): then any write the user sees counts.
export function pageScopes() {
  const scopes = [];
  for (const app of document.querySelectorAll('.tasks-app:not([data-headless])')) {
    const d = app.dataset;
    if (d.initMine || !d.initList) return '';
    scopes.push(d.initList);
  }
  return scopes.join(',');
}
export async function refreshDueBadge(poll = false) {
  if (!tasksLinks.length) return;
  try {
    const places = placesNow();
    const held = pageScopes();
    const query = [places.length ? 'places=1' : '', held ? 'held=' + encodeURIComponent(held) : ''].filter(Boolean).join('&');
    const res = await fetch('/api/tasks/due-count' + (query ? '?' + query : ''));
    if (!res.ok) return;   // an error says nothing of the counts: they stay
    const c = await res.json();
    const word = res.headers.get('Zone-Tasks');
    const had = document.body.dataset.tasksWord;
    const changed = poll === true && (word && had && word !== had
      || document.querySelector('.tasks-app:not([data-headless]) .tasks-part:not([hidden])'));
    // After this page's own write the word is its own; a poll leaves it to
    // the lists' load, so a list that was busy is told again next minute.
    if (word && had && poll !== true) document.body.dataset.tasksWord = word;
    if (changed) document.dispatchEvent(new CustomEvent('zone:tasks-changed'));
    const line = allTasksLine();
    [...tasksLinks, tasksHeading, line].forEach(a => {
      if (!a) return;
      showCount(a.querySelector('.module-due'), c.count);
      showCount(a.querySelector('.module-focus'), c.focus);
      if (a !== line) a.title = c.title;
    });
    // What is new for the user, of every kind: the bell (Updates).
    document.querySelectorAll('.top-updates-count').forEach(el => showCount(el, c.updates || 0));
    // The counts as they are now, for a page that shows what they count
    // (Updates asks for its rows again: js/updates.js).
    document.dispatchEvent(new CustomEvent('zone:counts', { detail: c }));
    places.forEach(a => {
      const p = c.places?.[a.dataset.place];
      showCount(a.querySelector('.module-due'), p ? p.count : 0);
      showCount(a.querySelector('.module-focus'), p ? p.focus : 0);
      showCount(a.querySelector('.module-new'), p ? p.new || 0 : 0);
    });
  } catch (e) {}
}

if (tasksLinks.length) {
  // Every minute while someone uses the page, and when the tab comes back.
  whileUsed(() => refreshDueBadge(true), 60000);
  // A page restored from the back/forward cache shows old counts.
  window.addEventListener('pageshow', e => { if (e.persisted) refreshDueBadge(); });
}

// ── The user menu, and the spaces' ───────────────────────────────────────────
// A menu rendered hidden, opened under the button that was pressed
// (buttonMenu in js/util.js). The user button
// (the sidebar's foot, a phone's top right) opens one for whoever is signed in (.module-menu: Settings, Help,
// who is signed in, Sign out). The others are of spaces and lists (.spaces-menu),
// opened by a link that without JavaScript goes to their page: the ⋯ under a
// section's lines opens the one of all its spaces (/spaces) or lists (/tasks);
// on the strip, which has no lines, Spaces opens the made ones (/spaces too,
// where a phone's tab goes) and Private, as the tab does, the private ones
// (/private), each space a link to its home. A menu with a find field (the ⋯'s,
// the others' with many) opens on it, empty: typing hides the rows without what
// is typed (Manage spaces… stays), and the line between the halves once one has
// none left; ↓ goes to the first left, Enter opens it. A row's pin leaves the
// menu open (rowsPin). opens(button): whether it opens the menu now; else it
// is the link it says (Private, beside the names).
function popoverMenu(menu, backdrop, buttons, opens = () => true) {
  if (!menu || !backdrop || !buttons.length) return;
  const { open, close, toggle } = buttonMenu(menu, backdrop, { left: true });
  const find = menu.querySelector('input[type="search"]');
  const choices = () => [...menu.querySelectorAll('.spaces-menu-row, [role="menuitem"]:not(.spaces-menu-manage, .spaces-menu-row *)')];   // a list made meanwhile is one
  const filter = () => {
    const q = find.value.trim().toLowerCase().replace(/^#/, ''), rows = choices();
    rows.forEach(row => { row.hidden = !row.textContent.toLowerCase().includes(q); });
    const line = menu.querySelector('.spaces-menu > .task-menu-sep');
    if (!line) return;
    const left = rows.filter(row => !row.hidden).map(row => !!(line.compareDocumentPosition(row) & Node.DOCUMENT_POSITION_FOLLOWING));
    line.hidden = !left.includes(true) || !left.includes(false);
  };
  const emptyFind = () => { if (find) { find.value = ''; filter(); } };
  find?.addEventListener('input', filter);
  find?.addEventListener('keydown', e => {
    const first = choices().find(row => !row.hidden);
    if (e.key !== 'Enter' || find.value.trim() === '' || !first) return;
    e.preventDefault();
    (first.querySelector('a') ?? first).click();
  });
  buttons.forEach(btn => {
    btn.addEventListener('click', e => {
      if (!opens(btn)) return;
      // A link that opens a menu: with Ctrl, Shift or the middle button it is a link.
      if (btn.tagName === 'A') {
        if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
      }
      emptyFind();
      toggle(btn);
    });
    // ↓ on the button opens it too, and Space on a link, as on a button.
    btn.addEventListener('keydown', e => {
      if ((e.key === 'ArrowDown' || (e.key === ' ' && btn.tagName === 'A')) && menu.hidden && opens(btn)) { e.preventDefault(); emptyFind(); open(btn); }
    });
  });
  menu.addEventListener('click', e => { if (e.target !== find && !e.target.closest('.spaces-menu-pin')) close(false); });
}
popoverMenu(document.querySelector('.module-menu:not(.spaces-menu)'),
  document.querySelector('.module-menu-backdrop:not(.spaces-menu-backdrop)'), document.querySelectorAll('.module-menu-btn'));
document.querySelectorAll('.spaces-menu').forEach(menu => {
  const key = menu.dataset.module;
  const lines = [...document.querySelectorAll({ private: '.module-link[data-module="private"]',
    spaces: '.module-switch .module-link[data-module="spaces"]' }[key] ?? `.nav-more[data-of="${key}"]`)];
  // Beside the private spaces' own lines Private is the link to the personal
  // one; on the strip, which hides them, it opens the menu, as a phone's tab.
  // Pins can leave none of theirs a line: the heading says which it is.
  const names = key === 'private' && document.querySelector('.nav-section[data-section="spaces"] > .sidebar-heading');
  const opens = line => !(names && names.getClientRects().length && line.matches('.sidebar .module-link'));
  const mark = () => lines.forEach(line => {
    if (!opens(line)) { line.removeAttribute('aria-haspopup'); line.removeAttribute('aria-expanded'); return; }
    line.setAttribute('aria-haspopup', 'menu');
    if (!line.hasAttribute('aria-expanded')) line.setAttribute('aria-expanded', 'false');
  });
  mark();
  if (names) new ResizeObserver(mark).observe(names);
  popoverMenu(menu, document.querySelector(`.spaces-menu-backdrop[data-module="${key}"]`), lines, opens);
});

// ── Pinned spaces and lists ──────────────────────────────────────────────────
// A row's pin in the menu of all spaces, or of all lists (js/listsrow.js), pins
// what it names to the sidebar, or unpins it: send(key, pin, signal) sends it
// (key: the row's; pin: '1' or '0') and gives the server's answer, the lines and
// the menu as they are after it, which put(drawn) puts on the page: the pin is
// saved then. One without the menu isn't the route's (a proxy's page), and may
// have come instead of it, as no answer may: whether it is saved isn't known. By
// the answer every row says whether it is pinned: also one pinned in another
// tab, or by a press whose answer was lost. The presses go one after another
// (turn), so the last answer has them all, and each turns what the row says once
// the ones before it are answered; one without an answer in 20 seconds holds up
// no more.
/** @param {HTMLElement|null} menu
 *  @param {(key: string, pin: string, signal: AbortSignal) => Promise<Response>} send
 *  @param {(drawn: Document) => void} put
 *  @param {(job: () => Promise<void>) => Promise<void>} [turn] */
export function rowsPin(menu, send, put, turn = inTurn()) {
  if (!menu) return;
  const press = async btn => {
    const pin = btn.getAttribute('aria-checked') !== 'true';
    let why = '';
    try {
      const res = await send(btn.parentElement.dataset.row, pin ? '1' : '0', AbortSignal.timeout(20000));
      const drawn = await drawnMenu(menu, res);
      if (drawn) {
        btn.setAttribute('aria-checked', String(pin));   // an answer in sharing mode has no pins
        put(drawn);
      } else why = await whyNot(res, "Can't tell whether the pin was saved");
    } catch (_) { why = "Can't tell whether the pin was saved: no answer from Zonewiki"; }
    if (why) showToast(why);
  };
  const pinOf = e => e.target.closest('.spaces-menu-pin');
  menu.addEventListener('click', e => {
    const btn = pinOf(e);
    if (btn) turn(() => press(btn));
  });
  // Enter held pins once at most.
  menu.addEventListener('keydown', e => { if (e.key === 'Enter' && e.repeat && pinOf(e)) e.preventDefault(); });
}

// Runs the jobs it is given one after another. A job sees to its own failures.
/** @returns {(job: () => Promise<void>) => Promise<void>} */
export function inTurn() {
  let last = Promise.resolve();
  return job => (last = last.then(job));
}

const menuSel = menu => `.spaces-menu[data-module="${menu.dataset.module}"]`;

// What the server drew after a pin, null where res isn't that.
/** @param {HTMLElement} menu @param {Response} res @returns {Promise<Document|null>} */
export async function drawnMenu(menu, res) {
  if (!res.ok) return null;
  const drawn = new DOMParser().parseFromString(await res.clone().text(), 'text/html');
  return drawn.querySelector(menuSel(menu)) ? drawn : null;
}

// The menu's rows as drawn has them, one made or deleted elsewhere too; a row
// that stays is the same element, so it keeps the focus, with the name it has now.
/** @param {HTMLElement} menu @param {Document} drawn */
export function putRows(menu, drawn) {
  const parts = box => [...box.querySelectorAll('.spaces-menu-row, .task-menu-sep')];
  const had = new Map(parts(menu).map(row => [row.dataset.row, row]));
  let next = menu.querySelector('.spaces-menu-manage');
  for (const now of parts(drawn.querySelector(menuSel(menu))).reverse()) {
    let row = had.get(now.dataset.row);
    had.delete(now.dataset.row);
    if (row) {
      row.querySelector('a')?.replaceChildren(...document.importNode(now, true).querySelector('a').childNodes);
      const pin = now.querySelector('.spaces-menu-pin');
      for (const name of pin ? ['aria-checked', 'aria-label'] : []) row.querySelector('.spaces-menu-pin')?.setAttribute(name, pin.getAttribute(name));
    } else menu.insertBefore(row = document.importNode(now, true), next);
    next = row;
  }
  had.forEach(row => row.remove());
  menu.querySelector('.spaces-menu-filter').dispatchEvent(new Event('input'));
}

// A space's pin: the section's lines take the place of those there.
const moreSpaces = document.querySelector('.spaces-menu[data-module="more-spaces"]');
rowsPin(moreSpaces,
  (space, pin, signal) => sendWrite('/api/pin-space', { body: new URLSearchParams({ space, pin, at: location.pathname }), signal }),
  drawn => {
    for (const part of ['.nav-spaces[data-of="private"]', '.nav-sep', '.nav-spaces[data-of="spaces"]']) {
      const was = document.querySelector(`.nav-section[data-section="spaces"] > ${part}`), now = drawn.querySelector(part);
      if (!was || !now) continue;
      was.replaceChildren(...now.childNodes);
      was.hidden = now.hidden;
    }
    putRows(moreSpaces, drawn);
  });
