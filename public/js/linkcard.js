import TasksCore from '../tasks-core.js';
import { sharingOn } from './sharing.js';
import { html, htmlNodes } from './html.js';
import { placeLabel } from './icons.js';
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
let quiet = null;     // a link closed by Escape or pressed: no card until it was left
let tabbed = false;   // a Tab key is moving the focus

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
  return id && /^[\w-]+(@[\w~/-]+)?$/.test(id) ? { path: `/api/tasks/${encodeURIComponent(id)}/card`, lines: taskLines } : null;
}

function pageLines(data) {
  const [space, ...folders] = data.where || [];
  return {
    where: space && [htmlNodes(html`${placeLabel(data.sign, space)}${folders.map(name => ` / ${name}`)}`)],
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
    if (due) facts.push(due < today ? marked('overdue', `Overdue since ${day(due)}`) : due === today ? marked('due-today', 'Due today') : `Due ${day(due)}`);
    if (start && start >= today) facts.push(start === today ? 'Starts today' : `Starts ${day(start)}`);
  } else if (closed) facts.push(`${state === 'done' ? 'Done' : 'Closed'} ${day(closed)}`);
  if (comments) facts.push(comments === 1 ? '1 comment' : `${comments} comments`);
  const said = { open: 'open', done: 'done', wontdo: "won't do" }[state];
  return {
    where: `Task, ${said}${data.list ? `, in ${data.list}` : ''}`,
    title: data.title, text: data.text, facts: facts.flatMap((fact, i) => i ? [', ', fact] : [fact]), task: true,
  };
}

// marked: words in the colour of the class name, as on a task's chip.
function marked(name, words) {
  const span = document.createElement('span');
  span.className = name;
  span.textContent = words;
  return span;
}

// fill: the lines into the card, as text beside the signs and marks; an empty one is left out.
function fill(lines) {
  card.classList.toggle('link-card-task', !!lines.task);
  card.replaceChildren(...['where', 'title', 'text', 'facts'].filter(name => lines[name]?.length).map(name => {
    const line = document.createElement('div');
    line.className = `link-card-${name}`;
    line.append(...[lines[name]].flat());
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

// place: the card under its link (the line of it nearest the pointer, as a
// link may wrap), or above where there is more room; never over that line,
// which it would keep from a click: its text gets fewer lines instead. false
// where the link isn't in the window any more, or is gone or folded away.
function place() {
  const { link, at } = open;
  const off = b => at ? Math.hypot(Math.max(b.left - at.x, 0, at.x - b.right), Math.max(b.top - at.y, 0, at.y - b.bottom)) : 0;
  const [r] = [...link.getClientRects()].sort((a, b) => off(a) - off(b));
  if (!r || r.bottom <= 0 || r.top >= innerHeight) return false;
  const over = r.top - 2 * GAP, under = innerHeight - r.bottom - 2 * GAP;
  fit(Math.max(over, under));
  const above = card.offsetHeight > under && over > under;
  card.style.top = `${above ? r.top - GAP - card.offsetHeight : r.bottom + GAP}px`;
  card.style.left = `${Math.max(GAP, Math.min(r.left, document.documentElement.clientWidth - card.offsetWidth - GAP))}px`;
  return true;
}

// fit: the card at most room high, by fewer lines of its text.
function fit(room) {
  card.style.maxHeight = `${room}px`;
  const text = card.querySelector('.link-card-text');
  if (!text) return;
  text.style.webkitLineClamp = '';
  const more = card.scrollHeight - card.clientHeight;
  if (more <= 0) return;
  const line = parseFloat(getComputedStyle(text).lineHeight);
  text.style.webkitLineClamp = Math.max(1, Math.floor((text.offsetHeight - more) / line));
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
  document.addEventListener('keydown', onKey, true);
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
  follow();
}

function close() {
  clearTimeout(leaving);
  leaving = 0;
  if (!open) return;
  const { link, ask, title } = open;
  open = null;
  ask.abort();
  document.removeEventListener('keydown', onKey, true);
  if (card.hidden) return;
  card.hidden = true;
  card.replaceChildren();
  changes.disconnect();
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
    if (!card.hidden) { e.preventDefault(); e.stopPropagation(); }   // else it is for something else
    quiet = open.link;
    stop();
  } else if (e.key.length === 1 && !((e.ctrlKey || e.metaKey) && selected())) stop();   // a shortcut: what it opens isn't to have a card over it
}

// selected: whether words of the card are, to be copied.
function selected() {
  const said = getSelection();
  return !said.isCollapsed && card.contains(said.anchorNode);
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
  if (link && !e.buttons) later(link, { x: e.clientX, y: e.clientY });
});
document.documentElement.addEventListener('pointerleave', () => {
  clearTimeout(opening);
  waiting = null;
  leave();
});

// By focus only where a Tab key moved it: one given back by a dialog or the
// window opens nothing. The browser moves it right after the keydown.
window.addEventListener('keydown', e => {
  if (e.key !== 'Tab') return;
  tabbed = true;
  setTimeout(() => { tabbed = false; });
}, true);
document.addEventListener('focusin', e => {
  const link = cardLink(e.target);
  if (open && open.link !== link) close();
  if (!link || !tabbed) return;
  if (open) open.byFocus = true;
  else show(link, null);
});
document.addEventListener('focusout', e => {
  if (e.target === quiet) quiet = null;
  if (open?.byFocus && e.target === open.link) close();
});

// Any button, and Enter, which is a click alone.
for (const type of ['pointerdown', 'click']) {
  document.addEventListener(type, e => {
    const link = [open?.link, waiting].find(l => l?.contains(e.target));
    if (link) { quiet = link; stop(); }
  }, true);
}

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
document.addEventListener('zone:sharing', stop);   // turned on in another tab (js/followsharing.js)
