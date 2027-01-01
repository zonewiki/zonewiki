import { buttonMenu, closeOnBackdropClick, copyText, showToast } from './util.js';
import { fromNowhere, linkFor, promotedSlug, slugOf } from './mdtext.js';
import { diagramsForPaper } from './figures.js';
import { editorSurface } from './editor.js';
import { openToc } from './chrome.js';
import { putHtml, trusted } from './html.js';
import { saidOk, sendWrite, whyNot } from './pagewrite.js';
import { moveOn } from './taskutil.js';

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
// rendered hidden) for the page's ⋯ button: a popover under it, a bottom sheet on phones (the tasks'
// .task-menu styles; buttonMenu in js/util.js).

(function () {
  const menu = document.getElementById('page-menu');
  const backdrop = document.querySelector('.page-menu-backdrop');
  if (!menu || !backdrop) return;
  const { close, toggle } = buttonMenu(menu, backdrop);
  document.querySelectorAll('.page-menu-btn').forEach(btn => btn.addEventListener('click', () => toggle(btn)));
  menu.addEventListener('click', e => {
    const item = e.target.closest('[role="menuitem"]');
    if (!item) return;
    const btn = close(false);
    if (item.dataset.action === 'contents') openToc(btn);
    else if (item.dataset.action === 'delete') document.getElementById('page-delete-dialog')?.showModal();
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
    const unnamed = folder.dataset.unnamed;   // where no folder leads
    // Link from: the folder's index page while it has one (a home page for
    // no folder), until edited.
    const linkFrom = document.getElementById('promote-link-from');
    const pages = new Set([...document.querySelectorAll('#wiki-pages option')].map(o => o.value));
    linkFrom.addEventListener('input', () => { linkFrom.dataset.edited = '1'; });
    const slugNow = () => promotedSlug(folder.value, name.value, keepDate.checked ? keepDate.value : '', unnamed);
    const update = () => {
      preview.textContent = slugNow() || '…';
      if (!linkFrom.dataset.edited) {
        const dir = slugOf(folder.value) || unnamed;
        const index = `${dir}/index`;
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
      const ok = await copyText(`[[${linkFor(fromNowhere(), '', slug)}|${label}]]`);
      document.getElementById('promote-copied').value = ok ? '1' : '';
      form.submit();
    });
    document.getElementById('page-promote-cancel').addEventListener('click', () => promote.close());
    // Turned on in another tab (js/followsharing.js): the pages to choose from
    // may be ones not for sharing; a name can be typed all the same.
    document.addEventListener('zone:sharing', () => document.getElementById('wiki-pages')?.replaceChildren());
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
    tell.querySelector('#tell-people-field')?.focus();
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

// Asks, then revokes the share link of button, a Revoke of share_row; whether
// it is known to be revoked. fail says why it isn't ('' clears it), and the
// button has the focus again, unless something else got it meanwhile.
/** @param {HTMLButtonElement} button @param {(why: string) => void} fail */
async function revokeShareLink(button, fail) {
  if (!confirm('Revoke this link? Whoever has it can no longer open it.')) return false;
  const unknown = 'Not known to be revoked. Reload the page to see whether the link is still there.';
  button.disabled = true;
  fail('');
  try {
    const res = await sendWrite(button.dataset.revoke);
    if (await saidOk(res)) return true;
    fail(await whyNot(res, unknown));
  } catch (_) {
    fail(unknown);
  }
  button.disabled = false;
  if (document.activeElement === document.body) button.focus();
  return false;
}

// A space's share links under its Manage… (templates/spaces.html): Revoke
// takes the link off the list, and the list with its last one. The focus
// goes on to a Revoke that can be pressed, unless it is elsewhere by then.
for (const links of document.querySelectorAll('.space-shares')) {
  const error = /** @type {HTMLElement | null} */ (links.querySelector('.share-link-error'));
  links.addEventListener('click', async e => {
    const button = /** @type {HTMLButtonElement | null} */ (/** @type {HTMLElement} */ (e.target).closest('button[data-revoke]'));
    if (!button || !await revokeShareLink(button, why => { error.textContent = why; error.hidden = !why; })) return;
    const manage = links.closest('details');
    button.closest('li').remove();
    if (!links.querySelector('li')) links.remove();
    if (document.activeElement !== document.body) return;
    const next = /** @type {HTMLElement | null} */ (links.querySelector('button[data-revoke]:not(:disabled)'));
    (next || manage.querySelector('summary')).focus();
  });
}

// Share link… (templates/partials/share_dialog.html): makes a link and shows its
// address, which the answer alone has, until the dialog closes; Revoke asks
// first. Closed before the answer, the dialog opens again with the address, or
// with why there is none. Once it is closed and nothing is under way, the page
// loads again, as the line above it says who shares it.
{
  const dialog = /** @type {HTMLDialogElement | null} */ (document.getElementById('share-link-dialog'));
  const said = dialog?.querySelector('.share-link-said');
  const error = /** @type {HTMLElement | null} */ (dialog?.querySelector('.share-link-error'));
  let changed = false, asking = 0;
  const show = () => { if (!dialog.open) dialog.showModal(); };
  /** @param {string} why */
  const fail = why => {
    error.textContent = why;
    error.hidden = !why;
    if (why) show();
  };
  const closed = () => {
    said?.querySelector('.share-link-made')?.remove();
    if (changed && !asking) moveOn(null, 'The share links changed: reload the page to see it.', () => location.reload());
  };
  const answered = () => {
    asking--;
    if (!dialog.open) closed();
  };
  dialog?.querySelector('.share-link-form')?.addEventListener('submit', async e => {
    e.preventDefault();
    const form = /** @type {HTMLFormElement} */ (e.target);
    const button = /** @type {HTMLButtonElement} */ (form.querySelector('button[type="submit"]'));
    if (button.disabled) return;
    button.disabled = true;
    asking++;
    fail('');
    try {
      const fields = new URLSearchParams([...new FormData(form)].map(([name, value]) => [name, String(value)]));
      const res = await sendWrite(form.getAttribute('action'), { body: fields });
      const text = res.ok ? await res.clone().text() : '';
      if (!text.includes('share-link-made')) return fail(await whyNot(res, "Can't tell whether the link was made. Reload the page to see."));
      changed = true;
      putHtml(said, trusted(text));   // the server's own template (share_said)
      show();
      /** @type {HTMLElement} */ (said.querySelector('.copy-btn')).focus();
    } catch (_) {
      fail("Can't tell whether the link was made: Zonewiki didn't answer. Reload the page to see.");
    } finally {
      button.disabled = false;
      answered();
    }
  });
  said?.addEventListener('click', async e => {
    const button = /** @type {HTMLButtonElement | null} */ (/** @type {HTMLElement} */ (e.target).closest('button'));
    if (!button) return;
    if (button.matches('.copy-btn')) {
      button.textContent = await copyText(said.querySelector('.copy-line code').textContent) ? 'Copied ✓' : 'Copy failed';
      return;
    }
    if (!button.dataset.revoke) return;
    asking++;
    try {
      if (!await revokeShareLink(button, fail)) return;
      changed = true;
      const made = /** @type {HTMLElement | null} */ (said.querySelector('.share-link-made'));
      if (made && button.dataset.revoke.includes(`/links/${made.dataset.id}/`)) made.remove();   // its address opens nothing now
      const list = button.closest('.share-link-list');
      button.closest('li').remove();
      if (!list.querySelector('li')) list.remove();
      /** @type {HTMLElement} */ (dialog.querySelector('[data-close]')).focus();
    } finally {
      answered();
    }
  });
  // The browser tells of a closing late: an answer may have opened the dialog again.
  dialog?.addEventListener('close', () => { if (!dialog.open) closed(); });
}
