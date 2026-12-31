// ── Import pages: the upload sent with its progress, refused before it is sent
// when it is too big, and Import and Cancel busy while they run ────────────
// The form's zip field (templates/import.html) carries upload-max in bytes
// and the server's refusal of a bigger zip. A file chosen over it is said so
// under the field at once, and Upload sends nothing while it is chosen (it
// focuses the field, which reads the line out: aria-describedby), so no one
// waits for a long upload only to be refused. The server still checks
// (importsweb.go): this saves the wait, it guards nothing.
//
// Upload sends the form with XMLHttpRequest (fetch has no upload progress):
// a bar with what was sent, then what the server does with it, asked for
// (follow) at the address its JSON answer (Accept) gives: "Unpacking: 8,200
// of 14,000 files", until its report is there to go to (/import?id=), or a
// refusal, shown in the form's error line, the Space and folder chosen
// kept. The page's address is the upload's meanwhile, so a reload goes on
// showing it (import.html's Working). Without JavaScript the form posts as it is, and
// is answered with a 303 to the report or the form again.

import { pageUserHeader, sendWrite, whyNot } from './pagewrite.js';
import { moveOn } from './taskutil.js';

const field = document.querySelector('#import-file[data-max-bytes]');
if (field) {
  const form = field.form;
  const max = Number(field.dataset.maxBytes);
  const said = document.getElementById('import-file-error');
  const check = () => {
    const f = field.files[0];
    const msg = f && f.size > max ? `“${f.name}” is ${formatSize(f.size)}. ${field.dataset.tooLarge}` : '';
    said.textContent = msg;
    said.hidden = !msg;
    return !msg;
  };
  field.addEventListener('change', check);
  form.addEventListener('submit', e => {
    e.preventDefault();
    if (!check()) {
      field.focus();
      return;
    }
    upload(form);
  });
  check(); // a file the browser kept, coming Back to the form
}

// The bar and its line: the phase, which is read out as it changes, and the
// amount, which changes often (the bar's value carries it to a screen
// reader).
const box = document.getElementById('import-progress');
const bar = document.getElementById('import-progress-bar');
const [phase, amount] = document.getElementById('import-progress-text')?.children ?? [];
const failed = document.getElementById('import-error');

function show(said, detail, pct) {
  if (phase.textContent !== said) phase.textContent = said; // said once
  amount.textContent = detail;
  if (pct === undefined) bar.removeAttribute('value'); // no count yet
  else bar.value = pct;
}

const EVERY = 700; // ms between two questions how far the server is

// follow asks path how far the server's work is, and shows it, until its
// report is there (report(address)) or it failed (refused(why)). A question
// that gets no answer (the connection, a proxy's error, a restart) is asked
// again. Signed out, it is refused(why, true): the work goes on, and the
// page's address stays the upload's, for the reload. The function it returns
// ends the asking.
function follow(path, { report, refused }) {
  let timer, over = false;
  const ask = async () => {
    let answer = null, away = false;
    try {
      const res = await fetch(path, { headers: { Accept: 'application/json' }, cache: 'no-store', redirect: 'manual' });
      away = res.type === 'opaqueredirect'; // sent to a sign-in page
      if ((res.headers.get('Content-Type') || '').startsWith('application/json')) answer = await res.json();
    } catch {
      // asked again below
    }
    if (over) return;
    if (away) return refused('You are signed out, so the page can’t follow the import. Sign in in another tab, then reload this page.', true);
    if (answer?.report) return report(answer.report);
    if (answer?.error) return refused(answer.error);
    if (!answer?.step) show('Waiting for the wiki’s answer …', '');
    else if (!answer.total) show(`${answer.step} …`, '');
    else {
      const n = v => v.toLocaleString('en-US');
      show(`${answer.step}:`, `${n(answer.done)} of ${n(answer.total)} ${answer.unit}`, Math.floor(answer.done / answer.total * 100));
    }
    timer = setTimeout(ask, EVERY);
  };
  ask();
  return () => { over = true; clearTimeout(timer); };
}

// arrived goes to an upload's report by go(), or links to it where a dialog
// is open, the page first tidied (instead).
function arrived(to, go, instead) {
  // One a newer upload in another tab dropped meanwhile says so there (404).
  if (moveOn(null, 'The zip is taken in: the page links to its report.', go)) return;
  instead();
  const link = document.createElement('a');
  link.href = to;
  link.textContent = 'Open its report';
  box.hidden = false;
  show('The zip is taken in.', '', 100);
  amount.replaceChildren(link);
}

// An upload's own page, its work still going on (reloaded, or come back to).
const working = document.getElementById('import-working');
if (working) {
  box.hidden = false;
  show('Unpacking and checking …', '');
  follow(working.dataset.progress, {
    report: to => arrived(to, () => location.replace(to), () => { working.hidden = true; }),
    refused: why => {
      box.hidden = true;
      failed.textContent = why;
      failed.hidden = false;
      const again = document.createElement('a');
      again.href = '/import';
      again.textContent = 'Back to Import pages';
      working.replaceChildren(again);
    },
  });
}

const formAt = location.href; // the form's address, the page's again after an upload's
let following = false; // the server's work on this page's upload is followed

