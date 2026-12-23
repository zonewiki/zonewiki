// The notes of a task app's edit modal (js/taskedit.js): the Description
// field, edited as a page is (with Edit | Preview), and the task its files
// are uploaded for.
import { markdownSurface } from './surface-markdown.js';
import { toggleCheckboxText } from './mdtext.js';
import { renderFigures } from './figures.js';
import { html, putHtml, trusted } from './html.js';
import { highlightIn, plainHtml, renderedHtml, renderTexts, textKey, textOf } from './tasktexts.js';
import { taskTextPage } from './completion.js';
import { showNotice } from './taskutil.js';

export function initTaskNotes(app) {
// The notes are edited as a page is (js/mdedit.js): the formatting bar
// (shown while the field has the focus, tasks.css), completion, snippets,
// lists, file paste and drop. Tab stays the key to the next field (it still
// expands a snippet). Edit | Preview (or F2) switches the field for the
// notes as the card will show them, in the field's place and at least as
// tall; it opens in Edit.
// The field, as the markdown surface (js/surface-markdown.js) has it:
// created further down, null where the app has no edit modal.
let notesSurface = null;
const notesPreview = document.getElementById('task-edit-preview' + app.sfx);
const notesBar = document.getElementById('task-edit-format' + app.sfx);
const notesModeBtns = [...app.form.querySelectorAll('[data-notes-mode]')];
// The server's HTML (renderMd, then defuseHTML) in the preview; a task only
// read has nothing to tick.
function drawNotes(rendered) {
  // A box ticked has the focus and goes with what is drawn anew.
  const had = notesPreview.contains(document.activeElement);
  putHtml(notesPreview, trusted(rendered));
  if (had) notesPreview.focus({ preventScroll: true });
  if (app.lastOpening().reads) notesPreview.querySelectorAll('input').forEach(box => { box.disabled = true; });
  highlightIn(notesPreview);
  renderFigures(notesPreview);
}
// The text as the server renders it: { html, marks (where its boxes are in the
// text) }, null when it refused.
async function renderNotes(text) {
  const res = await fetch('/api/render-notes', {
    // From the edited task's space (its id), or the space of the list it
    // is going to (a new task's, one whose list was changed: listGoing).
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ notes: [text], note_tasks: [document.getElementById('task-edit-id' + app.sfx).value || ''],
      note_lists: [app.listGoing?.() ?? null] }),
  });
  const got = res.ok ? await res.json() : null;
  return got && { html: got.notes[0], marks: got.marks?.[0] || [] };
}
async function fetchNotesPreview() {
  const text = notesSurface.getText().trim(), mine = app.lastOpening();
  if (!text) { putHtml(notesPreview, html`<p class="task-notes-empty">Nothing to preview</p>`); return; }
  try {
    const got = await renderNotes(text);
    if (got && app.lastOpening() === mine && notesSurface.getText().trim() === text) {
      drawNotes(got.html);
      notesPreview.zoneMarks = { text, marks: got.marks };
    }
  } catch (_) { notesPreview.textContent = 'Could not render the preview'; }
}
const previewing = () => !!notesPreview && !notesPreview.hidden;
// The page the edited task's texts (notes, comments) complete as if on,
// following the List field as chosen.
app.taskTextPage = () => {
  const id = document.getElementById('task-edit-id' + app.sfx)?.value;
  // listGoing: null while the List field names the task's own list; the
  // list it names otherwise, whose space ("store") the text is from.
  const going = app.listGoing?.() ?? null;
  // (Gone from the list while its form is open: as it was last taken in.)
  return taskTextPage(id ? app.st.tasks.find(t => t.id === id) || app.lastOpening().task : null, app.appEl?.dataset.privateFolder, app.editPrivate(),
    going !== null, app.listChoices?.find(l => l.ref === going)?.store);
};
// Another list, another space its links resolve from: shown again.
app.listSelect?.addEventListener('change', () => { if (previewing()) fetchNotesPreview(); });
function switchNotes(show) {
  // No shorter than the field, so a short description moves nothing below.
  if (show) notesPreview.style.minHeight = `${notesSurface.element.offsetHeight}px`;
  notesPreview.hidden = !show;
  notesSurface.element.hidden = show;
  if (notesBar) notesBar.hidden = show;
  notesModeBtns.forEach(b => b.setAttribute('aria-pressed', String((b.dataset.notesMode === 'preview') === show)));
}
function setNotesPreview(show, focus = true) {
  if (!notesPreview) return;
  switchNotes(show);
  // Focus follows: the hidden field would drop it out of the modal, whose
  // keys (F2 back, Esc) then wouldn't reach it. Arrows scroll the preview.
  if (show) { notesPreview.innerHTML = ''; fetchNotesPreview(); if (focus) notesPreview.focus({ preventScroll: true }); }
  else { fitNotes(); if (focus) notesSurface.focus(); }
}
// The description drawn as the form opens (one only read, and the panel's),
// from the same HTML as its card's: kept per text and asked for once, so j/k
// down a list asks for nothing again. Where its boxes are in the text is
// asked for when one is ticked.
async function showNotes(task) {
  const text = textOf(task, task.description), mine = app.lastOpening();
  const have = () => renderedHtml.notes.get(textKey(text));
  const field = notesSurface.getText();
  if (!previewing()) switchNotes(true);
  notesPreview.zoneMarks = null;
  if (have() === undefined) {
    notesPreview.innerHTML = '';
    await renderTexts({ notes: [text] });
    if (app.opening() !== mine || !previewing() || notesSurface.getText() !== field) return;
  }
  drawNotes(have() ?? plainHtml(task.description));
}
// The preview, where it shows, once the task changed from outside: asIs, the
// field has the task's text, not one typed.
function redrawNotes(task, asIs) {
  if (!previewing()) return;
  if (asIs && task.description) showNotes(task); else fetchNotesPreview();
}
// The field is as tall as its text: two lines when empty, growing as the
// text does up to its max-height (tasks.css), where it scrolls. Measured
// with the height let go, which must not move what the dialog shows.
function fitNotes() { notesSurface?.fit(app.lastOpening().host.scroller); }
notesModeBtns.forEach(b => b.addEventListener('click', () => setNotesPreview(b.dataset.notesMode === 'preview')));
// Ticking a box in the preview ticks the item in the text, recording when
// as on the card (the field is hidden, so not through its undo; unticking
// undoes it); the preview redraws with the date chip, keeping the focus.
// Until it is in the text it isn't saved (the opening's tick): one after the
// other, as each changes the text the next one is in.
notesPreview?.addEventListener('change', e => {
  if (!e.target.matches('.task-list-item-checkbox')) return;
  const box = e.target, idx = [...notesPreview.querySelectorAll('.task-list-item-checkbox')].indexOf(box);
  const mine = app.lastOpening(), shown = app.opening();
  const tick = mine.tick = Promise.resolve(mine.tick).then(() => tickBox(shown, box, idx)).finally(() => {
    if (mine.tick !== tick) return;
    mine.tick = null;
    app.syncPanel();
    app.follow();
  });
  app.syncPanel();
});
// The idx-th box of the opening mine (null: no host shows it); false, and said, where its place in the
// text can't be told.
async function tickBox(mine, box, idx) {
  if (app.opening() !== mine) return false;
  const text = notesSurface.getText().trim();
  let shown = notesPreview.zoneMarks;
  if (shown?.text !== text) {
    const got = await renderNotes(text).catch(() => null);
    if (app.opening() !== mine) return false;
    shown = got && { text, marks: got.marks };
  }
  // The preview's text is the field's trimmed: its marks count from there.
  const value = notesSurface.getText(), at = shown?.text === value.trim() ? shown.marks[idx] : undefined;
  if (at === undefined) {
    box.checked = !box.checked;
    showNotice('The box wasn’t changed. Try again.');
    return false;
  }
  notesSurface.setText(toggleCheckboxText(value, value.length - value.trimStart().length + at));
  fetchNotesPreview();
  return true;
}
// Tab goes from field to field (Title, Description, Tags, the dates …):
// the formatting bar's buttons are a click or Ctrl+B/I/K away, not a Tab.
notesBar?.querySelectorAll('button').forEach(b => { b.tabIndex = -1; });
// The task a pasted or attached file is for: the one being edited, or the
// new one, by an id made up here that the task then gets (so its files are
// kept by the task: seen by who sees it, wherever it goes), its opening's
// newTaskId; an opening that brings a kept draft back has that draft's id, to
// whose folder its files' links point. Without
// crypto.randomUUID (a page over plain http) the id is put together.
const uuid4 = () => crypto.randomUUID?.() || '10000000-1000-4000-8000-100000000000'.replace(/[018]/g, c =>
  (+c ^ crypto.getRandomValues(new Uint8Array(1))[0] & 15 >> +c / 4).toString(16));
