import { escapeLabel } from './textescape.js';
import { sendWrite } from './pagewrite.js';
import { showNotice } from './taskutil.js';
import { closeOnBackdropClick } from './util.js';

// ── Uploads ──────────────────────────────────────────────────────────────────
// A file sent to /api/upload, the request part both editor surfaces share
// (the markdown one's in js/mdedit.js, the visual one's in
// js/visual/uploads.js): each puts its own placeholder in and its link
// after.
//
// uploadFile(file, opts) → { url, name, image } once it is up, null when it
// isn't (cancelled, refused: a 401, 403, 404, 413 or 507 says why in an alert,
// failed: a notice says so).
// opts: page (the page it goes in: a private page's uploads are private
// too), task (a function: the name of the task it is for, whose files are seen
// by who sees it, asked at each send; null: it can't be told, nothing is sent),
// newTask (that task isn't made yet, its id its dialog's: only then does the
// server keep a file for an id no task has), unique (a clipboard image: the
// server gives it a name of its own, no clash), clash(existing) (on a name
// that exists already: before the dialog asks; false stops), retry(name)
// (after a new name or Overwrite was chosen, before it goes again; false
// stops).
export async function uploadFile(file, { page = '', task = null, newTask = false, unique = false, clash = () => true, retry = () => true } = {}) {
  let name = file.name || 'file', overwrite = false, rename = false;
  const image = file.type.startsWith('image/');
  for (;;) {
    const forTask = task?.();
    if (forTask === null) return null;
    const fd = new FormData();
    fd.append('file', file, file.name || 'upload');
    if (unique && !rename) fd.append('unique', '1');
    if (rename) fd.append('filename', name);
    if (overwrite) fd.append('overwrite', '1');
    if (page) fd.append('page', page);
    if (forTask) fd.append('task', forTask);
    if (newTask) fd.append('new', '1');
    let res, said;
    try {
      res = await sendWrite('/api/upload', { body: fd });
      said = await res.text();
    } catch (_) {
      showNotice(`“${name}” wasn’t uploaded: no answer from Zonewiki.`);
      return null;
    }
    const plain = res.headers.get('Content-Type')?.startsWith('text/plain');
    if (res.status === 409 && !plain) {
      let existing = name;
      try { existing = JSON.parse(said).filename || name; } catch (_) { /* the name sent */ }
      if (!clash(existing)) return null;
      const choice = await askConflict(existing);
      if (!choice || !retry(choice.name)) return null;
      ({ name, overwrite } = choice);
      rename = true;
      continue;
    }
    // Signed out (401), not allowed (403), no such task or place (404), nothing written there
    // for now (409, not the question above), too large (413) or the wiki full
    // (507): the server says why, in plain text.
    if ([401, 403, 404, 409, 413, 507].includes(res.status) && plain) alert(said);
    else if (!res.ok) showNotice(`“${name}” wasn’t uploaded.`);
    let url = '';
    try { if (res.ok) url = JSON.parse(said).url || ''; } catch (_) { /* no link */ }
    return url ? { url, name, image } : null;
  }
}

// An upload's markdown: an image or an HTML file shown, any other file linked; its name
// (the browser's, or typed in the clash dialog) as text, never markdown.
export const uploadMarkdown = ({ url, name, image }) => `${image || /\.html?$/i.test(url) ? '!' : ''}[${escapeLabel(name) || 'file'}](${url})`;

// The dialog (layout.html) when an uploaded file's name exists already;
// resolves with { name, overwrite } or null on cancel.
function askConflict(existingName) {
  const modal = document.getElementById('upload-conflict-modal');
  const msg = document.getElementById('upload-conflict-msg');
  const nameInput = document.getElementById('upload-conflict-name');
  const ok = document.getElementById('upload-conflict-confirm');
  const cancel = document.getElementById('upload-conflict-cancel');
  if (!modal) return Promise.resolve(null);
  if (!modal.dataset.wired) {
    modal.dataset.wired = '1';
    closeOnBackdropClick(modal);
  }
  return new Promise(resolve => {
    msg.textContent = `"${existingName}" already exists. Enter a new name or keep it to overwrite.`;
    nameInput.value = existingName;
    const updateBtn = () => {
      ok.textContent = nameInput.value.trim() === existingName ? 'Overwrite' : 'Upload';
    };
    updateBtn();
    nameInput.oninput = updateBtn;
    modal.showModal();
    nameInput.focus();
    nameInput.select();

    function done(result) {
      modal.close();
      nameInput.oninput = null;
      ok.onclick = null;
      cancel.onclick = null;
      resolve(result);
    }
    ok.onclick = () => {
      const n = nameInput.value.trim() || existingName;
      done({ name: n, overwrite: n === existingName });
    };
    cancel.onclick = () => done(null);
  });
}
