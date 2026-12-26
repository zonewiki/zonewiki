// @ts-check
// ── Task app helpers ─────────────────────────────────────────────────────────
// What tasks.js's task apps use that holds no state of an app's own: how
// dates read and are classed, notices and the toast's place, tag
// input helpers (the tag autocomplete, # words at the caret), comment
// stamps. An ES module tasks.js imports.

import TasksCore from '../tasks-core.js';
import { splitWikilink, taskCheckboxOffsets, taskTitleLink } from './mdtext.js';
import { SAFE_HREF_RE, attrs, html, trusted } from './html.js';
import { ICONS } from './icons.js';
import { sharingOn } from './sharing.js';
import { listRules } from './tasklistrules.js';
import { whyNot } from './pagewrite.js';
import { sendJson, toast } from './util.js';

/** @typedef {import('../tasks-core.js').Task} Task */
/** @typedef {import('../tasks-core.js').People} People */

const { dateToStr, sanitizeTagInput } = TasksCore;

// How dates read and the week starts: the locale setting (empty: US
// English) and date-format = iso (YYYY-MM-DD), see tasks-core.js.
export const DATES = TasksCore.dateSettings(document.body.dataset);
export const LOCALE = DATES.locale;

// Start a task on `day` from the board (and the quick ways below). A day
// after its deadline asks to move the deadline along; cancelling changes
// nothing. Undo restores both.
// A start date after the deadline is usually a slip, so setting one asks
// whether the deadline moves too (confirmDeadlineMove), on the board and
// everywhere else a start date is set (setStart, the 📅 picker, f/F, 1–7). The
// exception: an overdue task started today, the normal way to catch up on a
// missed deadline.
/** @param {Task|null|undefined} task @param {string|null} day */
export function startsAfterDeadline(task, day) {
  if (!day || !task?.due_date || day <= task.due_date) return false;
  const today = todayStr();
  return !(task.due_date < today && day === today);
}

// A toast goes into an open modal dialog if there is one: in <body> it
// would sit under the dialog (top layer) and its Undo couldn't be clicked.
// It moves back to <body> when the dialog closes.
export function placeToast(el) {
  const dialog = document.querySelector('dialog[open]');
  (dialog || document.body).appendChild(el);
  dialog?.addEventListener('close', () => {
    if (el.isConnected) document.body.appendChild(el);
  }, { once: true });
}

// Plain auto-dismissing toast (no undo button) — for server-rejected writes.
export function showNotice(msg) {
  const el = toast(msg);
  placeToast(el);
  setTimeout(() => el.remove(), 4000);
}

// The page again by go(), for what was just saved or changed: true. Not over
// a dialog but `asker`, the one the save was sent from (null: it asks anew by
// now), or what is typed there would go: then `words` say it, and false.
export function loadAgain(asker, words, go) {
  if ([...document.querySelectorAll('dialog[open]')].every(d => d === asker)) { go(); return true; }
  showNotice(`${words}: reload the page to see them.`);
  return false;
}

// A write that moves a task or a list to another space is asked first
// (Moving a task or a list to another space in docs/spec/tasks.md): the
// server answers 409 with its question, the yes and, from batch-update, the
// task it is of. send(yes) writes, given the yeses so far by task id ('' for
// a write of one task); ask(text) puts the question, as text. The answer
// to the last write, or null when a question was declined.
export async function askedWrite(send, ask) {
  const yes = {};
  let res = await send(yes);
  for (let n = 0; n < 100 && res.status === 409; n++) {
    const body = await res.clone().json().catch(() => ({}));
    if (!body.confirm) break;                       // a conflict of another kind
    if (!(await ask(body.error || ''))) return null;
    yes[body.id || ''] = body.confirm;
    res = await send(yes);
  }
  return res;
}

// The read was sent on to the sign-in page, the session over, and the browser
// followed (an OK page, not the answer asked for). Said so, and true; the
// page is read to its end, so the request ends too. (A write's answer is a
// 401 then: sendWrite in js/pagewrite.js.)
export function signedOut(res) {
  if (new URL(res.url, location.href).pathname !== '/login') return false;
  res.text().catch(() => {});
  showNotice('You are signed out. Sign in in another tab, then try again here.');
  return true;
}

// Why the server refused, as a notice; fallback where it doesn't say.
export async function noticeFromResponse(res, fallback) {
  showNotice(await whyNot(res, fallback));
}

export function todayStr() {
  return dateToStr(new Date());
}

/** @param {Task} t @param {string} today */
export function isDueNow(t, today) {
  return !!t.due_date && t.due_date <= today;
}

