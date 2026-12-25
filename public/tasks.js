// ── Zonewiki Task App ────────────────────────────────────────────────────────────
// An ES module; zonewiki.js imports it on every page. initTaskApps() starts each
// task app (.tasks-app) on the page, and one added later (the hidden tasks
// that a new task from any page loads, actions.js).
//
// A task app is put together here (initTasksInstance): its elements, the
// state its parts share (app.st), what the embed and the address say it
// shows, and the list's own listeners. What it does is in its parts,
// js/task*.js, each an initTask…(app) that is handed `app`, uses the others
// through it (app.render(), app.updateTask(…)) and returns its own functions,
// which are added to `app`. In the order below: a part's top-level code runs
// when it is started, so one that calls another while starting comes after
// it. tests/test_task_app_wiring.py checks that every app.name a part uses
// is one that is put there, and by one place only.

import TasksCore from './tasks-core.js';
import { cleanList } from './js/mdtext.js';
import { linkAutocomplete } from './js/completion.js';
import { whyNot } from './js/pagewrite.js';
import { pasteUrlAsLink, sendJson } from './js/util.js';
import { sharingOn } from './js/actions.js';
import { HIDDEN_LIST, listHidden as hiddenAmong, listUnnamed as unnamedAmong, people } from './js/taskutil.js';
import { openDatePicker } from './js/datepicker.js';
import { forgetInitialTasks, initTaskData } from './js/taskdata.js';
import { initTaskView } from './js/taskview.js';
import { initTaskOrder } from './js/taskorder.js';
import { initTaskChips } from './js/taskchips.js';
import { initTaskTabs } from './js/tasktabs.js';
import { initTaskKeys } from './js/taskkeys.js';
import { initTaskRender } from './js/taskrender.js';
import { initTaskNotes } from './js/tasknotes.js';
import { initTaskComments } from './js/taskcomments.js';
import { initTaskDates } from './js/taskdates.js';
import { initTaskQuick } from './js/taskquick.js';
import { initTaskFields } from './js/taskfields.js';
import { initTaskListField } from './js/tasklistfield.js';
import { initTaskEdit } from './js/taskedit.js';
import { initTaskDialog } from './js/taskdialog.js';
import { initTaskMerge } from './js/taskmerge.js';
import { initTaskPanel } from './js/taskpanel.js';
import { initTaskSelect } from './js/taskselect.js';
import { initTaskMenu } from './js/taskmenu.js';
import { initTaskDnd } from './js/taskdnd.js';
import { initTaskTouch } from './js/tasktouch.js';
import { initTaskSettings } from './js/tasksettings.js';
import { initTabEdit } from './js/taskeditabs.js';
import { initTaskFit } from './js/taskfit.js';
import { initTaskRows } from './js/taskrows.js';
import { dateOffset, DATES, formatDate, showNotice, startsAfterDeadline, todayStr } from './js/taskutil.js';
import { renderTexts, textsOf } from './js/tasktexts.js';

// Pure task logic lives in tasks-core.js.
const { parseFilter, tasksInView, tagParamToQuery } = TasksCore;


// Track which instance owns keyboard focus (only one at a time)
let activeTasksInstance = null;

// Registry of initialized instances. Each embed on the page holds its own
// task array, so after a write in one embed the others would show stale data
// until reload. Every instance registers a `refresh` callback here; a write
// in one instance refreshes the rest.
const tasksInstances = [];
function refreshOtherInstances(exceptId) {
  tasksInstances.forEach(inst => { if (inst.id !== exceptId) inst.refresh(); });
}

// A task list page can stay open for days (phones keep their tabs). Coming back
// to it — the tab shown again, or the page restored from the back/forward
// cache — reloads every embed, so tasks changed elsewhere appear and the
// day sections are computed for today, not the day the page was loaded.
function refreshStaleInstances() {
  tasksInstances.forEach(inst => inst.refreshIfIdle());
}
document.addEventListener('visibilitychange', () => { if (!document.hidden) refreshStaleInstances(); });
// Someone else changed a task (js/chrome.js asks every minute): the lists
// show it without the tab having been away. A long list of every task (All
// tasks or a tag's view, of a team) at most every EVERY_MS: there some task
// changes every minute, and such a list is all of them, loaded again each
// time.
const EVERY_MS = 5 * 60 * 1000;
document.addEventListener('zone:tasks-changed', () => {
  tasksInstances.forEach(inst => {
    const wait = inst.holdsEvery() ? inst.loadedAt() + EVERY_MS - Date.now() : 0;
    if (wait <= 0) inst.refreshIfIdle();
    // Told once (the page then has the server's word): it loads when its time has come.
    else if (!inst.later) inst.later = setTimeout(() => { inst.later = null; inst.refreshIfIdle(); }, wait);
  });
});
window.addEventListener('pageshow', e => { if (e.persisted) refreshStaleInstances(); });

// The edit modal of the last task app started: the editor's Make task and a
// new task from any page open it (`openEditModal`'s arguments).
let openEdit = null;
export function openTasksEdit(taskId, opts) {
  return openEdit?.(taskId, opts);
}

// The edit modal of a task, in the task app of the page that holds it (a
// page's Linked tasks open theirs where they are: js/discuss.js). False
// when none does.
export function openTaskIn(taskId) {
  const inst = tasksInstances.find(i => i.has(taskId));
  if (!inst) return false;
  inst.openEdit(taskId);
  return true;
}

// Start every task list app on the page that hasn't started yet (marked
// data-ready once it has). Returns how many it started.
export function initTaskApps() {
  const apps = [...document.querySelectorAll('.tasks-app:not([data-ready])')];
  apps.forEach(appEl => {
    initTasksInstance(appEl);
    appEl.dataset.ready = '1';
  });
  // The tasks the page came with were for these.
  forgetInitialTasks();
  // Default: a lone instance is active
  if (!activeTasksInstance && tasksInstances.length === 1) activeTasksInstance = tasksInstances[0].id;
  return apps.length;
}

