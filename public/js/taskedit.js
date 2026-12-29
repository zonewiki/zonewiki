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
//   setReads(on) the words on its second button, for a task only read or not
//   scroller     the element that scrolls the form
//   popups       the element a popup of the form (the date picker) goes into
//   mayFocus()   whether a field may take the focus after a wait
//   keeps        what is typed in it stays until it is saved or discarded:
//                no other opening takes its place (unsaved), and a save
//                leaves it shown
//   seesLater    a task may only flit past in it: the host says when the one
//                it shows was seen (app.seeOpened), not the opening
//   sent()       a save goes out; then, while no other opening took this
//                one's place, one of
//   saved(task)  it was taken: the task as saved, null where nothing had
//                changed, and for several new ones, however many were made
//                (their onCreated hears which)
//   refused()    it wasn't: the form is to be seen again, as it was
// A save that failed on the way (an exception) is refused, too.
// A host binds the form's keys to its element once (app.bindKeys) and tells
// app.hostClosed(host) each time it has closed.
import TasksCore from '../tasks-core.js';
import { NOT_THERE, people, placeToast, showNotice } from './taskutil.js';
import { nameSince } from './tasknames.js';
import { copyText, toast } from './util.js';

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
  seen: null,         // the task as the form would read it, as of data (formOf)
  waits: false,       // a Save waits for its files or its comment
  saving: false,      // a Save is out
  commenting: false,  // a comment is
  tick: null,         // a box ticked in the description drawn: settled once the text has it (js/tasknotes.js)
  next: null,         // what would leave the form ({ act, id, and the selection then }): done once all is saved (leaveFor)
  sent: null,         // the fields a save without an answer had sent: they may arrive yet
  // The task changed from outside meanwhile (js/taskmerge.js):
  outside: {},        // the fields typed in and changed there too, with their value there
  gone: '',           // the list no longer has it: 'gone', or 'changed' as well
  left: false,        // only read by now, with something typed left to copy
  drawn: '',          // the task as last merged
  answer: null,       // a save's answer that came during a composition, and what was sent
  // What is known of the task, set by adopt alone:
  task: null,         // as last taken in (null: a new one)
  reads: false,       // the user only reads it (setReads)
  privateWas: false,  // it was in a private list
  listAtOpen: '',     // the list it was in
  listWas: '',        // the field's choice, to go back to from New list…
  autoInbox: false,   // a new task's Inbox that nobody chose (titleAssigns)
  about: null,        // the page a new task is a point on (discussing)
  sharedByEdit: false,   // the List field gave it to its user once (assignShared)
  onCreated: null,    // called with a new task once it is saved
  newTaskId: '',      // a new task's id, once a file was uploaded for it (uploadTask)
  followed: {},       // the fields the title sets, each with what it held before (followTitle)
  editingCid: null,   // the comment the comment field edits; null: a new one
  commentWas: '',     // and the text that began from
  commentSent: null,  // the text an edit of it without an answer had sent: it may arrive yet
});
let opened = newOpening(null);   // a blank one before the first
// The opening while its host shows it (null: none open): after a wait,
// another one means it was closed meanwhile.
const opening = () => opened.host?.shown() ? opened : null;
// The last opening, its host closed or not.
const lastOpening = () => opened;
// The task as it is now, at an opening and after a save, by the name it has.
function adopt(task) {
  if (task && opened.key && opened.key === opened.task?.id) opened.key = task.id;
  document.getElementById('task-edit-id' + app.sfx).value = task ? task.id : '';
  Object.assign(opened, {
    task: task || null, reads: !!task && !app.writesTask(task), privateWas: !!task?.private, listAtOpen: task?.list || '',
  });
}

// Tasks were moved to another space here (js/tasknames.js): the form goes on
// under its task's new name, and so does what is kept for one (drafts).
function renameForm(now) {
  for (const d of drafts) d.key = now(d.key);
  const { task, next } = opened;
  if (next) Object.assign(next, { id: next.id && now(next.id), selected: next.selected.map(now) });
  if (!task || now(task.id) === task.id) return;
  adopt({ ...task, id: now(task.id) });
  if (st.commentsTaskId === task.id) st.commentsTaskId = opened.task.id;
}

// ── What isn't saved ───────────────────────────────────────────────────────

