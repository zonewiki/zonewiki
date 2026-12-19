// ── Import pages: a zip over upload-max refused before it is sent ───────────
// The form's zip field (templates/import.html) carries upload-max in bytes
// and the server's refusal of a bigger zip. A file chosen over it is said so
// under the field at once, and Upload sends nothing while it is chosen (it
// focuses the field, which reads the line out: aria-describedby), so no one
// waits for a long upload only to be refused. The server still checks
// (importsweb.go): this saves the wait, it guards nothing.

const field = document.querySelector('#import-file[data-max-bytes]');
if (field) {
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
  field.form.addEventListener('submit', e => {
    if (check()) return;
    e.preventDefault();
    field.focus();
  });
  check(); // a file the browser kept, coming Back to the form
}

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
