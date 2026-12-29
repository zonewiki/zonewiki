// The details of the selected task beside the list (.task-panel in
// templates/tasks_page.html): the other host of js/taskedit.js's form, whose
// head says what one gives. It is there on the Tasks page where the list
// leaves it room (style.css, Tasks beside their details); elsewhere there is
// only the dialog. It shows what is selected, and what is typed in it stays
// until Save or Discard: whatever becomes of the selection meanwhile, the
// form goes to no other task (the door, openIn in js/taskedit.js). A new
// task, and one no row shows, has the dialog, which has the form until it
// closes and its save is answered.
import { html, putHtml } from './html.js';
import { loadPeople, plainTitle } from './taskutil.js';
import { covered } from './util.js';

// j/k through ten tasks has seen none of them: this long in the panel has.
const SEEN_AFTER = 1000;
// A press or key this soon after the question came was meant for what it covers.
const ASKED_WAIT = 400;
const FIELD = 'input:not([type="checkbox"]), textarea, select';

export function initTaskPanel(app) {
const { st } = app;
const panel = app.appEl?.closest('.tasks-beside')?.querySelector('.task-panel');
if (!panel) return { follow() {}, syncPanel() {}, holdKeys() {}, showInPanel: () => false };

const menuBtn = panel.querySelector('.task-panel-menu');
const tagsInput = document.getElementById('task-edit-tags' + app.sfx);
const stateEl = document.getElementById('task-edit-state' + app.sfx);
let on = false;          // it shows the form (no while a task is being filled in)
let seenTimer = 0;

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

// How much of the panel its foot covers, so that what gets the focus is
// scrolled clear of it: it grows with what changed outside. It is told to what
// scrolls: the panel (--foot, tasks.css) or, in a narrow window, the page
// (--page-foot, style.css).
function measureFoot() {
  const foot = `${app.cancelBtn.parentNode.offsetHeight}px`, page = document.documentElement.style;
  panel.style.setProperty('--foot', foot);
  if (displayed() && getComputedStyle(panel).overflowY === 'visible') page.setProperty('--page-foot', foot);
  else page.removeProperty('--page-foot');
}

// Its foot: Save and Discard once something isn't saved, Won't do before.
// Called for what changes the form without an event, too. What had the focus
// may be hidden by now, or off (a button of the foot, a field drawn as words).
const STATE_WORDS = { file: 'Waiting for a file', out: 'Saving' };
const titleOf = id => `“${plainTitle(st.tasks.find(t => t.id === id)?.title || '')}”`;
function syncPanel() {
  const state = app.saveState(), { reads, task, next } = app.lastOpening();
  app.drawOutside();
  panel.toggleAttribute('data-unsaved', app.unsaved());
  panel.classList.toggle('task-panel-nofoot', reads || !!task?.closed_at);   // no Won't do either
  stateEl.textContent = !state ? '' : `${STATE_WORDS[state]}${next ? `, then ${next.id ? titleOf(next.id) : 'a new task'}` : ''}…`;
  // A request is out: what it saves can't be taken back from here.
  app.cancelBtn.disabled = state === 'out';
  menuBtn.disabled = !st.tasks.some(t => t.id === task?.id);   // it left the list: no row, no menu
  tagsInput.placeholder = on && !reads && !tagsInput.parentNode.querySelector('.tag-chip') ? 'Add a tag' : '';
  measureFoot();
  const el = document.activeElement;
  if (el.disabled || !el.getClientRects().length) holdKeys();
}
// Its ⋯: the menu of its task alone, whatever is selected or typed here.
menuBtn.addEventListener('click', () => app.openTaskMenu(app.opening().task.id, menuBtn, null, true));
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

// The question before another task takes the form (leaveFor in js/taskedit.js,
// whose next waits for the answer; Esc is Stay). Its Save is the foot's in all:
// what it asks or says shows there, and an end that keeps the text drops next.
const leaveEl = document.getElementById('task-leave-modal' + app.sfx);
let askedAt = 0, early = false;
let asked = null;        // the opening it asks about
// The panel's field the mouse press of this moment took the caret from, and the
// one Stay gives it back to: a press comes before the click that asks.
let pressedFrom = null, back = null;
for (const type of ['mousedown', 'keydown']) {
  document.addEventListener(type, e => {
    if (st.taskMenu) return;   // in a row's menu: the press that opened it took the caret
    const el = document.activeElement;
    pressedFrom = e.type === 'mousedown' && st.lastPointerType !== 'touch' && panel.contains(el) && el.matches(FIELD) ? el : null;
  }, true);
}
// Whether the user did something else since an act began to wait: other tasks
// selected (a row the save took from view doesn't count), a field elsewhere
// typed in, something opened over the page.
function movedOn({ selected, selecting }) {
  const el = document.activeElement;
  const drawn = ids => String(app.visibleItems().map(row => row.dataset.id).filter(id => ids.includes(id)));
  return covered() || !panel.contains(el) && el.matches(FIELD)
    || st.selectMode !== selecting || drawn([...st.selectedIds]) !== drawn(selected);
}
function askToLeave() {
  asked = app.lastOpening();
  back = pressedFrom;
  const { task, reads } = asked;
  putHtml(document.getElementById('task-leave-text' + app.sfx), html`“${plainTitle(task.title)}” has changes that aren’t saved.`);
  leaveEl.querySelector('[data-leave="save"]').hidden = reads;   // only read by now: nothing can be saved
  askedAt = performance.now();
  early = false;
  if (!leaveEl.open) leaveEl.showModal();
}
// The second click of a double-click and a key held down answer nothing.
function notMeant(e) {
  early = !!e.repeat || performance.now() - askedAt < ASKED_WAIT;
  if (early) e.preventDefault();   // nor does its press move the focus from Stay
}
leaveEl.addEventListener('mousedown', notMeant);
leaveEl.addEventListener('keydown', notMeant);
leaveEl.addEventListener('click', e => {
  const answer = e.target.closest('[data-leave]')?.dataset.leave, { next } = asked || {};
  if (!answer || early) return;
  if (e.detail) swallowDouble();
  if (answer !== 'stay') back = null;
  leaveEl.close();   // which gives the focus back
  const saves = answer === 'save' && app.unsaved();   // it may all be there by now
  if (saves) app.form.requestSubmit();
  if (app.saveState()) return;
  asked.next = null;
  if (answer === 'stay' || saves || !next) return;
  holdKeys();
  if (answer === 'discard') discard();
  next.act(next.id);
});
// The rest of a double click on an answer isn't for the row under it: until
// the next press of its own.
function swallowDouble() {
  const over = new AbortController();
  for (const type of ['mousedown', 'mouseup', 'click', 'dblclick']) {
    document.addEventListener(type, e => {
      if (e.detail < 2) { over.abort(); return; }
      e.preventDefault();
      e.stopImmediatePropagation();
    }, { capture: true, signal: over.signal });
  }
}
// After Esc, too; a focus left on its button would take the list's keys.
leaveEl.addEventListener('close', () => {
  if (leaveEl.open) return;
  if (!app.saveState()) asked.next = null;
  if (leaveEl.contains(document.activeElement)) document.activeElement.blur();
  back?.focus({ preventScroll: true });
  back = null;
});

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
  measureFoot();
  const typedIn = panel.contains(document.activeElement);
  if (panel.offsetWidth !== width && (typedIn || app.unsaved())) {
    (typedIn ? document.activeElement : panel).scrollIntoView({ block: 'nearest' });
  }
  width = panel.offsetWidth;
  if (displayed() === room) return;
  room = !room;
  if (room) follow(); else on = false;
}).observe(panel);

