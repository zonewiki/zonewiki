// A task changed from outside while the panel beside the list shows it: by
// someone else, in another tab, by the user's own key or tick on its row. A
// field nobody typed in takes the new value; one typed in keeps what is typed,
// and the panel's foot shows the other value with Take it and Keep mine, which
// Save waits for (TasksCore.mergeOpened decides which; Two people on one task
// in docs/spec/tasks.md). What it knows of a change is on the opening
// (js/taskedit.js: outside, gone, left, sent). The dialog merges nothing but what
// its own save without an answer had sent: the list waits while it is open.
import TasksCore from '../tasks-core.js';
import { html, putHtml } from './html.js';
import { formatDate, showNotice } from './taskutil.js';

// Repeat's fields and Keep after done are one field of a merge.
const REPEAT = ['rec_type', 'rec_interval', 'rec_from', 'keep'];
const EVERY = { daily: 'day', weekly: 'week', monthly: 'month', yearly: 'year' };
const repeatWords = v => v.keep ? 'Keep after done' : !v.rec_type ? 'No repeat'
  : `Every ${v.rec_interval > 1 ? `${v.rec_interval} ${EVERY[v.rec_type]}s` : EVERY[v.rec_type]}${v.rec_from === 'completion' ? ', from done' : ''}`;
const dateWords = day => day ? formatDate(day) : 'No date';
const upper = word => word[0].toUpperCase() + word.slice(1);
const GONE = {
  gone: 'This task is no longer in this list. What you typed isn’t saved yet.',
  changed: 'This task was changed and is no longer in this list. Copy what you typed.',
};
const READS = 'You can only read this task now. What you typed isn’t saved: copy what you need.';

