// The dialog a task app's form is edited in (#task-edit-modal): a host of
// js/taskedit.js, whose head says what one gives. It shows and closes, by
// Cancel and Esc too, and knows nothing of the task or its fields.
export function initTaskDialog(app) {
const { modal } = app;

const dialogHost = {
  el: modal,
  show: () => modal.showModal(),
  hide: () => modal.close(),
  shown: () => modal.open,
  setReads(on) { app.cancelBtn.textContent = on ? 'Close' : 'Cancel'; },
  scroller: modal,
  popups: modal,   // only what is in the dialog shows over it
  mayFocus: () => true,
  // Closed as its save goes out, back when that is refused.
  sent: () => modal.close(),
  saved: () => {},
  refused: () => modal.showModal(),
};

app.cancelBtn.addEventListener('click', () => { app.hideSuggestions(); modal.close(); });
// Focus would stay on a field of the closed dialog, and the task app's keys
// (j/k, Enter, Esc …) ignore keys typed into a field. Esc's cancel comes
// at once (close only after the key), so the next key already works.
const blurInside = () => { if (modal.contains(document.activeElement)) document.activeElement.blur(); };
modal.addEventListener('cancel', blurInside);
modal.addEventListener('close', () => { app.hostClosed(); blurInside(); });
app.bindKeys(modal);

// The dialog covers the page: the list's keys and its refresh wait.
const dialogOpen = () => modal.open;

return { dialogHost, dialogOpen };
}
