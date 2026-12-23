// A task app's menus and confirmations (tasks.js initTasksInstance): a
// card's ⋯ menu (every card action in one place, by tap too), a Plan
// header's menu of its due tasks, and the subtasks and deadline dialogs.
// What it uses of the app comes in app (its state in app.st).
import { copyText } from './util.js';
import { openDatePicker } from './datepicker.js';
import { attrs, html, putHtml } from './html.js';
import { dateOffset, formatDate, noticeFromResponse, people, plainTitle, shortDate, showNotice, subtaskCounts, todayStr } from './taskutil.js';

export function initTaskMenu(app) {
const { st } = app;

// Every card action in one place, reachable by tap — the hover buttons,
// double-click and keyboard shortcuts don't exist on a phone. Renders as a
// popover at the button on desktop and as a bottom sheet on narrow screens.

st.taskMenu = null;

function closeTaskMenu() {
  if (!st.taskMenu) return;
  st.taskMenu.backdrop.remove();
  st.taskMenu.el.remove();
  document.removeEventListener('keydown', st.taskMenu.onKey, true);
  st.taskMenu.anchor?.focus({ preventScroll: true });
  st.taskMenu = null;
}

// `at` ({x, y}, a right-click): the menu opens there instead of at the
// anchor (the ⋯ button). On a card of a multi-selection the menu acts on
// every selected task (runSelectionAction), as the selection bar does;
// `alone` (the panel's ⋯, js/taskpanel.js): on this one whatever is selected.
function openTaskMenu(id, anchor, at, alone) {
  closeTaskMenu();
  // Assign…: as the dialog's Assignee field, there only in a team with
  // someone else to give a task to (CanAssign in go/internal/web/tasksembed.go).
  const canAssign = !!document.getElementById('task-edit-assignee-field' + app.sfx);
  if (!alone && app.inSelection(id)) {
    if (!app.selectionWrites()) return;   // one of them the user only reads: nothing to do to all
    const allDone = st.tasks.filter(t => st.selectedIds.has(t.id)).every(t => t.closed_at);
    const items = grouped([
      [['tag', 'Tag…', '', 't'], ['list', 'Move to list…', '', 'm'], canAssign && ['assign', 'Assign…', '', 'a']],
      [!allDone && ['today', 'Start today', '', 'f'], app.anyPlanned() && ['unplan', 'Unplan', '', '0']],
      [['done', allDone ? 'Reopen' : 'Done', '', 'Space'], !allDone && ['wontdo', "Won't do", '', 'Del']],
    ]);
    showMenu(`${st.selectedIds.size} tasks`, items, action => app.runSelectionAction(action), anchor, at);
    return;
  }
  const task = st.tasks.find(t => t.id === id);
  if (!task) return;
  if (!app.writesTask(task)) {
    // A task the user only reads: to open, and its link.
    showMenu(plainTitle(task.title), [['edit', 'Open…', '', 'Enter'], '-', ['copylink', 'Copy link']],
      action => runTaskAction(task, action, anchor), anchor, at);
    return;
  }
  // A closed task can be deleted for good by who made it, or its space's
  // owners (a task of one's own, or one by no one: mayDeleteTask in
  // go/internal/wiki/tasks.go).
  // In a team (data-team), a shared task: follow it, to be told of its news without it
  // being yours (applyFollow in go/internal/wiki/tasks.go); in a list they follow, it is
  // followed with it.
  const follow = document.body.dataset.team === '1' && !task.private && !!people.me &&
    ((task.followers || []).includes(people.me) || people.listSince(task) ? ['unfollow', 'Unfollow'] : ['follow', 'Follow']);
  // Tell…: a shared task's comment field, opened with @ typed, so that who
  // is named there is told (Mentions in docs/spec/tasks.md). Not a viewer's:
  // a viewer writes no comment.
  const tell = document.body.dataset.team === '1' && !task.private && !!people.me && !document.body.dataset.viewer &&
    ['tell', 'Tell…'];
  const mayDelete = app.ownsSpaceOf(task) ||
    task.private || !task.created_by || task.created_by === people.me;
  // Groups, the same ones in the same order on every task, so a row is
  // found by its place: Edit… first, then its time (when it starts, one
  // row, when it is due, this occurrence skipped), where it is and whose,
  // what ends it, and its link last.
  const open = !task.closed_at;
  const items = grouped([
    [['edit', 'Edit…', '', 'Enter']],
    [
      open && { row: 'Start', items: [
        ['today', 'Today', 'Start today', 'f'],
        ['tomorrow', 'Tomorrow', 'Start tomorrow', 'F'],
        ['pick', 'Pick…', 'Pick start date…'],
        task.start_date && ['unplan', 'Unplan', 'Unplan', '0'],
      ].filter(Boolean) },
      open && ['due', 'Due date…'],
      open && task.recurrence && ['skip', 'Skip this occurrence'],
    ],
    [
      open && ['importance', 'Importance…', '', 'i'],
      open && ['list', 'Move to list…', '', 'm'],
      // Who has it (a private one is its user's, and goes to someone
      // else with a shared list).
      open && canAssign && ['assign', 'Assign…', '', 'a'],
      follow,
    ],
    open ? [
      ['wontdo', "Won't do", '', 'Del'],
    ] : [
      ['reopen', 'Reopen'],
      mayDelete && ['delete', 'Delete for good…'],
    ],
    [tell, ['copylink', 'Copy link']],
  ]);
  showMenu(plainTitle(task.title), items, action => runTaskAction(task, action, anchor), anchor, at);
}

// A Plan header's "N due" (a day), "N overdue" (Unplanned) or "N carried"
// (Today): those tasks as a menu (a bottom sheet on phones); picking one
// selects its card, wherever it sits on the board, unfolding its section.
function headerTasksMenu(btn) {
  const section = app.boardBuckets(app.filterTasks()).find(s => s.key === btn.dataset.headerTasks);
  const which = btn.dataset.headerList || 'due';
  const list = section?.[which] || [];
  if (!list.length) return;
  const items = list.map(t => [t.id, plainTitle(t.title)]);
  const title = { due: `Due ${section.label}`, overdue: 'Overdue', carried: 'Carried over' }[which];
  showMenu(title, items, id => app.leaveFor(() => { app.unfoldFor(id); app.chooseTask(id); }, id), btn);
}

// A menu's rows from its groups: what is not there dropped, a separator
// ('-') between the groups that are left.
function grouped(groups) {
  return groups.map(g => g.filter(Boolean)).filter(g => g.length)
    .flatMap((g, i) => i ? ['-', ...g] : g);
}

// The menu itself: `items` are [action, label, class?, key?] (key: the
// keyboard shortcut that does the same, shown beside the label where there
// is a keyboard), '-' for a line between two groups, or { row, items } for
// several small buttons on one line under one label ([action, label, name,
// key?, on?]: name is the button's full name, "Start today" for Today; on,
// where given, marks the one chosen, aria-pressed).
// Labels and names are text. `run(action)`.
function showMenu(title, items, run, anchor, at) {
  const backdrop = document.createElement('div');
  backdrop.className = 'task-menu-backdrop';
  const el = document.createElement('div');
  el.className = 'task-menu';
  el.setAttribute('role', 'menu');
  putHtml(el, html`<div class="task-menu-title">${title}</div>${items.map(item => {
    if (item === '-') return html`<hr class="task-menu-sep">`;
    if (item.row) {
      const buttons = item.items.map(([key, label, name, hint, on]) =>
        html`<button type="button" role="menuitem" data-action="${key}" aria-label="${name}" title="${name + (hint ? ` (${hint})` : '')}"${attrs({ 'aria-pressed': on == null ? null : String(on) })}>${label}</button>`);
      return html`<div class="task-menu-row" role="group" aria-label="${item.row}"><span class="task-menu-row-label">${item.row}</span>${buttons}</div>`;
    }
    const [key, label, cls, hint] = item;
    return html`<button type="button" role="menuitem" data-action="${key}"${attrs({ class: cls || null, 'data-key': hint || null })}>${label}</button>`;
  })}`);
  document.body.append(backdrop, el);

  // Desktop popover: under the button, right-aligned, flipped up if needed.
  // (The narrow-screen bottom sheet is pure CSS and ignores these.)
  const r = at ? { top: at.y, bottom: at.y, right: at.x } : anchor.getBoundingClientRect();
  const m = el.getBoundingClientRect();
  const top = r.bottom + 4 + m.height > window.innerHeight ? r.top - 4 - m.height : r.bottom + 4;
  el.style.top = `${Math.max(4, top)}px`;
  const left = at ? at.x : r.right - m.width;
  el.style.left = `${Math.max(4, Math.min(left, window.innerWidth - m.width - 4))}px`;

  const onKey = e => {
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeTaskMenu(); }
    else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      // Down and up go from line to line (a row of buttons is one line, entered at its first).
      e.preventDefault(); e.stopPropagation();
      const lines = [...el.querySelectorAll(':scope > button, :scope > .task-menu-row')];
      const i = lines.indexOf(document.activeElement.closest('.task-menu-row') || document.activeElement);
      const next = lines[(i + (e.key === 'ArrowDown' ? 1 : -1) + lines.length) % lines.length];
      (next.matches('button') ? next : next.querySelector('button')).focus();
    } else if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
      // Right and left along a row of buttons.
      const row = document.activeElement.closest('.task-menu-row');
      if (!row || !el.contains(row)) return;
      e.preventDefault(); e.stopPropagation();
      const btns = [...row.querySelectorAll('button')];
      const i = btns.indexOf(document.activeElement);
      btns[(i + (e.key === 'ArrowRight' ? 1 : -1) + btns.length) % btns.length].focus();
    }
  };
  document.addEventListener('keydown', onKey, true);
  backdrop.addEventListener('click', closeTaskMenu);
  st.taskMenu = { el, backdrop, anchor, onKey };
  el.querySelector('button')?.focus({ preventScroll: true });

  el.addEventListener('click', e => {
    const action = e.target.closest('[data-action]')?.dataset.action;
    if (!action) return;
    closeTaskMenu();
    run(action);
  });
}