const touched = () => Object.keys(changedFields(app.readFields())).length > 0;
// Whether leaving the form would lose something, in a host that keeps it: a
// field typed in (a half-typed tag or name counts), a comment, a file still
// uploading, a box's tick, a change from outside not answered, a save that got
// no answer (it may be written), a save or a comment under way; of a task only read by now, what was typed before.
function unsaved() {
  const mine = opening();
  if (!mine?.host.keeps || !mine.data) return false;
  return under(mine) || (mine.reads ? mine.left : holdsText());
}
const holdsText = () => !!opened.tick || app.notesUploading() || app.commentUploading() || app.commentTyped() || touched()
  || !!opened.sent || Object.keys(opened.outside).length > 0;
const under = mine => mine.waits || mine.saving || mine.commenting;
// How far a save of it is: '', 'file' (it waits for one: Discard still
// drops all) or 'out' (a request is, whose answer has to come first).
function saveState() {
  const mine = opening();
  if (!mine?.host.keeps) return '';
  if (mine.saving || mine.commenting) return 'out';
  return mine.waits ? app.notesUploading() || app.commentUploading() ? 'file' : 'out' : '';
}
// The one way to another task, id (null: a new one), which act goes to: at
// once where nothing would be lost, or for the task shown; while a save is
// under way at its end, a later act in its place; else it is asked
// (askToLeave in js/taskpanel.js: save, discard or stay). act is given the name
// the task has by then.
function leaveFor(act, id) {
  if (!unsaved() || opened.task.id === id) {
    if (opened.next) { opened.next = null; app.syncPanel(); }
    act(id);
    return;
  }
  opened.next = { act, id, selected: [...st.selectedIds], selecting: st.selectMode };
  if (under(opened)) app.syncPanel(); else app.askToLeave();
}
// The end of a save, or of a comment's: what waited goes on when all was taken
// (typed on meanwhile, it is asked about) and the user did nothing else since
// (app.movedOn); else it is forgotten, and what was typed stays.
function saveEnded(mine, yes) {
  const { next } = mine;
  mine.next = null;
  if (opened !== mine) return;
  app.syncPanel();
  if (yes && next && !app.movedOn(next)) {
    if (!unsaved()) app.holdKeys();   // the next key isn't the next task's text
    leaveFor(next.act, next.id);
  }
  app.follow();
}
// Why an upload that began in the opening mine links nowhere.
const whyEnded = mine => mine?.host.keeps ? 'you discarded the changes'
  : !mine?.host.shown() ? 'its dialog was closed'
  : !mine.task || mine.task.id !== opened.task?.id ? 'the dialog shows another task now' : 'the dialog was opened again';
// A link, a reload, the tab closed: the browser asks (as in the editor), also
// for what a refused save left (drafts).
window.addEventListener('beforeunload', e => {
  if (!unsaved() && !drafts.size) return;
  e.preventDefault();
  e.returnValue = '';
});

// ── Add task ───────────────────────────────────────────────────────────────

app.addBtn.addEventListener('click', () => openEditModal(null));

// ── Edit modal ─────────────────────────────────────────────────────────────

