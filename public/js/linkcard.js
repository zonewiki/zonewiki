import TasksCore from '../tasks-core.js';
import { sharingOn } from './actions.js';
import { askJson, pageOfHref, pagePreviewPath } from './util.js';

// ── A link's preview card ─────────────────────────────────────────────────────
// Hovering or focusing a link to a page or a task in a page's text shows a
// small card: where it is, its title, its first words, a line of facts. The
// server is asked at each opening and nothing is kept, so a page made private
// meanwhile shows nothing. Anything but a good answer shows nothing either,
// and says nothing: "there is something here" would be too much. The answer
// goes into the card as text, never as HTML.

const OPEN_MS = 350;    // the pointer rests on a link this long
const CLOSE_MS = 200;   // and may be away this long, to cross to the card
const GAP = 8;          // between link and card, and card and window

// Which links get one: those of a page view's own text, which alone has
// data-task-keys; not a list's in it, nor Zonewiki's buttons beside a heading.
const TEXT = 'article.page-content[data-task-keys]';
const NO_CARD = '.section-tasks, .tasks-app, .heading-link, .section-edit-btn, .wikilink-missing';

let card = null;      // the one element, made when first used
let open = null;      // the opening: { link, at, byFocus, ask, title }, asked for or shown
let waiting = null;   // the link the pointer rests on, before its OPEN_MS are over
let opening = 0;      // that wait's timer
let leaving = 0;      // CLOSE_MS's timer
let quiet = null;     // a link closed by Escape or clicked: no card until it was left

// cardLink: the link el is in, if it gets a card, else null.
function cardLink(el) {
  if (sharingOn()) return null;   // a pointer at rest would show another page by accident
  const link = el.closest?.('a[href]');
  return link?.closest(TEXT) && !link.closest(NO_CARD) && askFor(link) ? link : null;
}

// askFor: where to ask for a link's card, and what makes its lines; null for
// a link to neither a page nor a task here, and for one to this very page.
function askFor(link) {
  const page = pageOfHref(link.href);
  if (page) {
    if (page.slug === pageOfHref(location.href)?.slug) return null;
    return { path: pagePreviewPath(page.slug, { card: 1, ...(page.hash && { section: page.hash }) }), lines: pageLines };
  }
  // By the link's own parts: new URL would throw for an address that is none.
  const id = link.origin === location.origin && link.pathname === '/tasks' && new URLSearchParams(link.search).get('task');
  return id && /^[\w-]+$/.test(id) ? { path: `/api/tasks/${id}/card`, lines: taskLines } : null;
}

function pageLines(data) {
  return {
    where: (data.where || []).join(' / '),
    title: data.section ? `${data.title} › ${data.section}` : data.title,
    text: data.text,
    facts: data.changed && `Changed ${data.changed}`,
  };
}

function taskLines(data) {
  const { state, due, start, closed, today, comments } = data;
  const day = d => TasksCore.shortDate(d, today, TasksCore.dateSettings(document.body.dataset));
  const facts = [];
  if (state === 'open') {
    if (due) facts.push(due < today ? `Overdue since ${day(due)}` : due === today ? 'Due today' : `Due ${day(due)}`);
    if (start && start >= today) facts.push(start === today ? 'Starts today' : `Starts ${day(start)}`);
  } else if (closed) facts.push(`${state === 'done' ? 'Done' : 'Closed'} ${day(closed)}`);
  if (comments) facts.push(comments === 1 ? '1 comment' : `${comments} comments`);
  const said = { open: 'open', done: 'done', wontdo: "won't do" }[state];
  return {
    where: `Task, ${said}${data.list ? `, in ${data.list}` : ''}`,
    title: data.title, text: data.text, facts: facts.join(', '),
  };
}

// fill: the lines into the card, as text; an empty one is left out.
function fill(lines) {
  card.replaceChildren(...['where', 'title', 'text', 'facts'].filter(name => lines[name]).map(name => {
    const line = document.createElement('div');
    line.className = `link-card-${name}`;
    line.textContent = lines[name];
    return line;
  }));
}

function makeCard() {
  card = document.createElement('div');
  card.id = 'link-card';
  card.setAttribute('role', 'tooltip');
  card.hidden = true;
  document.body.append(card);
}

