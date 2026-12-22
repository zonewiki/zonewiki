import { closeOnBackdropClick, copyText, showToast } from './util.js';
import { ONE_STORE, fromNowhere, layoutOf, linkFor, promotedSlug, slugOf } from './mdtext.js';
import { MAIN_SPACE } from './layout.js';
import { diagramsForPaper } from './figures.js';
import { editorSurface } from './editor.js';

// ── Page delete dialog ────────────────────────────────────────────────────────

document.getElementById('page-delete-cancel')?.addEventListener('click', () => {
  document.getElementById('page-delete-dialog').close();
});
closeOnBackdropClick(document.getElementById('page-delete-dialog'));

// Print… (the page's ⋯ menu): the browser's print dialog, which prints the
// page, or with "Save as PDF" makes a file of it, as the print styles lay it
// out (style.css, Print). The
// file is named after the page (the tab's title has "— Zonewiki" after it), and
// on a dark screen the diagrams are drawn again for paper first.
async function printPage() {
  const tabTitle = document.title;
  const title = document.querySelector('.page-header h1')?.firstChild?.textContent.trim();
  if (title) document.title = title;
  await diagramsForPaper(true);
  window.addEventListener('afterprint', () => {
    document.title = tabTitle;
    diagramsForPaper(false);
  }, { once: true });
  window.print();
}

// The editor's hint after Move to wiki (views.paste_hint, templates/partials/page.html): Copy puts
// the link in the clipboard (again), × closes it; either way it is gone
// from the URL, so a reload doesn't bring it back.
(function () {
  const hint = document.querySelector('.paste-hint');
  if (!hint) return;
  const url = new URL(location.href);
  url.searchParams.delete('paste');
  url.searchParams.delete('copied');
  history.replaceState(null, '', url);
  const copy = hint.querySelector('.paste-hint-copy');
  copy.addEventListener('click', async () => {
    copy.textContent = await copyText(hint.dataset.link) ? 'Copied ✓' : 'Copy failed';
    editorSurface?.focus();
  });
  hint.querySelector('.paste-hint-close').addEventListener('click', () => {
    hint.remove();
    editorSurface?.focus();
  });
}());

// ── Page ⋯ menu ───────────────────────────────────────────────────────────────
// Present, History, Rename…, Delete… on a page view. One menu (#page-menu,
// rendered hidden) for the header's ⋯ button: a popover under it, a bottom sheet on phones (the tasks'
// .task-menu styles). ↑/↓ move, Esc closes and returns focus to the ⋯.

