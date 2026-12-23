// The details of the selected task beside the list (.task-panel in
// templates/tasks_page.html): the other host of js/taskedit.js's form, whose
// head says what one gives. It is there on the Tasks page where the list
// leaves it room (style.css, Tasks beside their details); elsewhere there is
// only the dialog. It shows what is selected, and what is typed in it stays
// until Save or Discard: whatever becomes of the selection meanwhile, the
// form goes to no other task (the door, openIn in js/taskedit.js). A new
// task, and one no row shows, has the dialog, which has the form until it
// closes and its save is answered.
import { loadPeople } from './taskutil.js';

// j/k through ten tasks has seen none of them: this long in the panel has.
const SEEN_AFTER = 1000;

export function initTaskPanel(app) {
const { st } = app;
const panel = app.appEl?.closest('.tasks-beside')?.querySelector('.task-panel');
if (!panel) return { follow() {}, syncPanel() {}, holdKeys() {}, showInPanel: () => false };

const stateEl = document.getElementById('task-edit-state' + app.sfx);
const historyEl = document.getElementById('task-edit-history' + app.sfx);
let on = false;          // it shows the form (no while a task is being filled in)
let drawn = null;        // the task it shows, as it was then: { id, was }
let seenTimer = 0;
let told = '';           // the task chosen instead of the one it stays on, once said why

// Words instead of a task.
function say(text) {
  on = false;
  clearTimeout(seenTimer);
  panel.classList.add('task-panel-empty');
  panel.querySelector('.task-panel-words').textContent = text;
  syncPanel();
}
const IN_DIALOG = 'The details are back here once the dialog closes.';

const panelHost = {
  el: panel,
  show() { on = true; panel.classList.remove('task-panel-empty'); },
  hide: () => say(IN_DIALOG),
  shown: () => on,
  setReads() { app.cancelBtn.textContent = 'Discard'; },
  scroller: panel,
  popups: document.body,
  // Only from its own buttons and boxes: the list's keys stay the list's, and
  // a field someone types in keeps what they type.
  mayFocus: () => {
    const el = document.activeElement;
    return panel.contains(el) && !el.matches('input:not([type="checkbox"]), textarea');
  },
  keeps: true,
  seesLater: true,
  // It stays as it is: syncPanel says how far the save is.
  sent() {}, saved() {}, refused() {},
};
app.bindKeys(panel);
// A click on its text is in it as well: the keys after it aren't the list's.
panel.tabIndex = -1;

// The keys never fall from the panel to the page, where the next Space would
// complete a task: called before what has the focus in it goes, or is another
// task's, this gives them to the panel itself, which does nothing with them
// and brings up no keyboard. A focus elsewhere stays where it is.
function holdKeys() {
  if (panel.contains(document.activeElement)) panel.focus({ preventScroll: true });
}

// Its foot: Save and Discard once something isn't saved, Won't do before.
// Called for what changes the form without an event, too. What had the focus
// may be hidden by now, or off (a button of the foot, a field drawn as words).
const STATE_WORDS = { file: 'Waiting for a file…', out: 'Saving…' };
function syncPanel() {
  const state = app.saveState(), { reads, task } = app.lastOpening();
  panel.toggleAttribute('data-unsaved', app.unsaved());
  panel.classList.toggle('task-panel-nofoot', reads || !!task?.closed_at);   // no Won't do either
  stateEl.textContent = STATE_WORDS[state] || '';
  // A request is out: what it saves can't be taken back from here.
  app.cancelBtn.disabled = state === 'out';
  const el = document.activeElement;
  if (el.disabled || !el.getClientRects().length) holdKeys();
}
app.form.addEventListener('input', syncPanel);
app.form.addEventListener('change', syncPanel);
app.cancelBtn.addEventListener('click', () => { if (on) discard(); });
// The opening ends with all that was typed, its uploads and its comment, and
// what is selected now opens anew.
function discard() {
  app.hideSuggestions();
  on = false;
  syncPanel();
  follow();
}

// The task shown counts as seen once it stood here a while, in a tab
// someone looks at.
function seeSoon() {
  clearTimeout(seenTimer);
  seenTimer = setTimeout(() => { if (on && !document.hidden) app.seeOpened(); }, SEEN_AFTER);
}
document.addEventListener('visibilitychange', seeSoon);

// Whether it is on the page: CSS says where (a print's layout is none of it).
// In a window made narrow it stays while something isn't saved or it is typed
// in, above the list, and what is typed in is brought into sight.
const displayed = () => panel.getClientRects().length > 0;
let room = displayed(), width = panel.offsetWidth;
new ResizeObserver(() => {
  if (matchMedia('print').matches) return;
  const typedIn = panel.contains(document.activeElement);
  if (panel.offsetWidth !== width && (typedIn || app.unsaved())) {
    (typedIn ? document.activeElement : panel).scrollIntoView({ block: 'nearest' });
  }
  width = panel.offsetWidth;
  if (displayed() === room) return;
  room = !room;
  if (room) follow(); else on = false;
}).observe(panel);

// A field has the focus, or a list is being made for the task: drawn again, the
// caret would jump.
const inUse = () => panel.contains(document.activeElement) && document.activeElement.matches('input, textarea, select')
  || !!document.querySelector('.list-new-modal[open]');

// The panel shows the one task selected, or says why it shows none. It runs
// after every change of the selection and of the list (render,
// updateSelectionClasses), as the dialog lets the form go, and where a press
// or a drag is cleared (endPress in tasks.js, js/taskdnd.js, js/tasktouch.js):
// under one nothing is opened. A task that is as it was drawn is left alone,
// and so is one in use, until that is over (focusout).
// What isn't saved keeps the panel on its task; who chose another is told,
// once, and not while a save is under way that may let it go.
function follow() {
  if (!room || st.pressed || st.draggedId || st.touchDrag) return;
  if (app.dialogHasForm()) return say(app.dialogOpen() ? IN_DIALOG : 'Saving…');
  const n = st.selectedIds.size;
  const task = n === 1 && !st.selectMode && st.tasks.find(t => st.selectedIds.has(t.id));
  if (app.unsaved()) {
    const other = task && task.id !== drawn.id ? task.id : '';
    if (other && app.saveState()) return;
    if (other && other !== told) app.sayUnsaved();
    told = other;
    return;
  }
  told = '';
  if (!task) return say(n > 1 || st.selectMode && n ? `${n} task${n > 1 ? 's' : ''} selected` : 'Select a task to see it here.');
  const same = on && drawn.id === task.id, was = JSON.stringify(task);
  if (same && (drawn.was === was || inUse())) return;
  // The same task, changed: it stays where it was scrolled, History as open as it was.
  const top = same ? panel.scrollTop : 0, open = same && historyEl.open;
  const el = document.activeElement;
  holdKeys();
  on = false;
  drawn = { id: task.id, was };
  app.openIn(panelHost, task.id);
  if (same) el.focus({ preventScroll: true });   // where it still is
  historyEl.open = open;
  panel.scrollTop = top;
  seeSoon();
}

panel.addEventListener('focusout', () => setTimeout(follow));

// Edit…, Enter, a double-click: the task chosen and shown here. False where it
// can't be (no panel, no row of it, several being selected, the dialog having
// the form): it opens in the dialog.
function showInPanel(id) {
  if (!displayed() || app.dialogHasForm()) return false;
  room = true;
  const row = !st.selectMode && app.listEl.querySelector(`.task-item[data-id="${CSS.escape(id)}"]`);
  if (row && (st.selectedIds.size !== 1 || !st.selectedIds.has(id))) app.setSelected(id);
  if (row) follow();
  return on && drawn.id === id;
}

// Who the people are comes with a request: a task shown before its answer
// is drawn again, for who has it and who follows it.
loadPeople().then(() => { if (on) { drawn.was = ''; follow(); } });

return { follow, syncPanel, holdKeys, showInPanel };
}