// How long ago a time was ("2024-05-01T09:30", the minute a task's history
// keeps), as Updates' rows say it: "just now", "5 minutes ago", "2 hours
// ago", "3 days ago" (relativeTime in go/internal/store/gitstore.go has the same words).
export function ago(at) {
  const seconds = Math.floor((Date.now() - new Date(at).getTime()) / 1000);
  const unit = (n, name) => `${n} ${name}${n === 1 ? '' : 's'} ago`;
  if (!(seconds >= 60)) return 'just now';
  if (seconds < 3600) return unit(Math.floor(seconds / 60), 'minute');
  if (seconds < 86400) return unit(Math.floor(seconds / 3600), 'hour');
  if (seconds < 2592000) return unit(Math.floor(seconds / 86400), 'day');
  if (seconds < 31536000) return unit(Math.floor(seconds / 2592000), 'month');
  return unit(Math.floor(seconds / 31536000), 'year');
}

// A day as a card, a toast and the dialog say it: Today, Tomorrow,
// Yesterday, else as the locale writes dates (shortDate), never ISO: a card
// said "since Sep 21" beside "2026-11-20" once.
export function formatDate(dateStr) {
  if (!dateStr) return '';
  const d = new Date(dateStr + 'T00:00:00');
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const diff = Math.round((d.getTime() - today.getTime()) / 86400000);
  if (diff === 0) return 'Today';
  if (diff === 1) return 'Tomorrow';
  if (diff === -1) return 'Yesterday';
  return shortDate(dateStr);
}

// "Sep 21" (plus the year when it isn't this year), in the locale's order.
export function shortDate(dateStr) {
  return TasksCore.shortDate(dateStr, todayStr(), DATES);
}

/** @param {Task} task */
export function dueDateClass(task) {
  if (!task.due_date || task.closed_at) return '';
  const today = todayStr();
  if (task.due_date < today) return 'task-overdue';
  if (task.due_date === today) return 'task-due-today';
  return '';
}

// One dropdown for every place a tag is typed: the filter field (#tag), the
// edit modal's Tags field, a new task's title (#tag shorthand) and the bulk
// tag dialog. The best match (TasksCore.rankTags) is highlighted from the
// start, so Tab or Enter completes a half-typed tag to it; ↑/↓ pick another,
// Esc closes (and keeps what was typed). Each field supplies:
//   word()          the tag being typed at the caret, or null
//   suggest(word)   tags to offer, best first
//   accept(tag, w)  write the chosen tag into the field
//   onEnter()       optional: Enter also does this after completing
//   prefix          what an offered word starts with: '#', or '@' for users
export function attachTagAc(input, { word, suggest, accept, onEnter, prefix = '#' }) {
  /** @type {HTMLElement|null} */
  let el = null;
  let idx = 0;
  /** @type {string[]} */
  let tags = [];
  const hide = () => { el?.remove(); el = null; tags = []; };
  function highlight(i) {
    idx = i;
    el?.querySelectorAll('.tag-ac-item').forEach((it, j) => it.classList.toggle('selected', j === idx));
  }
  function choose(i) {
    const w = word();
    if (w && tags[i] != null) accept(tags[i], w);
    hide();
  }
  function show() {
    const w = document.activeElement === input ? word() : null;
    const next = w ? suggest(w) : [];
    hide();
    if (!next.length) return;
    tags = next;
    el = document.createElement('div');
    el.className = 'tag-ac-dropdown';
    tags.forEach((tag, i) => {
      const item = document.createElement('div');
      item.className = 'tag-ac-item';
      item.textContent = prefix + tag;
      item.addEventListener('mouseenter', () => highlight(i));
      item.addEventListener('mousedown', e => { e.preventDefault(); choose(i); });
      /** @type {HTMLElement} */ (el).appendChild(item);
    });
    // Inside the field's parent (not <body>): in the edit modal the dropdown
    // must be in the dialog's top layer to be visible at all.
    // A chip field's dropdown hangs under the whole box, not the input.
    const anchor = input.closest('.chip-input') || input;
    const parent = anchor.parentElement;
    if (getComputedStyle(parent).position === 'static') parent.style.position = 'relative';
    el.style.top = anchor.offsetTop + anchor.offsetHeight + 'px';
    el.style.left = anchor.offsetLeft + 'px';
    el.style.width = anchor.offsetWidth + 'px';
    parent.appendChild(el);
    highlight(0);
  }
  // Capture phase: runs before the field's own key handlers, which must not
  // see a key the dropdown used (Enter submitting, Esc closing the dialog).
  input.addEventListener('keydown', e => {
    if (!el) return;
    const used = () => { e.preventDefault(); e.stopImmediatePropagation(); };
    if (e.key === 'ArrowDown') { used(); highlight((idx + 1) % tags.length); }
    else if (e.key === 'ArrowUp') { used(); highlight((idx - 1 + tags.length) % tags.length); }
    else if ((e.key === 'Tab' && !e.shiftKey) || e.key === 'Enter') {
      used(); choose(idx);
      if (e.key === 'Enter') onEnter?.();
    }
    else if (e.key === 'Escape') { used(); hide(); }
  }, true);
  input.addEventListener('input', show);
  input.addEventListener('click', show);
  // A moment after the field is left (a click on an item comes first), and
  // only if it is still left: a field left and entered again at once ('@'
  // from the list right after a blur) had the list it then opened closed
  // under the typing, and Tab completed nothing.
  input.addEventListener('blur', () => setTimeout(() => { if (document.activeElement !== input) hide(); }, 150));
  return { hide, isOpen: () => !!el };
}

