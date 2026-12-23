// The editing of a task in a task app (tasks.js initTasksInstance): it opens
// the form (#task-edit-form) on a task, saves it, and brings back what a
// refused save had typed. What it uses of the app comes in app (its state in
// app.st). The form's fields are other parts': js/taskfields.js fills and
// reads them, js/tasklistfield.js has the List field and who sees the task,
// js/tasknotes.js the notes, js/taskdates.js the dates, the repeat and the
// rare fields, js/taskquick.js the quick-add shorthand and several new tasks
// at once; history, followers and comments are js/taskcomments.js's.
//
// The form stands in a host (the dialog, js/taskdialog.js, or the panel
// beside the list, js/taskpanel.js), which this part knows only by its
// contract:
//   el           the element the form stands in: an opening moves it there
//   show()       shows the form, hide() puts it away
//   shown()      whether it shows the form: a state it keeps, not a look at
//                the layout
//   setReads(on) the words on its second button, for a task only read
//   scroller     the element that scrolls the form
//   popups       the element a popup of the form (the date picker) goes into
//   mayFocus()   whether a field may take the focus, at an opening or after
//                a wait
//   readsOnly    every task is only read in it: nothing to type or save, and
//                what a refused save had typed waits for a host that edits
//   seesLater    a task may only flit past in it: the host says when the one
//                it shows was seen (app.seeOpened), not the opening
//   sent()       a save goes out; then, while no other opening took this
//                one's place, one of
//   saved(task)  it was taken: the task as saved, null where nothing had
//                changed, and for several new ones, however many were made
//                (their onCreated hears which)
//   refused()    it wasn't: the form is to be seen again, as it was
// A host binds the form's keys to its element once (app.bindKeys) and tells
// app.hostClosed(host) each time it has closed.
import { people, showNotice } from './taskutil.js';

