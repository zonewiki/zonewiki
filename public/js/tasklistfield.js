// The List field of a task app's edit modal: the lists a task can go to, New
// list…, and the lines that say who sees the task there (syncTarget under a
// new task's title, syncListNote under the fields of one being edited). It
// asks for a shared list where the task needs one (askForList). Of the modal
// (js/taskedit.js) it asks only which opening it is for; it saves nothing.
import TasksCore from '../tasks-core.js';
import { html, putHtml } from './html.js';
import { listForField, people, showNotice } from './taskutil.js';

export function initTaskListField(app) {
// (Only where the user can assign: in a team.)
const assigneeInput = document.getElementById('task-edit-assignee' + app.sfx);

// A private task is its user's alone, and a task for someone else is
// shared work: with another name in Assignee the List field asks for a
// shared list (askForList): it is marked, a line says why (under the title
// of a new task, under the fields of one being edited), and only the lists
// the person named sees can be chosen in it. The field is the one place a
// list is chosen: the line offered the lists as buttons of its own until
// 2026-11, a second picker beside it. None is chosen for the user either:
// before that the List field moved to the last used one by itself, and a
// task went where nobody had looked. Save without one asks for it.
//
// A point on a page (the page's Discuss…: openEditModal's `about`, the page's
// title and the group whose page it is) is for the page's readers, so with
// users it asks for a list others see as a task for someone else does, and
// says so when more people see that list than see the page.
const discussing = () => !!app.lastOpening().about && document.body.dataset.team === '1';
const assignedNow = () => !!app.namedNow();

// whoSees: the list ref as an <option> says it, text alone: another space's
// than the main one's with who sees it, as New list…'s For does (WhoSeesText
// in go/internal/access/placewords.go), since a title may begin with a lock.
const whoSees = (ref, isPrivate) => {
  const { space } = TasksCore.listParts(ref);
  return app.listLabel(ref) + (!space || space === 'main' ? '' : isPrivate ? ': only you' : ': its members see it');
};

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
  const sel = app.listSelect, opened = app.lastOpening();
  if (!sel) return;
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
    const o = new Option(whoSees(l.ref, l.private), l.ref);
    o.disabled = l.private && shared;
    if (o.disabled) o.title = 'A shared task stays shared';
    if (o.disabled) o.dataset.off = '1';     // whatever the assignee (askForList)
    options.push(o);
  }
  // A list the page doesn't know (made or renamed since it got its lists):
  // named as the task names it, so the field neither says Inbox nor moves it.
  const unknown = !!task && !!ref && !app.listSet.has(ref);
  if (unknown) options.splice(1, 0, new Option(whoSees(ref, task.private), ref));
  options.push(new Option('New list…', NEW_LIST));
  sel.replaceChildren(...options);
  sel.value = unknown || app.listSet.has(ref) ? ref : '';
  opened.listWas = sel.value;
  app.showField('list', app.listChoices.length > 0 || unknown);
}
// The opening's List: the task's, or where a new one starts (opts.list, else
// the view's or the default list).
function startList(task, opts) {
  const opened = app.lastOpening();
  fillLists(task, task ? task.list || '' : opts && 'list' in opts ? opts.list || '' : app.newTaskList());
  syncListNote();
  // Nobody chose the Inbox of a new task that starts there.
  opened.autoInbox = !task && app.inboxPrivate && !!app.listSelect && app.listSelect.value === '';
}
// The opening's task was saved: the field offers what it can go to from where
// it is now, its choice as it stands.
function relist() {
  if (app.listSelect) fillLists(app.lastOpening().task, app.listSelect.value);
  app.syncAssigneeField();
  app.syncTarget();
}
// The list the edited task is going to where that is not where it is: a
// new task's (the Inbox, '', where the dialog has no list field), one the
// field changed; null where it stays (the notes' preview resolves its
// links from there: tasknotes.js).
app.listGoing = () => {
  const isNew = !document.getElementById('task-edit-id' + app.sfx).value;
  if (!app.listSelect) return isNew ? '' : null;
  return isNew || app.listSelect.value !== app.lastOpening().listAtOpen ? app.listSelect.value : null;
};
// Before the field's other listener: New list… is no list to sync to, so
// the field goes back to what it said and the name is asked for.
app.listSelect?.addEventListener('change', e => {
  const sel = app.listSelect, opened = app.lastOpening();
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
  const sel = app.listSelect, opened = app.lastOpening();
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
  dlg.addEventListener('close', () => { dlg.remove(); if (app.lastOpening().host.mayFocus()) sel.focus(); });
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
    const mine = app.opening();   // the edit dialog the list is asked for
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
    if (!dlg.open || app.opening() !== mine) {
      showNotice(`The list “${made.name || nameInput.value.trim()}” was made; no task was put in it.`);
      return;
    }
    fillLists(app.lastOpening().task, made.ref);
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
  const opened = app.lastOpening();
  if (!opened.privateWas || opened.sharedByEdit || app.editPrivate() || !assigneeInput || !people.users?.has(people.me)) return;
  opened.sharedByEdit = true;
  if (!app.assigneeNow()) app.setAssignee(people.me);
  app.syncAssigneeField();
}
// Names as a line says them: the first three, and how many others.
function namesOr(names) {
  return names.length > 3 ? `${names.slice(0, 3).join(', ')} and ${names.length - 3} others` : names.join(', ');
}
// A task moved to a list fewer people see: who loses it, and whose move it is.
const lostNote = lost => `${namesOr(lost)} will no longer see this task: fewer people see that list.`;
function syncListNote() {
  if (!app.listNote) return;
  const opened = app.lastOpening();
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
  const about = app.lastOpening().about;
  syncListNote();   // a task being edited says it under its fields
  if (!targetEl) return;
  const isNew = !document.getElementById('task-edit-id' + app.sfx).value && !app.batch();
  targetEl.hidden = !isNew;
  if (app.batch()) {
    // Several titles: each says its own, and List asks for a shared list
    // when one of them needs it.
    app.syncQuickPreview();
    askForList(app.batchNeeds(app.namedNow()).some(Boolean));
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
  else if (discussing() && about.group && app.listGroup(ref) !== about.group) {
    targetEl.textContent += app.listGroup(ref) ? ` Not the same people as see the page (the space ${about.groupTitle}).`
      : ` That is more people than see the page (the space ${about.groupTitle}).`;
  }
  askForList(needsList);
}
// What the line says while the task needs a shared list: for whom, when
// the name is a user's (a name half typed is "someone else").
function needsListText() {
  const who = app.namedNow();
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
  const who = app.namedNow(), user = people.users?.has(who);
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
  app.lastOpening().autoInbox = false;
  app.syncAssigneeField();
  app.syncMore();
  app.titleChanged();
  assignShared();
  app.listSelect.setCustomValidity('');
  syncListNote();
  syncTarget();
  app.syncQuickPreview();
});

// Save stops at the List field: it shows, says why, and nothing is sent.
function refuseList(why) {
  app.showField('list', true);
  app.listSelect.setCustomValidity(why);
  app.listSelect.reportValidity();
}

return { startList, fillLists, relist, syncListNote, syncTarget, refuseList, discussing };
}