// What a tags-only field (the edit modal's Tags, the bulk tag dialog) is
// completing: the typed text, with or without a leading '#' ("#wo" and "wo"
// suggest the same tags; a lone "#" lists the most used).
export function tagWordOf(input) {
  const typed = input.value.trim();
  return typed ? { partial: typed.replace(/^#+/, '') } : null;
}

// Keep spaces out of a tag-only field as it is typed (sanitizeTagInput).
// On `input`, not keydown: that also covers paste and phone keyboards,
// which often report no key for a space. Registered before attachTagAc's
// own input listener, so suggestions see the cleaned value.
export function noSpacesInTags(input, list) {
  input.addEventListener('input', e => {
    // Deleting never adds a space, and cleaning after it would undo the
    // deletion (Backspace on "work, " re-added the space after the comma).
    if (e.isComposing || e.inputType?.startsWith('delete')) return;
    const { value, caret } = sanitizeTagInput(input.value, input.selectionStart, list);
    if (value === input.value) return;
    input.value = value;
    input.setSelectionRange(caret, caret);
  });
}

// The word under the caret, if it starts with '#' (or '-#', an exclusion:
// the word then starts after the '-'). Inside an OR word (#a|b) only the
// part after the last pipe is being completed; `\|` is a pipe of the tag's own
// (tagPart in tasks-core.js). `sigil`: '@' for a user's
// name (@anna, -@anna, @anna|bob) instead.
export function hashWordAtCaret(input, sigil = '#') {
  const val = input.value;
  const caret = input.selectionStart ?? val.length;
  let start = val.lastIndexOf(' ', caret - 1) + 1;
  if (val.startsWith('-' + sigil, start) && caret > start) start++;
  let end = val.indexOf(' ', caret);
  if (end < 0) end = val.length;
  const w = val.slice(start, end);
  if (!w.startsWith(sigil)) return null;
  let pipe = w.lastIndexOf('|', caret - start - 1);
  while (pipe > 0 && w[pipe - 1] === '\\') pipe = w.lastIndexOf('|', pipe - 1);
  const partStart = pipe >= 0 ? start + pipe + 1 : start;
  const part = val.slice(partStart, end).replace(/\\\|/g, '|');
  return { start, end, partStart, sigil, partial: part.startsWith(sigil) ? part.slice(1) : part };
}

// Who a task can be assigned to and who is signed in, for every task app
// on the page: `users` a Set of names, null while not known (then '@' is
// no syntax), and for a visitor, who is told no names. A page view with a task list brings them
// along with its tasks (setPeople, from js/taskdata.js initialTasks); any
// other page asks once (GET /api/tasks/assignable).
/** @type {People} */
export const people = { me: '', users: null, unfollowed: new Set(), listSince: () => '' };
/** @type {Promise<People>|null} */
let peopleLoading = null;
// Whether sharing mode hides the list ref (listHidden in tasklistrules.js),
// for the [[task: completion (js/completion.js), which is on pages without a
// task app too: there people.lists is none, and every list is unknown.
export { HIDDEN_LIST } from './tasklistrules.js';
/** @param {string} ref */
export function listHidden(ref) {
  return listRules({ choices: people.lists || [], people, sharing: sharingOn }).listHidden(ref);
}
export function setPeople(d) {
  people.me = d.me || '';
  people.users = new Set(d.users || []);
  people.writers = d.writers || {};
  peopleLoading = Promise.resolve(people);
}
export function loadPeople() {
  if (!document.body.dataset.user) return Promise.resolve(people);   // a signed-in name only
  return peopleLoading ||= fetch('/api/tasks/assignable')
    .then(res => res.ok ? res.json() : null)
    .then(d => { if (d) setPeople(d); return people; })
    .catch(() => people);
}

// Replace that word (or its OR part) with "#tag " (the word's own sigil)
// and put the caret after it.
export function insertHashTag(input, tag, w) {
  const val = input.value;
  const after = val.slice(w.end);
  const insert = (w.partStart === w.start ? w.sigil || '#' : '') + tag + (after.startsWith(' ') ? '' : ' ');
  input.value = val.slice(0, w.partStart) + insert + after;
  const caret = w.partStart + insert.length;
  input.focus();
  input.setSelectionRange(caret, caret);
}

export function commentWhen(at) {
  return `${shortDate(at.slice(0, 10))} ${at.slice(11, 16)}`;
}

// When, and who: "12 Mar 09:30 · alice" (a comment, or a
// History entry); a comment written by hand may have no time.
export function commentStamp(c) {
  return [c.at && commentWhen(c.at), c.by].filter(Boolean).join(' · ');
}
// A task's importance, before its title: "!" for high, "↓" for low; normal
// (most tasks) shows nothing.
export const IMPORTANCE = { high: [ICONS.important, 'High importance'], low: [ICONS.unimportant, 'Low importance'] };
/** @param {Task} task @returns {import('./html.js').Html|''} */
export function importanceMark(task) {
  const mark = IMPORTANCE[/** @type {'high'|'low'} */ (task.importance)];   // none: undefined
  return mark
    ? html`<span class="task-importance task-importance-${task.importance}" title="${mark[1]}" aria-label="${mark[1]}">${mark[0]}</span>`
    : '';
}

// A task's subtasks: the checklist items in its notes (`- [ ] item`), as
// the notes render them. { total, done }, kept per text: every draw asks.
const subtasksOf = new Map();
export function subtaskCounts(notes) {
  if (!notes || !notes.includes('[')) return { total: 0, done: 0 };
  let counts = subtasksOf.get(notes);
  if (!counts) {
    const at = taskCheckboxOffsets(notes, false);
    counts = { total: at.length, done: at.filter(i => notes[i] !== ' ').length };
    if (subtasksOf.size > 2000) subtasksOf.clear();
    subtasksOf.set(notes, counts);
  }
  return counts;
}

// A comment on a card: one of a single line goes on the line of its
// time; any other (several lines or paragraphs, a list, code …) under it,
// rendered as the notes are.
// rendered: the comment's HTML as htmlOf gives it (js/taskrender.js).
const ONE_PARAGRAPH = /^<p>((?:(?!<\/p>|<br\b)[\s\S])*)<\/p>\s*$/;
/** @param {string} stamp @param {string} rendered */
export function commentCardHtml(stamp, rendered) {
  const when = html`<span class="task-comment-when">${stamp}</span>`;
  const one = ONE_PARAGRAPH.exec(rendered);
  // Both trusted(): the server's renderMd, then defuseHTML (POST
  // /api/render-notes), or plainHtml's escaped text while that is fetched.
  return one
    ? html`<p class="task-card-comment">${when} ${trusted(one[1])}</p>`
    : html`<div class="task-card-comment">${when}<div class="task-comment-body page-content" data-rendered>${trusted(rendered)}</div></div>`;
}

// Relative-date helpers (used by card rendering and focus defaults).
export function dateOffset(days) {
  const d = new Date();
  d.setDate(d.getDate() + days);
  return dateToStr(d);
}

// ── Links in a task's title ────────────────────────────────────────────────

// A link to another site opens in a new tab (as go/markdown.go's
// external marks them in pages); a full URL to Zonewiki itself stays.
const extAttrs = (/** @type {string} */ href) => {
  try {
    const u = new URL(href, location.href);
    return /^https?:$/.test(u.protocol) && u.host !== location.host
      ? attrs({ target: '_blank', rel: 'noopener noreferrer' }) : '';
  } catch (_) { return ''; }
};

// Links in a title: [[wikilinks]], [label](url) (a pasted URL with the
// name the dialog asked for) and bare URLs; the rest is text. A link to
// anything but the web, mail or this wiki (javascript: …) stays text. A
// wikilink resolves from space, the task's (its "space"), by slug alone;
// one that names no page from there is its label alone.
const TITLE_LINK_RE = /\[\[([^\[\]]+)\]\]|\[([^\[\]]*)\]\(([^()\s]+)\)|(https?:\/\/[^\s<>"]+)/g;
/** @param {string} text */
export function linkifyTitle(text, space) {
  const out = [];
  let last = 0;
  for (const m of text.matchAll(TITLE_LINK_RE)) {
    let href, label, cls = 'task-link';
    if (m[1] !== undefined) {
      ({ href, label } = taskTitleLink(m[1], space));
      cls += ' wikilink';
      if (href === null) {
        out.push(text.slice(last, m.index), label);
        last = (m.index ?? 0) + m[0].length;
        continue;
      }
    } else if (m[3] !== undefined) { href = m[3]; label = m[2] || m[3]; }
    else { href = label = m[4]; }
    if (!SAFE_HREF_RE.test(href)) continue;
    out.push(text.slice(last, m.index), html`<a href="${href}" class="${cls}"${extAttrs(href)}>${label}</a>`);
    last = (m.index ?? 0) + m[0].length;
  }
  return html`${out}${text.slice(last)}`;
}
// A title as text (menus, toasts, dialogs): its links reduced to their
// labels, as mdtext.plain_task_title does for the server.
export function plainTitle(text) {
  return String(text || '').replace(TITLE_LINK_RE, (all, wiki, label, url, bare) =>
    wiki !== undefined ? splitWikilink(wiki).label : url !== undefined ? (label || url) : bare);
}
// What a dragged card carries, with the mouse and on touch: a chip with
// its title beside the pointer, not a copy of the card over the list, so
// the line where it lands stays in sight (tasks.css "Dragging").
export function dragChip(item) {
  const chip = document.createElement('div');
  chip.className = 'task-drag-chip';
  chip.textContent = item.querySelector('.task-title')?.textContent.trim() || '';
  return chip;
}

// A For of New list… that keeps the list the user's alone: their own
// ("private") or one of their private spaces ("private:<space>").
export const privateFor = v => v === 'private' || String(v ?? '').startsWith('private:');
// New list…'s For: the spaces the user may make a list in,
// the task app's data-list-places ([{for, label}]: newListPlaces in
// go/internal/web/listsweb.go, each asked of its place), as a select that
// starts on `preset` (Discuss…: the page's space; a private task's: the
// user's own), else on the space of
// the view (data-list-for), else the main space; their own and their
// private spaces (privateFor) are off for a shared task, which stays shared. null where there is nothing to choose.
export function listForField(appEl, id, { preset = null, shared = false } = {}) {
  let places = [];
  try { places = JSON.parse(appEl?.dataset.listPlaces || '[]'); } catch (_) {}
  if (!places.length) return null;
  const takes = v => places.some(p => p.for === v && !(shared && privateFor(v)));
  const label = document.createElement('label');
  label.className = 'list-for-field';
  label.htmlFor = id;
  label.append('For ');
  const sel = document.createElement('select');
  sel.id = id;
  sel.title = 'Who sees the list and its tasks: the space it is kept in, as for a page';
  for (const p of places) {
    const o = new Option(p.label, p.for);
    if (privateFor(p.for) && shared) { o.disabled = true; o.title = 'A shared task stays shared'; }
    sel.append(o);
  }
  sel.value = [preset, appEl.dataset.listFor, ''].find(v => v != null && takes(v))
    ?? places.find(p => takes(p.for))?.for ?? '';
  label.append(sel);
  return { el: label, select: sel, value: () => sel.value };
}

// Makes the list a New list… form asks for: its name, its For (listForField's,
// null where there is nothing to choose). The list as the server answers it
// ({ref, name, private, …}), told to every task app of the page (tasks.js)
// and the Tasks page's row of lists (js/listsrow.js) whatever became of the
// dialog meanwhile; or null, and `error` says why, the name focused (a notice,
// once the dialog is closed).
export async function makeList(nameInput, forField, error) {
  let why = 'The list couldn’t be made';
  try {
    const res = await sendJson('/api/tasks/lists', { name: nameInput.value, for: forField?.value() || '' });
    const data = res.ok ? await res.json().catch(() => ({})) : {};
    if (data.ref) {
      document.dispatchEvent(new CustomEvent('zone:list-made', { detail: data }));
      return data;
    }
    if (!res.ok) why = await whyNot(res, why);
  } catch (_) { why = 'The list couldn’t be made: no answer from Zonewiki'; }
  if (!nameInput.closest('dialog')?.open) { showNotice(why); return null; }
  error.textContent = why;
  error.hidden = false;
  nameInput.focus();
  return null;
}
