// ── Discussing a page ────────────────────────────────────────────────────────
// A point on a page is a task that links to it (Discussing a page in
// docs/spec/tasks.md): Discuss… in the page's ⋯ menu, and the speech bubble
// by a ## or ### heading, open the new-task dialog with the link to the
// page, or to that section, in its description, the text selected on the
// page under it as a quote. The page lists such tasks under Linked tasks
// and at their section's ☑ N; here they open in their dialog where the
// reader is, and the page's lists of them follow what the dialog changed.

import { headingId, layoutOf, linkFromAnywhere } from './mdtext.js';
import { openNewTask, openTaskHere } from './actions.js';
import { showToast } from './util.js';

const BUBBLE_ICON = '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 3.5h11v7.5h-6l-3 2.5v-2.5h-2z"/></svg>';
const QUOTE_MAX = 600;

const article = document.querySelector('.page-grid article.page-content');
const item = document.querySelector('#page-menu [data-action="discuss"]');
const sectionHeads = () => article
  ? [...article.querySelectorAll('h2[id], h3[id]')].filter(h => !h.closest('.tasks-app')) : [];

// A heading's text as the page wrote it: without what the page view adds
// to it (the fold's button and label, the icons).
function headingText(h) {
  const copy = h.cloneNode(true);
  copy.querySelectorAll('button, .heading-link').forEach(el => el.remove());
  return copy.textContent.replace(/\s+/g, ' ').trim();
}

// The link a task's description gets, naming the page's space, as the task
// may be in another: [[/main/page]], [[/main/page#Section]] where that names
// the heading (its id is the text's, mdtext.headingId), else a markdown link
// to the heading's id (a second heading of one name, a name with a bracket
// in it).
export function linkTo(slug, h) {
  const layout = layoutOf(document.body.dataset);
  if (!h) return linkFromAnywhere(layout, slug);
  const text = headingText(h);
  if (text && !/[[\]|#]/.test(text) && headingId(text) === h.id) return linkFromAnywhere(layout, slug, text);
  return `[${text.replace(/[[\]]/g, '') || 'this section'}](/page/${slug}#${h.id})`;
}

// What is selected in the page's text, and the section it starts in.
function selected() {
  const sel = window.getSelection();
  if (!article || !sel || sel.isCollapsed || !sel.rangeCount) return null;
  const range = sel.getRangeAt(0);
  if (!article.contains(range.commonAncestorContainer)) return null;
  const text = sel.toString().trim();
  if (!text) return null;
  const start = range.startContainer;
  const heading = sectionHeads().filter(h => h.contains(start)
    || h.compareDocumentPosition(start) & Node.DOCUMENT_POSITION_FOLLOWING).pop() || null;
  return { text: text.length > QUOTE_MAX ? text.slice(0, QUOTE_MAX).trimEnd() + '…' : text, heading };
}
// A button takes the focus, and on some phones the selection with it: what
// was selected when the ⋯ (or a heading's speech bubble) was pressed is
// kept for its Discuss….
let held = null;
for (const btn of document.querySelectorAll('.page-menu-btn')) {
  btn.addEventListener('pointerdown', () => { held = selected(); }, true);
}

async function discuss(heading, quote) {
  const lines = [linkTo(item.dataset.page, heading || quote?.heading)];
  if (quote) lines.push('', ...quote.text.split('\n').map(l => ('> ' + l).trimEnd()));
  const ok = await openNewTask({
    title: '', description: lines.join('\n') + '\n', placeholder: 'Your point, e.g. Is this still right?',
    list: '', tags: '', assignee: '', keep: false, start_date: '',
    // The page's space: its lists first in List (as an address names a
    // space: main, private, a space's name), its New list… for it.
    about: { title: item.dataset.title, group: item.dataset.group || '', groupTitle: item.dataset.groupTitle || item.dataset.group || '',
      home: item.dataset.listHome || 'main' },
    onCreated: task => {
      if (!task) return;
      showToast(`Added “${task.title}” to this page’s linked tasks`);
      refreshLinked();
    },
  });
  if (ok) follow();
  else showToast('The task dialog couldn’t be opened');
}

if (item && article) {
  item.addEventListener('click', () => { discuss(null, selected() || held); held = null; });
  for (const h of sectionHeads()) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'heading-discuss';
    b.title = 'Discuss this section';
    b.setAttribute('aria-label', b.title);
    b.innerHTML = BUBBLE_ICON;
    b.addEventListener('pointerdown', () => { held = selected(); }, true);
    b.addEventListener('click', e => {
      e.preventDefault();
      // What is selected in this section is quoted; a selection elsewhere isn't about it.
      const quote = selected() || held;
      held = null;
      discuss(h, quote?.heading === h ? quote : null);
    });
    h.append(b);
  }
}

// ── The page's linked tasks ───────────────────────────────────────────────────

// A linked task opens in its dialog on the page (a plain click; with a
// modifier key, or where no task app here holds it, the link leads to the
// tasks as ever).
document.addEventListener('click', e => {
  const a = e.target.closest?.('a[data-task]');
  if (!a || !article || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  openTaskHere(a.dataset.task).then(ok => {
    if (ok) follow(); else window.location.href = a.href;
  });
});

// Once a dialog was opened from here, the page's Linked tasks and ☑ N
// follow the tasks: asked again when a write changed them (the word of the
// tasks the page holds, which js/chrome.js keeps after every write).
let following = false, word;
function follow() {
  if (following) return;
  following = true;
  word = document.body.dataset.tasksWord;
}
document.addEventListener('zone:counts', () => {
  if (!following || document.body.dataset.tasksWord === word) return;
  word = document.body.dataset.tasksWord;
  refreshLinked();
});

// The page as the server renders it now gives its Linked tasks (at the
// page's end and in the right column) and its sections' ☑ N; nothing else
// of the page is touched.
async function refreshLinked() {
  let fresh;
  try {
    const res = await fetch(location.pathname + location.search);
    if (!res.ok) return;
    fresh = new DOMParser().parseFromString(await res.text(), 'text/html');
  } catch (_) { return; }
  const swap = (holder, attr) => {
    const live = document.querySelector(`${holder} [${attr}="task-backlinks"]`);
    const now = fresh.querySelector(`${holder} [${attr}="task-backlinks"]`);
    const section = now && document.importNode(now, true);
    if (live && section) live.replaceWith(section);
    else if (live) live.remove();
    else if (section) {
      // After Backlinks, before what follows (Related, Files).
      const before = document.querySelector(`${holder} [${attr}="backlinks"]`);
      if (before) before.after(section);
      else document.querySelector(holder)?.prepend(section);
    }
  };
  swap('.page-foot', 'id');
  swap('.rail-context', 'data-id');
  article.querySelectorAll('.section-tasks').forEach(el => el.remove());
  for (const chip of fresh.querySelectorAll('article.page-content .section-tasks')) {
    const id = chip.previousElementSibling?.id;
    const h = id && document.getElementById(id);
    if (h && article.contains(h)) h.after(document.importNode(chip, true));
  }
}
