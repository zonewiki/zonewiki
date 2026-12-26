import { sendWrite, whyNot } from './pagewrite.js';
import { moveOn } from './taskutil.js';
import { sendJson, whileUsed } from './util.js';

// ── Uncommitted changes badge ────────────────────────────────────────────────

(function () {
  const uncommittedBadge = document.getElementById('uncommitted-badge');
  const uncommittedCount = document.getElementById('uncommitted-count');

  if (!uncommittedBadge) return;

  async function checkUncommitted() {
    try {
      const res = await fetch('/api/uncommitted');
      const files = await res.json();

      if (files.length > 0) {
        uncommittedCount.textContent = files.length;
        uncommittedBadge.style.display = 'inline-flex';
      } else {
        uncommittedBadge.style.display = 'none';
      }
    } catch (e) {
      // Silently ignore errors (git might not be enabled)
    }
  }

  // Check on page load, when the tab comes back, and every 30 seconds while
  // someone uses the page (whileUsed): not from a tab nobody is at.
  checkUncommitted();
  whileUsed(checkUncommitted, 30000);
}());

// ── Commit file actions ───────────────────────────────────────────────────────
// Handles .commit-file-form submit and #commit-all-btn click.
// Forms use data-filepath, data-title, and data-then attributes.
// data-then: "reload" (default) or a URL path to go to.

document.addEventListener('submit', async (e) => {
  const form = e.target.closest('.commit-file-form');
  if (!form) return;
  e.preventDefault();
  const filepath = form.dataset.filepath;
  const title    = form.dataset.title;
  const then = form.dataset.then || 'reload';
  const btn = form.querySelector('button');
  const label = btn.textContent; // Commit, or Save as a version (data-version)
  const version = 'version' in form.dataset;

  if (!confirm(version ? `Save "${title}" as a version?` : `Commit "${title}"?`)) return;
  btn.disabled = true;
  btn.textContent = version ? 'Saving…' : 'Committing…';

  try {
    // The commit message is derived server-side from the filepath.
    const res = await sendJson('/api/commit-file', { filepath });
    if (res.ok) {
      const gone = moveOn(null, `“${title}” is ${version ? 'saved as a version' : 'committed'}: reload the page to see it.`, () => {
        if (then === 'reload') window.location.reload();
        else window.location.href = then;
      });
      if (!gone) btn.textContent = version ? 'Saved' : 'Committed';
    } else {
      alert(await whyNot(res, 'Error committing file'));
      btn.disabled = false;
      btn.textContent = label;
    }
  } catch (_) {
    alert('Not committed: no answer from Zonewiki.');
    btn.disabled = false;
    btn.textContent = label;
  }
});

// Forms that ask first (data-confirm), e.g. restoring an old version.
document.querySelectorAll('form[data-confirm]').forEach(form => form.addEventListener('submit', e => {
  if (!confirm(form.dataset.confirm)) e.preventDefault();
}));

document.getElementById('commit-all-btn')?.addEventListener('click', async () => {
  const btn = document.getElementById('commit-all-btn');
  const also = btn.dataset.notShared ? `, also ${btn.dataset.notShared} not for sharing` : '';
  if (!confirm(`Commit all uncommitted files${also}? Each file will get its own commit.`)) return;
  btn.disabled = true;
  btn.textContent = 'Committing…';
  try {
    const res = await sendWrite('/api/commit-all');
    if (res.ok) {
      if (!moveOn(null, 'The files are committed: reload the page to see it.', () => window.location.reload())) btn.textContent = 'Committed';
    } else {
      alert(await whyNot(res, 'Error committing files'));
      btn.disabled = false;
      btn.textContent = 'Commit All';
    }
  } catch (_) {
    alert('Not committed: no answer from Zonewiki.');
    btn.disabled = false;
    btn.textContent = 'Commit All';
  }
});