// opts (new tasks): `list` (a ref, instead of the view's or the default
// list), `tags` (comma-separated; given, even empty, it
// replaces the filter's tags), `keep` (instead of the embed's keep=), and from the editor's Make
// task a starting `title` and `description`, a `start_date` (null: none,
// instead of Focus's today), `onCreated(task)`, called once it is saved.
// `titles` instead of `title` makes one task per title (batch mode), and
// onCreated gets them all (a null where creating failed, then it stops).
// A task whose row is beside the panel opens there, `byKey` with the focus in
// its title, else by a finger without (no keyboard comes up); any other, and a
// new one, in the dialog.
const openEditModal = (taskId, opts) => leaveFor(id => openForm(id, opts), taskId);
function openForm(taskId, opts) {
  if (taskId && !st.tasks.some(t => t.id === taskId)) return;   // gone while it waited
  if (!(taskId && app.showInPanel(taskId)) && !openIn(app.dialogHost, taskId, opts)) return;
  const { task, reads, host } = opened;
  if (task && opts?.tell) app.startTell();   // Tell…: a comment that starts with @, the names offered at once
  else if (task && opts?.focusComment && !reads) app.toComment();
  else if (!host.keeps || opts?.byKey || st.lastPointerType !== 'touch') app.focusFields();
}
// The one door: the only way a host gets the form, which leaves the host that
// had it. False, and nothing is touched, while the form holds what isn't saved.
function openIn(host, taskId, opts) {
  if (unsaved()) return false;
  const task = taskId ? st.tasks.find(t => t.id === taskId) : null;
  if (opened.host && opened.host !== host) opened.host.hide();
  // First of all: what is filled in below is this opening's.
  opened = newOpening(host);
  adopt(task);
  if (app.form.parentNode !== host.el) host.el.append(app.form);
  opened.about = !task && opts?.about || null;
  opened.onCreated = !task && opts?.onCreated || null;
  app.startTitle(!task && opts?.titles);
  app.startComments(task);
  app.fillFields(task, opts);
  // A new task's draft comes back where it was typed: a plain Add task's in
  // the next one, the editor's Make task's on the same line, Discuss…'s for
  // the same page (never several titles').
  opened.key = opened.reads ? null : task ? task.id : opts?.titles ? null
    : 'new ' + JSON.stringify([opts?.about || null, opts?.title || '', opts?.description || '']);
  drawAround(task, true);
  opened.data = task ? app.readFields() : null;
  opened.seen = TasksCore.formOf(task);
  host.show();
  const draft = bringBack();
  // The panel is read more often than typed in: it opens on the description
  // drawn, F2 or Edit away from the field.
  if (task?.description && (opened.reads || host.keeps && !draft)) app.showNotes(task);
  if (!host.seesLater) seeOpened();
  app.fitNotes();
  app.syncPanel();
  if (draft) app.mergeOpening();   // the task may be another one than what was typed began from
  if (opened.reads) textsLost(taskId);
  return true;
}
// What the form shows of its task that is no field: its history, who follows
// it, Won't do. One the user only reads (app.writesTask) is shown as it is, its
// description as the card does, with nothing to change, save or comment
// (task-reads, tasks.css), and Close.
function drawAround(task, anew = false) {
  app.renderHistory(task, { anew });
  app.renderFollow(task);
  app.wontDoBtn.style.display = task && !task.closed_at ? '' : 'none';
  app.form.classList.toggle('task-reads', opened.reads);
  app.setReads(opened.reads);
  app.setCommentReads(opened.reads);
  opened.host.setReads(opened.reads);
}

