import { closingOf, copyText, hashTarget, localizeDates, putTask, showToast } from './util.js';
import { editorSurface, tickPreviewBox } from './editor.js';
import { HIGHLIGHT_CODE, renderFigures } from './figures.js';
import { elementBlock, goToPlace, keepPlace, takePlace } from './place.js';
import { putHtml } from './html.js';
import { sendWrite, whyNot } from './pagewrite.js';
import { ICONS } from './icons.js';

// ── Syntax highlighting, math and diagrams ────────────────────────────────────

document.addEventListener('DOMContentLoaded', () => {
  if (window.hljs) document.querySelectorAll(HIGHLIGHT_CODE).forEach(el => hljs.highlightElement(el));
  const back = backFromSection() || backFromEditor();
  // What the reader was sent to stays where it is while figures above it render.
  const target = () => {
    const mark = document.querySelector('mark.search-hl.current');
    return mark || hashTarget(location.hash) || back;
  };
  for (const root of document.querySelectorAll('article.page-content, .rail-toc')) renderFigures(root, target);
  scrollToRawAnchor();
});

// ── Back from a section's ✎ ───────────────────────────────────────────────────

// A section's ✎ remembers where the reader was (for the browser's tab), and
// the page, opened again from its editor (Done or Cancel), goes back there:
// the section's heading where it was in the window, or, its heading renamed
// or gone, the same scroll position. Taken once; not over a #anchor or a
// search's highlight, and only from that section's editor: not from the
// whole page's, nor when the page was opened from anywhere else. A ✎ opened
// in another tab (a middle or modified click) leaves this tab's spot alone.
const SECTION_RETURN = 'zone_section_return';
const SECTION_RETURN_AGE = 12 * 3600 * 1000;