function initTasksInstance(appEl) {
const sfx = appEl.dataset.instance && appEl.dataset.instance !== '0'
  ? '-' + appEl.dataset.instance : '';
const instanceId = appEl.dataset.instance || '0';
// The app's state its modules share (js/task*.js), as st.name; what
// only one part of it uses stays a variable there.
const st = {};

const listEl = document.getElementById('tasks-list' + sfx);
const tabsEl = document.getElementById('tasks-tabs' + sfx);
const addBtn = document.getElementById('task-add-btn' + sfx);
const sortSel = document.getElementById('task-sort' + sfx);
const cutEl = document.getElementById('task-cut' + sfx);
const filterSearch = document.getElementById('task-filter-search' + sfx);
const closedLink = document.getElementById('task-closed-link' + sfx);
const modal = document.getElementById('task-edit-modal' + sfx);
const form = document.getElementById('task-edit-form' + sfx);
const cancelBtn = document.getElementById('task-edit-cancel' + sfx);
const wontDoBtn = document.getElementById('task-edit-wontdo' + sfx);
const recTypeSelect = document.getElementById('task-edit-rec-type' + sfx);
const keepCb = document.getElementById('task-edit-keep' + sfx);
// The list the task is in (a private list's tasks are the user's alone),
// and the line that says who sees it.
const listSelect = document.getElementById('task-edit-list' + sfx);
const listNote = document.getElementById('task-edit-list-note' + sfx);
const deadlineModal = document.getElementById('task-deadline-modal' + sfx);
const deadlineTextEl = document.getElementById('task-deadline-text' + sfx);
const selBar = document.getElementById('task-selbar' + sfx);
// Hidden on the editor page, which only uses its edit modal (Make task).
const headless = appEl.dataset.headless === '1';

if (!listEl) return;

// What the app's modules (js/task*.js) use of it: its elements and
// functions, and as getters what is set further down or changes.
const app = {
  st, appEl,
  listEl, sfx, instanceId, cancelBtn, deadlineModal, deadlineTextEl, selBar, tasksInstances,
  addBtn, modal, form, wontDoBtn, recTypeSelect, keepCb, listSelect, listNote,

  // its functions
  boardDivider, clearBoardDropOver, dropOnBucket, dropWrite, planOnDay,
  taskList, openOrder,
  filterTasks, boardBuckets,
  refreshOtherInstances, listTooltip, listMembers, listGroup, assignableIn, widens, narrows, ownsSpaceOf, writesTask, selectionWrites, inScope, listName, listHidden, listUnnamed, listLabel, unaskedLabel, masked, unmasked, byListLabel, spaceTitleOf, editPrivate, newTaskList, pendingList,

  flashTask,

  forgetSession,
  scopeQuery, headless,
  sortSel, cutEl,
  filterSearch,
  tabsEl, closedLink, saveActiveTab,
  // what is set further down, or changes
  get activeTasksInstance() { return activeTasksInstance; },
  get listSet() { return listSet; },
  get initKeep() { return initKeep; },
  get privateLists() { return privateLists; },
  get listChoices() { return listChoices; },
  get titleInput() { return titleInput; },
  get descTextarea() { return descTextarea; },
  // WIP limit: Plan flags a day at >= LIMIT tasks, the shown tab's, on
  // Open Open's own (a filter tab warns at its own too: taskrender.js);
  // null none.
  get LIMIT() { return app.st.tab ? app.st.tab.limit : app.openLimit; },
  get tabLabel() { return tabLabel; },
  get thisYear() { return thisYear; },
  get initList() { return initList; },
  get listHome() { return listHome; },
  get inboxView() { return inboxView; },
  get inboxPrivate() { return inboxPrivate; },
  get initMine() { return initMine; },
  get sourceKey() { return sourceKey; },
  get initUpdates() { return initUpdates; },
  newsOf,
  isPrivateList,
  get ownsOrder() { return !!initMine; },
  own, setOwnOrder,
};

st.tasks = [];
st.closedLoaded = false;   // the closed tasks are among st.tasks
st.activeView = 'open';   // how the tab shown draws its tasks: 'open', 'plan', 'closed' (tasktabs.js)
st.tab = null;             // the filter tab shown (tasktabs.js tabs: the Open tab's tasks filtered), null Open
st.draggedId = null;
st.selectedId  = null;
st.selectedIds = new Set();
st.anchorId    = null;
// Selection mode (⋯ → Select; meant for touch, which has no Shift or Ctrl):
// a tap or click on a card adds or drops it, nothing else on the card reacts.
st.selectMode  = false;
st.closedLimit = 50;
st.drawAll = new Set();    // the long sections shown whole (taskrender.js windowed)
st.mustDraw = new Set();   // tasks that have to be drawn: a link's, a new one
st.pendingUndo = null;   // what Undo (the toast's button, Ctrl+Z) would run
// The tasks ticked off in this view, each as it was (id → the task before
// the tick): done at once on the server, and shown struck through in their
// place until the view shows something else or a while has passed
// (js/taskdata.js Ticked tasks).
st.ticked = new Map();

// Plan day board: dragging a task onto a day section sets its start_date;
// dropping on "Unplanned" clears it. These list-level
// listeners are attached once and no-op outside the board view. Per-item
// dragstart is (re)wired each render by setupBoardDragAndDrop().
function boardDivider(el) {
  let li = el.closest && el.closest('li');
  while (li && !li.classList.contains('board-day-divider')) li = li.previousElementSibling;
  return li;
}
function clearBoardDropOver() {
  listEl.querySelectorAll('.board-drop-over').forEach(el => el.classList.remove('board-drop-over'));
}
listEl.addEventListener('dragover', e => {
  if (st.activeView !== 'plan' || !st.draggedId) return;
  const div = boardDivider(e.target);
  if (!div || !div.dataset.dropBucket) return;  // non-droppable section
  if (refusesDrop(st.tasks.find(t => t.id === st.draggedId), div)) return;   // not this task
  e.preventDefault();
  if (!div.classList.contains('board-drop-over')) { clearBoardDropOver(); div.classList.add('board-drop-over'); }
});
listEl.addEventListener('drop', e => {
  if (st.activeView !== 'plan' || !st.draggedId) return;
  const div = boardDivider(e.target);
  if (!div || !div.dataset.dropBucket) return;
  e.preventDefault();
  dropOnBucket(st.draggedId, div);
});
// What a section stands for other than a day (By person, By list): the
// user a drop there assigns the task to ('' no one), the list it moves it
// to ('' the Inbox); undefined on the board by day.
const dropPerson = div => div.dataset.dropPerson;
const dropList = div => unmasked(div.dataset.dropList);
// Why the section doesn't take the task, '' when it does: a private task
// is its user's (never no one's), and a shared task stays shared.
function refusesDrop(task, div) {
  if (!task) return '';
  if (dropPerson(div) === '' && task.private) return 'A private task is yours: only a shared task can be no one’s';
  if (dropList(div) !== undefined && !task.private && isPrivateList(dropList(div))) return 'A shared task stays shared';
  return '';
}
// Write what a drop on the section means for the task: a day starts it
// there, a person's section assigns it, a list's moves it (a private task
// into a shared list only after asking: everyone sees it from then on).
// Whether it was written.
async function dropWrite(id, div) {
  const task = st.tasks.find(t => t.id === id);
  if (!task) return false;
  const why = refusesDrop(task, div);
  if (why) { showNotice(why); return false; }
  if (dropPerson(div) !== undefined) {
    if (!task.private) return app.assignTasks([task], dropPerson(div));
    // A private task is its user's: for someone else it needs a shared
    // list, which the move dialog asks for (and then writes both).
    if (dropPerson(div) !== people.me) app.openBulkListModal([id], { giveTo: dropPerson(div) });
    return dropPerson(div) === people.me;
  }
  if (dropList(div) !== undefined) {
    const ref = dropList(div), toPrivate = isPrivateList(ref);
    return app.moveTasks([task], ref, toPrivate, false);   // to another space asked first
  }
  return app.startOn([id], div.dataset.dropDay);
}
// Move a task to a board section: a day sets its start date, Unplanned
// clears it, and Later asks for a date; a person's section assigns it, a
// list's moves it there (dropWrite). A drop on the task's own section
// does nothing, except on Later, where it picks another later date, and a
// carried-over task's on Today, which starts it today: committing to it
// again.
function dropOnBucket(id, div) {
  clearBoardDropOver();
  const el = listEl.querySelector(`.task-item[data-id="${CSS.escape(id)}"]`);
  const task = st.tasks.find(t => t.id === id);
  const recommit = div.dataset.dropDay === todayStr() && task && TasksCore.isCarried(task, todayStr());
  if (el && boardDivider(el) === div && div.dataset.dropBucket !== 'later' && !recommit) return;
  if (dropPerson(div) !== undefined || dropList(div) !== undefined) dropWrite(id, div);
  else if (div.dataset.dropBucket === 'unplanned') app.startOn([id], null);
  else if (div.dataset.dropBucket === 'later') {
    // "Later" is a range, not a day — ask which date (min: beyond this week).
    openDatePicker('', d => { if (d) app.startOn([id], d); }, div, dateOffset(7));
  }
  else if (div.dataset.dropDay) app.startOn([id], div.dataset.dropDay);
}

// Returns whether the task now starts on `day`.
async function planOnDay(id, day) {
  const task = st.tasks.find(t => t.id === id);
  if (!task || !startsAfterDeadline(task, day)) return updateTask(id, { start_date: day });
  if (!await confirmDeadlineMove(task, day)) return null;
  return await app.withUndo(`Starts and due ${formatDate(day)}`, () => updateTask(id, { start_date: day, due_date: day }), app.undoWrite) && true;
}

// A checkbox in a card's notes ("- [ ] milk"), as on a page: ticking it
// saves the notes with the date it was ticked (POST …/toggle-check: the
// box by its place and its key among the notes shown), with an undo toast.
// Each save says the state wanted (on), so one without an answer can be made
// again. Saves are chained, so an undo never overtakes the tick it reverts.
// Whether it was saved; undefined where the notes changed since (409): that
// can't be made again, so the tasks are read anew.
/** @type {Promise<boolean|void>} */
let noteCheckQueue = Promise.resolve();
function saveNoteCheck(id, box, on) {
  noteCheckQueue = noteCheckQueue.then(async () => {
    const res = await sendJson(`/api/tasks/${encodeURIComponent(id)}/toggle-check`, { ...box, on }).catch(() => null);
    if (!res?.ok) {
      const failed = 'Could not save the checkbox';
      showNotice(res ? await whyNot(res, failed) : failed);
      render();
      if (res?.status !== 409) return false;
      await refresh().catch(() => {});
      return undefined;
    }
    const updated = await res.json();
    await renderTexts(textsOf([updated]));
    const i = st.tasks.findIndex(t => t.id === id);
    if (i !== -1) st.tasks[i] = own(updated);
    render();
    refreshOtherInstances(instanceId);
    return true;
  });
  return noteCheckQueue;
}
listEl.addEventListener('change', e => {
  const cb = e.target.closest('.task-desc .task-list-item-checkbox');
  const item = cb?.closest('.task-item');
  if (!item) return;
  const id = item.dataset.id;
  const idx = [...item.querySelectorAll('.task-desc .task-list-item-checkbox')].indexOf(cb);
  const box = { idx, key: cb.closest('.task-desc').dataset.taskKeys?.split(',')[idx] ?? '' };
  const text = (cb.closest('li')?.textContent || '').trim().split('\n')[0];
  const label = text.length > 40 ? text.slice(0, 39) + '…' : text;
  const on = cb.checked;
  app.withUndo(`${on ? 'Checked' : 'Unchecked'} “${label}”`, () => saveNoteCheck(id, box, on), () => saveNoteCheck(id, box, !on));
});

// Touch: the first tap on a card selects it (and expands it),
// a tap on the selected card opens the editor (double-click, the
// desktop gesture, is unreliable on phones). Mouse clicks keep selecting.
st.lastPointerType = 'mouse';
// Whether the press started on the one selected card: the compat mousedown
// that touch fires before the click selects it, so the click can't tell.
let pressedSelected = false;
let pressedAt = { x: 0, y: 0 };
listEl.addEventListener('pointerdown', e => {
  pressedAt = { x: e.clientX, y: e.clientY };
  st.lastPointerType = e.pointerType;
  const pressed = e.target.closest('.task-item');
  pressedSelected = !!pressed && st.selectedIds.size === 1 && st.selectedId === pressed.dataset.id;
  // Under a finger a card is not natively draggable: phone browsers (Chrome
  // on Android, iOS Safari) start their own HTML5 drag on a long press, which
  // cancels the touch drag below mid-gesture, so the first drop was lost.
  // A mouse press turns it back on (hybrid devices).
  // A press on a control of the card (its box, a box in its notes, a
  // button) is that control's, never a drag: a hand that moves a few pixels
  // while it presses would otherwise carry the card off (and lose the tick).
  const card = e.target.closest('.task-item[data-drag]');
  if (card) card.draggable = e.pointerType !== 'touch' && !e.target.closest('input, button, label');
}, true);
// A mouse button held down on the list (st.pressed): until it comes up
// nothing moves under the pointer (busy(), finishCollapse in
// js/taskview.js), since the browser turns a press that moved a few pixels
// into a drag, and drops the card on whatever has slid under the pointer by
// then. It ends with the button (mouseup), with the drag the press became
// (dragend, js/taskdnd.js: a drag has no mouseup), and with the first move
// that has no button down or the window left (a mouseup that never came:
// let go outside the window, or eaten by the browser's own menu).
st.pressed = false;
const endPress = () => {
  if (!st.pressed) return;
  st.pressed = false;
  app.follow();
};
listEl.addEventListener('mousedown', e => {
  if (e.button === 0 && st.lastPointerType !== 'touch') st.pressed = true;
}, true);
document.addEventListener('mouseup', endPress, true);
document.addEventListener('mousemove', e => { if (!(e.buttons & 1)) endPress(); }, true);
window.addEventListener('blur', endPress);
listEl.addEventListener('click', e => {
  const yearBtn = e.target.closest('[data-closed-year]');
  if (yearBtn) setClosedYear(yearBtn.dataset.closedYear);
  const listBtn = e.target.closest('[data-header-tasks]');
  if (listBtn) { headerTasksMenu(listBtn); return; }
  const fold = e.target.closest('[data-fold]');
  if (fold) toggleFold(unmasked(fold.dataset.fold));
});
// Selection mode: a tap or click anywhere on a card (its checkbox, a link,
// a date chip too) adds or drops the card, and does nothing else.
listEl.addEventListener('click', e => {
  if (!st.selectMode) return;
  const card = e.target.closest('.task-item');
  if (!card) return;
  e.preventDefault();
  e.stopPropagation();
  toggleSelection(card.dataset.id);
}, true);
// A press or click on a card's tag that is the tag's, not the card's: with the
// mouse a plain one (Shift and Ctrl select cards), by touch one on the
// selected card, as on the card's list (below).
app.onTag = e => e.button === 0 && !!e.target.closest('.task-tag-filter') &&
  (st.lastPointerType === 'touch' ? pressedSelected : !(e.shiftKey || e.ctrlKey || e.metaKey));
// It filters the list, which moves the cards: the second click of a double
// one would land on whatever is under the pointer then, and does nothing.
let tagClicked = false;
for (const type of ['mousedown', 'click', 'dblclick']) {
  listEl.addEventListener(type, e => {
    if (e.detail < 2) tagClicked = false;
    else if (tagClicked) { e.preventDefault(); e.stopPropagation(); }
  }, true);
}
listEl.addEventListener('click', e => {
  if (!app.onTag(e)) return;
  // The mouse moved along the tag, as when selecting text: no click. (One by
  // script, as assistive technology's, has no place: detail 0.)
  if (e.detail && st.lastPointerType !== 'touch' && Math.hypot(e.clientX - pressedAt.x, e.clientY - pressedAt.y) > 4) return;
  tagClicked = true;
  app.filterByTag(e.target.closest('.task-tag-filter').dataset.tag);
});
listEl.addEventListener('click', e => {
  if (st.lastPointerType !== 'touch' || app.onTag(e)) return;
  const card = e.target.closest('.task-item');
  // The card's list is a link, in the line a thumb taps to select: it is
  // followed on the selected card, and selects any other, as the title does.
  const listLink = !!card && !pressedSelected && e.target.closest('a.task-tag-list');
  if (listLink) e.preventDefault();
  // A figure in the notes or comments opens enlarged (js/enlarge.js).
  else if (!card || e.target.closest('input, button, a, label, .task-clickable-date, .enlargeable')) return;
  const id = card.dataset.id;
  if (pressedSelected) { openEditModal(id); return; }
  app.chooseTask(id, () => expandSelected(id));
});

Object.assign(app, initTaskTouch(app));

// Claim keyboard focus when user interacts with this instance
// (A page with several task lists shows the selection bar of the active one.)
function claimInstance() {
  if (activeTasksInstance === instanceId) return;
  activeTasksInstance = instanceId;
  tasksInstances.forEach(inst => inst.syncSelBar());
}
appEl.addEventListener('pointerdown', claimInstance);
appEl.addEventListener('focusin', claimInstance);

const urlParams = new URLSearchParams(window.location.search);
const initTag = appEl?.dataset.initTag || urlParams.get('tag') || '';
// [[tasks: assignee=…]] / ?assignee=: whose tasks.
const initAssignee = appEl?.dataset.initAssignee || urlParams.get('assignee') || '';
// Lists: a list is a place a task is in (its `list`; one, or none). A view
// of a list ([[tasks: list=<name>]], /tasks?list=) shows its tasks, and a
// new task there goes into it; My tasks (data-init-mine, with the lists
// left out of it in data-init-out) shows what TasksCore.inMine says.
// Elsewhere (all tasks, a tag's embed) every task shows, with its list as
// a chip. A task in no list is in the Inbox, where a new task goes unless
// its view has a list: its maker's own (data-inbox-private). The
// lists come as refs, their addresses with their spaces (listAddress in
// tasks-core.js: the main space's by name, private/<name> the user's own,
// private/<space>/<name> a private space's of theirs, <space>/<name> a
// space's), as a task's `list` names its list; data-lists
// has those the user sees, with which are private (theirs alone, and so
// are the tasks in them). A plain name in an embed's filter is the list of
// its page's space (data-list-home).
const initList = cleanList(appEl?.dataset.initList);
const listHome = appEl?.dataset.listHome || '';
// My tasks ('1': only who has it gets it, no viewer, so assignment
// counts); and the lists left out of it.
const initMine = appEl?.dataset.initMine || '';
const initOut = (appEl?.dataset.initOut || '').split('|').filter(Boolean);
// What this browser remembers of a task list it keeps by its page and its
// source (the list, mine, or none for All tasks): the tab chosen, the
// grouping, the sort, the folded sections. /tasks shows each source by
// ?list=, and a choice in one must not show in another.
const sourceKey = [location.pathname, initList || (initMine ? 'mine' : ''), appEl?.dataset.initTag || '', instanceId].join('|');
// Updates (/tasks?updates=1, data-init-updates): the tasks with news for
// the user, wherever they are, open or closed; one view,
// no tabs, the latest news first, nothing ranked. A task shown there stays
// until the page is left: read (opened, Mark all read, anything done with
// it), its card stays where it was, dimmed, with the news it had (st.news:
// what each task shown here had when it came). So nothing goes away under
// the eyes, and what was just read can be opened again.
const initUpdates = appEl?.dataset.initUpdates === '1';
st.news = new Map();
// What the task's card says of its news: what it has now, in Updates else
// what it had when it came (read since).
function newsOf(t) { return t.news || (initUpdates && st.news.get(t.id)) || null; }
// My tasks has a manual order of its own, the user's (mineOrder in
// go/internal/wiki/tasklists.go): a list's order (a task's sort_order) is the list's, for
// everyone who looks at it, and ranking across lists in My tasks moves
// nothing there. The view lays its order over its own copies of the tasks
// (own: a task's place in it as its sort_order, none: not placed there
// yet, on top, newest first), so the
// rest of the app orders as it does everywhere; a move saves the order as
// the user's (postReorder) and writes no task.
let ownOrder = null;
// The manual order the view shows: My tasks' own, else space by space, each in
// its own order (TasksCore.openOrder: the made spaces in the order the body's
// data-space-order gives).
let spacesOrder = null;
function openOrder(a, b) {
  if (initMine) return TasksCore.byOpenOrder(a, b);
  spacesOrder ??= TasksCore.openOrder((document.body.dataset.spaceOrder || '').split(' ').filter(Boolean));
  return spacesOrder(a, b);
}
function setOwnOrder(ids) { ownOrder = new Map(ids.map((id, i) => [id, i])); }
function own(t) {
  if (initMine && ownOrder && t) t.sort_order = ownOrder.has(t.id) ? ownOrder.get(t.id) : null;
  return t;
}
// A task in no list is in its user's Inbox: private.
const inboxPrivate = appEl?.dataset.inboxPrivate === '1';
let listChoices = [];
try { listChoices = JSON.parse(appEl?.dataset.lists || '[]'); } catch (_) {}
const listSet = new Set(listChoices.map(l => l.ref));
people.lists = listChoices;   // every task app's page has the same, for js/completion.js
// The members of the groups' lists, where the rules ask who has a task
// (TasksCore.assigneeGone): the page's lists are every task app's.
people.members = { ...people.members, ...Object.fromEntries(listChoices.filter(l => l.members).map(l => [l.ref, l.members])) };
const privateLists = new Set(listChoices.filter(l => l.private).map(l => l.ref));
// The lists the user follows, since when (listChoices' following), and the
// tasks of them they unfollowed (data-unfollowed): whether they follow a task
// with its list (people.listSince: is:following, Unfollow in its menu and
// dialog). The page's lists are every task app's.
for (const id of (appEl?.dataset.unfollowed || '').split(',')) if (id) people.unfollowed.add(id);
people.listSince = t => {
  if (!t || t.private || people.unfollowed.has(t.id)) return '';
  const ref = taskList(t);
  return (ref && listChoices.find(l => l.ref === ref)?.following) || '';
};
// A list made while the page is open (New list… in the dialog that moves
// tasks to a list, js/taskselect.js, which says so to every task app of the
// page): one more list the user sees, in the List field and the dialogs.
document.addEventListener('zone:list-made', e => {
  const { ref, private: isPrivate, space = '', space_title: spaceTitle = '', group = '', members } = e.detail || {};
  if (!ref || listSet.has(ref)) return;
  listChoices.push({ ref, name: listName(ref), private: !!isPrivate, space, space_title: spaceTitle, unnamed: sharingOn(), ...(group ? { group, members } : {}) });
  listChoices.sort((a, b) => listName(a.ref).localeCompare(listName(b.ref)) || a.ref.localeCompare(b.ref));
  if (members) people.members = { ...people.members, [ref]: members };
  listSet.add(ref);
  if (isPrivate) privateLists.add(ref);
});
// A group's list: its members, who see it (a Set of names); null for a
// list that is everyone's.
function listMembers(ref) {
  const members = listChoices.find(l => l.ref === ref)?.members;
  return members ? new Set(members) : null;
}
// The group whose list ref is ('' for any other).
function listGroup(ref) { return listChoices.find(l => l.ref === ref)?.group || ''; }
// What the screen calls the space of the list ref (its space's title:
// "Recipes", one's own "Private", the main space's); '' for a list the
// user doesn't see.
function spaceTitleOf(ref) {
  const l = listChoices.find(c => c.ref === ref);
  return l ? l.space_title || l.space || '' : '';
}
// The task would leave a group's list for a list that is everyone's: more
// people see it than now (the dialogs say so, a drop asks).
function widens(task, ref) {
  return !task.private && !!listMembers(taskList(task) || '') && !isPrivateList(ref) && !listMembers(ref);
}
// The task would go to a list that some who see it now are none of: fewer
// people see it than now. Their names (null: none lose it); the dialogs say
// so, and the server asks first (Moving a task or a list to another space).
function narrows(task, ref) {
  const to = listMembers(ref);
  if (task.private || isPrivateList(ref) || !to || (taskList(task) || '') === ref) return null;
  const now = listMembers(taskList(task) || '') || people.users || new Set();
  const lost = [...now].filter(name => !to.has(name));
  return lost.length ? lost : null;
}
// The user owns the space of the task's list (listChoices' owns: OwnsTasksAt
// in go/internal/access/access.go): its tasks are theirs to delete for good and
// its comments to remove, whoever made them.
function ownsSpaceOf(task) { return !!listChoices.find(l => l.ref === taskList(task))?.owns; }
// The user writes the task: its list is none they only read (listChoices'
// reads: not CanWriteList in go/internal/access/access.go; a task in no list
// is in their own Inbox). One they only read is there to read: no tick,
// edit, comment, drag, assign or follow of its own on its card, in its
// menu or dialog, by a key or a swipe, nor in a selection (the server
// refuses those anyway). A view of one such list offers no New either
// (data-reads, tasks.css).
function writesTask(task) { return !!task && !listChoices.find(l => l.ref === taskList(task))?.reads; }
// Every task selected (else the one the keys act on) is the user's to write.
function selectionWrites() {
  const ids = st.selectedIds.size ? [...st.selectedIds] : [st.selectedId];
  return ids.every(id => !id || writesTask(st.tasks.find(t => t.id === id)));
}
if (initList && listChoices.find(l => l.ref === initList)?.reads) appEl.dataset.reads = '1';
// Who a task in the list ref can be given to.
function assignableIn(ref) {
  const all = listMembers(ref) || people.users || new Set();
  return new Set([...all].filter(name => TasksCore.writesIn(ref, name, people)));
}
// A list's name: its address without its space (TasksCore.listParts: a
// private space's list private/<space>/<name> too).
function listName(ref) { return TasksCore.listParts(ref).name; }
function listHidden(ref) { return hiddenAmong(ref, listChoices); }
function listUnnamed(ref) { return unnamedAmong(ref, listChoices); }
// A list as a person reads it (its chip, the List field, the dialogs, the
// notices): its name, and for every list but the main space's its space's
// title before it ("Recipes / todo", one's own "Private / todo"), so two
// lists of one name in different spaces read apart. Where a list is typed
// or linked it is its address (the ref).
// A list the page doesn't know (made or renamed since it got its lists) is
// read the same way, with the title of a known list of its space.
function listLabel(ref) {
  if (listHidden(ref)) return HIDDEN_LIST;
  const l = listChoices.find(c => c.ref === ref);
  if (l) return l.space && l.space !== 'main' ? `${l.space_title || l.space} / ${listName(ref)}` : listName(ref);
  const { space } = TasksCore.listParts(ref);
  if (!space || space === 'main') return listName(ref);
  return `${listChoices.find(c => c.space === space && c.space_title)?.space_title || space} / ${listName(ref)}`;
}
// The list where the user didn't ask for it: a card, a By list heading.
function unaskedLabel(ref) { return listUnnamed(ref) ? HIDDEN_LIST : listLabel(ref); }
// A word that has the list ref in it, as an attribute of what shows
// unaskedLabel: for a list not named there a number, which only this page
// can read back (unmasked).
const maskedWords = [];
function masked(word, ref) {
  if (!ref || !listUnnamed(ref)) return word;
  if (!maskedWords.includes(word)) maskedWords.push(word);
  return `${HIDDEN_LIST} ${maskedWords.indexOf(word)}`;
}
function unmasked(word) {
  return word?.startsWith(HIDDEN_LIST) ? maskedWords[Number(word.slice(HIDDEN_LIST.length))] : word;
}
// The order the pickers offer lists in: the main space's first, then the
// others by space and name, as listLabel reads them.
function byListLabel(a, b) {
  const main = r => (listChoices.find(c => c.ref === r)?.space || 'main') === 'main' ? 0 : 1;
  return main(a) - main(b) || listLabel(a).localeCompare(listLabel(b)) || a.localeCompare(b);
}
// The tooltip of a list's chip (cards, the filter).
function listTooltip(ref) {
  const r = String(ref).replace(/^-?list:/, '').toLowerCase();
  if ((r === 'inbox' || r === 'none') && !listSet.has(r)) return inboxPrivate ? 'In your Inbox: only you see it' : 'In the Inbox: in no list';
  if (listGroup(r)) return `The group ${spaceTitleOf(r)}'s list: only its members (${[...(listMembers(r) || [])].join(', ')}) see it and its tasks`;
  return privateLists.has(r) ? 'List (private: only you see it)' : 'List';
}
// The tabs' names, by their words (tasktabs.js): a filter tab's, Open's
// (Plan is Open drawn as a board), as the tab buttons have them
// (templates/partials/tasks_embed.html).
const tabLabel = view => app.tabOf(view)?.name
  || tabsEl.querySelector(`[data-view="${view === 'plan' ? 'open' : view}"]`)?.textContent.trim() || view;
// [[tasks: keep=1]]: new tasks are keep tasks (a shopping list of staples).
const initKeep = appEl?.dataset.initKeep === '1';
Object.assign(app, initTaskView(app));
const { toggleFold, unfoldFor, activeSort, applySort, sortKey, groupKey, applyGroup, expandSelected } = app;
const { initCut } = app;

// The list a task is in, as a ref (TaskListRef in go/internal/wiki/tasklists.go): its `list`,
// the list's address; null for none (and for a list this user doesn't see).
function taskList(t) {
  return t.list && listSet.has(t.list) ? t.list : null;
}
// list=inbox (no list is called so): the Inbox, the view of the user's own
// tasks in no list, as the server scopes it (InScope in
// go/internal/tasksyntax/tasklists.go): a page with another list beside it
// brings the tasks of both, a shared one in no list among them.
const inboxView = initList === 'inbox' && !listSet.has('inbox');
function inScope(t) {
  if (initUpdates) return !!newsOf(t);
  if (initMine) {
    return TasksCore.inMine(t, initOut.includes(taskList(t)), { me: people.me, people });
  }
  if (inboxView) return !t.list && !!t.private === inboxPrivate;
  return !initList || taskList(t) === initList;
}
// The scope of the server's closed counts, matching inScope.
function scopeQuery() {
  return initUpdates ? '?updates=1' : initMine ? '?list=mine' : initList ? `?list=${encodeURIComponent(initList)}` : '';
}
// The list a new task starts in here: in an embed of every task on a page
// of the main space or a made space, that space's general (data-new-list:
// embedNewList in go/internal/web/tasksembed.go), so the page's readers see
// it; else the view's own, else none: the Inbox.
// (Not where the address filters by person, ?assignee=, which the server
// doesn't see: that is a personal view, and its new task the Inbox's.)
const newList = initAssignee ? '' : appEl?.dataset.newList || '';
function newTaskList() { return newList || (inboxView ? '' : initList); }
// ref is that general while it isn't there yet (data-new-list-pending, no
// task in it): the server makes it for a new task only, so it is no list
// to move a task to (openBulkListModal, an existing task's List field).
function pendingList(ref) {
  return !!ref && ref === newList && !!appEl.dataset.newListPending && !st.tasks.some(t => t.list === ref);
}
// The edit modal's List field names a private list, or the
// Inbox: the task is (or will be) the user's alone.
function isPrivateList(ref) { return ref ? privateLists.has(ref) : inboxPrivate; }
function editPrivate() { return isPrivateList(listSelect?.value || ''); }
// ?view= / [[tasks: view=…]] pick the tab, by the views' names: open,
// closed, and with open group= how it shows its tasks (none, day, person,
// list; without it as the view's own group= says); any other word is a
// filter tab's name (tabNamed: a link's as written, an embed's as the
// server matched it). The app keeps a tab by a word (namedView: 'tab:<i>'
// a filter tab, 'open' the Open tab as one list, 'plan' as the board,
// 'closed'; tasktabs.js); a name no tab has is none.
const urlViewName = urlParams.get('view') || '';   // explicit per-navigation override
const urlGroup = urlParams.get('group') || '';
const embedViewName = appEl?.dataset.initView || '';   // [[tasks: view=…]] — always wins when specified
// ?new=1 opens the new-task modal in one embed: My tasks' or the Inbox's
// if the page has it (data-home, as the phone's Task tab does), else the first.
const newTarget = document.querySelector('.tasks-app[data-home]:not([data-headless])')
  || document.querySelector('.tasks-app:not([data-headless])');
const initNew = appEl?.dataset.initNew === '1' || (urlParams.has('new') && appEl === newTarget);
// The year Closed shows: '' is this year, an earlier one ('2025', from
// ?year= or the year switcher) comes from that year's archive.
const thisYear = String(new Date().getFullYear());
st.closedYear = /^\d{4}$/.test(urlParams.get('year') || '') && urlParams.get('year') !== thisYear
  ? urlParams.get('year') : '';
st.closedYears = [];   // years Closed can show (/api/tasks/closed-years)

// Remember the active tab per page + embed instance for the current tab only
// (sessionStorage): a reload lands on the tab it left, but a fresh load
// in a new tab / next day starts empty so the embed's configured filter loads.
// It is the source's (sourceKey): a tab chosen in one must not move another
// off its Opens on, which comes after it.
const tabStorageKey = `zone-tasks-tab:${sourceKey}`;
// The tab shown, whoever chose it (the user, a link's ?view=, the embed): what
// a reload comes back to. The tab the user chose is what a plain [[tasks:]]
// opens on; a link's tab isn't remembered for that.
const shownStorageKey = `zone-tasks-shown:${location.pathname}#${instanceId}`;
// Closed kept so keeps the tab it was opened from (backStorageKey), whose
// words it takes (closedTabWords) and which its link goes back to.
const backStorageKey = `zone-tasks-back:${location.pathname}#${instanceId}`;
// A filter tab is kept with a mark of its name (tab:<i>, a tab, the mark):
// read back only while the tab at <i> still has that name, so a remembered
// tab never outlives its set, also where the set was saved from another
// page (forgetSession forgets only this page's). A mark (TasksCore.tabMark), not the
// name: the browser's storage says no more than it must until Sign out
// empties it (js/editcopy.js).
const tabMark = f => TasksCore.tabMark(app.tabOf(f)?.name);
const keptTab = f => (/^tab:/.test(f || '') ? `${f}\t${tabMark(f)}` : f);
function readTab(key) {
  let v = null;
  try { v = sessionStorage.getItem(key); } catch (_) { return null; }
  if (v == null) return null;
  const [f, mark] = v.split('\t');
  return !/^tab:/.test(f) || (mark && tabMark(f) === mark) ? f : null;
}
function saveShownTab(f) {
  try {
    sessionStorage.setItem(shownStorageKey, keptTab(f));
    if (f === 'closed') sessionStorage.setItem(backStorageKey, keptTab(st.lastTab));
  } catch (_) {}
}
const loadBackTab = () => readTab(backStorageKey);
const loadShownTab = () => readTab(shownStorageKey);
function saveActiveTab(f) { saveShownTab(f); try { sessionStorage.setItem(tabStorageKey, keptTab(f)); } catch (_) {} }
const loadActiveTab = () => readTab(tabStorageKey);
// The settings or a set of tabs saved: the tab and every tab's grouping and
// sort this browser tab remembered give way to the new defaults (a tab's
// Edit… may be of one not shown).
function forgetSession() {
  try {
    sessionStorage.removeItem(tabStorageKey); sessionStorage.removeItem(shownStorageKey); sessionStorage.removeItem(backStorageKey);
    sessionStorage.removeItem(sortKey());
    for (const tab of [null, ...app.tabs]) sessionStorage.removeItem(groupKey(tab));   // null: Open's
  } catch (_) {}
}

Object.assign(app, initTaskData(app));
const { fetchTasks, refresh, fetchClosed, setClosedYear, updateTask } = app;

Object.assign(app, initTaskMenu(app));
const { headerTasksMenu, confirmDeadlineMove } = app;

// ── Filtering ──────────────────────────────────────────────────────────────

// `query` defaults to the filter field; the tag autocomplete passes the
// field minus the word being typed.
function filterTasks(query = filterQuery()) {
  // A filter tab is Open with its words (tasktabs.js); the filter field's
  // words narrow it further. Its words are parsed again on every call, not
  // kept parsed: a date word (by:today, by:+1) then moves on at midnight.
  // Closed takes the tab's words but its days (closedTabWords).
  const tab = st.tab && st.activeView !== 'closed' ? parseFilter(st.tab.words, people, listHome, todayStr()) : null;
  const f = parseFilter(`${query} ${app.closedTabWords()}`, people, listHome, todayStr());
  return tasksInView(app.shownTasks(), f, tab ? 'open' : app.shown(), tab);
}

Object.assign(app, initTaskOrder(app));

Object.assign(app, initTaskSelect(app));
const { toggleSelection, syncSelBar, setSelected } = app;

// ── Rendering ──────────────────────────────────────────────────────────────
// Day-board grouping lives in TasksCore; bind it to the current date here.
// What the board's sections stand for is st.cut (js/taskview.js): days,
// people or lists.
// A header's lists (due, carried over, overdue) name what is still to do:
// not a task ticked off that still shows (st.ticked).
function boardBuckets(list) {
  const sections = cutBuckets(list);
  if (!st.ticked.size) return sections;
  const live = l => l && l.filter(t => !st.ticked.has(t.id));
  return sections.map(s => ({ ...s, due: live(s.due), carried: live(s.carried), overdue: live(s.overdue) }));
}
function cutBuckets(list) {
  if (st.cut === 'person') return TasksCore.personBuckets(list, todayStr(), activeSort(), people, openOrder);
  if (st.cut === 'list') {
    // The user's own lists before the shared ones, each A–Z.
    const lists = [...listChoices].sort((a, b) => b.private - a.private
      || byListLabel(a.ref, b.ref))
      .map(l => ({ ref: l.ref, label: unaskedLabel(l.ref) }));
    // A task's own list, known here or not (one made or renamed since the
    // page got its lists is a section of its name, not the Inbox).
    return TasksCore.listBuckets(list, todayStr(), activeSort(), lists, t => t.list || '', openOrder, unaskedLabel)
      .map(b => b.list ? b : { ...b, sign: inboxPrivate ? 'private' : '' });
  }
  return TasksCore.boardBuckets(list, todayStr(), activeSort(), DATES, openOrder);
}

Object.assign(app, initTaskRender(app));
Object.assign(app, initTaskRows(app));
const { render } = app;
// Page completion in the title ([[ and [text](, linkAutocomplete in
// js/completion.js, shared with the editor).
const titleInput = document.getElementById('task-edit-title' + sfx);
const descTextarea = document.getElementById('task-edit-desc' + sfx);
if (titleInput) {
  // A private task's title may link private pages, a shared one's not: as
  // its notes (js/tasknotes.js).
  linkAutocomplete(titleInput, { page: () => app.taskTextPage() });
  // Pasting a URL asks for its name, as in the notes and the editor
  // (pasteUrlAsLink): [name](url), shown as a link on the card.
  titleInput.addEventListener('paste', e => pasteUrlAsLink(titleInput, e));
}

Object.assign(app, initTaskChips(app));

Object.assign(app, initTaskTabs(app));
const { isWord, syncClosedLink, markActiveTab, filterChips, filterQuery } = app;

Object.assign(app, initTaskNotes(app));
Object.assign(app, initTaskComments(app));
Object.assign(app, initTaskDates(app));
Object.assign(app, initTaskQuick(app));
Object.assign(app, initTaskFields(app));
Object.assign(app, initTaskListField(app));
Object.assign(app, initTaskEdit(app));
Object.assign(app, initTaskMerge(app));
Object.assign(app, initTaskDialog(app));
Object.assign(app, initTaskPanel(app));
Object.assign(app, initTabEdit(app));
initTaskFit(app);
initTaskSettings(app);
const { openEditModal } = app;

// ── Drag and Drop ──────────────────────────────────────────────────────────
Object.assign(app, initTaskDnd(app));

initTaskKeys(app);

// ── Expose refresh and modal for quick-add ────────────────────────────────

// Register this instance so writes in sibling embeds can refresh it.
// Background refresh re-renders the list, so it waits while the user is in
// the middle of something the re-render would destroy: a mouse press, a
// drag or swipe, the ⋯ menu or the editor.
const busy = () => !!(st.pressed || st.draggedId || st.touchDrag || st.taskMenu || app.dialogOpen() || deadlineModal.open);
app.busy = busy;
function refreshIfIdle() {
  if (!busy()) refresh();
}
// holdsEvery: the list holds every task the user sees (no list's, not My
// tasks), and they are many (what a long list is: LAZY_FROM in
// js/taskdata.js); loadedAt: when it last asked for its tasks.
tasksInstances.push({ id: instanceId, refresh, refreshIfIdle, syncSelBar, openEdit: openEditModal,
  has: id => st.tasks.some(t => t.id === id),
  holdsEvery: () => !scopeQuery() && st.tasks.length > 150, loadedAt: () => st.loadedAt || 0 });

openEdit = openEditModal;

// ── Init ───────────────────────────────────────────────────────────────────

// Apply URL-param pre-filtering
// [[tasks: tag=…]] / ?tag= and ?search= all land in the one filter field.
const initSearch = urlParams.get('search') || '';
// ?tag= / [[tasks: tag=…]] arrive as chips, ?search= as text.
if (filterSearch) {
  // ?from=me: the tasks that user made, as the word from:me.
  const initFrom = /^[a-z0-9-]+$/i.test(urlParams.get('from') || '') ? ['from:' + urlParams.get('from').toLowerCase()] : [];
  filterChips.set([...tagParamToQuery(initTag).split(' '), ...tagParamToQuery(initAssignee, '@').split(' '), ...initFrom].filter(Boolean), true);
  filterSearch.value = initSearch || '';
  app.syncFilterShown();   // now, not with the tasks: the list then draws in its place
}
// Precedence when a page is opened: URL ?view= > the embed's own view= >
// tab remembered this session > the source's Opens on (data-source-view)
// > the leftmost tab. So a link and a [[tasks: view=…]] embed open on
// their tab, and a plain [[tasks:]] or /tasks on the one last shown in
// this browser tab. A reload (F5) is not opening the page: it stays on the tab
// it showed, whatever the URL or the embed say, so the tab it showed comes
// first. A name that is no tab's is passed over.
const isReload = performance.getEntriesByType?.('navigation')[0]?.type === 'reload';
// open and closed by those words (viewNamed), the Open tab drawn as group= says.
const namedView = (name, group) => TasksCore.viewNamed(name) !== 'open' ? TasksCore.viewNamed(name)
  : group === 'none' ? 'open' : ['day', 'person', 'list'].includes(group) ? 'plan' : app.openView();
// A link's view names a filter tab too, and so does an embed's (the
// server gives it the tab's name, "" for one no tab has); an unknown name
// is none.
function tabView(name, group) {
  const i = TasksCore.tabNamed(app.tabs.map(t => t.name), name);
  return namedView(name, group) || (i >= 0 ? `tab:${i}` : '');
}
const urlView = tabView(urlViewName, urlGroup);
const embedView = tabView(embedViewName, appEl?.dataset.initGroup || '');
const sourceView = tabView(appEl?.dataset.sourceView || '', appEl?.dataset.initGroup || '');
const leftmost = app.leftmost();
const asked = [isReload && loadShownTab(), urlView, embedView, loadActiveTab(), sourceView].find(isWord)
  || (leftmost === 'open' ? namedView('open', appEl?.dataset.initGroup || '') : leftmost);
// The tab the page opens on takes the embed's group= (js/taskview.js
// defaultGroup), whichever it is.
st.openedOn = app.tabOf(asked);
// The board's sections on the Open tab: what a link's ?view=open&group=
// says, else what the view or this browser tab says.
const byLink = !(isReload && isWord(loadShownTab()));
initCut(urlView === 'plan' && ['day', 'person', 'list'].includes(urlGroup) && byLink, urlGroup);
// A filter tab is the Open tab's tasks filtered (st.tab), drawn as its own
// grouping says: a link's ?view=<name>&group=, else this browser tab's, the
// tab's or the view's.
st.tab = app.tabOf(asked);
st.activeView = !st.tab ? asked
  : urlView === asked && byLink && ['none', 'person', 'list'].includes(urlGroup) ? app.filterTabView(st.tab, urlGroup) : app.filterTabView(st.tab);
// Closed this browser tab kept (not one a link or the embed asks for) is
// still of the tab it was opened from.
if (asked === 'closed' && (!byLink || ![urlView, embedView].includes('closed')) && isWord(loadBackTab())) {
  st.lastTab = loadBackTab();
  st.tab = app.tabOf(st.lastTab);
}
if (initUpdates) {
  // Updates is one view ('updates'), whatever a link or this browser tab
  // says of tabs; it remembers none.
  st.tab = null;
  st.activeView = 'updates';
} else {
  saveShownTab(app.shown());
  if (st.activeView !== 'closed') st.lastTab = app.shown();
}
applySort();
applyGroup();
markActiveTab(st.activeView);
syncClosedLink();

// ?task=<id> (search results, a page's "Linked tasks"): show exactly that
// task — the link sets its tab, and here it is selected, scrolled into view
// and briefly highlighted. By id, not by title: a title can be shared, or
// contain a #word the filter field would read as a tag.
// Not after a reload on another tab than the link's: the user has moved on.
const initTaskId = isReload && isWord(urlView) && app.shown() !== urlView ? '' : urlParams.get('task') || '';
function revealTask(id) {
  if (!st.tasks.some(t => t.id === id)) {
    // Deleted (or in another list). One notice per page.
    if (instanceId === '0') showNotice('That task is no longer in your tasks.');
    return;
  }
  unfoldFor(id);
  setSelected(id);
  const el = listEl.querySelector(`.task-item[data-id="${CSS.escape(id)}"]`);
  if (!el) return;
  el.scrollIntoView({ block: 'center' });
  flashTask(el);
}

function flashTask(el) {
  el.classList.add('task-flash');
  setTimeout(() => el.classList.remove('task-flash'), 2000);
}

fetchTasks().then(async () => {
  if (st.activeView === 'closed') await fetchClosed();
  if (initTaskId) revealTask(initTaskId);
});

// Auto-open new item modal if ?new=1 in URL
if (initNew) {
  openEditModal(null);
  // Clean up URL
  const url = new URL(window.location);
  url.searchParams.delete('new');
  history.replaceState(null, '', url);
}

} // end initTasksInstance

initTaskApps();
