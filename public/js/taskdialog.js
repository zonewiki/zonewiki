// The dialog a task app's form is edited in (#task-edit-modal): a host of
// js/taskedit.js, whose head says what one gives. It shows and closes, by
// Cancel and Esc too, and knows nothing of the task or its fields.
import { placeToast } from './taskutil.js';

export function initTaskDialog(app) {
const { modal } = app;

// A save of it is out: the form stays here, with what was typed, until the
// answer (a refusal shows it again).
let saving = false;

const dialogHost = {
  el: modal,
  show: () => { saving = false; modal.showModal(); },
  hide: () => modal.close(),
  shown: () => modal.open,
  setReads(on) { app.cancelBtn.textContent = on ? 'Close' : 'Cancel'; },
  scroller: modal,
  popups: modal,   // only what is in the dialog shows over it
  mayFocus: () => true,
  // Closed as its save goes out, back when that is refused.
  sent: () => { saving = true; modal.close(); },
  saved: () => { saving = false; app.follow(); },
  refused: () => {
    saving = false;
    modal.showModal();
    document.querySelectorAll('body > .raw-toast').forEach(placeToast);   // why, said while it was closed
    app.follow();
  },
};

app.cancelBtn.addEventListener('click', () => { if (modal.open) { app.hideSuggestions(); modal.close(); } });
// Focus would stay on a field of the closed dialog, and the task app's keys
// (j/k, Enter, Esc …) ignore keys typed into a field. Esc's cancel comes
// at once (close only after the key), so the next key already works.
const blurInside = () => { if (modal.contains(document.activeElement)) document.activeElement.blur(); };
modal.addEventListener('cancel', blurInside);
// The event comes after close() has returned: opened again by then, it is
// an earlier closing's. The panel takes the form (js/taskpanel.js).
modal.addEventListener('close', () => {
  if (modal.open) return;
  app.hostClosed(dialogHost);
  blurInside();
  app.follow();
});
app.bindKeys(modal);

// The dialog covers the page: the list's keys and its refresh wait.
const dialogOpen = () => modal.open;
// It has the form, shown or while a save of it is out.
const dialogHasForm = () => modal.open || saving;

return { dialogHost, dialogOpen, dialogHasForm };
}