document.addEventListener('click', e => {
  const pencil = e.target.closest?.('article.page-content .section-edit-btn');
  if (!pencil || e.defaultPrevented || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
  const edit = new URL(pencil.href, location.href);
  const h = pencil.closest('.section-header')?.querySelector(':scope > :is(h2, h3)[id]');
  const spot = { path: location.pathname, edit: edit.pathname, section: edit.searchParams.get('section') || '', y: window.scrollY, id: h?.id || '', top: h ? h.getBoundingClientRect().top : 0, at: Date.now() };
  try { sessionStorage.setItem(SECTION_RETURN, JSON.stringify(spot)); } catch (_) { /* no storage: the page opens at its top */ }
});

function backFromSection() {
  let spot;
  try { spot = JSON.parse(sessionStorage.getItem(SECTION_RETURN) || 'null'); } catch (_) { return null; }
  if (!spot || spot.path !== location.pathname) return null;   // the editor's own load, another page
  sessionStorage.removeItem(SECTION_RETURN);
  let from = null;
  try { from = new URL(document.referrer); } catch (_) { /* none */ }
  if (!from || from.origin !== location.origin || from.pathname !== spot.edit
      || !spot.section || from.searchParams.get('section') !== spot.section
      || location.hash || document.querySelector('mark.search-hl.current')
      || Date.now() - spot.at > SECTION_RETURN_AGE) return null;
  const h = spot.id && document.getElementById(spot.id);
  if (h) window.scrollBy(0, h.getBoundingClientRect().top - spot.top);
  else window.scrollTo(0, spot.y);
  return h || null;
}

// ── The reader's place, to the editor and back ───────────────────────────────

// Edit (clicked, or E) keeps the first block the reader sees, and the page
// opened from its editor scrolls it back to where the editor showed it
// (js/place.js); not over a #anchor or a search's highlight.
const editPath = () => {
  const edit = document.querySelector('.page-header-actions a[href^="/edit/"]');
  return edit && new URL(edit.href).pathname;
};
// The view's blocks: its article's, a section's heading by its text alone.
const viewBlocks = () => [...document.querySelectorAll('article.page-content > *')]
  .map(el => elementBlock(el, (el.matches('.section-header') ? el.querySelector(':scope > :is(h2, h3)') || el : el).textContent));

document.addEventListener('click', e => {
  const edit = e.target.closest?.('a[href^="/edit/"]');
  if (!edit || e.defaultPrevented || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
  const to = new URL(edit.href);
  if (to.search || to.pathname !== editPath()) return;
  keepPlace(to.pathname, 'edit', viewBlocks());
});

function backFromEditor() {
  const path = editPath();
  const spot = path && takePlace(path, 'view');
  let from = null;
  try { from = new URL(document.referrer); } catch (_) { /* none */ }
  if (!spot || from?.pathname !== path || location.hash || document.querySelector('mark.search-hl.current')) return null;
  // Never in the way of the page's figures (this runs before them).
  try { return goToPlace(spot, viewBlocks())?.el || null; } catch (_) { return null; }
}

// ── Anchors of a page's raw HTML ──────────────────────────────────────────────

// An id or name a page's raw HTML gives has "user-content-" in front
// (go/markdown.go defuseHTML: so it can't stand in for one of Zonewiki's
// elements), and so has a heading named as one of Zonewiki's ids (headingID),
// so for #note the browser finds no element and stays where it is, and for
// #modal it goes to the new note's dialog: this goes where hashTarget says
// instead, on opening the page and when a link changes the hash (fold.js has
// unfolded its section by then).
function scrollToRawAnchor() {
  let id = location.hash.slice(1);
  if (!id) return;
  try { id = decodeURIComponent(id); } catch (_) { /* as written */ }
  const el = hashTarget(location.hash);
  if (el && el.id !== id) requestAnimationFrame(() => el.scrollIntoView());
}
window.addEventListener('hashchange', scrollToRawAnchor);

// ── Dates ─────────────────────────────────────────────────────────────────────

// The task chips' dates in the locale setting (the server writes them in US English).
localizeDates();

// ── Heading links ─────────────────────────────────────────────────────────────

// On a page view, a link icon after the title and after each heading with an
// anchor (#, ##, ###; not a task list embed's), shown on hover: a click copies the
// link to the page, or to the section, and puts the section's anchor in the URL.

(function () {
  const article = document.querySelector('.page-grid article.page-content');
  const title = document.querySelector('.page-grid .page-header h1');
  if (!article || !title) return;
  const heads = [...article.querySelectorAll('h1[id], h2[id], h3[id]')].filter(h => !h.closest('.tasks-app'));
  for (const h of [title, ...heads]) {
    const a = document.createElement('a');
    a.className = 'heading-link';
    a.href = h === title ? location.pathname : '#' + h.id;
    a.title = h === title ? 'Copy link to page' : 'Copy link to section';
    a.setAttribute('aria-label', a.title);
    putHtml(a, ICONS.link);
    a.addEventListener('click', async e => {
      e.preventDefault();
      if (h !== title) history.replaceState(null, '', a.hash);
      if (!await copyText(a.href)) { showToast('Could not copy the link'); return; }
      showToast('Link copied');
      // A ✓ in the icon's place for a moment.
      putHtml(a, ICONS.check);
      a.classList.add('copied');
      clearTimeout(a.copiedTimer);
      a.copiedTimer = setTimeout(() => { putHtml(a, ICONS.link); a.classList.remove('copied'); }, 1500);
    });
    h.append(a);
  }
}());


// ── Task list checkboxes ───────────────────────────────────────────────────────

// The page's own checkboxes: a task list's task notes have theirs (tasks.js),
// and so has the form a task is edited in, wherever it stands.
const IN_TASKS = '.tasks-app, .task-edit-modal, .task-edit-form';
document.addEventListener('change', e => {
  if (!e.target.matches('.task-list-item-checkbox') || e.target.closest(IN_TASKS)) return;
  const checkboxes = Array.from(document.querySelectorAll('.task-list-item-checkbox'))
    .filter(cb => !cb.closest(IN_TASKS));
  const idx = checkboxes.indexOf(e.target);
  if (idx === -1) return;

  if (editorSurface) {
    // Editor: tick the box in the text where the server said it is in the
    // text the preview shows (js/editor.js); a text changed since waits for
    // the preview that follows it.
    if (!tickPreviewBox(idx)) e.target.checked = !e.target.checked;
  } else {
    tickOnPage(e.target, idx);
  }
});

// Page view: save cb, the page's checkbox idx, as it is now, and once that is
// saved offer to undo it — a mis-tap on a phone otherwise edits the file
// silently. Each save says the state wanted, so one that got no answer can be
// made again, an undo too. The box changes at once; when nothing more of it
// is on its way, it is as last saved (its defaultChecked, at first what the
// server rendered).
async function tickOnPage(cb, idx) {
  const on = cb.checked;
  const text = (cb.closest('li')?.textContent || '').trim().split('\n')[0];
  const label = text.length > 40 ? text.slice(0, 39) + '…' : text;
  // Answers whether the box was saved as `want` and isn't changed again since;
  // one not saved says why, with `again` to try once more where given.
  const save = async (want, again) => {
    cb.saving = (cb.saving || 0) + 1;
    const failed = await saveCheckbox(idx, want);
    if (!failed) cb.defaultChecked = want;
    cb.saving -= 1;
    if (!cb.saving) cb.checked = cb.defaultChecked;
    if (failed === 'changed') showToast('The page changed: reload to tick this', () => window.location.reload(), 'Reload');
    else if (failed) showToast(failed, cb.saving ? undefined : again);
    return !failed && !cb.saving;
  };
  const undo = () => {
    if (cb.checked !== on) return;
    cb.checked = !on;
    save(!on, undo);
  };
  if (await save(on)) showToast(`${on ? 'Checked' : 'Unchecked'} “${label}”`, undo);
}

// Saves the page's checkbox idx as `on`. Saves are chained, so an undo can
// never overtake the tick it reverts. Each sends its box's key, as this view
// has it: on a page changed since, the server finds the item by it.
// Answers why it wasn't saved, '' where it was ('changed': no item has the
// key; a 409 for another reason says its own, as reloading wouldn't
// help).
/** @type {Promise<string|void>} */
let checkboxQueue = Promise.resolve();
function saveCheckbox(idx, on) {
  const slug = window.location.pathname.replace(/^\/page\//, '');
  const keys = document.querySelector('article.page-content[data-task-keys]')?.dataset.taskKeys.split(',');
  const data = new FormData();
  data.append('idx', idx);
  data.append('on', on);
  if (keys) data.append('key', keys[idx] ?? '');
  checkboxQueue = checkboxQueue
    .then(() => sendWrite(`/api/toggle-checkbox/${slug}`, { body: data }))
    .then(async r => {
      const changed = r.status === 409 && (await r.clone().json().catch(() => null))?.error === 'page_changed';
      return r.ok ? '' : changed ? 'changed' : await whyNot(r, 'Could not save the checkbox');
    })
    .catch(() => 'Could not save the checkbox');
  return checkboxQueue;
}


// ── Task references ([[task:…]] chips) ───────────────────────────────────────

// A chip's checkbox completes (or reopens) the task in the tasks, through the
// same API as the tasks, so repeating and keep tasks behave as there. The chip
// is then re-rendered by the server (/api/preview of the reference): a
// repeating task shows its next occurrence, a keep task its "✓ today".
async function rerenderTaskRef(chip, id) {
  try {
    // From the page the chip is on (its view, or the editor's), as every preview.
    const on = (document.getElementById('editor-form')?.getAttribute('action') || location.pathname).match(/^\/(?:edit|page)\/(.+)$/)?.[1];
    const res = await sendWrite(on ? `/api/preview?page=${encodeURIComponent(decodeURIComponent(on))}` : '/api/preview', {
      headers: { 'Content-Type': 'text/plain' }, body: `[[task:${id}]]`,
    });
    const fresh = new DOMParser().parseFromString(await res.text(), 'text/html').querySelector('.task-ref');
    if (fresh) { localizeDates(fresh); chip.replaceWith(fresh); return fresh; }
  } catch (_) { /* keep the old chip */ }
  return chip;
}


document.addEventListener('change', async e => {
  const cb = e.target;
  if (!cb.matches('.task-ref-check')) return;
  let chip = cb.closest('.task-ref');
  const id = chip.dataset.taskId;
  const done = cb.checked;
  // The open task as it is now, for undo: completing a keep task changes
  // its dates instead of archiving it, and undo must restore them.
  let before = null;
  if (done) {
    try { before = (await (await fetch('/api/tasks')).json()).find(t => t.id === id) || null; } catch (_) { /* no undo data */ }
  }
  const res = await putTask(id, { completed: done }).catch(() => null);
  if (!res?.ok) {
    cb.checked = !done;
    const failed = 'Could not update the task';
    showToast(res ? await whyNot(res, failed) : failed);
    // Closed as won't do since the page was drawn: the chip shows it.
    if (res?.status === 400) await rerenderTaskRef(chip, id);
    return;
  }
  const closed = done ? closingOf(await res.json().catch(() => null)) : null;
  const title = chip.querySelector('.task-ref-title')?.textContent || '';
  const label = title.length > 40 ? title.slice(0, 39) + '…' : title;
  chip = await rerenderTaskRef(chip, id);
  const takeBack = async () => {
    const undo = before?.keep
      ? { start_date: before.start_date, due_date: before.due_date, last_done: before.last_done,
          history: before.history }
      : { completed: !done, ...(before ? { history: before.history } : {}) };
    const r = await putTask(id, done ? { ...undo, takes_back: closed } : undo).catch(() => null);
    if (r?.status === 409) {   // closed again since: not to be tried again
      showToast(await whyNot(r, 'Could not undo'));
      chip = await rerenderTaskRef(chip, id);
    } else if (r?.ok) chip = await rerenderTaskRef(chip, id);
    else showToast(r ? await whyNot(r, 'Could not undo') : 'Could not undo', takeBack);   // to be tried again
  };
  showToast(`${done ? 'Done' : 'Reopened'} “${label}”`, takeBack);
});

// ── Sortable tables ───────────────────────────────────────────────────────────

// Clicking a column header of a table in a page's article sorts its rows:
// ascending, descending, then back to the file's order. View only — the file
// is never touched. Tables with merged cells (raw HTML) are left alone. Click
// handling is delegated, so cloned presentation slides sort too.
const tableCollator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

function tableCellNumber(text) {
  const t = text.replace(/[\s%€$£]/g, '');
  if (!/^[-+]?(\d+|\d{1,3}(,\d{3})+)(\.\d+)?$/.test(t)) return null;
  return parseFloat(t.replace(/,/g, ''));
}

function sortTableBy(th) {
  const table = th.closest('table');
  const tbody = table.tBodies[0];
  const col = th.cellIndex;
  const next = { none: 'ascending', ascending: 'descending', descending: 'none' };
  const dir = next[th.getAttribute('aria-sort') || 'none'];
  table.querySelectorAll('thead th').forEach(h => h.setAttribute('aria-sort', 'none'));
  th.setAttribute('aria-sort', dir);

  const rows = Array.from(tbody.rows);
  const text = r => (r.cells[col]?.textContent || '').trim();
  // A column sorts as numbers only when every non-empty cell is one
  const numeric = rows.every(r => !text(r) || tableCellNumber(text(r)) !== null);
  const sign = dir === 'descending' ? -1 : 1;
  rows.sort((a, b) => {
    if (dir === 'none') return a.dataset.sortIdx - b.dataset.sortIdx;
    const ta = text(a), tb = text(b);
    if (!ta || !tb) return (!ta) - (!tb);  // empty cells last either way
    const c = numeric ? tableCellNumber(ta) - tableCellNumber(tb) : tableCollator.compare(ta, tb);
    return sign * c || a.dataset.sortIdx - b.dataset.sortIdx;
  });
  rows.forEach(r => tbody.appendChild(r));
}

document.querySelectorAll('article.page-content table').forEach(table => {
  if (!table.tHead || table.tBodies.length !== 1 || table.tBodies[0].rows.length < 2) return;
  if (table.querySelector('[colspan], [rowspan]')) return;
  table.classList.add('sortable-table');
  Array.from(table.tBodies[0].rows).forEach((r, i) => { r.dataset.sortIdx = i; });
  table.querySelectorAll('thead th').forEach(th => {
    th.tabIndex = 0;
    th.setAttribute('aria-sort', 'none');
  });
});

document.addEventListener('click', e => {
  const th = e.target.closest('table.sortable-table thead th');
  if (!th || e.target.closest('a') || getSelection().toString()) return;
  sortTableBy(th);
});
document.addEventListener('keydown', e => {
  if (e.key !== 'Enter' && e.key !== ' ') return;
  const th = e.target.closest?.('table.sortable-table thead th');
  if (!th) return;
  e.preventDefault();
  sortTableBy(th);
});
