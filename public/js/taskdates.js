// The dates of a task app's edit modal (js/taskedit.js), with their pickers
// and the warning when Start is after Due, its repeat, and its rare fields,
// shown when set or asked for. A date changed by hand takes its word out of the
// title (app.byHand).
import TasksCore from '../tasks-core.js';
import { openDatePicker } from './datepicker.js';
import { formatDate, todayStr } from './taskutil.js';

const { addDays } = TasksCore;

export function initTaskDates(app) {
// The fields a task rarely has (Repeat with Every and From done, Days
// before due, Keep after done) show only when set as the dialog opens, or
// once asked for: the line under the fields (.task-add-fields) has a button
// for each one not shown, which shows it and goes to it; Keep is ticked by
// it, since asking for the box is asking for that.
// A field stays for as long as the dialog is open, also emptied again.
const propsEl = document.getElementById('task-edit-props' + app.sfx);
const moreEl = document.getElementById('task-edit-more' + app.sfx);
const recNote = document.getElementById('task-edit-rec-note' + app.sfx);
// (Assignee is a field of its own above the boxes.)
const fieldEl = name => (name === 'assignee' ? app.form : propsEl).querySelector(`[data-field="${name}"]`);
const fieldShown = name => { const el = fieldEl(name); return !!el && !el.hidden; };
function showField(name, show = true) {
  const el = fieldEl(name);
  if (el) el.hidden = !show;
}
// Which buttons the line has: no Repeat for a keep task (it can't repeat),
// Days before due only with a due date.
function syncMore() {
  const can = {
    repeat: !app.keepCb.checked,
    lead: !!document.getElementById('task-edit-due' + app.sfx).value,
    keep: true,
  };
  let any = false;
  moreEl.querySelectorAll('[data-more]').forEach(btn => {
    btn.hidden = fieldShown(btn.dataset.more) || !can[btn.dataset.more];
    any = any || !btn.hidden;
  });
  moreEl.hidden = !any;
}
moreEl.addEventListener('click', e => {
  const name = e.target.closest('[data-more]')?.dataset.more;
  if (!name) return;
  showField(name);
  const box = { keep: app.keepCb }[name];
  if (box) {
    box.checked = true;
    box.dispatchEvent(new Event('change', { bubbles: true }));
  }
  syncDates('more');
  // A Repeat that is off (no date yet) can't take the focus: the first field that can.
  [...fieldEl(name).querySelectorAll('input, select')].find(el => !el.disabled)?.focus();
});

// Every N / From done are only meaningful with a repeat type: they show
// once Repeat is both enabled and set. "Every 2 weeks": the unit follows
// the type and the number.
const REC_UNIT = { daily: 'day', weekly: 'week', monthly: 'month', yearly: 'year' };
function syncRecFields() {
  const on = !app.recTypeSelect.disabled && !!app.recTypeSelect.value;
  const intervalEl = document.getElementById('task-edit-rec-interval' + app.sfx);
  intervalEl.disabled = !on;
  intervalEl.closest('.task-prop').hidden = !on;
  const unit = REC_UNIT[app.recTypeSelect.value] || '';
  document.getElementById('task-edit-rec-unit' + app.sfx).textContent =
    unit && (parseInt(intervalEl.value, 10) || 1) > 1 ? unit + 's' : unit;
  const rf = document.getElementById('task-edit-rec-from' + app.sfx);
  if (rf) {
    rf.disabled = !on;
    rf.closest('.task-prop').hidden = !on;
  }
}
app.recTypeSelect.addEventListener('change', syncRecFields);
document.getElementById('task-edit-rec-interval' + app.sfx).addEventListener('input', syncRecFields);

// ── Modal date triggers (custom calendar popup, no native <input type=date>) ──
// Each date field is a hidden <input> holding the value plus a visible button
// showing it; clicking the button opens the same in-page calendar the cards use.
function refreshDateTriggers() {
  app.form.querySelectorAll('.date-trigger').forEach(btn => {
    const input = document.getElementById(btn.dataset.dateTrigger);
    btn.textContent = input && input.value ? formatDate(input.value) : (btn.dataset.placeholder || 'Set date');
    btn.classList.toggle('date-trigger--set', !!(input && input.value));
  });
}
app.form.querySelectorAll('.date-trigger').forEach(btn => {
  btn.addEventListener('click', () => {
    const input = document.getElementById(btn.dataset.dateTrigger), of = app.opening()?.task?.id;
    openDatePicker(input.value || '', d => {
      if (app.opening()?.task?.id !== of) return;   // the panel shows another task by now
      input.value = d || '';
      const which = btn.dataset.dateTrigger === 'task-edit-due' + app.sfx ? 'due' : 'start';
      app.byHand(which + '_date');
      syncDates(which);
      if (app.lastOpening().host.keeps) btn.focus({ preventScroll: true });   // the picker had it: else the next key is the list's
    }, btn, todayStr(), app.lastOpening().host.popups);
  });
});

// "Days before due" is not stored: it is just another way to enter the start
// date, shown as the gap between the two dates (and that gap is what a
// recurring task carries to its next instance). `changed` says which field
// the user touched: typing a number ('lead') sets start = due − N; any other
// change recomputes the number from the two dates. Moving the due date never
// moves the start date — like the inline ⏰ edit, one edit changes one date.
// Also gates Repeat on having at least one date.
function syncDates(changed) {
  const leadEl  = document.getElementById('task-edit-lead' + app.sfx);
  const dueEl   = document.getElementById('task-edit-due' + app.sfx);
  const startEl = document.getElementById('task-edit-start' + app.sfx);
  const lead = leadEl.value.trim();
  if (changed === 'lead' && dueEl.value && lead !== '') {
    startEl.value = addDays(dueEl.value, -Math.max(0, parseInt(lead, 10) || 0));
  }
  if (changed !== 'lead') {
    const gap = (dueEl.value && startEl.value)
      ? Math.round((new Date(dueEl.value + 'T00:00:00') - new Date(startEl.value + 'T00:00:00')) / 86400000)
      : null;
    leadEl.value = gap != null && gap >= 0 ? gap : '';
  }
  // Only meaningful relative to a due date.
  leadEl.disabled = !dueEl.value;
  syncDateWarning(changed);
  refreshDateTriggers();
  // Repeat requires at least one date to be meaningful, and a keep task
  // never repeats (Keep and Repeat both say what happens after done).
  const noDate = !dueEl.value && !startEl.value;
  app.recTypeSelect.disabled = noDate || app.keepCb.checked;
  const why = app.keepCb.checked ? 'A keep task does not repeat.'
    : noDate ? 'To repeat, a task needs a due or start date.' : '';
  app.recTypeSelect.closest('.task-prop').title = why;
  // Said under the fields too, where Repeat shows and is off.
  recNote.hidden = !why || !fieldShown('repeat');
  recNote.textContent = why;
  syncRecFields();
  syncMore();
  app.syncPanel();   // set without an event
}
app.keepCb.addEventListener('change', () => syncDates('keep'));

// Start after Due: a hint under the dates with a one-click fix that moves
// the date not just changed (the deadline, or the start when Due was moved
// before it). It doesn't block saving: a late task may well start later.
const dateWarn = document.getElementById('task-edit-date-warn' + app.sfx);
const dateWarnFix = document.getElementById('task-edit-date-warn-fix' + app.sfx);
let dateWarnMove = null;   // 'due' | 'start'
function syncDateWarning(changed) {
  if (!dateWarn) return;
  const due = document.getElementById('task-edit-due' + app.sfx).value;
  const start = document.getElementById('task-edit-start' + app.sfx).value;
  const late = !!(due && start && start > due);
  dateWarn.hidden = !late;
  if (!late) return;
  if (changed === 'open') dateWarnMove = null;
  if (changed === 'due' || changed === 'start') dateWarnMove = changed === 'due' ? 'start' : 'due';
  if (!dateWarnMove) dateWarnMove = 'due';
  document.getElementById('task-edit-date-warn-text' + app.sfx).textContent =
    `Starts after its deadline (${formatDate(due)}).`;
  dateWarnFix.textContent = dateWarnMove === 'due'
    ? `Move deadline to ${formatDate(start)}` : `Move start to ${formatDate(due)}`;
}
dateWarnFix?.addEventListener('click', () => {
  const due = document.getElementById('task-edit-due' + app.sfx);
  const start = document.getElementById('task-edit-start' + app.sfx);
  if (dateWarnMove === 'due') due.value = start.value; else start.value = due.value;
  app.byHand(dateWarnMove + '_date');
  syncDates(dateWarnMove);
});
document.getElementById('task-edit-lead' + app.sfx).addEventListener('input', () => { syncDates('lead'); app.byHand('start_date'); });

return { showField, fieldEl, syncMore, syncDates };
}
