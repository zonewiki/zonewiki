// The quick-add shorthand of a task app's edit modal (js/taskedit.js): what
// a new task's title says ("tomorrow #work due:fri"), shown under it and
// followed by the fields, with its completions; and several new tasks at once
// (the editor's Make task), each title with its own.
import TasksCore from '../tasks-core.js';
import { html, putHtml } from './html.js';
import { IMPORTANCE, attachTagAc, formatDate, hashWordAtCaret, insertHashTag, people, todayStr } from './taskutil.js';

const { tagCounts, rankTags, parseQuickAdd } = TasksCore;

export function initTaskQuick(app) {
const { st } = app;

const importanceSelect = document.getElementById('task-edit-importance' + app.sfx);
// (Only where the user can assign: in a team.)
const assigneeInput = document.getElementById('task-edit-assignee' + app.sfx);

// A new task's title: the #tag shorthand (TasksCore.parseQuickAdd) gets the
// same suggestions, from every tag in use. A #word is a tag, always: the
// list is chosen in the List field.
if (app.titleInput) attachTagAc(app.titleInput, {
  word: () => document.getElementById('task-edit-id' + app.sfx).value ? null : hashWordAtCaret(app.titleInput),
  suggest: w => rankTags(w.partial, tagCounts(st.tasks), w.partial ? 8 : 12),
  accept: (tag, w) => { insertHashTag(app.titleInput, tag, w); titleChanged(); },
});
// And the @name shorthand, from the users who can be assigned.
if (app.titleInput && assigneeInput) attachTagAc(app.titleInput, {
  prefix: '@',
  word: () => document.getElementById('task-edit-id' + app.sfx).value || !app.titleAssigns() || !people.users
    ? null : hashWordAtCaret(app.titleInput, '@'),
  suggest: w => {
    const counts = {};
    for (const name of app.assignableHere()) counts[name] = 1;
    for (const t of st.tasks) if (t.assignee in counts) counts[t.assignee]++;
    if (people.me in counts) counts[people.me] += st.tasks.length + 1;
    return rankTags(w.partial, counts);
  },
  // (A name taken from the suggestions is no input event: the fields and
  // the line under the title follow here.)
  accept: (name, w) => { insertHashTag(app.titleInput, name, w); titleChanged(); },
});

// Quick-add shorthand (TasksCore.parseQuickAdd) — new tasks only: a title
// ending in "tomorrow #work due:fri" fills those fields, as it is typed
// (followTitle). The line under the title shows what was recognised, the
// tags too, which have no field to follow into until they are chips.
const quickPreview = document.getElementById('task-edit-quick' + app.sfx);
function quickParse() {
  if (document.getElementById('task-edit-id' + app.sfx).value) return null;   // editing
  const q = parseQuickAdd(app.titleInput.value, todayStr(), quickPeople());
  return q.found ? q : null;
}
// Whom the shorthand's @name may name: no one on a private task.
const quickPeople = () => {
  if (!app.titleAssigns()) return null;
  // (Only who writes in the list's space: anyone else's name is text.)
  const writers = app.assignableIn(app.listSelect?.value || '');
  return people.users ? { me: people.me, users: new Set([...people.users].filter(n => writers.has(n))) } : people;
};
function quickText(q) {
  const said = [
    q.start_date && `start ${formatDate(q.start_date)}`,
    q.due_date && `due ${formatDate(q.due_date)}`,
    q.importance && IMPORTANCE[q.importance][1].toLowerCase(),
    ...q.tags.map(t => '#' + t),
    q.assignee && '@' + q.assignee,
  ].filter(Boolean);
  return html`${said.map((s, i) => [i ? ' · ' : '', s])}`;
}

// Batch mode (the editor's Make task with several lines): the modal makes
// one task per title. The titles are listed instead of the title field,
// and the fields apply to all of them; shorthand on a line adds to them.
// startTitle: the form opens, with titles for several new tasks at once.
let batchTitles = null;
const titleField = app.titleInput.closest('.task-field');
const batchField = document.getElementById('task-edit-batch' + app.sfx);
function startTitle(titles) {
  batchTitles = titles?.length ? titles : null;
  titleField.style.display = batchTitles ? 'none' : '';
  app.titleInput.required = !batchTitles;
  if (!batchField) return;
  batchField.style.display = batchTitles ? '' : 'none';
  if (!batchTitles) return;
  document.getElementById('task-edit-batch-label' + app.sfx).textContent = `${batchTitles.length} tasks`;
}
// Which titles need a shared list, as one task does (submit in
// js/taskedit.js): the list is private and the line is for someone else,
// by its @name, else by the dialog's assignee (yourself counts as no one).
function batchNeeds(assignee) {
  const who = quickPeople(), list = app.listSelect?.value || '';
  const priv = !!app.listSelect && app.isPrivateList(list);
  return (batchTitles || []).map(t => {
    const name = priv && (parseQuickAdd(t, todayStr(), who).assignee || assignee) || '';
    return !!name && name !== people.me;
  });
}
// Each title with what its line says, as Save reads it now: whom an @name may
// name hangs on the List field. A line that needs a shared list says so.
function drawBatch() {
  if (!batchTitles || !batchField) return;
  const list = document.getElementById('task-edit-batch-list' + app.sfx);
  const needs = batchNeeds(app.namedNow());
  list.replaceChildren(...batchTitles.map((t, i) => {
    const q = parseQuickAdd(t, todayStr(), quickPeople());
    const li = document.createElement('li');
    li.textContent = q.title;
    if (q.found) {
      const extra = document.createElement('span');
      extra.className = 'task-quick-preview';
      putHtml(extra, html` ${quickText(q)}`);
      li.append(extra);
    }
    if (needs[i]) {
      const warn = document.createElement('span');
      warn.className = 'task-batch-warn';
      warn.textContent = ' · needs a shared list';
      li.append(warn);
    }
    return li;
  }));
}

function syncQuickPreview() {
  drawBatch();
  const q = !batchTitles && quickParse();
  quickPreview.hidden = !q;
  if (!q) return;
  putHtml(quickPreview, quickText(q));
}

// A new task's fields follow its title: Start, Due, Importance and
// Assignee show what the title's words say while they say it, and what they
// showed before once the word is gone (the opening's followed: the fields
// the title sets now, each with what it held before). So the dialog never
// says two things: until 2026-11 the line under the title said "tomorrow" and the Start
// field below it "Today". A field changed by hand takes its word out of the
// title (byHand) and keeps what the hand gave it.
const startEl = document.getElementById('task-edit-start' + app.sfx);
const dueEl = document.getElementById('task-edit-due' + app.sfx);
const FOLLOW = {
  start_date: { get: () => startEl.value, set: v => { startEl.value = v; } },
  due_date: { get: () => dueEl.value, set: v => { dueEl.value = v; } },
  importance: { get: () => importanceSelect.value, set: v => { importanceSelect.value = v; } },
  assignee: { get: () => app.assigneeNow(), set: v => app.setAssignee(v) },
};
let following = false;   // the fields are being set from the title: no hand's change
function titleSays() {
  const q = !batchTitles && quickParse();
  if (!q) return {};
  return {
    ...(q.start_date ? { start_date: q.start_date } : {}),
    ...(q.due_date ? { due_date: q.due_date } : {}),
    ...(q.importance ? { importance: q.importance } : {}),
    ...(q.assignee && assigneeInput ? { assignee: q.assignee } : {}),
  };
}
function followTitle() {
  following = true;
  const { followed } = app.lastOpening();
  const says = titleSays();
  for (const f of Object.keys(FOLLOW)) {
    if (f in says) {
      if (!(f in followed)) followed[f] = FOLLOW[f].get();
      if (FOLLOW[f].get() !== says[f]) FOLLOW[f].set(says[f]);
    } else if (f in followed) {
      FOLLOW[f].set(followed[f]);
      delete followed[f];
    }
  }
  following = false;
}
// The title changed (typed, completed, a word taken out): the fields, the
// line of what was recognised and the line of where the task goes follow.
function titleChanged() {
  followTitle();
  app.syncAssigneeField();
  app.syncDates('title');
  syncQuickPreview();
  app.syncTarget();
}
// A field the title set was changed by hand: its word leaves the title.
function byHand(field) {
  const { followed } = app.lastOpening();
  if (following || !(field in followed)) return;
  delete followed[field];
  app.titleInput.value = TasksCore.dropQuickWord(app.titleInput.value, todayStr(), quickPeople(), field);
  titleChanged();
}
importanceSelect.addEventListener('change', () => byHand('importance'));
app.titleInput.addEventListener('input', titleChanged);

// The titles of several new tasks, null for one.
const batch = () => batchTitles;

// One task per title, each with the dialog's data and what its line says:
// the tasks made (a null where that failed, then it stops). Whom a line's
// @name may name is read once, here, before the first wait: the dialog is
// closed but still the batch's then; another opened meanwhile (the next
// Make task) has its own List. data's id is the first task's: only where
// that one wasn't made does the dialog come back, to be saved again.
async function saveBatch(titles, data, names) {
  const today = todayStr(), made = [], who = quickPeople();
  for (const title of titles) {
    const q = parseQuickAdd(title, today, who);
    const task = await app.createTask({
      ...data, id: made.length ? undefined : data.id, title: q.title,
      start_date: q.start_date || data.start_date, due_date: q.due_date || data.due_date,
      importance: q.importance || data.importance,
      tags: [...new Set([...data.tags, ...q.tags])],
      ...(q.assignee ? { assignee: q.assignee } : {}),
    }, names);
    made.push(task);
    if (!task) break;
  }
  return made;
}
// Shorthand in a new task's title is what the fields show (followTitle);
// its tags join the Tags field's.
function takeShorthand(data) {
  const quick = quickParse();
  if (quick) {
    data.title = quick.title;
    if (quick.start_date) data.start_date = quick.start_date;
    if (quick.due_date) data.due_date = quick.due_date;
    data.tags = [...new Set([...data.tags, ...quick.tags])];
    if (quick.importance) data.importance = quick.importance;
    if (quick.assignee) data.assignee = quick.assignee;
  }
}

return { quickParse, titleChanged, byHand, syncQuickPreview, startTitle, batch, batchNeeds, saveBatch, takeShorthand };
}