function runTaskAction(task, action, anchor) {
  const id = task.id;
  switch (action) {
    case 'edit':     app.openEditModal(id); break;
    case 'tell':     app.openEditModal(id, { tell: true }); break;
    case 'today':    app.startOn([id], dateOffset(0)); break;
    case 'tomorrow': app.startOn([id], dateOffset(1)); break;
    case 'unplan':   app.startOn([id], null); break;
    case 'pick':
      openDatePicker(task.start_date || '', d => d !== undefined && app.startOn([id], d), anchor, todayStr());
      break;
    case 'due':
      // The picker the card's ⏰ opens, which shows on a card without a due date only under the pointer.
      openDatePicker(task.due_date || '', d => d !== undefined && app.updateTask(id, { due_date: d }), anchor, todayStr());
      break;
    case 'skip':     app.skipOccurrence(id); break;
    case 'importance': {
      // A second menu in the first one's place: the three levels, the task's own ticked.
      const now = task.importance || 'normal';
      showMenu('Importance', [['high', 'High'], ['normal', 'Normal'], ['low', 'Low']]
        .map(([level, label]) => [level, label + (level === now ? ' ✓' : '')]),
      level => app.setImportance([id], level), anchor);
      break;
    }
    case 'list':     app.openBulkListModal([id]); break;
    case 'assign':   app.openBulkAssignModal([id]); break;
    case 'follow': case 'unfollow': app.setFollow(id, action === 'follow'); break;
    case 'wontdo':   app.markWontDo(id); break;
    case 'reopen':
      app.updateTask(id, { completed: false });
      app.showUndo('Task reopened', () => app.completeTasks([id], true));
      break;
    case 'delete':
      // No undo: it asks first. The task leaves its file; git keeps what it was.
      if (!confirm(`Delete “${plainTitle(task.title)}” for good? It can't be brought back here.`)) break;
      fetch(`/api/tasks/${id}`, { method: 'DELETE' }).then(async res => {
        if (!res.ok) return showNotice(await noticeFromResponse(res));
        showNotice('Task deleted');
        app.afterBatchWrite();
      }).catch(() => showNotice('Could not delete the task'));
      break;
    case 'copylink':
      copyText(location.origin + taskHref(task)).then(ok => showNotice(ok ? 'Link copied' : 'Could not copy the link'));
      break;
  }
}