(function () {
  const menu = document.getElementById('page-menu');
  const backdrop = document.querySelector('.page-menu-backdrop');
  if (!menu || !backdrop) return;
  let opener = null;
  const items = () => [...menu.querySelectorAll('[role="menuitem"]')].filter(el => !el.hidden);

  function close(refocus) {
    if (menu.hidden) return;
    menu.hidden = backdrop.hidden = true;
    document.removeEventListener('keydown', onKey, true);
    opener?.setAttribute('aria-expanded', 'false');
    if (refocus) opener?.focus();
    opener = null;
  }
  function open(btn) {
    opener = btn;
    menu.hidden = backdrop.hidden = false;
    btn.setAttribute('aria-expanded', 'true');
    // Under the button, right-aligned, flipped up if it doesn't fit below.
    const r = btn.getBoundingClientRect(), m = menu.getBoundingClientRect();
    const top = r.bottom + 4 + m.height > window.innerHeight ? r.top - 4 - m.height : r.bottom + 4;
    menu.style.top = `${Math.max(4, top)}px`;
    menu.style.left = `${Math.max(4, Math.min(r.right - m.width, window.innerWidth - m.width - 4))}px`;
    document.addEventListener('keydown', onKey, true);
    items()[0]?.focus({ preventScroll: true });
  }
  function onKey(e) {
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(true); }
    else if (e.key === 'Tab') close(false);
    else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault(); e.stopPropagation();
      const list = items(), i = list.indexOf(document.activeElement);
      list[(i + (e.key === 'ArrowDown' ? 1 : -1) + list.length) % list.length]?.focus();
    }
  }

  document.querySelectorAll('.page-menu-btn').forEach(btn => btn.addEventListener('click', () => {
    const again = opener === btn;
    close(false);
    if (!again) open(btn);
  }));
  backdrop.addEventListener('click', () => close(false));
  menu.addEventListener('click', e => {
    const item = e.target.closest('[role="menuitem"]');
    if (!item) return;
    close(false);
    if (item.dataset.action === 'delete') document.getElementById('page-delete-dialog')?.showModal();
    else if (item.dataset.action === 'rename') openRename();
    else if (item.dataset.action === 'privacy') document.getElementById('page-privacy-dialog')?.showModal();
    else if (item.dataset.action === 'tell') openTell();
    else if (item.dataset.action === 'promote') openPromote();
    else if (item.dataset.action === 'append') openAppend();
    else if (item.dataset.action === 'print') printPage();
    else if (item.dataset.dialog) openDialog(document.getElementById(item.dataset.dialog));
  });

  // Move to wiki (notes): the slug the page will get, as the server
  // makes it (mdtext.js promotedSlug), shown while typing.
  const promote = document.getElementById('page-promote-dialog');
  function openPromote() {
    if (!promote) return;
    promote.showModal();
    const name = document.getElementById('promote-name');
    name.focus();
    name.select();
  }
  if (promote) {
    const preview = document.getElementById('promote-slug');
    const fields = ['promote-folder', 'promote-name', 'promote-keep-date'].map(id => document.getElementById(id));
    const [folder, name, keepDate] = fields;
    // Link from: the folder's index page while it has one (the home page
    // for no folder), until edited.
    const linkFrom = document.getElementById('promote-link-from');
    const pages = new Set([...document.querySelectorAll('#wiki-pages option')].map(o => o.value));
    linkFrom.addEventListener('input', () => { linkFrom.dataset.edited = '1'; });
    const layout = layoutOf(document.body.dataset);
    const slugNow = () => promotedSlug(layout, folder.value, name.value, keepDate.checked ? keepDate.value : '');
    const update = () => {
      preview.textContent = slugNow() || '…';
      if (!linkFrom.dataset.edited) {
        const dir = slugOf(layout, folder.value) || (layout === ONE_STORE ? '' : MAIN_SPACE);
        const index = dir ? `${dir}/index` : 'index';
        linkFrom.value = pages.has(index) ? index : '';
      }
    };
    fields.forEach(f => f.addEventListener('input', update));
    update();
    // With a page to link from, Move copies the new page's link first: the
    // editor opens on that page to paste it, written as its hint has it
    // (pasteLink in go/internal/web/views.go: from no space).
    const form = promote.querySelector('form');
    form.addEventListener('submit', async e => {
      if (!linkFrom.value.trim() || form.dataset.copying) return;
      e.preventDefault();
      form.dataset.copying = '1';
      const slug = slugNow();
      const label = promote.dataset.title.replace(/[[\]|]/g, '').trim() || slug;
      const ok = await copyText(`[[${linkFor(fromNowhere(layout), '', slug)}|${label}]]`);
      document.getElementById('promote-copied').value = ok ? '1' : '';
      form.submit();
    });
    document.getElementById('page-promote-cancel').addEventListener('click', () => promote.close());
    closeOnBackdropClick(promote);
    reopenWithError(promote, openPromote, 'promote_to', 'promote_link');
  }

  // Append to page (notes): the page, then the section's heading.
  const append = document.getElementById('page-append-dialog');
  function openAppend() {
    if (!append) return;
    append.showModal();
    document.getElementById('append-page').focus();
  }
  if (append) {
    document.getElementById('page-append-cancel').addEventListener('click', () => append.close());
    closeOnBackdropClick(append);
    reopenWithError(append, openAppend, 'append_page', 'append_heading');
  }

  // A refused move comes back to the note with the error: show it in its
  // dialog, and drop it from the URL.
  function reopenWithError(dialog, open, ...params) {
    if (!dialog.hasAttribute('data-open')) return;
    open();
    const url = new URL(location.href);
    for (const param of params) url.searchParams.delete(param);
    history.replaceState(null, '', url);
  }

  // Tell…: who to tell, and a line to them. Not sent with nobody named.
  const tell = document.getElementById('page-tell-dialog');
  function openTell() {
    if (!tell) return;
    tell.showModal();
    tell.querySelector('.pick-input, #tell-people-field')?.focus();
  }
  if (tell) {
    const form = tell.querySelector('form');
    const error = tell.querySelector('.tell-error');
    document.getElementById('page-tell-cancel').addEventListener('click', () => tell.close());
    closeOnBackdropClick(tell);
    form.addEventListener('submit', e => {
      if (e.defaultPrevented) return;   // a name typed that is none: its box says so (js/namepick.js)
      const named = [...form.querySelectorAll('input[name="user"], input[name="group"]')].some(f => f.value.trim());
      error.hidden = named;
      if (!named) e.preventDefault();
    });
    form.addEventListener('input', () => { error.hidden = true; });
  }
  // Back from Tell…: who was told, or why nobody was; then gone from the URL.
  // Why is a code said in these fixed words, and who as the server says
  // it (the dialog's data-told: only who can be told of the page): no
  // words of a link are shown as the wiki's.
  {
    const url = new URL(location.href);
    const told = url.searchParams.get('told'), refused = url.searchParams.get('tell_error');
    const why = {
      'nobody-else': 'There is nobody else who reads this page to tell.',
      'none-named': 'Nobody was named to tell.',
      refused: "Not told: someone you named can't be told about this page (only who reads it can, and only a group you are in).",
    };
    if (told !== null || refused !== null) {
      if (refused) showToast(why[refused] || 'Nobody was told.');
      else if (tell?.dataset.told) showToast('Told ' + tell.dataset.told);
      url.searchParams.delete('told');
      url.searchParams.delete('tell_error');
      history.replaceState(null, '', url);
    }
  }

  // Make private / Make shared: the confirmation (a rename into or out of the folder).
  const privacy = document.getElementById('page-privacy-dialog');
  if (privacy) {
    document.getElementById('page-privacy-cancel').addEventListener('click', () => privacy.close());
    closeOnBackdropClick(privacy);
  }

  const rename = document.getElementById('page-rename-dialog');
  const renameInput = document.getElementById('page-rename-input');
  function openRename() {
    if (!rename) return;
    rename.showModal();
    renameInput.focus();
    renameInput.select();
  }
  if (rename) {
    document.getElementById('page-rename-cancel').addEventListener('click', () => rename.close());
    closeOnBackdropClick(rename);
    // A refused rename comes back here with the error: show it in the dialog.
    if (rename.hasAttribute('data-open')) {
      openRename();
      const url = new URL(location.href);
      url.searchParams.delete('rename_name');
      url.searchParams.delete('refused');
      history.replaceState(null, '', url);
    }
  }
}());