// The panel shows the one task selected, or says why it shows none. It runs
// after every change of the selection and of the list (render,
// updateSelectionClasses), as the dialog lets the form go, and where a press
// or a drag is cleared (endPress in tasks.js, js/taskdnd.js, js/tasktouch.js):
// under one nothing is opened. The task it shows is never opened anew: what
// changed of it is merged into the form (js/taskmerge.js), typed in or not.
// What isn't saved keeps the panel on its task.
function follow() {
  if (!room || st.pressed || st.draggedId || st.touchDrag) return;
  if (app.dialogHasForm()) return say(app.dialogOpen() ? IN_DIALOG : 'Saving…');
  if (on && app.mergeOpening()) seeSoon();
  const n = st.selectedIds.size, shown = on && app.opening().task.id;
  const task = n === 1 && !st.selectMode && st.tasks.find(t => st.selectedIds.has(t.id));
  if (app.unsaved()) return;
  if (!task) return say(n > 1 || st.selectMode && n ? `${n} task${n > 1 ? 's' : ''} selected` : 'Select a task to see it here.');
  if (shown === task.id) return;
  holdKeys();
  on = false;
  app.openIn(panelHost, task.id);
  panel.scrollTop = 0;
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
  return on && app.opening().task.id === id;
}

// Who the people are comes with a request: a task shown before its answer
// is opened again, for who has it and who follows it; one in use is merged.
loadPeople().then(() => {
  if (!on) return;
  app.opening().drawn = '';
  if (!app.unsaved() && !panel.contains(document.activeElement)) on = false;
  follow();
});

return { follow, syncPanel, holdKeys, showInPanel, askToLeave, movedOn };
}