// A task someone gave you, opened: no longer new, and its History here says so.
function seeOpened() {
  const mine = opened;
  if (mine.task) app.markSeen(mine.task.id)?.then(seen => { if (seen && opening() === mine) app.renderHistory(seen); });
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
    if (e.key === 'Enter' && app.isCommentField(e.target)) app.addComment();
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
// answer came (Save closes the dialog at once), and a comment refused once its
// dialog was closed: kept in the page's memory, oldest first, each by its key,
// the task's name with its space (a new task's: where it was opened), until the
// form opens again for that task, never another copy of it. draft: the form's
// (typed …) or a comment's (toKeep in js/taskcomments.js), with the list the
// task was in; gone: the server has no such task.
const drafts = new Set();
const keptFor = key => [...drafts].filter(d => d.key === key);
function keepText(draft, gone = false) {
  const sentAs = draft.key, key = draft.key = nameSince(st.tasks, sentAs);
  drafts.add(draft);
  // (Moved here meanwhile, only its old name is gone.)
  if (gone && key === sentAs) { textsLost(key); return; }
  // The panel shows the task by now: it is brought back at once.
  if (opened.host.keeps && opened.task?.id === key && openIn(opened.host, key)) return;
  showNotice(draft.typed ? `“${draft.typed.title}” wasn’t saved: what you typed comes back when you open it again.`
    : `Your comment on “${draft.title}” wasn’t saved: it comes back when you open the task again.`);
}
function forget(draft) { draft?.notice?.remove(); drafts.delete(draft); }
// What is kept for a task that is gone, or only read by now, has no form to come
// back into: it is offered to be copied, and forgotten once that notice is gone.
function textsLost(key) {
  for (const draft of keptFor(key)) {
    const { typed, base, title, comment } = draft;
    draft.notice?.remove();
    draft.notice = toast(`${typed ? `“${typed.title}”` : `Your comment on “${title}”`} wasn’t saved: the task is ${NOT_THERE}.`, async () => {
      const ok = await copyText(typed ? app.typedWords(typed, base) : comment);
      showNotice(ok ? 'Copied' : 'Could not copy what you typed');
      if (ok) forget(draft); else textsLost(key);
    }, 'Copy what you typed', () => forget(draft));
    placeToast(draft.notice);
  }
}
// Into the form shown, what is kept for it: the oldest of the form's and of the
// comments. Of a task's form what was typed, still held against what that began
// from (base: the server's check of the text); the rest is as the task is now,
// once it was moved its list and who has it too. Whether the form has any.
function bringBack() {
  const { task, key, listAtOpen } = opened, kept = keptFor(key), form = kept.find(d => d.typed), comment = kept.find(d => !d.typed);
  forget(form);
  forget(comment);
  const moved = d => task && d.list !== listAtOpen;
  const said = (what, d) => showNotice(`${what} is back: it wasn’t saved yet.${moved(d) ? ` The task is in ${app.listLabel(listAtOpen) || 'Inbox'} now.` : ''}`);
  if (form) {
    const { typed, base, seen, autoInbox, newId } = form, sent = form.sent && { ...form.sent };
    if (moved(form)) for (const k of ['list', 'assignee']) {
      if (k in typed) typed[k] = base[k];
      if (sent) delete sent[k];   // (that save may be what moved it)
    }
    // (newId: a new task's, which its files' links point to.)
    Object.assign(opened, { autoInbox, newTaskId: newId || '', sharedByEdit: form.sharedByEdit && !moved(form) });
    app.fillTyped(typed);
    Object.assign(opened, { data: base, seen, sent });
    const now = app.readFields(), { write, move } = TasksCore.mergeOpened(base, seen, now, TasksCore.formOf(task), sent);
    if (task) app.settle(opened, now, write, move);
    if (touched()) said(`What you typed in “${typed.title}”`, form);
  }
  if (comment && app.takeComment(comment)) said(`Your comment on “${comment.title}”`, comment);
  return !!form && touched();
}

// The fields of data that differ from what the dialog opened with. The
// repeat's three go together (one choice in the dialog), and a
// private task's assignee with the list that shares it. A changed title or
// description says what it started from (was): the server refuses it when
// the task's is another text by now.
function changedFields(data) {
  const was0 = opened.data;
  if (!was0) return data;
  const same = k => TasksCore.sameField(k, data[k], was0[k]);
  const rec = ['rec_type', 'rec_interval', 'rec_from'];
  const out = {};
  for (const k of Object.keys(data)) {
    if (rec.includes(k)) continue;
    if (!same(k)) out[k] = data[k];
  }
  if (!rec.every(same)) for (const k of rec) out[k] = data[k];
  if ('list' in out && opened.privateWas && !app.editPrivate()) {
    // Who has it goes with a share, also when it is no one: without a word
    // the server gives a task to who shares it (sharedBy in go/internal/tasks/taskfields.go).
    if ('assignee' in data) out.assignee = data.assignee;
    // (Your name as the List field put it there is the server's to give, so
    // that the save's undo leaves it to you: the task stays shared.)
    if (opened.sharedByEdit && data.assignee === people.me) delete out.assignee;
  }
  const was = {};
  for (const k of ['title', 'description']) if (k in out) was[k] = was0[k];
  if (Object.keys(was).length) out.was = was;
  return out;
}

// Those fields as they are written: of the tags what was put on and taken off
// here, so one that someone else put on meanwhile stays.
function asWritten(changed, was0) {
  const { tags, ...rest } = changed;
  return tags ? { ...rest, ...TasksCore.tagsChange(was0.tags, tags) } : changed;
}

// The form's Save. (The browser has checked the fields before it submits.)
app.form.addEventListener('submit', e => { e.preventDefault(); saveOpening(); });

// Saves what the opening holds, its comment too. True only when all of it was
// taken, or nothing had changed; at every other end (a name that is no one's,
// a list needed, a refusal, no answer, an exception) what was typed stays.
async function saveOpening() {
  const mine = opened;
  if (opening() !== mine || mine.reads || mine.saving) return false;   // over: discarded, its text still in the hidden form
  // A name typed into Assignee that names no one: say so, save nothing.
  if (!app.checkAssignee()) return false;
  // A file still uploading: Save waits, the form open, so the text it
  // saves has the file's link, not its placeholder. A second Save meanwhile
  // saves at once without the files still uploading (a notice names them);
  // Cancel or Discard meanwhile, or another opening, ends this one (a
  // comment whose save began in the dialog is saved all the same).
  if (mine.waits) { app.skipCommentUploads(); app.skipNotesUploads(); return false; }
  if (app.outsideStops()) return false;
  let ready = false, yes = false, again = false;
  try {
    // The dialog closes with the save: a comment begun meanwhile is saved first.
    do {
      ready = await waitedFor(mine, again) && await upToDate(mine);
      again = ready && !mine.host.keeps && app.commentTyped();
    } while (again);
    yes = ready && await sendOpening(mine);
  } finally {
    mine.saving = false;
    saveEnded(mine, yes);
  }
  return yes;
}
// A comment still in its field, saved with the task (after its files), the
// description's files and a box ticked in it; whether mine is still the one
// shown then. again: not asked by a press.
async function waitedFor(mine, again) {
  mine.waits = true;
  app.syncPanel();
  try {
    if (!await app.saveComment(!again)) return false;
    await app.uploadsDone();
    if (await mine.tick === false) return false;
  } finally { mine.waits = false; }
  return opening() === mine;
}
// The list loaded again within a save, and the form merged with the task as it
// is; what kept it from being loaded, else ''.
async function reloaded(mine) {
  mine.saving = true;
  app.syncPanel();
  try { return (await app.loadFor(mine.task.id)).why || ''; } finally {
    mine.saving = false;
    app.mergeOpening();
  }
}
// Before the request: what a save without an answer had sent may be there by
// now, and nothing goes out over a change from outside nobody answered.
async function upToDate(mine) {
  const why = mine.sent ? await reloaded(mine) : '';
  if (why === 'no answer') showNotice('Not saved: no answer from Zonewiki');
  if (why) return false;
  return opening() === mine && !app.outsideStops() && !mine.reads;
}
// The server has another text than the form began from. Beside the list that is
// shown to be answered; where nothing is left to ask, it is sent again, once.
async function changedMeanwhile(mine, again) {
  const why = await reloaded(mine);
  if (opening() !== mine || why === 'signed out') return false;
  if (!why && !st.tasks.some(t => t.id === mine.task.id)) {
    mine.gone = 'changed';
    app.syncPanel();
    return false;
  }
  if (app.outsideStops() || mine.reads) return false;
  if (!why && !again) return sendOpening(mine, true);
  showNotice('Not saved: this task was changed meanwhile. Try again.');
  return false;
}
const tookIt = (mine, task) => { if (opened === mine) mine.host.saved(task); return true; };
// The form as Save sends it, null where something is missing, which is said.
function dataToSave(id) {
  // Read again after the wait: a name typed meanwhile is the one saved.
  if (!app.checkAssignee()) return null;
  const data = app.readFields();
  if (app.batch() && !id) {
    // A line for someone else on a private list: as for one task (below),
    // nothing is sent until List names a shared list.
    return app.batchNeeds(data.assignee).some(Boolean) ? refuseList('A task for someone else needs a shared list') : data;
  }
  if (!id) app.takeShorthand(data);
  if (!data.title) { document.getElementById('task-edit-title' + app.sfx).focus(); return null; }
  // A task for someone, still in the user's Inbox (or a private list): it
  // needs a shared list. New list… in the field makes one.
  if (data.assignee === people.me && app.isPrivateList(data.list || '')) data.assignee = null;   // yours as it is
  if (data.assignee && app.listSelect && app.isPrivateList(data.list || '')) return refuseList('A task for someone else needs a shared list');
  // A point on a page, still in the user's Inbox: nobody else would see it.
  if (!id && app.discussing() && app.listSelect && app.isPrivateList(data.list || '')) return refuseList('Choose a list the page’s readers see');
  return data;
}
async function sendOpening(mine, again = false) {
  const id = document.getElementById('task-edit-id' + app.sfx).value, data = dataToSave(id);
  if (!data) return false;
  if (app.batch() && !id) return sendTitles(mine, data);
  const created = mine.onCreated;
  // A refused save (a text someone else changed meanwhile, a list that
  // won't do): the form stays, or the dialog comes back, with what was typed
  // still in it. Once another dialog opened meanwhile, that one is left
  // alone: what was typed is kept for the task's next opening (drafts), and a
  // notice says so.
  const draft = { key: mine.key, list: mine.listAtOpen, typed: app.readFields(), base: mine.data, seen: mine.seen, sent: mine.sent, autoInbox: mine.autoInbox, sharedByEdit: mine.sharedByEdit };
  const refused = why => {
    if (opened === mine) return broughtBack(mine, created);
    if (mine.key === null) return false;   // nowhere to bring it back (not reached: sendTitles makes several)
    keepText(draft, why === 'gone');
    return false;
  };
  // Only what was changed here; nothing changed, nothing written. A new task,
  // refused or unanswered, comes back as an existing one does, the editor's
  // Make task still waiting for it (onCreated).
  const sent = id ? changedFields(data) : app.withId(data);
  if (!id) draft.newId = sent.id;
  mine.onCreated = null;
  mine.saving = true;
  mine.host.sent();
  app.syncPanel();
  if (id && !Object.keys(sent).length) {
    mine.sent = null;   // looked for just now (upToDate), and not there
    return tookIt(mine, null);
  }
  const { keeps } = mine.host;
  let task, why;
  try {
    ({ task, why } = id ? await app.writeTask(id, asWritten(sent, mine.data), { quiet: keeps }) : { task: await app.createTask(sent) });
  } catch (e) { refused(); throw e; }
  if (why === 'unanswered') {
    draft.sent = { ...mine.sent, ...sent };
    delete draft.sent.was;
    if (keeps) mine.sent = draft.sent;
  }
  if (!task && keeps && why === 'conflict' && opened === mine) return changedMeanwhile(mine, again);
  if (!task) return refused(why);
  if (id) {
    if (opened === mine && keeps) takeIn(mine, task, draft.typed, Object.keys(sent));
    return tookIt(mine, task);
  }
  tookIt(mine, task);
  if (created) created(task); else showMade(task);
  return true;
}
// Several new tasks, one per title, however many are made; the first not
// made (refused, which was said), the dialog comes back as for one task.
async function sendTitles(mine, data) {
  const created = mine.onCreated;
  mine.onCreated = null;
  mine.host.sent();
  let made;
  try { made = await app.saveBatch(app.batch(), app.withId(data)); } catch (e) { if (opened === mine) broughtBack(mine, created); throw e; }
  if (!made[0] && opened === mine) return broughtBack(mine, created);
  tookIt(mine, null);
  created?.(made);
  return true;
}
// A save that wasn't taken, its opening still the last: as it was.
function broughtBack(mine, created) { mine.onCreated = created; mine.host.refused(); return false; }
// Save stops at the List field, which says why.
function refuseList(why) { app.refuseList(why); return null; }
// The opening goes on after its save: what was sent is what the form is held
// against from now on, so what was typed meanwhile is still to be saved. The
// answer is then merged as any change is: another field may be someone's, and
// so are the tags where one came with it that wasn't sent.
function takeIn(mine, task, typed, sent) {
  const plain = tags => (tags || []).map(t => t.toLowerCase());
  if (!TasksCore.sameField('tags', plain(task.tags), plain(typed.tags))) sent = sent.filter(k => k !== 'tags');
  mine.data = mine.seen = typed;
  mine.sent = null;
  app.mergeOpening(task, sent);
}
// Select the new task so it is easy to find wherever the view sorts it
// (on Focus it lands at the end, possibly below the fold). A view that
// doesn't show it (another list, a filter) leaves the selection alone.
function showMade(task) {
  app.unfoldFor(task.id);
  const el = app.listEl.querySelector(`.task-item[data-id="${CSS.escape(task.id)}"]`);
  if (!el) return;
  app.setSelected(task.id);
  app.flashTask(el);
}

// Won't do: the task is closed undone, what was typed in the dialog dropped
// (the panel has the button only while nothing is).
app.wontDoBtn.addEventListener('click', async () => {
  const id = document.getElementById('task-edit-id' + app.sfx).value;
  if (!id || unsaved()) return;
  if (!opened.host.keeps) opened.host.hide();
  app.holdKeys();
  app.wontDoBtn.disabled = true;   // once: the panel stays until the answer
  try { await app.markWontDo(id); } finally { app.wontDoBtn.disabled = false; }
});

return { openEditModal, openIn, adopt, renameForm, keepText, textsLost, drawAround, seeOpened, opening, lastOpening, holdsText, unsaved, saveState, leaveFor, saveEnded, whyEnded, hostClosed, bindKeys };
}