// place: the card under its link (the line of it the pointer is on, as a link
// may wrap), above where there is more room; false where the link isn't in
// the window any more, or is gone or folded away.
function place() {
  const { link, at } = open;
  const rects = [...link.getClientRects()];
  const r = rects.find(b => at && at.x >= b.left && at.x <= b.right && at.y >= b.top && at.y <= b.bottom) || rects[0];
  if (!r || r.bottom <= 0 || r.top >= innerHeight) return false;
  const width = card.offsetWidth, height = card.offsetHeight;
  const above = r.bottom + GAP + height > innerHeight - GAP && r.top > innerHeight - r.bottom;
  const inside = (from, size, room) => Math.max(GAP, Math.min(from, room - size - GAP));
  card.style.top = `${inside(above ? r.top - GAP - height : r.bottom + GAP, height, innerHeight)}px`;
  card.style.left = `${inside(r.left, width, document.documentElement.clientWidth)}px`;
  return true;
}

// wanted: whether the reader is still at the link, or on its card.
function wanted() {
  const { link, byFocus } = open;
  return link.isConnected
    && (link.matches(':hover') || card.matches(':hover') || (byFocus && document.activeElement === link));
}

// show: ask, and show the answer if it is one and still wanted. at: where the
// pointer is, null for a link opened by focus.
async function show(link, at) {
  stop();
  if (!card) makeCard();
  const ask = new AbortController();
  open = { link, at, byFocus: !at, ask, title: null };
  const { path, lines } = askFor(link);
  const data = await askJson(path, ask.signal);
  if (ask.signal.aborted) return;   // closed, or another link's turn
  if (!data?.title || !wanted()) { close(); return; }
  fill(lines(data));
  card.hidden = false;
  // The browser's own tooltip would cover the card.
  open.title = link.getAttribute('title');
  link.removeAttribute('title');
  link.setAttribute('aria-describedby', card.id);
  changes.observe(link.closest(TEXT), { childList: true, subtree: true, attributes: true, attributeFilter: ['hidden'] });
  document.addEventListener('keydown', onKey, true);
  follow();
}

function close() {
  clearTimeout(leaving);
  leaving = 0;
  if (!open) return;
  const { link, ask, title } = open;
  open = null;
  ask.abort();
  if (card.hidden) return;
  card.hidden = true;
  card.replaceChildren();
  changes.disconnect();
  document.removeEventListener('keydown', onKey, true);
  link.removeAttribute('aria-describedby');
  if (title !== null) link.setAttribute('title', title);
}

// stop: no card, and none on its way.
function stop() {
  clearTimeout(opening);
  waiting = null;
  close();
}

// follow: the card goes where its link went, or goes.
function follow() { if (!place()) close(); }

// The page changed under an open card: a ticked chip is another element now,
// a section was folded, a line came in above.
const changes = new MutationObserver(() => { if (open) follow(); });

function onKey(e) {
  if (e.key === 'Escape') {
    e.preventDefault();
    e.stopPropagation();
    quiet = open.link;
    stop();
  } else if (e.key.length === 1) stop();   // a shortcut: what it opens isn't to have a card over it
}

function later(link, at) {
  if (link === waiting || link === quiet) return;
  clearTimeout(opening);
  waiting = link;
  opening = setTimeout(() => {
    waiting = null;
    if (link.isConnected && link.matches(':hover')) show(link, at);
  }, OPEN_MS);
}

function leave() {
  if (open && !leaving) leaving = setTimeout(() => { leaving = 0; if (open && !wanted()) close(); }, CLOSE_MS);
}

// Delegated, so a link that comes later (a ticked chip's) has its card too.
document.addEventListener('pointerover', e => {
  if (e.pointerType === 'touch') return;
  if (quiet && !quiet.contains(e.target)) quiet = null;
  const link = cardLink(e.target);
  if (link !== waiting) { clearTimeout(opening); waiting = null; }
  if (open && (open.link === link || card.contains(e.target))) {
    clearTimeout(leaving);
    leaving = 0;
    return;
  }
  leave();
  if (link) later(link, { x: e.clientX, y: e.clientY });
});
document.documentElement.addEventListener('pointerleave', () => {
  clearTimeout(opening);
  waiting = null;
  leave();
});

document.addEventListener('focusin', e => {
  const link = cardLink(e.target);
  if (open && open.link !== link) close();
  if (!link?.matches(':focus-visible')) return;
  if (open) open.byFocus = true;
  else show(link, null);
});
document.addEventListener('focusout', e => {
  if (e.target === quiet) quiet = null;
  if (open?.byFocus && e.target === open.link) close();
});

document.addEventListener('click', e => {
  const link = [open?.link, waiting].find(l => l?.contains(e.target));
  if (link) { quiet = link; stop(); }
}, true);

// Tab to a link further down scrolls right after its focusin, so a scroll
// closes only what the pointer opened.
window.addEventListener('scroll', () => {
  if (!open) return;
  if (!open.byFocus) close();
  else if (!card.hidden) follow();
}, { capture: true, passive: true });
window.addEventListener('resize', stop);
window.addEventListener('pagehide', stop);
document.addEventListener('visibilitychange', stop);
