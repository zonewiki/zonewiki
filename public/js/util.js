import TasksCore from '../tasks-core.js';
import { putHtml } from './html.js';
import { ICONS } from './icons.js';
import { sendWrite } from './pagewrite.js';

// ── Helpers ───────────────────────────────────────────────────────────────────

// whileUsed keeps something on the page fresh without asking the server for
// ever: fn runs when the tab comes back to the front, and every ms only if
// someone used the page since its last run (a key, the pointer, a scroll). A
// tab left open with nobody at it asks nothing, so the server it talks to is
// idle then (a hosted wiki is put to sleep when it is).
let lastUse = 0;
for (const type of ['keydown', 'pointerdown', 'pointermove', 'wheel', 'scroll', 'touchstart']) {
  window.addEventListener(type, () => { lastUse = Date.now(); }, { capture: true, passive: true });
}
export function whileUsed(fn, ms) {
  let ran = Date.now();
  const run = () => { ran = Date.now(); fn(); };
  setInterval(() => { if (!document.hidden && lastUse >= ran) run(); }, ms);
  document.addEventListener('visibilitychange', () => { if (!document.hidden) run(); });
}

// A key that is an input method's (its Enter ends the composition, its Escape
// drops it), not the field's. 229: Safari sends the Enter that ends one after
// it, told by the keyCode alone.
/** @param {KeyboardEvent} e */
export const composing = e => e.isComposing || e.keyCode === 229;
// Such a key in a field does nothing of the page's: no list, menu or dialog
// around it gets the key (this module is loaded before any that listens, so
// this runs first). Only the keys a composition is steered with: Android says
// 229 for every key, Backspace too. The visual editor's text, no field, sees to
// its own.
window.addEventListener('keydown', e => {
  if (composing(e) && /^(Enter|Escape|Tab|Arrow\w+)$/.test(e.key) && e.target.matches?.('input, textarea')) e.stopImmediatePropagation();
}, true);

export function closeOnBackdropClick(dialog) {
  // A press that began in it and ends on the backdrop is a click on the dialog
  // too, as the nearest element around both.
  let began = null;
  dialog?.addEventListener('pointerdown', e => { began = e.target; });
  dialog?.addEventListener('click', e => {
    if (e.target === dialog && (!began || began === dialog)) dialog.close();
  });
}

// A dialog is open over the page: the page's keys and the task list's are off.
export const dialogOver = () => !!document.querySelector('dialog[open]');
// That, the slides, a date picker, a menu or a page's contents opened as one:
// something lies over the page and has the keys.
export const covered = () => dialogOver() || !!document.querySelector('.presentation-overlay, .tasks-datepicker, .rail.open')
  || [...document.querySelectorAll('[role="menu"]')].some(el => el.getClientRects().length);

// The first key of a two-key shortcut (g or c, shortcuts.js) while it waits
// for the second, else null. The tasks' keydown runs before the page's (tasks.js
// is imported first), so it leaves that second key alone: the t of c t isn't
// the task app's t (tag the selected tasks).
export const keyPrefix = { key: null, timer: null };

// The element a #hash names: a heading (or footnote) of the text Zonewiki
// rendered with that id (or, for a #user-content-x, with the id x, which
// a page's raw link to its heading is rewritten to); else one with
// "user-content-" in front, which a
// page's raw HTML gave that id or name, or a heading named as one of
// Zonewiki's own ids has (go/internal/render/rawhtml.go defuseHTML, headingID: so it can't
// stand in for one of Zonewiki's elements), as GitHub's do; else Zonewiki's
// own element of that id. So #modal goes to a heading "Modal", not to the
// new note's dialog, and #tasks-app not to a task list in the page. null
// for none.
export function hashTarget(hash) {
  if (!hash || hash.length < 2) return null;
  let id = hash.slice(1);
  try { id = decodeURIComponent(id); } catch (_) { /* as written */ }
  const rendered = e => e?.closest('[data-rendered]') && !e.closest('.tasks-app, dialog');
  const el = document.getElementById(id);
  if (rendered(el)) return el;
  // A page's <a href="#note"> comes as #user-content-note (defuseHTML
  // prefixes every href to a "#"): its heading, in the rendered text only.
  if (id.startsWith('user-content-')) {
    const raw = document.getElementById(id.slice('user-content-'.length));
    if (rendered(raw)) return raw;
  }
  return document.getElementById('user-content-' + id)
    || document.getElementsByName('user-content-' + id)[0] || el || null;
}

