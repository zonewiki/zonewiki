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
// a bar with what was sent, then "Unpacking and checking …" until the
// server answers, in JSON (Accept): the report's address to go to
// (/import?id=), or a refusal, shown in the form's error line, the Space
// and folder chosen kept. Without JavaScript the form posts as it is, and
// is answered with a 303 to the report or the form again.

import { pageUserHeader } from './pagewrite.js';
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

// upload sends form with its progress (see above).
function upload(form) {
  const box = document.getElementById('import-progress');
  const bar = document.getElementById('import-progress-bar');
  const [phase, amount] = document.getElementById('import-progress-text').children;
  const failed = document.getElementById('import-error');
  const submit = form.querySelector('button[type=submit]');
  const cancel = document.getElementById('import-upload-cancel');
  const xhr = new window.XMLHttpRequest();
  const done = msg => {
    box.hidden = cancel.hidden = true;
    submit.disabled = false;
    cancel.onclick = null;
    failed.textContent = msg;
    failed.hidden = !msg;
  };
  const progress = (sent, whole) => {
    const pct = Math.floor(sent / whole * 100);
    bar.value = pct;
    // Only the phase is live; the amount changes on every event (the bar's
    // value carries it to a screen reader).
    if (phase.textContent !== 'Uploading:') phase.textContent = 'Uploading:'; // said once
    amount.textContent = `${pct}% (${formatSize(sent)} of ${formatSize(whole)})`;
  };
  xhr.upload.addEventListener('progress', e => {
    if (e.lengthComputable) progress(e.loaded, e.total);
  });
  xhr.upload.addEventListener('load', () => {
    bar.removeAttribute('value'); // indeterminate: the server's work
    phase.textContent = 'Unpacking and checking …';
    amount.textContent = '';
    cancel.hidden = true;
  });
  xhr.addEventListener('load', () => {
    let answer = {};
    if ((xhr.getResponseHeader('Content-Type') || '').startsWith('application/json')) {
      try {
        answer = JSON.parse(xhr.responseText);
      } catch {
        // a broken answer: said below as what it is, not a stuck bar
      }
    }
    if (answer.report) {
      // Its report; one a newer upload in another tab dropped meanwhile
      // says so there (404).
      if (moveOn(null, 'The zip is taken in: the form links to its report.', () => location.assign(answer.report))) return;
      done('');
      const link = document.createElement('a');
      link.href = answer.report;
      link.textContent = 'Open its report';
      box.hidden = false;
      bar.value = 100;
      phase.textContent = 'The zip is taken in.';
      amount.replaceChildren(link);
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
// Back to a page the browser kept: its buttons as they were.
window.addEventListener('pageshow', e => {
  if (!e.persisted) return;
  for (const b of document.querySelectorAll('.import-actions button[data-busy]')) {
    b.disabled = false;
    if (b.dataset.label) b.textContent = b.dataset.label;
  }
  if (!field) return;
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
