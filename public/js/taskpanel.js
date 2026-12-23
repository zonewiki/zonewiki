// The details of the selected task beside the list (.task-panel in
// templates/tasks_page.html): the other host of js/taskedit.js's form, whose
// head says what one gives. It is there on the Tasks page where the list
// leaves it room (style.css, Tasks beside their details); elsewhere there is
// only the dialog. It shows what is selected and takes nothing: a
// double-click, Enter and Edit… open the dialog, which has the form until it
// closes and its save is answered.
import { loadPeople } from './taskutil.js';

// j/k through ten tasks has seen none of them: this long in the panel has.
const SEEN_AFTER = 1000;

export function initTaskPanel(app) {
const { st } = app;
const panel = app.appEl?.closest('.tasks-beside')?.querySelector('.task-panel');
if (!panel) return { follow() {} };

const historyEl = document.getElementById('task-edit-history' + app.sfx);
let on = false;          // it shows the form (no while a task is being filled in)
let drawn = null;        // the task it shows, as it was then: { id, was }
let seenTimer = 0;

// Words instead of a task.
function say(text) {
  on = false;
  clearTimeout(seenTimer);
  panel.classList.add('task-panel-empty');
  panel.querySelector('.task-panel-words').textContent = text;
}
const IN_DIALOG = 'The details are back here once the dialog closes.';

const panelHost = {
  el: panel,
  show() { on = true; panel.classList.remove('task-panel-empty'); },
  hide: () => say(IN_DIALOG),
  shown: () => on,
  setReads() {},           // it has no button
  scroller: panel,
  popups: document.body,
  mayFocus: () => false,   // the keys stay the list's
  readsOnly: true,
  seesLater: true,
  // Nothing is saved from here.
  sent() {}, saved() {}, refused() {},
};

// The task shown counts as seen once it stood here a while, in a tab
// someone looks at.
function seeSoon() {
  clearTimeout(seenTimer);
  seenTimer = setTimeout(() => { if (on && !document.hidden) app.seeOpened(); }, SEEN_AFTER);
}
document.addEventListener('visibilitychange', seeSoon);

// Whether it is on the page: CSS says where (a print's layout is none of it).
const displayed = () => panel.getClientRects().length > 0;
let room = displayed();
new ResizeObserver(() => {
  if (matchMedia('print').matches || displayed() === room) return;
  room = !room;
  if (room) follow(); else on = false;
}).observe(panel);

// The panel shows the one task selected, or says why it shows none. It runs
// after every change of the selection and of the list (render,
// updateSelectionClasses), as the dialog lets the form go, and when a press
// or a drag ends: under one nothing is opened. A task that is as it was drawn
// is left alone.
function follow() {
  if (!room || st.pressed || st.draggedId || st.touchDrag) return;
  if (app.dialogHasForm()) return say(app.dialogOpen() ? IN_DIALOG : 'Saving…');
  const n = st.selectedIds.size;
  const task = n === 1 && !st.selectMode && st.tasks.find(t => st.selectedIds.has(t.id));
  if (!task) return say(n > 1 || st.selectMode && n ? `${n} task${n > 1 ? 's' : ''} selected` : 'Select a task to see it here.');
  const same = on && drawn.id === task.id, was = JSON.stringify(task);
  if (same && drawn.was === was) return;
  // The same task, changed: it stays where it was scrolled, History as open as it was.
  const top = same ? panel.scrollTop : 0, open = same && historyEl.open;
  on = false;
  drawn = { id: task.id, was };
  app.openIn(panelHost, task.id);
  historyEl.open = open;
  panel.scrollTop = top;
  seeSoon();
}
// (After the handlers that end it.)
for (const end of ['mouseup', 'dragend', 'touchend', 'touchcancel']) {
  document.addEventListener(end, () => setTimeout(follow));
}
window.addEventListener('blur', () => setTimeout(follow));

// Who the people are comes with a request: a task shown before its answer
// is drawn again, for who has it and who follows it.
loadPeople().then(() => { if (on) { drawn.was = ''; follow(); } });

return { follow };
}
