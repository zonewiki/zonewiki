import { sendWrite } from './pagewrite.js';
import { closeOnBackdropClick } from './util.js';

// ── Report a problem ──────────────────────────────────────────────────────────
// The dialog the user menu's "Report a problem…" opens (templates/partials/
// report.html, only where the deployment takes reports: go/internal/web/
// report.go). What the browser adds to a report stands in the dialog word for
// word, and exactly that text is sent.

const dialog = /** @type {HTMLDialogElement | null} */ (document.getElementById('report-dialog'));

const ERRORS_KEPT = 5;
const PICTURE_MAX = 5 * 1024 * 1024;   // reportPictureMax (report.go)

// The last errors of the page's scripts, the oldest first.
/** @type {string[]} */
const errors = [];

// A page's path as a report has it: an address that is a way in by itself (a
// welcome or a confirmation link) without its token.
const withoutToken = path => path.replace(/^\/(welcome|email\/confirm)\/.*/, '/$1/…');

// Where an error happened: the path and line of one of Zonewiki's own scripts;
// '' for any other address, which can hold a page's name, its text (data:) or
// a token.
function placeOf(url, line) {
  let at;
  try { at = new URL(url); } catch { return ''; }
  return at.origin === location.origin && /^\/public\/[\w./-]+\.js$/.test(at.pathname) ? `${at.pathname}:${line}` : '';
}

// A line of a stack: Chrome's "    at f (url:1:2)" or "    at url:1:2",
// Firefox's and Safari's "f@url:1:2".
const FRAME = /^(?: {4}at (?:.* \(|async )?|[^@]*@)(https?:\/\/[^\s()]+):(\d+):\d+\)?$/;

// The place of an Error's first frame in a script of Zonewiki's. Chrome's stack
// begins with the name and the message, whose lines may look like frames: a
// stack that begins with anything but these or a frame of Firefox's tells no
// place.
function placeInStack(error) {
  const stack = String(error.stack), head = `${error}\n`;
  if (!stack.startsWith(head) && !/^[^@:\n]*@/.test(stack)) return '';
  const lines = (stack.startsWith(head) ? stack.slice(head.length) : stack).split('\n');
  return lines.map(line => placeOf(...(FRAME.exec(line) ?? []).slice(1))).find(Boolean) ?? '';
}

// Only an error's name and place are kept, never its message: that can quote
// a page's text or a search. A name that doesn't look like one could too.
function keepError(error, place) {
  const name = error instanceof Error ? String(error.name) : '';
  errors.push((/^[a-z][a-z0-9]{0,39}$/i.test(name) ? name : 'Error') + (place ? ` (${place})` : ''));
  if (errors.length > ERRORS_KEPT) errors.shift();
}

if (dialog) {
  window.addEventListener('error', e => keepError(e.error, placeOf(e.filename, e.lineno)));
  window.addEventListener('unhandledrejection', e => keepError(e.reason, e.reason instanceof Error ? placeInStack(e.reason) : ''));
}

// The lines the browser adds: the page's path alone, never its query, its
// token or its text.
function browserLines() {
  const lines = [
    `Page: ${withoutToken(location.pathname)}`,
    `Browser: ${navigator.userAgent}`,
    `Screen: ${screen.width}x${screen.height}, window ${window.innerWidth}x${window.innerHeight}`,
    errors.length ? 'Errors on this page:' : 'Errors on this page: none',
  ];
  return [...lines, ...errors.map(e => `  ${e}`)].join('\n');
}

// Leaving the page while a report is on its way: the browser asks, as the
// text would be gone and nobody told whether it was sent.
function askToLeave(e) {
  e.preventDefault();
  e.returnValue = '';
}

function wireReport() {
  const get = id => document.getElementById(id);
  const form = /** @type {HTMLFormElement} */ (get('report-form'));
  const text = /** @type {HTMLTextAreaElement} */ (get('report-text'));
  const reply = /** @type {HTMLInputElement} */ (get('report-reply'));
  const picture = /** @type {HTMLInputElement} */ (get('report-picture'));
  const send = /** @type {HTMLButtonElement} */ (get('report-send'));
  const shown = get('report-browser');
  const error = get('report-error');
  const sent = get('report-sent');

  // How a report went is told until the dialog closes: one that ended while
  // it was closed is told at its next opening. Whether it was seen is asked
  // then, not in the dialog's close event: the browser sends that later, even
  // after the answer or the next opening.
  let seen = false;
  const say = message => {
    error.textContent = message;
    error.hidden = !message;
    seen = dialog.open;
  };
  const sending = on => {
    for (const field of [text, reply, picture, send]) field.disabled = on;
    send.textContent = on ? 'Sending…' : 'Send';
  };

  document.querySelector('.menu-report')?.addEventListener('click', () => {
    // Not while one is on its way: what is shown is what is sent.
    if (!send.disabled) shown.textContent = browserLines();
    if (seen) {
      sent.hidden = true;
      form.hidden = false;
      say('');
    }
    dialog.showModal();
    seen = true;
    (sent.hidden ? text : get('report-close')).focus();
  });
  closeOnBackdropClick(dialog);
  for (const id of ['report-cancel', 'report-close']) get(id).addEventListener('click', () => dialog.close());

  form.addEventListener('submit', async e => {
    e.preventDefault();
    if (send.disabled) return;
    const file = picture.files[0];
    if (file && file.size > PICTURE_MAX) { say('The picture is too large: at most 5 MB'); return; }
    say('');
    const body = new FormData();
    body.append('text', text.value);
    body.append('reply', reply.value);
    body.append('context', shown.textContent);
    if (file) body.append('picture', file, 'picture');   // not the file's own name
    sending(true);
    // Only now, not from the start: Sign out's own question comes first, and
    // its listener (editcopy.js) has to be the page's first.
    window.addEventListener('beforeunload', askToLeave);
    try {
      const resp = await sendWrite('/api/report', { body });
      // Sent on elsewhere than /login (a refusal: sendWrite), as by a proxy to its own sign-in: that is not sent.
      if (resp.redirected) say('You are signed out: the report wasn’t sent. Sign in in another tab, then send it again.');
      else if (!resp.ok) say((await resp.text()).trim() || 'The report wasn’t sent. Try again later.');
      else {
        form.reset();
        form.hidden = true;
        sent.hidden = false;
        seen = dialog.open;
        get('report-close').focus();
      }
    } catch {
      say('Zonewiki didn’t answer: the report may not have been sent. Try again later.');
    } finally {
      window.removeEventListener('beforeunload', askToLeave);
      sending(false);
    }
  });
}

if (dialog) wireReport();