// upload sends form with its progress (see above).
function upload(form) {
  const submit = form.querySelector('button[type=submit]');
  const cancel = document.getElementById('import-upload-cancel');
  const xhr = new window.XMLHttpRequest();
  const done = (msg, keepAddress) => {
    following = false;
    box.hidden = cancel.hidden = true;
    submit.disabled = false;
    cancel.onclick = null;
    failed.textContent = msg;
    failed.hidden = !msg;
    if (!keepAddress) history.replaceState(history.state, '', formAt);
  };
  const progress = (sent, whole) => {
    const pct = Math.floor(sent / whole * 100);
    show('Uploading:', `${pct}% (${formatSize(sent)} of ${formatSize(whole)})`, pct);
  };
  xhr.upload.addEventListener('progress', e => {
    if (e.lengthComputable) progress(e.loaded, e.total);
  });
  xhr.upload.addEventListener('load', () => {
    show('Unpacking and checking …', '');
    cancel.hidden = true; // until the server's work has an id to cancel
  });
  const report = to => {
    following = false;
    arrived(to, () => location.assign(to), () => done(''));
  };
  xhr.addEventListener('load', () => {
    let answer = {};
    if ((xhr.getResponseHeader('Content-Type') || '').startsWith('application/json')) {
      try {
        answer = JSON.parse(xhr.responseText);
      } catch {
        // a broken answer: said below as what it is, not a stuck bar
      }
    }
    if (answer.progress) {
      const id = new URL(answer.progress, location.href).searchParams.get('id') || '';
      history.replaceState(history.state, '', `/import?id=${id}`);
      const go = () => follow(answer.progress, { report, refused: done });
      let stop = go();
      following = true;
      cancel.hidden = false;
      cancel.onclick = async () => {
        stop(); // or it would say the cancelled import is gone
        cancel.disabled = true;
        const words = 'The import couldn’t be cancelled. Nothing is written until you choose Import.';
        let why = words;
        try {
          const res = await sendWrite('/import/cancel', { body: new URLSearchParams({ id }) });
          why = res.ok ? '' : await whyNot(res, words);
        } catch {
          // no answer: said, and Cancel can be pressed again
        }
        cancel.disabled = false;
        if (!why) return done('');
        failed.textContent = why;
        failed.hidden = false;
        stop = go();
      };
    } else if (answer.error) {
      done(answer.error);
    } else if (xhr.status < 400 && new URL(xhr.responseURL).pathname !== new URL(form.action).pathname) {
      // Not the route's answer: a sign-in page it was sent to.
      const words = 'The zip wasn’t taken in: you are signed out. Sign in in another tab, then try again.';
      if (!moveOn(null, words, () => location.assign(xhr.responseURL))) done(words);
    } else if (xhr.status < 400) {
      done('The wiki gave no answer the upload can follow. Reload the page to see whether it was taken in, then try again.');
    } else {
      done(refusalOf(xhr));
    }
  });
  xhr.addEventListener('error', () => done('The upload failed: the connection to the wiki was lost. Try again.'));
  xhr.addEventListener('abort', () => done(''));
  xhr.open('POST', form.action);
  xhr.setRequestHeader('Accept', 'application/json'); // the answer as JSON (importsweb.go: uploadAsks)
  for (const [name, user] of Object.entries(pageUserHeader())) xhr.setRequestHeader(name, user);
  failed.hidden = true;
  submit.disabled = true;
  box.hidden = cancel.hidden = false; // shown first, so the phase is read out
  phase.textContent = ''; // so a new upload says its phase again
  progress(0, field.files[0]?.size || 1);
  cancel.onclick = () => xhr.abort();
  xhr.send(new FormData(form));
}

// refusalOf: what a refusal that isn't the route's JSON says: a check's
// plain text (http.Error: a viewer's 403, a bad request), else its status.
function refusalOf(xhr) {
  const t = (xhr.getResponseHeader('Content-Type') || '').startsWith('text/plain') ? xhr.responseText.trim() : '';
  return t && t.length < 300 ? t : `The upload was refused: ${xhr.status} ${xhr.statusText}`.trim();
}

// Import and Cancel on the report: busy while their post runs, the
// server's work (no percentage).
for (const btn of document.querySelectorAll('.import-actions button[data-busy]')) {
  btn.form.addEventListener('submit', () => {
    for (const b of document.querySelectorAll('.import-actions button')) b.disabled = true;
    btn.dataset.label = btn.textContent;
    btn.textContent = btn.dataset.busy;
  });
}
// Back to a page the browser kept: its buttons as they were, but where it
// still follows an upload, which goes on.
window.addEventListener('pageshow', e => {
  if (!e.persisted) return;
  for (const b of document.querySelectorAll('.import-actions button[data-busy]')) {
    b.disabled = false;
    if (b.dataset.label) b.textContent = b.dataset.label;
  }
  if (!field || following) return;
  field.form.querySelector('button[type=submit]').disabled = false;
  document.getElementById('import-progress').hidden = true;
  document.getElementById('import-upload-cancel').hidden = true;
});

// formatSize: n bytes as store.FormatSize writes a size (KB, MB, … of 1024).
export function formatSize(n) {
  if (n < 1024) return `${n} bytes`;
  let v = n / 1024, unit = 'KB';
  for (const u of ['MB', 'GB', 'TB']) {
    if (v < 1024) break;
    v /= 1024; unit = u;
  }
  return `${Number.isInteger(v) ? v : v.toFixed(1)} ${unit}`;
}
