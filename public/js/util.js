import TasksCore from '../tasks-core.js';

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
// Zonewiki's own ids has (go/markdown.go defuseHTML, headingID: so it can't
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

// A short message at the bottom with an optional Undo; one at a time.
let toastEl = null;
export function showToast(msg, undo, label = 'Undo') {
  toastEl?.remove();
  const el = document.createElement('div');
  el.className = 'raw-toast task-undo-toast';
  const span = document.createElement('span');
  span.textContent = msg;
  el.appendChild(span);
  if (undo) {
    const btn = document.createElement('button');
    btn.className = 'btn task-undo-btn';
    btn.textContent = label;
    btn.addEventListener('click', () => { el.remove(); undo(); });
    el.appendChild(btn);
  }
  document.body.appendChild(el);
  toastEl = el;
  setTimeout(() => el.remove(), 6000);
}

// PUT fields of a task (the task chips here, tasks.js's batched writes).
export function putTask(id, body) {
  return fetch(`/api/tasks/${encodeURIComponent(id)}`, {
    method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  });
}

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