// A day as YYYY-MM-DD in local time (toISOString() would give UTC's day,
// yesterday's shortly after midnight in Europe).
export const localDate = (d = new Date()) =>
  `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;

// The dates the server writes in US English (<time class="local-date">, the
// task chips' badges) rewritten in the locale setting; without one they stay as they
// are (with date-format = iso the server writes them as ISO already).
export function localizeDates(root = document) {
  const dates = TasksCore.dateSettings(document.body.dataset);
  if (!dates.locale || dates.iso) return;
  const today = localDate();
  root.querySelectorAll('time.local-date').forEach(el => {
    el.textContent = TasksCore.shortDate(el.dateTime, today, dates);
  });
}

// Prompt for a display name when pasting a bare URL. Resolves with the name,
// null (no name — insert plain URL), or false (cancelled). Shared with tasks.js.
function askUrlName(url) {
  const urlNameModal   = document.getElementById('url-name-modal');
  const urlNameHref    = document.getElementById('url-name-href');
  const urlNameInput   = document.getElementById('url-name-input');
  const urlNameConfirm = document.getElementById('url-name-confirm');
  const urlNameCancel  = document.getElementById('url-name-cancel');
  return new Promise(resolve => {
    urlNameHref.textContent = url;
    urlNameInput.value = '';
    urlNameModal.showModal();
    urlNameInput.focus();

    function done(result) {
      urlNameModal.close();
      urlNameConfirm.onclick = null;
      urlNameCancel.onclick = null;
      urlNameInput.onkeydown = null;
      resolve(result);
    }
    urlNameConfirm.onclick = () => done(urlNameInput.value.trim() || null);
    urlNameCancel.onclick  = () => done(false);
    urlNameInput.onkeydown = e => {
      if (e.key === 'Enter') { e.preventDefault(); done(urlNameInput.value.trim() || null); }
    };
  });
}
closeOnBackdropClick(document.getElementById('url-name-modal'));

// Pasting a bare URL into a markdown textarea (page editor, tasks notes):
// selected text becomes [selection](url); otherwise the name prompt asks for
// a label (none, or cancel, inserts the plain URL). The insertion goes through
// execCommand('insertText') so it is one step on the native undo stack and
// fires `input` (preview, auto-save). Returns false if the paste is no URL,
// or the field takes none (read-only).
export async function pasteUrlAsLink(ta, e) {
  if (ta.readOnly) return false;
  const url = (e.clipboardData.getData('text/plain') || '').trim();
  if (!/^https?:\/\/\S+$/.test(url)) return false;
  e.preventDefault();
  const start = ta.selectionStart, end = ta.selectionEnd;
  let md;
  if (start !== end) {
    md = `[${ta.value.slice(start, end)}](${url})`;
  } else {
    const name = await askUrlName(url);
    md = name ? `[${name}](${url})` : url;
    ta.focus();                       // the prompt took focus and selection
    ta.setSelectionRange(start, end);
  }
  document.execCommand('insertText', false, md);
  return true;
}

// scrollerOf: what scrolls el into view, the nearest box around it that
// scrolls (a dialog's), else the window; shownBox: the viewport's band
// of it the reader sees. For keeping what one reads where it is on
// screen when something above it changes height.
export function scrollerOf(el) {
  for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
    const overflow = getComputedStyle(p).overflowY;
    if ((overflow === 'auto' || overflow === 'scroll') && p.scrollHeight > p.clientHeight) return p;
  }
  return window;
}

export function shownBox(scroller) {
  if (scroller !== window) return scroller.getBoundingClientRect();
  return { top: 0, bottom: innerHeight };
}

// ── List continuation ─────────────────────────────────────────────────────────

// Enter at the end of a list item starts the next one (a checkbox item gets
// an unchecked box, a number counts up); Enter on an empty item ends the
// list. Returns true when it handled the key. Shared with the task app's task
// notes (tasks.js), so it takes the textarea.
export function continueList(ta, e) {
  const pos = ta.selectionStart;
  if (pos !== ta.selectionEnd) return false;
  const val = ta.value;
  const lineStart = val.lastIndexOf('\n', pos - 1) + 1;
  const line = val.slice(lineStart, pos);

  const cb       = line.match(/^(\s*)([-*+]) \[[xX ]\] (.+)/);
  const cbEmpty  = line.match(/^(\s*)([-*+]) \[[xX ]\] $/);
  const ocb      = line.match(/^(\s*)(\d+)\. \[[xX ]\] (.+)/);
  const ocbEmpty = line.match(/^(\s*)(\d+)\. \[[xX ]\] $/);
  const ul       = line.match(/^(\s*)([-*+]) (.+)/);
  const ulEmpty  = line.match(/^(\s*)([-*+]) $/);
  const ol       = line.match(/^(\s*)(\d+)\. (.+)/);
  const olEmpty  = line.match(/^(\s*)(\d+)\. $/);

  if (cbEmpty || ocbEmpty) {
    // Empty checkbox item → exit list
    e.preventDefault();
    ta.setSelectionRange(lineStart, pos);
    document.execCommand('insertText', false, '\n');
  } else if (cb) {
    e.preventDefault();
    document.execCommand('insertText', false, '\n' + cb[1] + cb[2] + ' [ ] ');
  } else if (ocb) {
    e.preventDefault();
    document.execCommand('insertText', false, '\n' + ocb[1] + (parseInt(ocb[2]) + 1) + '. [ ] ');
  } else if (ulEmpty || olEmpty) {
    // Empty list item → exit list
    e.preventDefault();
    ta.setSelectionRange(lineStart, pos);
    document.execCommand('insertText', false, '\n');
  } else if (ul) {
    e.preventDefault();
    document.execCommand('insertText', false, '\n' + ul[1] + ul[2] + ' ');
  } else if (ol) {
    e.preventDefault();
    document.execCommand('insertText', false, '\n' + ol[1] + (parseInt(ol[2]) + 1) + '. ');
  } else {
    return false;
  }
  return true;
}

// Put text in the clipboard; false when the browser won't. The Clipboard
// API needs a secure context (plain http on the LAN isn't), so without it
// the old copy command, which works during a user's click.
export async function copyText(text) {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch (_) {}
  const ta = document.createElement('textarea');
  ta.value = text;
  ta.setAttribute('readonly', '');
  ta.style.cssText = 'position:fixed;opacity:0;top:0;left:0';
  document.body.appendChild(ta);
  ta.select();
  let ok = false;
  try { ok = document.execCommand('copy'); } catch (_) {}
  ta.remove();
  return ok;
}

// A short message at the bottom, not yet in the page, with a button (label)
// that takes it away and runs `undo`, where given, and a × that runs `close`.
export function toast(msg, undo, label = 'Undo', close = undefined) {
  const el = document.createElement('div');
  el.className = 'raw-toast task-undo-toast';
  const span = document.createElement('span');
  span.textContent = msg;
  el.appendChild(span);
  for (const [words, act] of [[label, undo], [ICONS.close, close]]) {
    if (!act) continue;
    const btn = document.createElement('button');
    Object.assign(btn, { className: 'btn task-undo-btn', ariaLabel: act === close ? 'Close' : null });
    if (act === close) putHtml(btn, words);
    else btn.textContent = words;
    btn.addEventListener('click', () => { el.remove(); act(); });
    el.appendChild(btn);
  }
  return el;
}

// A toast of the page's own, outside its dialogs; one at a time.
let toastEl = null;
export function showToast(msg, undo, label) {
  toastEl?.remove();
  const el = toastEl = toast(msg, undo, label);
  document.body.appendChild(el);
  setTimeout(() => el.remove(), 6000);
}

// ── Menus ─────────────────────────────────────────────────────────────────────

// Shows a menu and its backdrop, as a popover under `anchor`, right-aligned
// (left: left-aligned) or at `at` ({x, y}, a right-click), flipped up if it
// doesn't fit below, or beside the element `beside`, as high as anchor, where
// there is room; the narrow screens' bottom sheet is pure CSS and ignores
// the place. ↑/↓ go round its lines, a find field among them and a row of
// buttons (.task-menu-row), or a link and its pin (.spaces-menu-row), one line, entered at its first, along which →/← go.
// Esc closes and returns the focus; tabLeaves: Tab closes too and goes on
// from there. Returns close(refocus), which calls gone().
export function openMenu(menu, backdrop, anchor, { at, left = false, beside = null, tabLeaves = false, gone }) {
  menu.hidden = backdrop.hidden = false;
  const r = at ? { top: at.y, bottom: at.y, left: at.x } : anchor.getBoundingClientRect();
  const m = menu.getBoundingClientRect();
  const top = r.bottom + 4 + m.height > window.innerHeight ? r.top - 4 - m.height : r.bottom + 4;
  const by = (beside?.getBoundingClientRect().right ?? Infinity) + 4, aside = by + m.width + 4 <= window.innerWidth;
  menu.style.top = `${Math.max(4, aside ? Math.min(r.top, window.innerHeight - m.height - 4) : top)}px`;
  menu.style.left = `${aside ? by : Math.max(4, Math.min(at || left ? r.left : r.right - m.width, window.innerWidth - m.width - 4))}px`;

  // Those that show: a find field hides some, a phone's menu has its own.
  const ROW = ':is(.task-menu-row, .spaces-menu-row)';
  const cells = row => [...row.querySelectorAll('a, button')];
  const lines = () => [...menu.querySelectorAll(`input[type="search"], ${ROW}, :is([role="menuitem"], [role="menuitemcheckbox"]):not(${ROW} *)`)]
    .filter(el => el.getClientRects().length);
  const enter = (line, how) => (line?.matches(ROW) ? cells(line)[0] : line)?.focus(how);
  const step = (list, by) => {
    const i = list.findIndex(el => el.contains(document.activeElement));
    return list[(i + by + list.length) % list.length];
  };
  function close(refocus) {
    document.removeEventListener('keydown', onKey, true);
    menu.hidden = backdrop.hidden = true;
    gone();   // first: a screen reader reads the button, closed, as it takes the focus
    if (refocus) anchor?.focus({ preventScroll: true });
  }
  function onKey(e) {
    if (e.key === 'Tab' && tabLeaves) { close(false); return; }
    const row = document.activeElement.closest(ROW);
    if (e.key === 'Escape') close(true);
    else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') enter(step(lines(), e.key === 'ArrowDown' ? 1 : -1));
    else if ((e.key === 'ArrowRight' || e.key === 'ArrowLeft') && menu.contains(row)) step(cells(row), e.key === 'ArrowRight' ? 1 : -1).focus();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
  document.addEventListener('keydown', onKey, true);
  enter(lines()[0], { preventScroll: true });   // (the arrows do scroll, in a menu higher than the window)
  return close;
}

// A menu the page brings along hidden, and the buttons that open it: open(btn),
// toggle(btn), and close(refocus), which returns the button it was open at.
// beside(btn): what it opens beside (openMenu), from that button.
// A click on the backdrop closes it.
export function buttonMenu(menu, backdrop, { left = false, beside = null } = {}) {
  let opener = null, shut = null;
  function open(btn) {
    opener = btn;
    btn.setAttribute('aria-expanded', 'true');
    shut = openMenu(menu, backdrop, btn, { left, beside: beside?.(btn), tabLeaves: true, gone: () => {
      btn.setAttribute('aria-expanded', 'false');
      opener = shut = null;
    } });
  }
  function close(refocus) {
    const btn = opener;
    shut?.(refocus);
    return btn;
  }
  backdrop.addEventListener('click', () => close(false));
  return { open, close, toggle: btn => { if (close(false) !== btn) open(btn); } };
}

// sendJson: a write (sendWrite) of body as JSON to path (a POST, or the method said), and the
// answer as fetch gives it: what an error means is the caller's to say.
// headers go along with the content type; keepalive and signal are fetch's.
/** @param {string} path @param {unknown} body
 *  @param {{method?: string, headers?: Record<string, string>, keepalive?: boolean, signal?: AbortSignal}} [opts] */
export function sendJson(path, body, { method = 'POST', headers = {}, ...opts } = {}) {
  return sendWrite(path, { ...opts, method, headers: { 'Content-Type': 'application/json', ...headers }, body: JSON.stringify(body) });
}

// PUT fields of a task.
/** @param {string} id @param {Record<string, unknown>} body @param {{signal?: AbortSignal}} [opts] */
export const putTask = (id, body, opts) => sendJson(`/api/tasks/${encodeURIComponent(id)}`, body, { ...opts, method: 'PUT' });

// The closing the task `t` has, as the undo of it names it (takes_back, in the
// PUT or the batch): the server refuses to take back another one, made since
// (go/internal/tasklogic/closing.go). `t` is the task as the write that closed
// it answered it, not as read later. Null: none.
/** @param {import('../tasks-core.js').Task|null|undefined} t */
export function closingOf(t) {
  const closings = (t?.history || []).filter(e => ['done', 'wontdo', 'skipped'].includes(e.event));
  const last = closings[closings.length - 1];
  if (!t || !last) return null;
  const { at, event, by = '' } = last;
  return { closed_at: t.closed_at, at, event, by,
           times: closings.filter(e => e.at === at && e.event === event && (e.by || '') === by).length };
}

// What takes back the closing that answered `t`, beside the status: its fields
// and that closing.
/** @param {import('../tasks-core.js').Task|null|undefined} t */
export const undoOfClosing = t => ({ undo: t?.undo ?? null, takes_back: closingOf(t) });

// An undo puts back only what still is as its change left it: what it left,
// by the keys the server names (kept).
/** @type {Record<string, string>} */
const FIELD_WORDS = { due_date: 'due date', start_date: 'start date', last_done: 'last done', recurrence: 'repeat' };
/** @param {string[]} kept */
export const notUndone = kept => `Not undone, as changed since: ${kept.map(k => FIELD_WORDS[k] || k).join(', ')}`;

// ── A link to a page, and short answers about it ──────────────────────────────

// pageOfHref: the page of this wiki a link leads to, as { slug, hash, url }
// (slug and hash decoded, hash without its "#"), or null: another site, a
// built-in page (/page/_…), an address that isn't a page's or can't be read,
// one with an encoded way up (..%2f), which no page has and which would lead
// a request made from it to another route.
export function pageOfHref(href) {
  try {
    const url = new URL(href, location.origin);
    const m = url.origin === location.origin && url.pathname.match(/^\/page\/(.+)$/);
    if (!m || m[1].startsWith('_')) return null;
    const slug = decodeURIComponent(m[1]);
    if (/(^|\/)\.\.?(\/|$)/.test(slug)) return null;
    return { slug, hash: decodeURIComponent(url.hash.slice(1)), url };
  } catch (_) { return null; }
}

// pagePreviewPath: where a page's preview is asked for, params ({ card: 1 })
// after it. Each part of the slug is encoded whole: encodeURI leaves "?" and
// "#", which would ask for another page.
export function pagePreviewPath(slug, params = {}) {
  const query = String(new URLSearchParams(params));
  return `/api/page-preview/${slug.split('/').map(encodeURIComponent).join('/')}${query && `?${query}`}`;
}

// askJson: the JSON a GET answers with, or null for everything else: an
// error, the sign-in page a redirect led to, no network, a signal aborted.
// For what is shown only when there is a good answer and never says why not.
export async function askJson(path, signal) {
  try {
    const res = await fetch(path, { cache: 'no-store', signal });
    const json = (res.headers.get('Content-Type') || '').startsWith('application/json');
    if (res.ok && !res.redirected && json) return await res.json();
    res.body?.cancel().catch(() => {});   // unread, it would hold its connection
    return null;
  } catch (_) { return null; }
}

// setPreference: a preference the server reads too (sharing mode, the
// collapsed sidebar), kept a year in the cookie name, which the page names
// for its scheme (hostCookieName in security.go): over https __Host-…,
// which has to be Secure. value '' clears it.
export function setPreference(name, value) {
  document.cookie = `${name}=${value}; path=/; SameSite=Lax; max-age=${value ? 31536000 : 0}${name.startsWith('__Host-') ? '; Secure' : ''}`;
}