// The link that opens this task in the tasks (render.task_link): an open
// one on Open, a done one on Closed (its archive's year when earlier),
// in its list when it has one.
function taskHref(task) {
  const params = new URLSearchParams({ task: task.id, view: task.closed_at ? 'closed' : 'open' });
  const list = app.taskList(task);
  if (list) params.set('list', list);
  if (task.closed_at && st.closedYear) params.set('year', st.closedYear);
  return `/tasks?${params}`;
}

async function postReorder(body) {
  // The moves, which the server places in the order it has now: a list's
  // order is everyone's, and My tasks' the user's own on every device, so a
  // view that is stale here never puts its old order back. My tasks' is
  // kept as theirs (mine): no task is written.
  if (app.ownsOrder) app.setOwnOrder(body.order || []);
  body = { moves: body.moves || [], ...(app.ownsOrder ? { mine: true } : {}) };
  await fetch('/api/tasks/reorder', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  app.refreshOtherInstances(app.instanceId);
}

// A start date after the task's deadline: the task would start after it is
// due, usually a slip, so it asks whether the deadline moves along.
function confirmDeadlineMove(task, day) {
  const when = d => ({ Today: 'today', Tomorrow: 'tomorrow', Yesterday: 'yesterday' })[formatDate(d)] || shortDate(d);
  app.deadlineTextEl.textContent =
    `“${plainTitle(task.title)}” is due ${when(task.due_date)}. Starting it ${when(day)} moves the deadline to that day too.`;
  return confirmModal(app.deadlineModal,
    document.getElementById('task-deadline-confirm' + app.sfx),
    document.getElementById('task-deadline-cancel' + app.sfx));
}

// Completing a task whose subtasks (checklist items in its notes) are not
// all ticked: usually a slip, so it asks. True at once when none of `tasks`
// (open ones count) has an open subtask.
// A task moved to another space (a drop, the move dialog, the edit dialog):
// the server's question, who will see it and who no longer will, put as
// text (askedWrite in taskutil.js); true for its yes.
function confirmMove(question) {
  document.getElementById('task-share-text' + app.sfx).textContent = question;
  return confirmModal(document.getElementById('task-share-modal' + app.sfx),
    document.getElementById('task-share-confirm' + app.sfx),
    document.getElementById('task-share-cancel' + app.sfx));
}

function confirmOpenSubtasks(tasks) {
  const open = t => { const c = subtaskCounts(t.description); return c.total - c.done; };
  const withOpen = tasks.filter(t => t && !t.closed_at && open(t) > 0);
  if (!withOpen.length) return Promise.resolve(true);
  const n = open(withOpen[0]);
  document.getElementById('task-subtasks-text' + app.sfx).textContent = tasks.length === 1
    ? `“${plainTitle(withOpen[0].title)}” has ${n} open subtask${n === 1 ? '' : 's'}.`
    : `${withOpen.length} of these ${tasks.length} tasks have open subtasks.`;
  return confirmModal(document.getElementById('task-subtasks-modal' + app.sfx),
    document.getElementById('task-subtasks-confirm' + app.sfx),
    document.getElementById('task-subtasks-cancel' + app.sfx));
}

// Show a confirmation <dialog>; resolves true for OK, false for Cancel/Esc.
function confirmModal(dialog, okBtn, cancelBtn) {
  return new Promise(resolve => {
    dialog.showModal();
    let resolved = false;
    const finish = ok => {
      if (resolved) return;
      resolved = true;
      okBtn.removeEventListener('click', onOk);
      cancelBtn.removeEventListener('click', onCancel);
      dialog.removeEventListener('close', onClose);
      dialog.close();
      // Focus left on a button of the closed dialog would swallow the task
      // app's keys (Space, j/k …).
      if (dialog.contains(document.activeElement)) document.activeElement.blur();
      resolve(ok);
    };
    const onOk     = () => finish(true);
    const onCancel = () => finish(false);
    // Esc closed it. A close event comes after its close(), as a task of
    // its own: the one of an earlier answer may arrive only now, with the
    // dialog open again, and is not this question's.
    const onClose  = () => { if (!dialog.open) finish(false); };
    okBtn.addEventListener('click', onOk);
    cancelBtn.addEventListener('click', onCancel);
    dialog.addEventListener('close', onClose);
  });
}

return { openTaskMenu, headerTasksMenu, showMenu, postReorder, confirmDeadlineMove, confirmOpenSubtasks, confirmMove };
}