export function initTaskEdit(app) {
const { st } = app;

// This opening of the form, a new object every openEditModal (a new
// task's too): an answer that comes after a wait belongs to the opening it
// was asked in, told by identity, not by the task's id. What the app's parts
// know of the task being edited is on it, not in variables beside it.
// A refused save brings back the same opening.
const newOpening = host => ({
  host,               // what shows the form (null: none opened yet)
  key: null,          // whose draft it takes and leaves (drafts)
  // What the form held when an existing task's dialog opened (null for a new
  // one): Save sends only what differs from it (changedFields), so a field
  // someone else changed meanwhile isn't written back as it was then.
  data: null,
  waits: false,       // a Save waits for its files or its comment
  reads: false,       // the user only reads the task (setReads)
  task: null,         // the task the List field was filled for (null: a new one)
  privateWas: false,  // as it opened: was the task in a private list
  listAtOpen: '',     // the List field's choice as filled: the task's list
  listWas: '',        // the field's choice, to go back to from New list…
  autoInbox: false,   // a new task's Inbox that nobody chose (titleAssigns)
  about: null,        // the page a new task is a point on (discussing)
  sharedByEdit: false,   // the List field gave it to its user once (assignShared)
  onCreated: null,    // called with a new task once it is saved
  newTaskId: '',      // a new task's id, once a file was uploaded for it (uploadTask)
  followed: {},       // the fields the title sets, each with what it held before (followTitle)
  editingCid: null,   // the comment the comment field edits; null: a new one
});
let opened = newOpening(null);   // a blank one before the first
// The opening while its host shows it (null: none open): after a wait,
// another one means it was closed meanwhile.
const opening = () => opened.host?.shown() ? opened : null;
// The same, null in a host that only shows (the panel): what is written and
// uploaded into the form is for this one.
const editing = () => opened.host?.readsOnly ? null : opening();
// The last opening, its host closed or not.
const lastOpening = () => opened;

// ── Add task ───────────────────────────────────────────────────────────────

app.addBtn.addEventListener('click', () => openEditModal(null));

// ── Edit modal ─────────────────────────────────────────────────────────────

// opts (new tasks): `list` (a ref, instead of the view's or the default
// list), `tags` (comma-separated; given, even empty, it
// replaces the filter's tags), `keep` (instead of the embed's keep=), and from the editor's Make
// task a starting `title` and `description`, a `start_date` (null: none,
// instead of Focus's today) and `onCreated(task)`, called once it is saved.
// `titles` instead of `title` makes one task per title (batch mode), and
// onCreated gets them all (a null where creating failed, then it stops).
const openEditModal = (taskId, opts) => openIn(app.dialogHost, taskId, opts);
// The one way a host gets the form: it leaves the host that had it.
function openIn(host, taskId, opts) {
  const task = taskId ? st.tasks.find(t => t.id === taskId) : null;
  if (opened.host && opened.host !== host) opened.host.hide();
  // First of all: what is filled in below is this opening's.
  opened = newOpening(host);
  if (app.form.parentNode !== host.el) host.el.append(app.form);
  opened.about = !task && opts?.about || null;
  opened.onCreated = !task && opts?.onCreated || null;
  app.startTitle(!task && opts?.titles);
  document.getElementById('task-edit-id' + app.sfx).value = task ? task.id : '';
  app.renderHistory(task);
  app.renderFollow(task);
  app.startComments(task);
  app.fillFields(task, opts);
  app.wontDoBtn.style.display = task && !task.closed_at ? '' : 'none';
  // A new task's draft comes back where it was typed: a plain Add task's in
  // the next one, the editor's Make task's on the same line, Discuss…'s for
  // the same page (never several titles').
  opened.key = host.readsOnly ? null : task ? task.id : opts?.titles ? null
    : 'new ' + JSON.stringify([opts?.about || null, opts?.title || '', opts?.description || '']);
  const draft = drafts.get(opened.key)?.[0];
  if (draft) fillForm(task, draft);
  // The task shown is one the user only reads (app.writesTask): the dialog
  // shows it as it is, its description as the card does, with nothing to
  // change, save or comment (task-reads, tasks.css), and Close.
  opened.reads = !!host.readsOnly || !!task && !app.writesTask(task);
  app.form.classList.toggle('task-reads', opened.reads);
  app.setReads(opened.reads);
  opened.host.setReads(opened.reads);
  opened.data = draft ? draft.base : task ? app.readFields() : null;
  opened.host.show();
  if (opened.reads && task?.description) app.showNotes(task);
  if (!host.seesLater) seeOpened();
  app.fitNotes();
  if (!host.mayFocus()) return;
  if (task && opts?.tell) {
    // Tell…: a comment that starts with @, the names offered at once.
    app.startTell();
  } else if (task && opts?.focusComment && !opened.reads) app.openCommentBox();
  else app.focusFields();
}

// A task someone gave you, opened: no longer new, and its History here says so.
function seeOpened() {
  const { value: id } = document.getElementById('task-edit-id' + app.sfx);
  if (id) app.markSeen(id)?.then(seen => {
    if (seen && opening() && document.getElementById('task-edit-id' + app.sfx).value === seen.id) app.renderHistory(seen);
  });
}

// Closed without saving (Cancel, Esc): no callback later by mistake. (A
// save took the callback with it before its host closed.) Another host's
// opening by now keeps its own.
function hostClosed(host) { if (opened.host === host) opened.onCreated = null; }

// The form's keys, in a host's el.
function bindKeys(el) {
  // Ctrl+Enter / Ctrl+S save the task; Ctrl+Enter in the comment field saves
  // the comment.
  el.addEventListener('keydown', e => {
    if (!((e.key === 'Enter' || e.key === 's') && (e.ctrlKey || e.metaKey))) return;
    e.preventDefault(); e.stopPropagation();
    if (e.key === 'Enter' && app.isCommentField(e.target)) app.saveComment();
    else app.form.requestSubmit();
  }, true);
  // Alt+C: the comment field ("Write a comment…" is no stop for Tab).
  el.addEventListener('keydown', e => {
    if (e.code !== 'KeyC' || !e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    if (!st.commentsTaskId || opened.reads) return;   // a new task has no comments yet, nor one the user only reads
    e.preventDefault(); e.stopPropagation();
    app.toComment();
  }, true);
  // F2: Edit | Preview of the notes, as in the editor (not the editor's,
  // on its page).
  el.addEventListener('keydown', e => {
    if (e.key !== 'F2' || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
    e.preventDefault(); e.stopPropagation();
    app.toggleNotesPreview();
  }, true);
}

// What a refused save had typed when another dialog had opened before its
// answer came (Save closes the dialog at once): kept in the page's memory,
// by the task's id (a new task's by where it was opened: two of a kind
// queue, oldest first), until the dialog opens again for it. That opening
// shows it again, and sends what it changes against what the refused one
// opened with (base), so the server's check that nobody changed the text
// meanwhile still holds. A save of the task drops it.
const drafts = new Map();
function fillForm(task, draft) {
  const queue = drafts.get(draft.key);
  queue.shift();
  if (!queue.length) drafts.delete(draft.key);
  if (!task) opened.newTaskId = draft.newId;   // its files' links point to that id
  opened.autoInbox = draft.autoInbox;
  opened.sharedByEdit = draft.sharedByEdit;
  app.fillTyped(draft.typed);
  showNotice(`What you typed in “${draft.typed.title}” is back: it wasn’t saved yet.`);
}

// The fields of data that differ from what the dialog opened with. The
// repeat's three go together (the server reads them as one), and a
// private task's assignee with the list that shares it. A changed title or
// description says what it started from (was): the server refuses it when
// the task's is another text by now.
function changedFields(data) {
  const was0 = opened.data;
  if (!was0) return data;
  const same = k => JSON.stringify(data[k]) === JSON.stringify(was0[k]);
  const rec = ['rec_type', 'rec_interval', 'rec_from'];
  const out = {};
  for (const k of Object.keys(data)) {
    if (rec.includes(k)) continue;
    if (!same(k)) out[k] = data[k];
  }
  if (!rec.every(same)) for (const k of rec) out[k] = data[k];
  if ('list' in out && opened.privateWas && !app.editPrivate()) {
    // Who has it goes with a share, also when it is no one: without a word
    // the server gives a task to who shares it (sharedBy in go/internal/wiki/tasks.go).
    if ('assignee' in data) out.assignee = data.assignee;
  }
  const was = {};
  for (const k of ['title', 'description']) if (k in out) was[k] = was0[k];
  if (Object.keys(was).length) out.was = was;
  return out;
}

app.form.addEventListener('submit', async e => {
  e.preventDefault();
  if (opened.reads) return;   // nothing to save
  // A name typed into Assignee that names no one: say so, save nothing.
  if (!app.checkAssignee()) return;
  // A file still uploading: Save waits, the dialog open, so the text it
  // saves has the file's link, not its placeholder. A second Save meanwhile
  // saves at once without the files still uploading (a notice names them);
  // Cancel meanwhile, or another opening, ends this one (a comment whose
  // save began is saved all the same).
  const mine = opened;
  if (mine.waits) { app.skipCommentUploads(); app.skipNotesUploads(); return; }
  mine.waits = true;
  let commented = false;
  try {
    // A comment still in its field is saved with the task (after its files).
    commented = await app.saveComment();
    if (commented) await app.uploadsDone();
  } finally { mine.waits = false; }
  if (!commented || opening() !== mine) return;
  // Read again after the wait: a name typed meanwhile is the one saved.
  if (!app.checkAssignee()) return;
  const id = document.getElementById('task-edit-id' + app.sfx).value;
  const data = app.readFields();
  const saved = task => { if (opened === mine) mine.host.saved(task); };
  if (app.batch() && !id) {
    // A line for someone else on a private list: as for one task (below),
    // nothing is sent until List names a shared list.
    if (app.batchNeeds(data.assignee).some(Boolean)) return app.refuseList('A task for someone else needs a shared list');
    const titles = app.batch(), created = mine.onCreated;
    mine.onCreated = null;
    mine.host.sent();
    const made = await app.saveBatch(titles, data);
    saved(null);
    created?.(made);
    return;
  }
  if (!id) app.takeShorthand(data);
  if (!data.title) { document.getElementById('task-edit-title' + app.sfx).focus(); return; }
  // A task for someone, still in the user's Inbox (or a private list): it
  // needs a shared list. New list… in the field makes one.
  if (data.assignee === people.me && app.isPrivateList(data.list || '')) data.assignee = null;   // yours as it is
  if (data.assignee && app.listSelect && app.isPrivateList(data.list || '')) return app.refuseList('A task for someone else needs a shared list');
  // A point on a page, still in the user's Inbox: nobody else would see it.
  if (!id && app.discussing() && app.listSelect && app.isPrivateList(data.list || '')) return app.refuseList('Choose a list the page’s readers see');
  const created = mine.onCreated;
  // A refused save (a text someone else changed meanwhile, a list that
  // won't do): the dialog comes back with what was typed still in it. Once
  // another dialog opened meanwhile, that one is left alone: what was typed
  // is kept for the task's next opening (drafts), and a notice says so.
  const draft = { key: mine.key, typed: app.readFields(), base: mine.data, autoInbox: mine.autoInbox, sharedByEdit: mine.sharedByEdit };
  const refused = () => {
    if (opened === mine) { mine.onCreated = created; mine.host.refused(); return; }
    if (mine.key === null) return;   // nowhere to bring it back (not reached: several titles are made apart)
    drafts.set(draft.key, [...drafts.get(draft.key) || [], draft]);
    showNotice(`“${draft.typed.title}” wasn’t saved: what you typed comes back when you open it again.`);
  };
  if (id) {
    // Only what was changed here; nothing changed, nothing written.
    const changed = changedFields(data);
    mine.onCreated = null;
    mine.host.sent();
    if (!Object.keys(changed).length) return saved(null);
    const task = await app.updateTask(id, changed);
    if (!task) return refused();
    drafts.delete(id);
    return saved(task);
  }
  // A new task: refused or unanswered, it comes back as an existing one's
  // does, the editor's Make task still waiting for it (onCreated).
  const sent = app.withId(data);
  draft.newId = sent.id;
  mine.onCreated = null;
  mine.host.sent();
  const task = await app.createTask(sent);
  if (!task) return refused();
  saved(task);
  if (created) created(task);
  else {
    // Select the new task so it is easy to find wherever the view sorts it
    // (on Focus it lands at the end, possibly below the fold). A view that
    // doesn't show it (another list, a filter) leaves the selection alone.
    app.unfoldFor(task.id);
    const el = task && app.listEl.querySelector(`.task-item[data-id="${CSS.escape(task.id)}"]`);
    if (el) {
      app.setSelected(task.id);
      app.flashTask(el);
    }
  }
});

// Won't do: the task is closed undone, what was typed dropped.
app.wontDoBtn.addEventListener('click', () => {
  const id = document.getElementById('task-edit-id' + app.sfx).value;
  if (!id) return;
  opened.host.hide();
  app.markWontDo(id);
});

return { openEditModal, openIn, seeOpened, opening, editing, lastOpening, hostClosed, bindKeys };
}
