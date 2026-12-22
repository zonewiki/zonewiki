// A task app's edit modal (tasks.js initTasksInstance): a task's fields, its
// tags as chips and the private box. What it uses of the app comes in app
// (its state in app.st); the notes are js/tasknotes.js's, history, followers
// and comments js/taskcomments.js's, the dates, the repeat and the rare
// fields js/taskdates.js's, the quick-add shorthand and several new tasks at
// once js/taskquick.js's.
import TasksCore from '../tasks-core.js';
import { html, putHtml } from './html.js';
import { attachTagAc, listForField, loadPeople, people, showNotice, tagWordOf } from './taskutil.js';

const { tagCounts, rankTags } = TasksCore;

export function initTaskModal(app) {
const { st } = app;

const importanceSelect = document.getElementById('task-edit-importance' + app.sfx);

// This opening of the dialog, a new object every openEditModal (a new
// task's too): an answer that comes after a wait belongs to the opening it
// was asked in, told by identity, not by the task's id. What the dialog
// knows of the task being edited is on it, not in variables beside it.
// A refused save brings back the same opening.
const newOpening = () => ({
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
});
let opened = newOpening();   // a blank one before the first
// The opening while the dialog shows it (null: none open): after a wait,
// another one means it was closed meanwhile.
const opening = () => app.modal.open ? opened : null;
// The last opening, the dialog closed or not.
const lastOpening = () => opened;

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
  onChange: () => { app.byHand('assignee'); drawYours(); syncTarget(); },   // the chip taken off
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
  syncTarget();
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
// A private task is its user's alone, and a task for someone else is
// shared work: with another name in Assignee the List field asks for a
// shared list (askForList): it is marked, a line says why (under the title
// of a new task, under the fields of one being edited), and only the lists
// the person named sees can be chosen in it. The field is the one place a
// list is chosen: the line offered the lists as buttons of its own until
// 2026-11, a second picker beside it. None is chosen for the user either:
// before that the List field moved to the last used one by itself, and a
// task went where nobody had looked. Save without one asks for it.
// The title's @name of a new task assigns only in the user's Inbox that
// nobody chose a list for (the opening's autoInbox: for as long as the List
// field holds what the dialog put there):
// in a private list the user chose, @name stays text. Choosing a list
// oneself ends it.
// A point on a page (the page's Discuss…: openEditModal's `about`, the page's
// title and the group whose page it is) is for the page's readers, so with
// users it asks for a list others see as a task for someone else does, and
// says so when more people see that list than see the page.
const discussing = () => !!opened.about && document.body.dataset.team === '1';
// Someone else is named on the task: the chip, a name being typed, the
// title's @name. Yourself doesn't count: a task in your Inbox is yours
// already, and stays there without a question (Save sends no assignee).
const namedNow = () => {
  if (!assigneeInput) return '';
  const typed = cleanName(assigneeInput.value);
  const name = typed ? userNamed(typed) || typed : assigneeChip.words()[0] || app.quickParse()?.assignee || '';
  return name === people.me || name === 'none' ? '' : name;
};
const assignedNow = () => !!namedNow();
const assigning = () => !!assigneeInput;
const titleAssigns = () => !!assigneeInput && (!app.editPrivate() || opened.autoInbox);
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
  assigneeInput.addEventListener('input', () => { assigneeInput.setCustomValidity(''); syncTarget(); });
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
function refuseAssignee() {
  const typed = cleanName(assigneeInput.value), list = app.listSelect?.value || '';
  assigneeInput.setCustomValidity(people.users?.has(typed) && app.listMembers(list)
    ? `${typed} isn’t in the space ${app.spaceTitleOf(list)}, whose list ${app.listLabel(list)} is`
    : `“${assigneeInput.value.trim()}” is no user a task can be assigned to`);
  assigneeInput.reportValidity();
}

// ── Add task ───────────────────────────────────────────────────────────────

app.addBtn.addEventListener('click', () => openEditModal(null));

// ── Edit modal ─────────────────────────────────────────────────────────────

// The List field: the lists the user sees, their own private ones marked,
// and the Inbox (no list). A task is as private as its list: one in a private list is
// the user's alone, any other everyone's. An existing task isn't offered a
// space's general that isn't there yet (pendingList). A shared task stays shared, so
// the private lists are off for it; a private task leaves for a shared
// place by choosing one, and the line under the fields says what that does.
// Its last choice, New list…, asks for a name (openNewList) and makes the
// list, which is then the field's choice; the task goes into it with Save.
const NEW_LIST = '/new';   // no list's ref: a name has no slash
function fillLists(task, ref) {
  const sel = app.listSelect;
  if (!sel) return;
  opened.task = task || null;
  const shared = !!task && !task.private;   // a shared task: no private list
  const inbox = new Option((app.inboxPrivate ? '🔒 ' : '') + 'Inbox', '');
  // The Inbox is its user's alone: no place for a shared task.
  inbox.disabled = app.inboxPrivate && shared;
  if (inbox.disabled) inbox.title = 'A shared task stays shared';
  if (inbox.disabled) inbox.dataset.off = '1';
  const options = [inbox];
  // A point on a page (Discuss…): the page's space's lists first.
  const home = opened.about?.home;
  const first = l => home && (l.space || 'main') === home ? 0 : 1;
  for (const l of [...app.listChoices].sort((a, b) => first(a) - first(b) || app.byListLabel(a.ref, b.ref))) {
    if (task && app.pendingList(l.ref)) continue;   // made for a new task only
    const o = new Option(app.listLabel(l.ref), l.ref);
    o.disabled = l.private && shared;
    if (o.disabled) o.title = 'A shared task stays shared';
    if (o.disabled) o.dataset.off = '1';     // whatever the assignee (askForList)
    options.push(o);
  }
  // A list the page doesn't know (made or renamed since it got its lists):
  // named as the task names it, so the field neither says Inbox nor moves it.
  const unknown = !!task && !!ref && !app.listSet.has(ref);
  if (unknown) options.splice(1, 0, new Option(app.listLabel(ref), ref));
  options.push(new Option('New list…', NEW_LIST));
  sel.replaceChildren(...options);
  sel.value = unknown || app.listSet.has(ref) ? ref : '';
  opened.listWas = opened.listAtOpen = sel.value;
  app.showField('list', app.listChoices.length > 0 || unknown);
}
// The list the edited task is going to where that is not where it is: a
// new task's (the Inbox, '', where the dialog has no list field), one the
// field changed; null where it stays (the notes' preview resolves its
// links from there: tasknotes.js).
app.listGoing = () => {
  const isNew = !document.getElementById('task-edit-id' + app.sfx).value;
  if (!app.listSelect) return isNew ? '' : null;
  return isNew || app.listSelect.value !== opened.listAtOpen ? app.listSelect.value : null;
};
// Before the field's other listener: New list… is no list to sync to, so
// the field goes back to what it said and the name is asked for.
app.listSelect?.addEventListener('change', e => {
  const sel = app.listSelect;
  if (sel.value !== NEW_LIST) { opened.listWas = sel.value; return; }
  e.stopImmediatePropagation();
  sel.value = opened.listWas;
  openNewList();
}, true);
// New list…: a small dialog over the edit modal with the list's name and
// the space it is for (listForField: the spaces the user
// writes in, starting with the view's, for Discuss… the page's, for a
// private task their own; not their own for a shared task, which stays
// shared). The list is made at once
// (POST /api/tasks/lists, as the dialog that moves tasks makes one), every
// task app of the page learns of it (zone:list-made), and the field names
// it, if its dialogs are still where Create was pressed (a notice instead).
// New list…'s For of the space home, as an address names it (main,
// private, private/<space> a private space of the user's, a space's name).
const homeFor = home => !home || home === 'main' ? '' : home === 'private' ? 'private'
  : home.startsWith('private/') ? `private:${home.slice('private/'.length)}` : `group:${home}`;
function openNewList() {
  const sel = app.listSelect;
  const shared = !!opened.task && !opened.task.private;
  const dlg = document.createElement('dialog');
  dlg.className = 'modal list-new-modal';
  putHtml(dlg, html`
    <p class="modal-label">New list</p>
    <form>
      <input type="text" id="task-new-list-name" autocomplete="off" spellcheck="false" required
             aria-label="The list's name" placeholder="Its name, e.g. shop">
      <p class="rename-error" hidden></p>
      <div class="modal-actions">
        <button type="submit" class="btn btn-primary" id="task-new-list-create">Create</button>
        <button type="button" class="btn" id="task-new-list-cancel">Cancel</button>
      </div>
    </form>`);
  document.body.appendChild(dlg);
  const nameInput = dlg.querySelector('#task-new-list-name');
  const error = dlg.querySelector('.rename-error');
  // A private task's starts on the user's own, the private space of its
  // list where it is in one's: nothing is shared by not looking (but one
  // for someone else, which needs a shared list).
  const ownSpace = app.listChoices.find(l => l.ref === sel.value)?.space || '';
  const own = ownSpace.startsWith('private/') ? homeFor(ownSpace) : 'private';
  const preset = opened.about ? homeFor(opened.about.home) : app.editPrivate() && !assignedNow() ? own : null;
  const forField = listForField(app.appEl, 'task-new-list-for', { shared, preset });
  if (forField) error.before(forField.el);
  const close = () => { if (dlg.open) dlg.close(); };
  dlg.addEventListener('close', () => { dlg.remove(); sel.focus(); });
  dlg.querySelector('#task-new-list-cancel').addEventListener('click', close);
  dlg.addEventListener('click', ev => { if (ev.target === dlg) close(); });
  // Keys stay in this dialog: the edit modal under it has its own.
  dlg.addEventListener('keydown', ev => ev.stopPropagation());
  let creating = false;
  dlg.querySelector('form').addEventListener('submit', async ev => {
    ev.preventDefault();
    ev.stopPropagation();
    if (creating) return;
    creating = true;
    const mine = opening();   // the edit dialog the list is asked for
    let made = null, why = 'The list couldn’t be made';
    try {
      const res = await fetch('/api/tasks/lists', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: nameInput.value, for: forField?.value() || '' }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok && data.ref) made = data; else if (data.error) why = data.error;
    } catch (_) { why = 'The list couldn’t be made: no answer from Zonewiki'; }
    creating = false;
    if (!made) {
      error.textContent = why;
      error.hidden = false;
      nameInput.focus();
      return;
    }
    // The list is there whatever the dialogs did meanwhile: every task app learns it.
    document.dispatchEvent(new CustomEvent('zone:list-made', { detail: made }));
    // This small dialog closed, or its edit dialog closed or opened anew,
    // while the list was made: no field takes it (Cancel or Esc says "not
    // this one"), and the person is told what did happen.
    if (!dlg.open || opening() !== mine) {
      showNotice(`The list “${made.name || nameInput.value.trim()}” was made; no task was put in it.`);
      return;
    }
    fillLists(opened.task, made.ref);
    sel.dispatchEvent(new Event('change', { bubbles: true }));
    close();
  });
  dlg.showModal();
  nameInput.focus();
}
// A private task that the List field takes to a shared list is assigned to
// its user, once: what was theirs stays in their My tasks unless they take
// the name off.
function assignShared() {
  if (!opened.privateWas || opened.sharedByEdit || app.editPrivate() || !assigneeInput || !people.users?.has(people.me)) return;
  opened.sharedByEdit = true;
  if (!assigneeChip.words().length) setAssignee(people.me);
  syncAssigneeField();
}
// Names as a line says them: the first three, and how many others.
function namesOr(names) {
  return names.length > 3 ? `${names.slice(0, 3).join(', ')} and ${names.length - 3} others` : names.join(', ');
}
// A task moved to a list fewer people see: who loses it, and whose move it is.
const lostNote = lost => `${namesOr(lost)} will no longer see this task: fewer people see that list.`;
function syncListNote() {
  if (!app.listNote) return;
  const isPrivate = app.editPrivate();
  // A new task says who sees it under its title (syncTarget): once is enough.
  const isNew = !document.getElementById('task-edit-id' + app.sfx).value;
  // A private task with someone else's name on it: it needs a shared list.
  const needsList = !isNew && isPrivate && assignedNow();
  app.listNote.classList.toggle('task-edit-target-warn', needsList);
  if (!isNew) askForList(needsList);
  if (needsList) {
    app.listNote.hidden = false;
    app.listNote.textContent = needsListText();
    return;
  }
  const group = app.listGroup(app.listSelect?.value || '');
  const text = isNew ? '' : isPrivate ? 'Private: only you see this task.'
    : opened.privateWas && group ? `The members of the space ${app.spaceTitleOf(app.listSelect.value)} will see and change this task. It can’t be made private again.`
    : opened.privateWas ? 'Who is in the main space will see and change this task. It can’t be made private again.'
    : opened.task && app.widens(opened.task, app.listSelect.value)
      ? `Who is in the main space will see and change this task. Now only the members of the space ${app.spaceTitleOf(app.taskList(opened.task))} do.`
    : opened.task && app.narrows(opened.task, app.listSelect.value)
      ? lostNote(app.narrows(opened.task, app.listSelect.value)) : '';
  app.listNote.hidden = !text;
  app.listNote.textContent = text;
}

