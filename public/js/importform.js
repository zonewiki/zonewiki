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
// server answers. Its answer leads to the report (a 303 to /import?id=,
// which the request followed); a refusal is shown in the form's error line,
// the Space and folder chosen kept. Without JavaScript the form posts as is.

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
  const xhr = new XMLHttpRequest();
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
    if (xhr.status < 400) {
      location.assign(xhr.responseURL || '/import');
      return;
    }
    if (xhr.status === 404 && xhr.responseURL.includes('/import?id=')) {
      // Taken in, then dropped by a newer upload of the same user (another tab).
      done('This upload was replaced by a newer one, from another tab or window. Reload this page to see the newer one.');
      return;
    }
    done(refusalOf(xhr));
  });
  xhr.addEventListener('error', () => done('The upload failed: the connection to the wiki was lost. Try again.'));
  xhr.addEventListener('abort', () => done(''));
  xhr.open('POST', form.action);
  failed.hidden = true;
  submit.disabled = true;
  box.hidden = cancel.hidden = false; // shown first, so the phase is read out
  phase.textContent = ''; // so a new upload says its phase again
  progress(0, field.files[0]?.size || 1);
  cancel.onclick = () => xhr.abort();
  xhr.send(new FormData(form));
}

// refusalOf: what a refused upload's answer says: the form's error line
// (role=alert) where it is the form again, else its status.
function refusalOf(xhr) {
  if ((xhr.getResponseHeader('Content-Type') || '').startsWith('text/html')) {
    const doc = new DOMParser().parseFromString(xhr.responseText, 'text/html');
    for (const el of doc.querySelectorAll('[role=alert]')) {
      const t = el.textContent.trim();
      if (t) return t;
    }
  }
  const t = xhr.responseText.trim();
  if (t && t.length < 300 && !t.startsWith('<')) return t; // http.Error's plain text
  return `The upload was refused: ${xhr.status} ${xhr.statusText}`.trim();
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
addEventListener('pageshow', e => {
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
