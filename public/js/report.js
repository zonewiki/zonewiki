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

// Where an error happened: its file's path and line, without the host and the
// query, which can hold words that were searched; '' for no file.
function placeOf(url, line) {
  let path = '';
  try { path = new URL(url).pathname; } catch { /* no address */ }
  return path.startsWith('/') ? `${withoutToken(path)}:${line}` : '';   // not a data: address, which holds its text
}

// The place of an Error's first frame that names a script. Its message stands
// in its stack too, and may look like a frame: it is taken out.
function placeInStack(error) {
  const [, url, line] = String(error.stack).replace(String(error.message), () => '')
    .match(/([a-z-]+:\/\/[^\s()]+\.m?js(?:\?[^\s()]*)?):(\d+):\d+\)?$/m) ?? [];
  return placeOf(url, line);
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
    `Screen: ${screen.width}×${screen.height}, window ${window.innerWidth}×${window.innerHeight}`,
    errors.length ? 'Errors on this page:' : 'Errors on this page: none',
  ];
  return [...lines, ...errors.map(e => `  ${e}`)].join('\n');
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

  const say = message => { error.textContent = message; error.hidden = !message; };
  const sending = on => {
    for (const field of [text, reply, picture, send]) field.disabled = on;
    send.textContent = on ? 'Sending…' : 'Send';
  };

  document.querySelector('.menu-report')?.addEventListener('click', () => {
    // Not while one is on its way: what is shown is what is sent.
    if (!send.disabled) shown.textContent = browserLines();
    dialog.showModal();
    (sent.hidden ? text : get('report-close')).focus();
  });
  // How a report went is told until the dialog closes: one that ended while
  // it was closed is told at its next opening.
  dialog.addEventListener('close', () => {
    sent.hidden = true;
    form.hidden = false;
    say('');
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
    try {
      const resp = await fetch('/api/report', { method: 'POST', body });
      // A session that ended answers with the login page: that is not sent.
      if (resp.redirected) say('You are signed out: the report wasn’t sent. Sign in in another tab, then send it again.');
      else if (!resp.ok) say((await resp.text()).trim() || 'The report wasn’t sent. Try again later.');
      else {
        form.reset();
        form.hidden = true;
        sent.hidden = false;
        get('report-close').focus();
      }
    } catch {
      say('Zonewiki didn’t answer: the report may not have been sent. Try again later.');
    } finally {
      sending(false);
    }
  });
}

if (dialog) wireReport();