// Where a new task goes, under its title: the list the List field names,
// or none, and whether that makes it private.
const targetEl = document.getElementById('task-edit-target' + app.sfx);
function syncTarget() {
  syncListNote();   // a task being edited says it under its fields
  if (!targetEl) return;
  const isNew = !document.getElementById('task-edit-id' + app.sfx).value && !app.batch();
  targetEl.hidden = !isNew;
  if (app.batch()) {
    // Several titles: each says its own, and List asks for a shared list
    // when one of them needs it.
    app.syncQuickPreview();
    askForList(app.batchNeeds(namedNow()).some(Boolean));
  }
  if (!isNew) return;
  const ref = app.listSelect?.value || '';
  // It says who sees it: a shared list's task can't be made private later.
  const where = ref ? `Adds to the list ${app.listLabel(ref)}` : 'Adds to your Inbox';
  const who = app.isPrivateList(ref) ? ': only you see it'
    : app.listGroup(ref) ? `: only the space ${app.spaceTitleOf(ref)} sees it` : ': the main space sees it';
  targetEl.textContent = where + who + '.';
  // A task for someone, still in the Inbox nobody chose: it needs a shared
  // list. (In the Inbox the user chose, as in a private list, there is no
  // assignee.)
  const needsList = app.isPrivateList(ref) && (assignedNow() || discussing());
  // A space's general not there yet, where the task starts: seen by more
  // than its typist, said in the warning's colour.
  targetEl.classList.toggle('task-edit-target-warn', needsList || app.pendingList(ref));
  if (needsList) targetEl.textContent = needsListText();
  // A point on a group's page in a list others see too: the quote goes with it.
  else if (discussing() && opened.about.group && app.listGroup(ref) !== opened.about.group) {
    targetEl.textContent += app.listGroup(ref) ? ` Not the same people as see the page (the space ${opened.about.groupTitle}).`
      : ` That is more people than see the page (the space ${opened.about.groupTitle}).`;
  }
  askForList(needsList);
}
// What the line says while the task needs a shared list: for whom, when
// the name is a user's (a name half typed is "someone else").
function needsListText() {
  const who = namedNow();
  if (!who && discussing()) return 'A point on a page is for its readers: choose a list in List.';
  return `A task for ${people.users?.has(who) ? who : 'someone else'} needs a shared list: choose one in List.`;
}
// The List field asks for a shared list (on), or no longer does: it is
// marked, and only the lists the person named sees can be chosen in it:
// not the Inbox nor a private list, nor a group's list they are none of
// (the server would refuse the name there). New list… stays, and the list
// the field has stays what it says. Nothing is chosen for the user.
function askForList(on) {
  const sel = app.listSelect;
  if (!sel) return;
  if (on) app.showField('list', true);   // also in a wiki without a list: New list… makes one
  app.fieldEl('list')?.classList.toggle('task-prop-warn', on);
  // No longer asked (the name taken off, a shared list chosen): a refused
  // Save's word on List goes with it. Save checks again and stops when a
  // task still needs a shared list.
  if (!on) sel.setCustomValidity('');
  const who = namedNow(), user = people.users?.has(who);
  for (const o of sel.options) {
    if (o.value === NEW_LIST || o.dataset.off) continue;
    const why = !on ? '' : app.isPrivateList(o.value)
      ? (who || !discussing() ? 'Only you see it: a task for someone else needs a shared list' : 'Only you see it: a point on a page is for its readers')
      : user && !app.assignableIn(o.value).has(who) ? `${who} isn’t in the space ${app.spaceTitleOf(o.value)}, whose list it is` : '';
    o.disabled = !!why;
    o.title = why;
  }
}
// The List field changed: one listener, for what follows it follows in this
// order. assignShared can set the assignee after the title was read again
// (whom its @name may name depends on the list), so the lines of who sees
// the task come after both.
app.listSelect?.addEventListener('change', () => {
  opened.autoInbox = false;
  syncAssigneeField();
  app.syncMore();
  app.titleChanged();
  assignShared();
  app.listSelect.setCustomValidity('');
  syncListNote();
  syncTarget();
  app.syncQuickPreview();
});