export function initTaskMerge(app) {
const { st } = app;
const outsideEl = document.getElementById('task-edit-outside' + app.sfx);

// The fields as the foot names them, each with the words of its value there.
const FIELDS = [
  ['title', 'The title was', v => v.title],
  ['description', 'The description was', v => v.description || '(empty)'],
  ['comment', 'The comment was', v => v.comment],
  ['tags', 'The tags were', v => v.tags.map(t => '#' + t).join(' ') || 'No tags'],
  ['assignee', 'The assignee was', v => v.assignee ? '@' + v.assignee : 'No one'],
  ['list', 'The list was', v => v.list ? app.listLabel(v.list) : 'Inbox'],
  ['due_date', 'The due date was', v => dateWords(v.due_date)],
  ['start_date', 'The start date was', v => dateWords(v.start_date)],
  ['importance', 'The importance was', v => upper(v.importance)],
  ['keep', 'The repeat was', repeatWords],
];
const keysOf = field => field === 'keep' ? REPEAT : [field];

// Nothing is put in while an input method is composing in the form: after it.
let composing = false;
app.form.addEventListener('compositionstart', () => { composing = true; });
app.form.addEventListener('compositionend', () => { composing = false; setTimeout(() => app.follow()); });

// The task shown, as the list has it now, into the form; true when it was
// another one than at the last merge. Not while a save is under way, whose
// answer is merged at its end: answer, with the fields that save sent, whose
// values there are this form's own (as the server keeps them).
function mergeOpening(answer = null, sent = []) {
  const mine = app.opening();
  if (mine?.sent && !mine.host.keeps) lookedFor(mine);
  if (!mine?.host.keeps || !mine.data) return false;
  if (composing) {
    if (answer) mine.answer = [answer, sent];
    return false;
  }
  if (mine.saving && !answer) return false;
  if (mine.answer) {
    const late = mine.answer;
    mine.answer = null;
    if (!answer) mergeOpening(...late);   // first, as it would have been
  }
  const task = answer || st.tasks.find(t => t.id === mine.task.id);
  if (!task) {
    mine.gone ||= 'gone';
    delete mine.outside.comment;
    if (!mine.reads) Object.assign(mine.outside, app.mergeComment());
    app.syncPanel();
    return false;
  }
  if (mine.gone) { mine.gone = ''; app.syncPanel(); }
  const comment = app.mergeComment(), drawn = JSON.stringify([task, app.writesTask(task)]);
  const changed = drawn !== mine.drawn;
  if (!changed && !Object.keys({ ...mine.outside, ...comment }).length) return false;
  const typed = app.readFields(), held = app.holdsText(), before = mine.task, { reads } = mine;
  mine.drawn = drawn;
  app.adopt(task);
  mine.left = mine.reads && (mine.left || held);
  const { write, move, conflict } = TasksCore.mergeOpened(mine.data, mine.seen, typed, TasksCore.formOf(task), mine.sent);
  if (sent.some(k => REPEAT.includes(k))) sent = [...sent, ...REPEAT];
  for (const k of sent) if (k in conflict) { move[k] = conflict[k]; delete conflict[k]; }
  const moved = ['list', 'private', 'space'].some(k => before[k] !== task[k]);
  settle(mine, typed, write, move, moved);
  mine.outside = mine.reads ? {} : { ...conflict, ...comment };
  if (mine.reads && !reads) app.holdKeys();   // the field with the focus may take none now
  app.drawAround(task);
  app.renderComments(task);
  const asIs = mine.seen.description === typed.description || 'description' in write;
  if ('description' in write || moved) app.redrawNotes(task, asIs);
  if (mine.left && !asIs) app.setNotesPreview(false, false);   // the text to copy, not its drawing
  app.syncPanel();
  return changed;
}

// In the dialog, only what a save without an answer had sent: arrived, it is no
// change any more, and the next save goes from what the task has now.
function lookedFor(mine) {
  const task = st.tasks.find(t => t.id === mine.task.id), typed = app.readFields();
  if (mine.saving || !task) return;
  const { write, move } = TasksCore.mergeOpened(mine.data, mine.seen, typed, TasksCore.formOf(task), mine.sent);
  settle(mine, typed, write, move);
}

// write goes into the form, and what it is held against (base) is then what it
// reads: a field may read a little otherwise than it was put. move: only what
// the form is held against. Either way the task's value was seen.
function settle(mine, typed, write, move, moved = false) {
  if (moved) app.relist();
  if (Object.keys(write).length) app.takeFields(write);
  const now = app.readFields(), base = { ...mine.data };
  const untouched = k => JSON.stringify(typed[k]) === JSON.stringify(base[k]);
  for (const k of Object.keys(now)) if (k in write || untouched(k)) base[k] = now[k];
  mine.data = { ...base, ...move };
  mine.seen = { ...mine.seen, ...write, ...move };
  // Answered, a value sent then is no longer this form's when found again.
  const left = Object.entries(mine.sent || {}).filter(([k]) => !(k in write || k in move));
  mine.sent = left.length ? Object.fromEntries(left) : null;
}

// The foot's lines, before Save: why it wasn't taken, and in the panel what
// changed outside. Drawn only where they changed: a button keeps
// the focus, and a screen reader says them once.
let drawnLines = '';
function drawOutside() {
  const at = app.opening(), mine = app.unsaved() ? at : null, why = !at?.host.keeps || mine ? at?.why : '';
  const words = !mine ? '' : mine.reads ? READS : GONE[mine.gone] || '';
  const fields = mine ? FIELDS.filter(([field]) => field in mine.outside) : [];
  const lines = !why && !words && !fields.length ? html`` : html`<div class="task-outside-box">${why && html`<p class="task-outside-words">${why}</p>`}${words && html`<p class="task-outside-words">${words}</p>`}${fields.map(([field, what, value]) => html`
    <div class="task-outside" role="group" aria-label="${what} changed outside this panel">
      <p>${what} changed outside this panel.</p>
      <div class="task-outside-text" tabindex="0">${value(mine.outside)}</div>
      <button type="button" class="btn btn-small" data-take="${field}">Take it</button>
      <button type="button" class="btn btn-small" data-keep="${field}">Keep mine</button>
    </div>`)}</div>`;
  if (String(lines) === drawnLines) return;
  drawnLines = String(lines);
  if (outsideEl.contains(document.activeElement)) app.holdKeys();
  putHtml(outsideEl, lines);
}
// Take it: the value shown, in the form. Keep mine: what is typed is held
// against the value shown, so Save writes over that one alone, and a further
// change is asked about again. The focus goes on to the next line's button.
const taken = name => `“${name}” wasn’t attached: you took the other text.`;
// Enter held down answers one line, not the next one unseen.
outsideEl?.addEventListener('keydown', e => { if (e.repeat && e.target.closest('button')) e.preventDefault(); });
outsideEl?.addEventListener('click', e => {
  const btn = e.target.closest('[data-take], [data-keep]'), mine = app.opening();
  if (!btn || !mine || mine.saving) return;
  const take = 'take' in btn.dataset, field = btn.dataset.take || btn.dataset.keep;
  const at = [...outsideEl.querySelectorAll('.task-outside')].indexOf(btn.closest('.task-outside'));
  // A file's placeholder goes with the text: its link would land in the other's.
  if (take && field === 'description') app.skipNotesUploads(taken);
  if (take && field === 'comment') app.skipCommentUploads(taken);
  const value = {};
  for (const k of keysOf(field)) { value[k] = mine.outside[k]; delete mine.outside[k]; }
  if (field === 'comment') app.settleComment(value.comment, take);
  else settle(mine, app.readFields(), take ? value : {}, take ? {} : value);
  if (take && field === 'description') app.redrawNotes(mine.task, true);
  app.syncPanel();
  app.follow();
  const next = [...outsideEl.querySelectorAll(take ? '[data-take]' : '[data-keep]')];
  (next[at] || next[0])?.focus();
});

// Whether a change from outside waits for its answer, which Save then says.
function outsideStops() {
  mergeOpening();
  if (!Object.keys(app.opening()?.outside || {}).length) return false;
  showNotice('Not saved: this task was changed meanwhile. Choose Take it or Keep mine first.');
  return true;
}

return { mergeOpening, drawOutside, outsideStops };
}