// A new task takes the id its files were uploaded for, or one made up now:
// always one, so a create sent again after it got no answer can't make the
// task twice (the server refuses an id it has; while it can't read a space
// it makes the task under an id of its own: the answer's is the task's).
const uploadTask = () => document.getElementById('task-edit-id' + app.sfx).value || (app.lastOpening().newTaskId ||= uuid4());
const withId = data => ({ ...data, id: uploadTask() });
// What an upload into one of the form's fields goes by: the task it is for and
// the opening it began in (js/mdedit.js).
const formUploads = {
  task: uploadTask, opening: () => app.opening(), ended: mine => app.whyEnded(mine),
  mayFocus: () => app.lastOpening().host.mayFocus(), onUpload: () => app.syncPanel(),
};
if (app.descTextarea) {
  // page: what the link completion offers and how it writes it (a private
  // task: private pages too; from the task's space: taskTextPage).
  notesSurface = markdownSurface(app.descTextarea, { bar: notesBar, attachInput: document.getElementById('task-edit-attach' + app.sfx),
                                 tabIndents: false, page: () => app.taskTextPage(), ...formUploads });
  // Fitted before the completion places its list (as before the surface):
  // a capture listener on the field runs ahead of the ones mdedit added.
  notesSurface.element.addEventListener('input', fitNotes, { capture: true });
}

const toggleNotesPreview = () => setNotesPreview(!previewing());
// Settles once no file uploads into the description: Save waits for it, so
// it saves the files' links, not their placeholders.
const uploadsDone = async () => { await notesSurface?.uploadsDone(); };
// A second Save while they upload: saved without them (js/mdedit.js).
const skipNotesUploads = words => notesSurface?.skipUploads(words);
const notesUploading = () => !!notesSurface?.uploading();

return { notesSurface, setNotesPreview, showNotes, redrawNotes, toggleNotesPreview, fitNotes, formUploads, withId, uploadsDone, skipNotesUploads, notesUploading };
}
