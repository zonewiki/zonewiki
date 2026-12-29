import { closeOnBackdropClick, dialogOver, keyPrefix } from './util.js';
import { tasksLinkHref, openDefaultTask, openNewNote, toggleSharing } from './actions.js';
import { openSearchModal } from './search.js';
import { editorSurface, togglePreview } from './editor.js';
import { foldAll } from './fold.js';
import { toggleSidebar } from './sidebar.js';

// ── Keyboard shortcuts ────────────────────────────────────────────────────────

// The section headings of a page view (the article's ## and ###, not those
// of a task list embed). The current section is the last heading scrolled past,
// as the side TOC marks it; ] / [ scroll to the next / previous one and put
// its anchor in the URL. False where there is nothing to jump to.
function jumpSection(step) {
  const article = document.querySelector('article.page-content');
  if (!article || document.querySelector('.presentation-overlay')) return false;
  // Not those inside a folded section.
  const heads = [...article.querySelectorAll('h2[id], h3[id]')]
    .filter(h => !h.closest('.tasks-app, [data-fold-hidden]'));
  if (!heads.length) return false;
  let current = -1;
  heads.forEach((h, i) => { if (h.getBoundingClientRect().top < 121) current = i; });
  const target = heads[current + step];
  if (!target) {
    if (step < 0 && current === 0) { window.scrollTo({ top: 0 }); return true; }
    return false;
  }
  window.scrollTo({ top: window.scrollY + target.getBoundingClientRect().top - 40 });
  history.replaceState(null, '', '#' + target.id);
  return true;
}

const shortcutsModal = document.getElementById('shortcuts-modal');
closeOnBackdropClick(shortcutsModal);

function resetPrefix() { keyPrefix.key = null; clearTimeout(keyPrefix.timer); }
function startPrefix(key) {
  resetPrefix();
  keyPrefix.key = key;
  keyPrefix.timer = setTimeout(resetPrefix, 1000);
}

document.addEventListener('keydown', e => {
  // Ctrl/Cmd+P — open search modal
  if (e.key === 'p' && (e.ctrlKey || e.metaKey)) {
    e.preventDefault();
    openSearchModal();
    return;
  }


  // Ctrl/Cmd+/ — show keyboard shortcuts
  if (e.key === '/' && (e.ctrlKey || e.metaKey)) {
    e.preventDefault();
    shortcutsModal?.showModal();
    return;
  }

  // F2 — toggle preview (in editor)
  if (e.key === 'F2' && !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey) {
    if (editorSurface) { e.preventDefault(); togglePreview(); }
    return;
  }

  // Ctrl/Cmd+S — save (in editor)
  if (e.key === 's' && (e.ctrlKey || e.metaKey)) {
    const form = document.getElementById('editor-form');
    // requestSubmit, not submit(): the submit handler waits for a save in
    // flight and handles a conflict in place
    if (form) { e.preventDefault(); form.requestSubmit(); }
    return;
  }

  // Ctrl/Cmd+Delete — delete current page (page view only: in the editor,
  // whose ⋯ has the same dialog, it deletes the next word)
  if (e.key === 'Delete' && (e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && !editorSurface) {
    const dlg = document.getElementById('page-delete-dialog');
    if (dlg) { e.preventDefault(); dlg.showModal(); }
    return;
  }

  // Bare key shortcuts — skip under a dialog and when focus is in an input/textarea/select
  if (dialogOver() || e.target.matches('input,textarea,select,[contenteditable]') || e.ctrlKey || e.metaKey || e.altKey) {
    resetPrefix();
    return;
  }

  // g-prefix navigation: gh=home (/: the wiki's, else your private home), gn=Notes, ga=all tasks, gt=where the
  // Tasks link goes (My tasks, or the view /tasks showed last)
  // (/tasks in a wiki without lists), gp=your private home (the Private
  // pill), gc=Changes, gu=Updates (the bell).
  if (keyPrefix.key === 'g') {
    resetPrefix();
    const dest = { h: '/', n: '/notes', a: '/tasks', t: tasksLinkHref() };
    if (document.querySelector('.module-link[data-module="private"]')) dest.p = '/private';
    // gg=your space's home (the list of them, with several): for who is in a made space.
    const spaces = document.querySelector('.module-link[data-module="spaces"]');
    if (spaces) dest.g = spaces.getAttribute('href');
    // gc=Changes: where the menu has it (git keeps the history).
    if (document.querySelector('.menu-changes')) dest.c = '/changes';
    // gu=Updates: for who has the bell (the sidebar).
    if (document.querySelector('.top-updates')) dest.u = '/updates';
    if (dest[e.key]) { e.preventDefault(); window.location.href = dest[e.key]; }
    return;
  }
  if (e.key === 'g') {
    e.preventDefault();
    startPrefix('g');
    return;
  }

  // c-prefix create: cn=note, ct=task in the Inbox
  if (keyPrefix.key === 'c') {
    resetPrefix();
    if (document.body.dataset.viewer) return;   // a viewer makes nothing
    if (e.key === 'n') { e.preventDefault(); openNewNote(); }
    else if (e.key === 't') { e.preventDefault(); openDefaultTask(); }
    return;
  }
  if (e.key === 'c') {
    e.preventDefault();
    startPrefix('c');
    return;
  }

  // S — sharing mode on/off
  if (e.key === 'S' && e.shiftKey) {
    e.preventDefault();
    toggleSharing();
    return;
  }

  // ] / [ — next / previous section (## or ###) of the page
  if ((e.key === ']' || e.key === '[') && jumpSection(e.key === ']' ? 1 : -1)) {
    e.preventDefault();
    return;
  }

  // E — go to edit, as a click on Edit does (keeping the place, js/page.js);
  // while presenting, the slide's own (js/present.js)
  if (e.key === 'e' && !document.querySelector('.presentation-overlay')) {
    const editLink = document.querySelector('a[href^="/edit/"]');
    if (editLink) editLink.click();
  }

  // Z — fold / unfold every section
  if (e.key === 'z' && !document.querySelector('.presentation-overlay')) {
    foldAll();
  }

  // B — collapse / open the sidebar
  if (e.key === 'b' && !e.repeat) toggleSidebar();

  // P — enter presentation mode
  if (e.key === 'p') {
    document.getElementById('present-btn')?.click();
  }

  // ? — show keyboard shortcuts
  if (e.key === '?') shortcutsModal?.showModal();
});