// opts (new tasks): `list` (a ref, instead of the view's or the default
// list), `tags` (comma-separated; given, even empty, it
// replaces the filter's tags), `keep` (instead of the embed's keep=), and from the editor's Make
// task a starting `title` and `description`, a `start_date` (null: none,
// instead of Focus's today) and `onCreated(task)`, called once it is saved.
// `titles` instead of `title` makes one task per title (batch mode), and
// onCreated gets them all (a null where creating failed, then it stops).
// The task shown is one the user only reads (app.writesTask): the dialog
// shows it as it is, its description as the card does, with nothing to
// change, save or comment (task-reads, tasks.css), and Close.
function setReads(task) {
  const reads = opened.reads = !!task && !app.writesTask(task);
  app.modal.classList.toggle('task-reads', reads);
  for (const el of [app.titleInput, editTagsInput]) el.readOnly = reads;
  app.notesSurface.setReadOnly(reads);
  for (const id of ['task-edit-props', 'task-edit-more', 'task-edit-assignee-field', 'task-edit-format']) {
    document.getElementById(id + app.sfx)?.toggleAttribute('inert', reads);
  }
  editTagsInput.closest('.task-field').toggleAttribute('inert', reads);
  app.cancelBtn.textContent = reads ? 'Close' : 'Cancel';
}
function openEditModal(taskId, opts) {
  const task = taskId ? st.tasks.find(t => t.id === taskId) : null;
  // First of all: what is filled in below is this opening's.
  opened = newOpening();
  opened.about = !task && opts?.about || null;
  const defaultTags = opts?.tags || '';
  const givenTags = !!opts && 'tags' in opts;
  opened.onCreated = !task && opts?.onCreated || null;
  app.startTitle(!task && opts?.titles);
  document.getElementById('task-edit-id' + app.sfx).value = task ? task.id : '';
  app.forgetUploads();
  document.getElementById('task-edit-title' + app.sfx).value = task ? task.title : opts?.title || '';
  app.notesSurface.setText(task ? task.description || '' : opts?.description || '');
  app.setNotesPreview(false, false);
  document.getElementById('task-edit-due' + app.sfx).value = task ? task.due_date || '' : '';
  document.getElementById('task-edit-start' + app.sfx).value = task ? task.start_date || ''
    : opts && 'start_date' in opts ? opts.start_date || '' : TasksCore.tabStartDay(app.shownDays()) || '';
  const startTags = task ? task.tags || []
    : givenTags ? defaultTags.split(',').map(app.cleanTag).filter(Boolean) : app.filterDefaultTags();
  editChips.set(startTags, true);
  editTagsInput.value = '';
  app.renderHistory(task);
  app.renderFollow(task);
  app.startComments(task);
  app.titleInput.placeholder = task ? '' : opts?.placeholder || 'e.g. Call Bob tomorrow #work due:fri';
  app.syncQuickPreview();
  importanceSelect.value = task?.importance || '';
  app.keepCb.checked = task ? !!task.keep : opts && 'keep' in opts ? !!opts.keep : app.initKeep;
  fillLists(task, task ? task.list || '' : opts && 'list' in opts ? opts.list || '' : app.newTaskList());
  opened.privateWas = !!task && !!task.private;
  syncListNote();
  // Nobody chose the Inbox of a new task that starts there.
  opened.autoInbox = !task && app.inboxPrivate && !!app.listSelect && app.listSelect.value === '';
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
  syncTarget();
  app.wontDoBtn.style.display = task && !task.closed_at ? '' : 'none';
  app.syncDates('open');
  if (!task) app.titleChanged();   // a title the dialog opens with (the editor's Make task)
  // A new task's draft comes back where it was typed: a plain Add task's in
  // the next one, the editor's Make task's on the same line, Discuss…'s for
  // the same page (never several titles').
  opened.key = task ? task.id : opts?.titles ? null
    : 'new ' + JSON.stringify([opts?.about || null, opts?.title || '', opts?.description || '']);
  const draft = drafts.get(opened.key)?.[0];
  if (draft) fillForm(task, draft);
  setReads(task);
  opened.data = draft ? draft.base : task ? formData(assigning() ? editAssignee() : null) : null;
  app.modal.showModal();
  if (opened.reads && task.description) app.setNotesPreview(true, false);
  // A task someone gave you, opened: no longer new, and its History here says so.
  if (task) app.markSeen(task.id)?.then(seen => {
    if (seen && app.modal.open && document.getElementById('task-edit-id' + app.sfx).value === seen.id) app.renderHistory(seen);
  });
  app.fitNotes();
  if (task && opts?.tell) {
    // Tell…: a comment that starts with @, the names offered at once.
    app.startTell();
  } else if (task && opts?.focusComment && !opened.reads) app.openCommentBox();
  else (app.batch() ? editTagsInput : app.titleInput).focus();
}

