// The dialog a task app's form is edited in (#task-edit-modal): a host of
// js/taskedit.js, whose head says what one gives. It shows and closes, by
// Cancel and Esc too, and knows nothing of the task or its fields.
import { closeDatePicker } from './datepicker.js';

// A sign that a save is out comes only for one that takes this long.
const WAIT_SHOWN = 500;

export function initTaskDialog(app) {
const { modal } = app;

const actions = app.form.querySelector('.task-edit-actions');
const parts = [...app.form.children].filter(el => el !== actions);
const stateEl = document.getElementById('task-edit-state' + app.sfx);

// A save of it is out: the fields take nothing until its answer, and the dialog
// closes only on a yes. Save keeps the focus meanwhile, which then goes back.
let locked = false, focused = null, waiting = 0;
function saving(on) {
  if (on === locked) return;
  locked = on;
  clearTimeout(waiting);
  stateEl.textContent = '';
  if (on) {
    focused = document.activeElement;
    app.hideSuggestions();
    closeDatePicker();   // it stands beside the form
    actions.querySelector('[type=submit]').focus({ preventScroll: true });
    waiting = setTimeout(() => { stateEl.textContent = 'Saving…'; }, WAIT_SHOWN);
  }
  for (const el of parts) el.inert = on;
  if (!on && modal.open) focused?.focus({ preventScroll: true });
}
const hide = () => { modal.close(); saving(false); };
const mayClose = () => !locked
  || confirm('Zonewiki hasn’t answered yet: this may still be saved. Close all the same? If it isn’t saved, what you typed is gone.');

const dialogHost = {
  el: modal,
  show: () => { saving(false); modal.showModal(); },
  hide,
  shown: () => modal.open,
  setReads(on) { app.cancelBtn.textContent = on ? 'Close' : 'Cancel'; },
  scroller: modal,
  popups: modal,   // only what is in the dialog shows over it
  mayFocus: () => true,
  saving,
};

app.cancelBtn.addEventListener('click', () => { if (modal.open && mayClose()) { app.hideSuggestions(); hide(); } });
// Focus would stay on a field of the closed dialog, and the task app's keys
// (j/k, Enter, Esc …) ignore keys typed into a field. Esc's cancel comes
// at once (close only after the key), so the next key already works.
const blurInside = () => { if (modal.contains(document.activeElement)) document.activeElement.blur(); };
modal.addEventListener('cancel', e => {
  if (e.target !== modal) return;
  if (!mayClose()) { e.preventDefault(); return; }
  saving(false);
  blurInside();
});
// The event comes after close() has returned: opened again by then, it is
// an earlier closing's. The panel takes the form (js/taskpanel.js).
modal.addEventListener('close', () => {
  if (modal.open) return;
  // By the browser, which lets a second Esc or Back through unasked.
  if (locked) { modal.showModal(); return; }
  app.hostClosed(dialogHost);
  blurInside();
  app.follow();
});
app.bindKeys(modal);

// The dialog covers the page: the list's keys and its refresh wait.
const dialogOpen = () => modal.open;

return { dialogHost, dialogOpen };
}