// /tasks: the dialogs of its ⋯ menu (New list…, a list's Rename…, Delete…,
// Make shared…, a tag's Rename tag…; tasks_page.html) and the folder
// view's Move folder… (folder.html), each a form the
// server answers. A menu item names its dialog (data-dialog); a refusal
// comes back with the error in the dialog (data-open), whose params
// (data-params) then leave the URL.
function openDialog(dialog) {
  if (!dialog) return;
  dialog.showModal();
  const field = dialog.querySelector('input[type="text"], select');
  field?.focus();
  field?.select?.();
}
// A line said once after a move (templates/folder.html, view.html, edit.html):
// the parameters that brought it (data-said, parted by spaces) leave the
// address, so a reload or a copied link says it no more, nor names a place.
for (const line of document.querySelectorAll('[data-said]')) {
  const url = new URL(location.href);
  for (const name of line.dataset.said.split(' ')) url.searchParams.delete(name);
  history.replaceState(null, '', url);
}
for (const dialog of document.querySelectorAll('dialog[data-params]')) {
  dialog.querySelector('[data-close]')?.addEventListener('click', () => dialog.close());
  closeOnBackdropClick(dialog);
  // A button outside a menu that names it (the folder view's Move folder…).
  for (const opener of document.querySelectorAll(`button[data-dialog="${dialog.id}"]:not([role="menuitem"])`)) {
    opener.addEventListener('click', () => openDialog(dialog));
  }
  // A name in use offers to merge (a tag's rename), until the name is edited.
  const merge = dialog.querySelector('input[name="merge"]');
  if (merge) {
    dialog.querySelector('input[type="text"]').addEventListener('input', () => {
      merge.disabled = true;
      dialog.querySelector('button[type="submit"]').textContent = 'Rename';
    });
  }
  if (dialog.hasAttribute('data-open')) {
    openDialog(dialog);
    const url = new URL(location.href);
    for (const name of dialog.dataset.params.split(' ')) url.searchParams.delete(name);
    history.replaceState(null, '', url);
  }
}