app.cancelBtn.addEventListener('click', () => { editTagAc?.hide(); assigneeAc?.hide(); app.modal.close(); });
// Closed without saving (Cancel, Esc): no callback later by mistake.
// Focus would stay on a field of the closed dialog, and the task app's keys
// (j/k, Enter, Esc …) ignore keys typed into a field. Esc's cancel comes
// at once (close only after the key), so the next key already works.
const blurInside = () => { if (app.modal.contains(document.activeElement)) document.activeElement.blur(); };
app.modal.addEventListener('cancel', blurInside);
app.modal.addEventListener('close', () => { opened.onCreated = null; blurInside(); });

// Ctrl+Enter / Ctrl+S save the task; Ctrl+Enter in the comment field saves
// the comment.
app.modal.addEventListener('keydown', e => {
  if (!((e.key === 'Enter' || e.key === 's') && (e.ctrlKey || e.metaKey))) return;
  e.preventDefault(); e.stopPropagation();
  if (e.key === 'Enter' && app.isCommentField(e.target)) app.saveComment();
  else app.form.requestSubmit();
}, true);
// Alt+C: the comment field ("Write a comment…" is no stop for Tab).
app.modal.addEventListener('keydown', e => {
  if (e.code !== 'KeyC' || !e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
  if (!st.commentsTaskId || opened.reads) return;   // a new task has no comments yet, nor one the user only reads
  e.preventDefault(); e.stopPropagation();
  app.toComment();
}, true);
// F2: Edit | Preview of the notes, as in the editor (not the editor's,
// on its page).
app.modal.addEventListener('keydown', e => {
  if (e.key !== 'F2' || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
  e.preventDefault(); e.stopPropagation();
  app.toggleNotesPreview();
}, true);

// The task as the form has it, as a write takes it. assignee: what the
// Assignee field says (editAssignee), where the task can have one.
function formData(assignee) {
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
    ...(assigning() ? { assignee } : {}),
  };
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
  if (!task) app.forgetUploads(draft.newId);   // its files' links point to that id
  const typed = draft.typed, val = (id, v) => { document.getElementById(id + app.sfx).value = v; };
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
  if ('list' in typed) fillLists(task, typed.list);
  opened.autoInbox = draft.autoInbox;
  opened.sharedByEdit = draft.sharedByEdit;
  syncListNote();
  if ('assignee' in typed) setAssignee(typed.assignee || '');
  syncAssigneeField();
  syncTarget();
  app.syncDates('open');
  app.titleChanged();
  app.syncQuickPreview();
  showNotice(`What you typed in “${typed.title}” is back: it wasn’t saved yet.`);
}

// The fields of data that differ from what the dialog opened with. The
// repeat's three go together (the server reads them as one), and a
// private task's assignee with the list that shares it. A changed title or description says what it started from
// (was): the server refuses it when the task's is another text by now.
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

// Save stops at the List field: it shows, says why, and nothing is sent.
function refuseList(why) {
  app.showField('list', true);
  app.listSelect.setCustomValidity(why);
  app.listSelect.reportValidity();
}

app.form.addEventListener('submit', async e => {
  e.preventDefault();
  if (opened.reads) return;   // nothing to save
  // A name typed into Assignee that names no one: say so, save nothing.
  if (assigning() && editAssignee() === undefined) return refuseAssignee();
  // A file still uploading: Save waits, the dialog open, so the text it
  // saves has the file's link, not its placeholder. A second Save meanwhile
  // saves at once without the files still uploading (a notice names them);
  // Cancel meanwhile, or another opening, ends this one (a comment whose
  // save began is saved all the same).
  const waiting = opened;
  if (waiting.waits) { app.skipCommentUploads(); app.skipNotesUploads(); return; }
  waiting.waits = true;
  let commented = false;
  try {
    // A comment still in its field is saved with the task (after its files).
    commented = await app.saveComment();
    if (commented) await app.uploadsDone();
  } finally { waiting.waits = false; }
  if (!commented || opening() !== waiting) return;
  // Read again after the wait: a name typed meanwhile is the one saved.
  const assignee = assigning() ? editAssignee() : null;
  if (assignee === undefined) return refuseAssignee();
  const id = document.getElementById('task-edit-id' + app.sfx).value;
  const data = formData(assignee);
  if (app.batch() && !id) {
    // A line for someone else on a private list: as for one task (below),
    // nothing is sent until List names a shared list.
    if (app.batchNeeds(data.assignee).some(Boolean)) return refuseList('A task for someone else needs a shared list');
    const titles = app.batch(), created = opened.onCreated;
    opened.onCreated = null;
    app.modal.close();
    const made = await app.saveBatch(titles, data);
    created?.(made);
    return;
  }
  if (!id) app.takeShorthand(data);
  if (!data.title) { document.getElementById('task-edit-title' + app.sfx).focus(); return; }
  // A task for someone, still in the user's Inbox (or a private list): it
  // needs a shared list. New list… in the field makes one.
  if (data.assignee === people.me && app.isPrivateList(data.list || '')) data.assignee = null;   // yours as it is
  if (data.assignee && app.listSelect && app.isPrivateList(data.list || '')) return refuseList('A task for someone else needs a shared list');
  // A point on a page, still in the user's Inbox: nobody else would see it.
  if (!id && discussing() && app.listSelect && app.isPrivateList(data.list || '')) return refuseList('Choose a list the page’s readers see');
  const created = opened.onCreated, mine = opened;
  // A refused save (a text someone else changed meanwhile, a list that
  // won't do): the dialog comes back with what was typed still in it. Once
  // another dialog opened meanwhile, that one is left alone: what was typed
  // is kept for the task's next opening (drafts), and a notice says so.
  const draft = { key: mine.key, typed: formData(assignee), base: mine.data, autoInbox: mine.autoInbox, sharedByEdit: mine.sharedByEdit };
  const refused = () => {
    if (opened === mine) { mine.onCreated = created; app.modal.showModal(); return; }
    if (mine.key === null) return;   // nowhere to bring it back (not reached: several titles are made apart)
    drafts.set(draft.key, [...drafts.get(draft.key) || [], draft]);
    showNotice(`“${draft.typed.title}” wasn’t saved: what you typed comes back when you open it again.`);
  };
  if (id) {
    // Only what was changed here; nothing changed, nothing written.
    const changed = changedFields(data);
    mine.onCreated = null;
    app.modal.close();
    if (!Object.keys(changed).length) return;
    if (await app.updateTask(id, changed)) drafts.delete(id);
    else refused();
    return;
  }
  // A new task: refused or unanswered, it comes back as an existing one's
  // does, the editor's Make task still waiting for it (onCreated).
  const sent = app.withId(data);
  draft.newId = sent.id;
  mine.onCreated = null;
  app.modal.close();
  const task = await app.createTask(sent);
  if (!task) return refused();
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

// Won't do: the task is closed undone, what was typed in the modal dropped.
app.wontDoBtn.addEventListener('click', () => {
  const id = document.getElementById('task-edit-id' + app.sfx).value;
  if (!id) return;
  app.modal.close();
  app.markWontDo(id);
});

return { assigneeNow, namedNow, assignableHere, setAssignee, titleAssigns, syncAssigneeField, syncTarget, openEditModal, opening, lastOpening };
}
