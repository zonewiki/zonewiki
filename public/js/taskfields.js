// The fields of a task app's edit modal, filled for a task and read for a
// save: Title, Tags as chips, Assignee and Importance are this part's own,
// the others it asks of theirs (the List field js/tasklistfield.js, the notes
// js/tasknotes.js, the dates js/taskdates.js). Of the modal (js/taskmodal.js)
// it asks only whether it is open, and for which task; it saves nothing.
import TasksCore from '../tasks-core.js';
import { attachTagAc, loadPeople, people, tagWordOf } from './taskutil.js';

const { tagCounts, rankTags } = TasksCore;

export function initTaskFields(app) {
const { st } = app;

const importanceSelect = document.getElementById('task-edit-importance' + app.sfx);

// Edit modal Tags field: each tag is a chip; the input holds the one being
// typed. Completing it (Tab/Enter on a suggestion), typing a comma or a
// space, or Enter on a tag no suggestion matches makes it a chip (Enter on
// an empty field saves); Backspace at the start removes the last chip.
const editTagsInput = document.getElementById('task-edit-tags' + app.sfx);
const editChips = editTagsInput && app.chipField(editTagsInput, { label: t => '#' + t });
if (editTagsInput) {
  app.chipsOnSeparators(editTagsInput, editChips);
  // The typed tag becomes a chip; false when nothing is typed.
  const commitTyped = () => {
    const typed = app.cleanTag(editTagsInput.value);
    if (typed) { editChips.add(typed); editTagsInput.value = ''; }
    return !!typed;
  };
  // Enter with no suggestion open (the dropdown takes it first when one
  // is): a typed tag becomes a chip rather than saving the task.
  editTagsInput.addEventListener('keydown', e => {
    if (e.key !== 'Enter' || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || e.isComposing) return;
    if (commitTyped()) e.preventDefault();
  });
  // Leaving the field (Tab, a tap elsewhere, a phone keyboard's Next, which
  // moves on without any Enter key) makes the typed tag a chip too.
  editTagsInput.addEventListener('change', commitTyped);
}
// Every tag in the field: the chips plus a half-typed one (Save takes it too).
function editTags() {
  return [...editChips.words(), app.cleanTag(editTagsInput.value)].filter(Boolean);
}
const editTagAc = editTagsInput && attachTagAc(editTagsInput, {
  word: () => tagWordOf(editTagsInput),
  suggest: w => {
    const committed = editChips.words().map(t => t.toLowerCase());
    const counts = tagCounts(st.tasks);
    for (const tag of Object.keys(counts)) if (committed.includes(tag.toLowerCase())) delete counts[tag];
    return rankTags(w.partial, counts);
  },
  accept: tag => {
    editChips.add(tag);
    editTagsInput.value = '';
    editTagsInput.focus();
  },
});

// The Assignee field (in a team): one user's name as a chip, completed
// from the users who can be assigned (your own name first). Only a name
// that is one is taken; a half-typed one keeps the modal open and says so.
// The name of someone who can no longer be given tasks stays as the task
// has it (struck through) until it is taken off or replaced. A private
// task is its user's own: the field shows their name there, as a chip
// without × (drawYours; no name is kept with the task), and another name
// asks for a shared list in the List field (askForList), since a task for
// someone else is shared work.
const assigneeInput = document.getElementById('task-edit-assignee' + app.sfx);
const assigneeField = document.getElementById('task-edit-assignee-field' + app.sfx);
const cleanName = v => v.trim().replace(/^@/, '').toLowerCase();
// The user a typed name means ('' none): a user who can be assigned, or me.
function userNamed(typed) {
  const name = cleanName(typed) === 'me' ? people.me : cleanName(typed);
  return people.users?.has(name) && assignableHere().has(name) ? name : '';
}
// Who the task can be given to where the List field has it: a group's
// list's members, else whoever can be given tasks.
const assignableHere = () => app.assignableIn(app.listSelect?.value || '');
const assigneeChip = assigneeInput && app.chipField(assigneeInput, {
  onChange: () => { app.byHand('assignee'); drawYours(); app.syncTarget(); },   // the chip taken off
  label: n => '@' + n,
  mark: (chip, n) => {
    if (!people.users) return;
    // (Read when the chip is drawn: the List field is filled before the name.)
    const list = app.listSelect?.value || '';
    if (people.users.has(n) && assignableHere().has(n)) return;
    chip.classList.add('tag-chip-former');
    chip.title = people.users.has(n) ? `${n} isn’t in the space ${app.spaceTitleOf(list)}, whose list it is: the task counts as no one’s`
      : `${n} can no longer be given tasks`;
  },
});
const assigneeNow = () => assigneeChip.words()[0] || '';
function setAssignee(name) {
  if (!assigneeInput) return;
  if (name === people.me && app.editPrivate()) name = '';   // theirs as it is
  assigneeChip.set(name ? [name] : [], true);
  assigneeInput.value = '';
  assigneeInput.setCustomValidity('');
  app.byHand('assignee');
  drawYours();
  app.syncTarget();
}
// A private task is yours: your name where the field would be empty, with
// no × (there is no "no one" to make of it).
function drawYours() {
  const box = assigneeInput.parentNode;
  box.querySelector('.tag-chip-yours')?.remove();
  const yours = !!people.me && app.editPrivate() && !assigneeChip.words().length;
  // "No one" is what an empty field says, not what stands beside a name.
  assigneeInput.placeholder = yours || assigneeChip.words().length ? '' : 'No one';
  if (!yours) return;
  const chip = document.createElement('span');
  chip.className = 'tag-chip tag-chip-locked tag-chip-yours';
  chip.title = 'A private task is yours. Name someone else to give it away: it then goes to a shared list';
  const text = document.createElement('span');
  text.className = 'tag-chip-label';
  text.textContent = '@' + people.me;
  chip.appendChild(text);
  box.insertBefore(chip, assigneeInput);
}
// What Save sends: a name, null for no one, undefined when what is typed
// names no one who can be assigned.
function editAssignee() {
  const typed = cleanName(assigneeInput.value);
  if (!typed) return assigneeChip.words()[0] || null;
  if (typed === 'none') return null;
  return userNamed(typed) || undefined;
}
// Someone else is named on the task: the chip, a name being typed, the
// title's @name. Yourself doesn't count: a task in your Inbox is yours
// already, and stays there without a question (Save sends no assignee).
const namedNow = () => {
  if (!assigneeInput) return '';
  const typed = cleanName(assigneeInput.value);
  const name = typed ? userNamed(typed) || typed : assigneeChip.words()[0] || app.quickParse()?.assignee || '';
  return name === people.me || name === 'none' ? '' : name;
};
// The title's @name of a new task assigns only in the user's Inbox that
// nobody chose a list for (the opening's autoInbox: for as long as the List
// field holds what the dialog put there):
// in a private list the user chose, @name stays text. Choosing a list
// oneself ends it.
const titleAssigns = () => !!assigneeInput && (!app.editPrivate() || app.lastOpening().autoInbox);
function syncAssigneeField() {
  if (!assigneeField) return;
  // Every task shows who has it: a shared one its assignee (or that no one
  // has it), a private one its user. Back in a private list, the user's own
  // name is no longer one the task keeps.
  app.showField('assignee', true);
  if (app.editPrivate() && assigneeChip.words()[0] === people.me) assigneeChip.set([], true);
  drawYours();
}
const assigneeAc = assigneeInput && attachTagAc(assigneeInput, {
  prefix: '@',
  // Something typed, if only "@" (which lists everyone): a click into the
  // empty field offers nothing, so Tab moves on without assigning anyone.
  word: () => assigneeInput.value.trim() ? { partial: cleanName(assigneeInput.value) } : null,
  suggest: w => {
    const counts = {};
    for (const name of assignableHere()) counts[name] = 1;
    for (const t of st.tasks) if (t.assignee in counts) counts[t.assignee]++;
    if (people.me in counts) counts[people.me] += st.tasks.length + 1;   // yourself first
    delete counts[assigneeChip.words()[0]];
    return rankTags(w.partial, counts);
  },
  accept: name => { setAssignee(name); assigneeInput.focus(); },
});
if (assigneeInput) {
  // Who a task can be given to comes with a request: a title typed before
  // its answer (c t on a page that loads the task app for it) is read
  // again then, for its @name.
  loadPeople().then(() => {
    if (app.modal.open) app.titleChanged();
    drawYours();
  });
  assigneeInput.addEventListener('input', () => { assigneeInput.setCustomValidity(''); app.syncTarget(); });
  // Enter with no suggestion open: a typed name becomes the chip rather
  // than saving the task (as in Tags); Enter on an empty field saves.
  assigneeInput.addEventListener('keydown', e => {
    if (e.key !== 'Enter' || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || e.isComposing) return;
    if (!assigneeInput.value.trim()) return;
    e.preventDefault();
    const name = editAssignee();
    if (name === undefined) return refuseAssignee();
    setAssignee(name);
  });
}
// Whether what is typed into Assignee can be saved: a name that is no one's
// who can be assigned is said at the field, and false.
function checkAssignee() {
  if (!assigneeInput || editAssignee() !== undefined) return true;
  refuseAssignee();
  return false;
}
function refuseAssignee() {
  const typed = cleanName(assigneeInput.value), list = app.listSelect?.value || '';
  assigneeInput.setCustomValidity(people.users?.has(typed) && app.listMembers(list)
    ? `${typed} isn’t in the space ${app.spaceTitleOf(list)}, whose list ${app.listLabel(list)} is`
    : `“${assigneeInput.value.trim()}” is no user a task can be assigned to`);
  assigneeInput.reportValidity();
}

// The opening's fields as they start: the task's, or a new one's from opts
// (openEditModal in js/taskmodal.js says which there are).
function fillFields(task, opts) {
  document.getElementById('task-edit-title' + app.sfx).value = task ? task.title : opts?.title || '';
  app.notesSurface.setText(task ? task.description || '' : opts?.description || '');
  app.setNotesPreview(false, false);
  document.getElementById('task-edit-due' + app.sfx).value = task ? task.due_date || '' : '';
  document.getElementById('task-edit-start' + app.sfx).value = task ? task.start_date || ''
    : opts && 'start_date' in opts ? opts.start_date || '' : TasksCore.tabStartDay(app.shownDays()) || '';
  const defaultTags = opts?.tags || '';
  const givenTags = !!opts && 'tags' in opts;
  const startTags = task ? task.tags || []
    : givenTags ? defaultTags.split(',').map(app.cleanTag).filter(Boolean) : app.filterDefaultTags();
  editChips.set(startTags, true);
  editTagsInput.value = '';
  app.titleInput.placeholder = task ? '' : opts?.placeholder || 'e.g. Call Bob tomorrow #work due:fri';
  app.syncQuickPreview();
  importanceSelect.value = task?.importance || '';
  app.keepCb.checked = task ? !!task.keep : opts && 'keep' in opts ? !!opts.keep : app.initKeep;
  app.startList(task, opts);
  // A new task starts with the user the filter names, as with its tags.
  setAssignee(task ? task.assignee || '' : opts && 'assignee' in opts ? opts.assignee || '' : app.filterDefaultAssignee());
  syncAssigneeField();
  const recType = task?.recurrence?.type || '';
  app.recTypeSelect.value = recType;
  document.getElementById('task-edit-rec-interval' + app.sfx).value = task?.recurrence?.interval || 1;
  const recFromCb = document.getElementById('task-edit-rec-from' + app.sfx);
  if (recFromCb) recFromCb.checked = task?.recurrence?.from === 'completion';
  app.showField('repeat', !!recType);
  app.showField('lead', false);
  app.showField('keep', app.keepCb.checked);
  app.syncTarget();
  app.syncDates('open');
  if (!task) app.titleChanged();   // a title the dialog opens with (the editor's Make task)
}
// What a refused save had typed (readFields), over what fillFields filled in.
function fillTyped(typed) {
  const val = (id, v) => { document.getElementById(id + app.sfx).value = v; };
  val('task-edit-title', typed.title);
  app.notesSurface.setText(typed.description);
  val('task-edit-due', typed.due_date || '');
  val('task-edit-start', typed.start_date || '');
  editChips.set(typed.tags, true);
  importanceSelect.value = typed.importance === 'normal' ? '' : typed.importance;
  app.keepCb.checked = typed.keep;
  app.recTypeSelect.value = typed.rec_type || '';
  val('task-edit-rec-interval', typed.rec_interval);
  const recFromCb = document.getElementById('task-edit-rec-from' + app.sfx);
  if (recFromCb) recFromCb.checked = typed.rec_from === 'completion';
  app.showField('repeat', !!typed.rec_type);
  app.showField('keep', typed.keep);
  // The list first: whom the field can name depends on it. Set without
  // its change event, which would give the task to who shares it.
  if ('list' in typed) app.fillLists(app.lastOpening().task, typed.list);
  app.syncListNote();
  if ('assignee' in typed) setAssignee(typed.assignee || '');
  syncAssigneeField();
  app.syncTarget();
  app.syncDates('open');
  app.titleChanged();
  app.syncQuickPreview();
}

// The task as the form has it, as a write takes it.
// (assignee: undefined while what is typed names no one, checkAssignee.)
function readFields() {
  return {
    title: document.getElementById('task-edit-title' + app.sfx).value.trim(),
    description: app.notesSurface.getText().trim(),
    due_date: document.getElementById('task-edit-due' + app.sfx).value || null,
    start_date: document.getElementById('task-edit-start' + app.sfx).value || null,
    tags: editTags(),
    rec_type: app.keepCb.checked ? null : app.recTypeSelect.value || null,
    rec_interval: parseInt(document.getElementById('task-edit-rec-interval' + app.sfx).value) || 1,
    rec_from: document.getElementById('task-edit-rec-from' + app.sfx)?.checked ? 'completion' : 'due',
    keep: app.keepCb.checked,
    importance: importanceSelect.value || 'normal',
    // Its list, and with it who sees it; leaving a private list for a shared
    // place shares the task (the line under the fields said so, and the
    // server asks first, as of any move to another space).
    ...(app.listSelect ? { list: app.listSelect.value } : {}),
    ...(assigneeInput ? { assignee: editAssignee() } : {}),
  };
}

// On for a task the user only reads: every field shows what it holds and
// takes nothing.
function setReads(reads) {
  for (const el of [app.titleInput, editTagsInput]) el.readOnly = reads;
  app.notesSurface.setReadOnly(reads);
  for (const id of ['task-edit-props', 'task-edit-more', 'task-edit-assignee-field', 'task-edit-format']) {
    document.getElementById(id + app.sfx)?.toggleAttribute('inert', reads);
  }
  editTagsInput.closest('.task-field').toggleAttribute('inert', reads);
}
// The field one starts in: the title, or Tags where the titles are given.
const focusFields = () => (app.batch() ? editTagsInput : app.titleInput).focus();
const hideSuggestions = () => { editTagAc?.hide(); assigneeAc?.hide(); };

return { fillFields, fillTyped, readFields, checkAssignee, setReads, focusFields, hideSuggestions, assigneeNow, namedNow, assignableHere, setAssignee, titleAssigns, syncAssigneeField };
}
