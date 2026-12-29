// The order of a task app's list (tasks.js initTasksInstance): each tab's
// sort, the manual order (one list on Open and Today; a day's share of it
// on the Plan board), and a task moved in it by a drop or a key. What it
// uses of the app comes in app (its state in app.st).

import TasksCore from '../tasks-core.js';
import { people } from './taskutil.js';

const { placeInOrder, mineUnplaced } = TasksCore;

export function initTaskOrder(app) {
const { st } = app;

// ── Sorting ────────────────────────────────────────────────────────────────

// Per-tab sort comparators. Open and Today sort with the view's manual order
// (app.openOrder) in render(), and Plan with TasksCore.boardBuckets.
const TAB_SORT = {
  closed: (a, b) => (b.closed_at || '').localeCompare(a.closed_at || ''),
};

// The tabs that show the manual order as one list, where it is edited: Open
// and Today (Open filtered). A new task is at its top; a move places the
// task among what is shown, and every other task keeps its place.
const ORDERED = { open: true, focus: true };

// Every open task in the manual order, the ones the view or filter hides
// too: app.openOrder, space by space, a task not yet placed (no sort_order)
// on top of its space, newest first.
// A task ticked off that still shows (st.ticked) is in it at its place, so
// the tasks around it keep theirs.
function manualOrderIds() {
  return [...app.shownTasks()].filter(t => !t.closed_at).reverse().sort(app.openOrder).map(t => t.id);
}
// The tasks the list shows, top to bottom.
function shownIds() {
  return app.visibleItems().map(el => el.dataset.id);
}
// Save the shown tasks `shown`, rearranged so that the tasks `moved` changed
// place (TasksCore.placeInOrder: every other task keeps its place, hidden
// ones too). The server is told the moves, not the order: each moved task
// with the task now before it and the next one that didn't move
// (TasksCore.orderMoves), so it places them in the order it has by then, a
// task not yet placed where it is shown, and a list that is stale here
// (someone ranked meanwhile) doesn't put its old order back.
// The new order shows at once. Not saved, it goes back to the one before
// (putBack): of several moves on their way, the one before the first of them,
// then to the server's, where that can be read (signed out it can't), once the
// last of them is answered: one of them may have been saved.
let saving = 0;       // the moves on their way
let stale = false;    // one of them wasn't saved, and the tasks not read since the last was answered
/** @type {() => void} */
let putBefore = () => {};   // the order as it was then, again
const placed = () => [...st.tasks, ...st.ticked.values()];
function putBack() {
  putBefore();
  app.render();
}
function keepBefore() {
  if (app.ownsOrder) {
    const was = app.ownOrder();
    putBefore = () => app.setOwnOrder(was);
    return;
  }
  const was = new Map(placed().map(t => [t.id, t.sort_order]));
  putBefore = () => { for (const t of placed()) if (was.has(t.id)) t.sort_order = was.get(t.id); };
}
/** @param {boolean} ok */
async function moveAnswered(ok) {
  saving--;
  if (!ok) { stale = true; putBack(); }
  if (saving || !stale) return;
  await app.refresh().catch(() => {});
  if (!saving) stale = false;   // else a move was made meanwhile: read again after it
}
function placeShown(shown, moved) {
  const old = manualOrderIds();
  const order = placeInOrder(old, shown, moved);
  if (order.join() === old.join()) return;
  if (!saving++) keepBefore();
  if (app.ownsOrder) placeOwn(order, moved);
  else {
    const at = new Map(order.map((id, i) => [id, i]));
    for (const t of placed()) if (at.has(t.id)) t.sort_order = at.get(t.id);
  }
  // The server hears of the open tasks: not of one ticked off and closed,
  // which is in no order of its.
  const open = new Set(st.tasks.filter(t => !t.closed_at).map(t => t.id));
  const live = order.filter(id => open.has(id));
  app.postReorder(TasksCore.orderMoves(live, moved)).then(moveAnswered);
  app.render();
}
// My tasks' own order after a move: every task has a place then, but an
// unassigned one only where the move needs it (TasksCore.withoutUnplaced). (One
// the view doesn't hold comes back with the list read again, and its place.)
function placeOwn(order, moved) {
  const ranked = new Set(app.ownOrder());
  const unplaced = new Set(placed().filter(t => mineUnplaced(t, ranked.has(t.id) ? 0 : null, people)).map(t => t.id));
  app.setOwnOrder(TasksCore.withoutUnplaced(order, unplaced, moved));
}

// Plan: every section (`data-ordered`) shows its share of the manual order,
// and moves in it place a task among the section's tasks as on Open.
function planSectionIds(div) {
  const ids = [];
  for (let el = div.nextElementSibling; el && !el.classList.contains('board-day-divider'); el = el.nextElementSibling) {
    if (el.classList.contains('task-item')) ids.push(el.dataset.id);
  }
  return ids;
}
// Each space has its own manual order (TasksCore.openOrder shows a view over
// several space by space), and a move places a task among its space's tasks
// alone: so a drop by a task of another space, or a key move past one, changes
// nothing (a drag never changes a task's list or space here). My tasks' order
// is the user's own, across spaces (app.ownsOrder).
function sameSpace(a, b) {
  if (app.ownsOrder) return true;
  const spaceOf = id => {
    const t = st.tasks.find(x => x.id === id) || st.ticked.get(id);
    return t ? TasksCore.spaceOf(t) : null;
  };
  return spaceOf(a) === spaceOf(b);
}
// Drop `draggedId` on the task `key`, before or after it (`side`, by the
// pointer: dropSide).
function orderDrop(key, side) {
  const list = shownIds();
  if (!list.includes(st.draggedId) || !list.includes(key) || key === st.draggedId || !sameSpace(key, st.draggedId)) return;
  list.splice(list.indexOf(st.draggedId), 1);
  list.splice(list.indexOf(key) + (side === 'after' ? 1 : 0), 0, st.draggedId);
  placeShown(list, [st.draggedId]);
}
// Ctrl+Shift+↑/↓: the selection moves one place among `list` (what the list
// shows, or a Plan section's tasks).
function orderKeyMove(direction, list = shownIds()) {
  const idxs = list.map((id, i) => st.selectedIds.has(id) ? i : -1).filter(i => i >= 0);
  if (!idxs.length || idxs.some(i => st.ticked.has(list[i]))) return;   // a ticked task isn't moved
  const group = idxs.map(i => list[i]);
  const rest = list.filter(id => !st.selectedIds.has(id));
  if (direction === 'up') {
    const above = list[idxs[0] - 1];
    if (above === undefined || group.some(id => !sameSpace(id, above))) return;
    rest.splice(rest.indexOf(above), 0, ...group);
  } else {
    const below = list[idxs[idxs.length - 1] + 1];
    if (below === undefined || group.some(id => !sameSpace(id, below))) return;
    rest.splice(rest.indexOf(below) + 1, 0, ...group);
  }
  placeShown(rest, group);
}

function sortTasks(tasksArr) {
  const fixed = TAB_SORT[st.activeView];
  return fixed ? [...tasksArr].sort(fixed) : [...tasksArr];
}

return { ORDERED, placeShown, planSectionIds, orderDrop, orderKeyMove, sortTasks, sameSpace };
}
