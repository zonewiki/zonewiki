import { closeOnBackdropClick } from './util.js';

// ── Report a problem ──────────────────────────────────────────────────────────
// The dialog the user menu's "Report a problem…" opens (templates/partials/
// report.html, only where the deployment takes reports: go/internal/web/
// report.go). What the browser adds to a report stands in the dialog word for
// word, and exactly that text is sent.

const dialog = /** @type {HTMLDialogElement | null} */ (document.getElementById('report-dialog'));

const ERRORS_KEPT = 5;
const ERROR_LENGTH = 300;
const PICTURE_MAX = 5 * 1024 * 1024;   // reportPictureMax (report.go)

// The last errors of the page's scripts, the oldest first.
/** @type {string[]} */
const errors = [];

// An address in an error without its host and what follows its path: a query
// can hold words that were searched.
const placeOf = url => String(url).replace(/^[a-z-]+:\/\/[^/]*/i, '').replace(/[?#].*$/, '');

// What an error says, on one line. Text in double quotes is left out: a
// parser's error quotes what it read, which can be a page's text.
function wordsOf(message) {
  return String(message).replace(/"[^]*"/g, '"…"').replace(/https?:\/\/\S+/g, placeOf).replace(/\s+/g, ' ').trim().slice(0, ERROR_LENGTH);
}

function keepError(message, place) {
  errors.push(wordsOf(message) + (place ? ` (${place})` : ''));
  if (errors.length > ERRORS_KEPT) errors.shift();
}

if (dialog) {
  window.addEventListener('error', e => {
    if (e.message) keepError(e.message, e.filename && `${placeOf(e.filename)}:${e.lineno}`);
  });
  window.addEventListener('unhandledrejection', e => {
    const why = e.reason;
    // Only an Error's name and message: anything else thrown could be data.
    keepError(why instanceof Error ? `${why.name}: ${why.message}` : 'A promise was rejected', '');
  });
}

// The lines the browser adds: the page's path alone, never its query or text.
function browserLines() {
  const lines = [
    `Page: ${location.pathname}`,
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

  document.querySelector('.menu-report')?.addEventListener('click', () => {
    if (!sent.hidden) { sent.hidden = true; form.hidden = false; }
    // Not while one is on its way: what is shown is what is sent.
    if (!send.disabled) { shown.textContent = browserLines(); say(''); }
    dialog.showModal();
    text.focus();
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
    send.disabled = true;
    send.textContent = 'Sending…';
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
      send.disabled = false;
      send.textContent = 'Send';
    }
  });
}

if (dialog) wireReport();
