// A task's history, who follows it, and its comments, as a task app's edit
// modal (js/taskedit.js) shows them. A comment and a follow are saved at
// once, by their own routes, not with the modal's Save.
import TasksCore from '../tasks-core.js';
import { markdownSurface } from './surface-markdown.js';
import { renderFigures } from './figures.js';
import { html, putHtml, trusted } from './html.js';
import { ICONS } from './icons.js';
import { sendJson } from './util.js';
import { bareTaskId } from './mdtext.js';
import { nameSince } from './tasknames.js';
import { commentStamp, noticeFromResponse, people, saysGone, shortDate, showNotice } from './taskutil.js';
import { highlightIn, renderTexts, textsOf } from './tasktexts.js';

// What a comment goes by here: its id; one written into the task's file by
// hand may have none, and goes by its time and text as read (behind a line
// break, which no id has). A change of it sends those as `was`, with the id
// it is to have (TaskComment in go/internal/tasklogic/tasks.go). An edit of
// any other sends its time and the text it began from (editStart).
const commentKey = c => c.id || `\n${JSON.stringify([c.at, c.text])}`;
function commentAsRead(key) {
  if (!key?.startsWith('\n')) return null;
  const [at, text] = JSON.parse(key);
  return { at, text };
}
const newCommentId = () => Array.from(crypto.getRandomValues(new Uint8Array(4)), b => b.toString(16).padStart(2, '0')).join('');

export function initTaskComments(app) {
const { st } = app;

// The modal's History section: the task's logged events, newest first
// (logEvent in go/taskstore.go), with its creation as the oldest. Closed on every open (anew);
// hidden for a new task. Tasks from before the log existed get their
// creation from created_at.
const historyDetails = document.getElementById('task-edit-history' + app.sfx);
const HISTORY_TEXT = {
  created: () => 'Created', done: () => 'Done', reopened: () => 'Reopened',
  wontdo: () => "Won't do", skipped: () => 'Skipped',
  private: () => 'Made private', shared: () => 'Made shared', moved: () => 'Moved to another space', listed: () => 'Added to a list', seen: () => 'Seen', mentioned: e => `Mentioned ${e.to || ''}`.trim(),
  described: () => 'Description changed',
  start: e => `Start ${historyDate(e.from)} → ${historyDate(e.to)}`,
  due: e => `Due ${historyDate(e.from)} → ${historyDate(e.to)}`,
  repeat: e => `Repeats: next ${historyDate(e.to)}`,
  assigned: e => (e.to ? `Assigned to ${e.to}` : 'Unassigned') + (e.from ? ` (was ${e.from})` : ''),
};
let drawnHistory = '';   // what renderHistory drew last
function historyDate(d) { return d ? shortDate(d) : '—'; }
function renderHistory(task, { anew = false } = {}) {
  const entries = (task?.history || []).filter(e => HISTORY_TEXT[e.event]);
  if (task?.created_at && !entries.some(e => e.event === 'created')) {
    entries.unshift({ at: task.created_at.slice(0, 16), event: 'created' });
  }
  historyDetails.hidden = !entries.length;
  if (anew) historyDetails.open = false;
  // (Only where it changed: what is selected in it, or has the focus, stays.)
  const drawing = JSON.stringify([task?.id, task && app.taskList(task), entries]);
  if (drawing === drawnHistory) return;
  drawnHistory = drawing;
  // A series' occurrence names the one before it, where that one's
  // comments are: they stay on the occurrence they were written on.
  const list = task && app.taskList(task);
  const before = task?.spawned_from ? html`<li><a class="task-history-before" href="/tasks?${String(new URLSearchParams({
    task: task.spawned_from, view: 'closed', ...(list ? { list } : {}) }))}">The occurrence before →</a></li>` : '';
  document.getElementById('task-edit-history-count' + app.sfx).textContent = entries.length || '';
  putHtml(document.getElementById('task-edit-history-list' + app.sfx), html`${entries.slice().reverse().map(e =>
    html`<li><span class="task-history-at">${commentStamp(e)}</span> ${HISTORY_TEXT[e.event](e)}</li>`)}${before}`);
}

// The modal's Follow line (in a team, a shared task that is there): who
// follows it, and the button that makes the user one of them or no longer.
// Saved at once, as a comment is (app.setFollow): it is no field of the form.
const followLine = document.getElementById('task-edit-follow' + app.sfx);
const followBtn = document.getElementById('task-edit-follow-btn' + app.sfx);
function renderFollow(task) {
  const shows = !!task && !task.private && document.body.dataset.team === '1' && !!people.me;
  followLine.hidden = !shows;
  if (!shows) return;
  // In a list the user follows, the task is followed with it (listSince).
  const names = task.followers || [], byList = !!people.listSince(task);
  const mine = names.includes(people.me) || byList;
  const others = names.filter(n => n !== people.me);
  const who = [...(mine ? [byList && !names.includes(people.me) ? `you (with the list ${app.listLabel(app.taskList(task))})` : 'you'] : []), ...others];
  putHtml(document.getElementById('task-edit-followers' + app.sfx),
    who.length ? html`${ICONS.watching} Followed by ${who.join(', ')}` : html``);
  followBtn.textContent = mine ? 'Unfollow' : 'Follow';
  followBtn.dataset.follow = mine ? '0' : '1';
}
followBtn?.addEventListener('click', async () => {
  const id = document.getElementById('task-edit-id' + app.sfx).value;
  const mine = app.opening();
  if (!id || !mine) return;
  const updated = await app.setFollow(id, followBtn.dataset.follow === '1');
  if (updated && app.opening() === mine) renderFollow(updated);
});

// The modal's Comments: markdown, a line or several, newest first. They are
// saved at once through their own routes (not with Save), so a comment is
// never lost to Cancel. Hidden for a new task. "Write a comment…" shows the field
// (Ctrl+Enter or Add saves it, Cancel puts it away, and Esc, but in the panel
// a text typed); ✎ puts the
// field in a comment's place, with its text (the opening's editingCid is the
// comment it edits, null a new one); × deletes one with undo.
const commentsBox = document.getElementById('task-edit-comments' + app.sfx);
const commentBox = document.getElementById('task-edit-comment-box' + app.sfx);
const commentOpenBtn = document.getElementById('task-edit-comment-open' + app.sfx);
const commentAddBtn = document.getElementById('task-edit-comment-add' + app.sfx);
const commentList = document.getElementById('task-edit-comment-list' + app.sfx);
// The field, as the markdown surface (js/surface-markdown.js) has it: the
// page editor's markdown helpers, lists go on, [[ completes pages, a pasted
// URL asks for its name, a pasted or dropped file is uploaded.
const commentSurface = markdownSurface(document.getElementById('task-edit-comment' + app.sfx), { tabIndents: false, page: () => app.taskTextPage(), ...app.formUploads });
st.commentsTaskId = null;
let drawnComments = '';   // what renderComments drew last
// The id each comment without one is given by the change begun last, by its key.
const givenIds = new Map();
const commentId = key => givenIds.get(key) ?? key;
const findComment = (task, key) => key ? task?.comments?.find(c => commentKey(c) === key) ?? task?.comments?.find(c => c.id === commentId(key)) : undefined;
// What an edit of task's comment at key says it was: text, or, while it has no
// id, what tells it.
function editStart(task, key, text) {
  const comment = findComment(task, key);
  return commentAsRead(key) && !comment?.id ? commentAsRead(key) : { at: comment?.at ?? '', text };
}
// The comment at key once a write has given each an id: told by its time and
// text as that write keeps them (CleanCommentList); undefined for two alike.
function commentSince(task, key) {
  const was = commentAsRead(key);
  const alike = was && task?.comments?.filter(c => c.at === was.at.slice(0, 16) && c.text === was.text.trim());
  return alike?.length === 1 ? alike[0] : undefined;
}
const commentItem = cid => cid ? [...commentList.children].find(li => li.dataset.comment === cid) : null;
function renderComments(task) {
  st.commentsTaskId = task?.id || null;
  commentsBox.hidden = !task;
  if (!task) return;
  const comments = task.comments || [];
  document.getElementById('task-edit-comments-count' + app.sfx).textContent = comments.length || '';
  // A comment is its author's: only they edit it, and delete it (its
  // space's owners delete any: MayChangeComment in
  // go/internal/wiki/taskby.go); one by no one, from before the wiki was named, is anyone's.
  const own = c => !c.by || c.by === people.me;
  const list = comments.slice().reverse().map(c => {
    // The server's rendered comment (renderMd, then defuseHTML), or its
    // text escaped (plainHtml) while that is fetched.
    return { c, body: app.htmlOf('comments', task, c.text), own: own(c), drops: own(c) || app.ownsSpaceOf(task) };
  });
  // Drawn again only where it changed, and not while a comment is edited in
  // its place: the field, its caret and a half-composed input stay in the
  // document. Closed, the list is drawn (closeCommentBox).
  const drawing = JSON.stringify([task.id, list]);
  if (drawing !== drawnComments && !(commentList.contains(commentBox) && !commentBox.hidden)) {
    drawnComments = drawing;
    drawComments(list);
  }
  if (!commentBox.hidden) placeCommentBox();
}
function drawComments(list) {
  if (commentList.contains(document.activeElement)) app.holdKeys();
  const editBtn = html`<button type="button" class="task-comment-btn" data-comment-action="edit" tabindex="-1" title="Edit" aria-label="Edit comment">${ICONS.edit}</button>`;
  const deleteBtn = html`<button type="button" class="task-comment-btn" data-comment-action="delete" tabindex="-1" title="Delete" aria-label="Delete comment">${ICONS.close}</button>`;
  putHtml(commentList, html`${list.map(({ c, body, own, drops }) =>
    html`<li data-comment="${commentKey(c)}"><span class="task-history-at">${commentStamp(c)}</span><div class="task-comment-text task-comment-body page-content" data-rendered>${trusted(body)}</div>${own ? editBtn : ''}${drops ? deleteBtn : ''}</li>`)}`);
  // What the comments hold (links, checkboxes) is no stop for Tab either.
  commentList.querySelectorAll('a, input, summary').forEach(el => { el.tabIndex = -1; });
  // Ticking a box in one would save nothing.
  commentList.querySelectorAll('input').forEach(box => { box.disabled = true; });
  highlightIn(commentList);
  renderFigures(commentList);
}
// The field goes where it is used: in the edited comment's place, or (a new
// comment, or the edited one is gone) above the list. Where it stands there
// already it isn't moved, which would take its focus.
function placeCommentBox() {
  const li = commentItem(app.lastOpening().editingCid);
  if (li) {
    li.classList.add('task-comment-editing');
    if (commentBox.parentNode !== li) li.append(commentBox);
  } else {
    app.lastOpening().editingCid = null;
    if (commentBox.nextElementSibling !== commentList) commentList.before(commentBox);
  }
  commentAddBtn.textContent = app.lastOpening().editingCid ? 'Save' : 'Add';
}
function openCommentBox(cid = null, text = '', focus = true) {
  commentItem(app.lastOpening().editingCid)?.classList.remove('task-comment-editing');
  app.lastOpening().editingCid = cid;
  Object.assign(app.lastOpening(), { commentWas: cid ? text.trim() : '', commentSent: null });
  commentSurface.setText(text);
  commentBox.hidden = false;
  commentOpenBtn.hidden = true;
  commentOpenBtn.setAttribute('aria-expanded', 'true');
  placeCommentBox();
  syncCommentAdd();
  app.syncPanel();
  if (focus) commentSurface.focus({ atEnd: true });
}
// How many of the user's own comments on task say text.
const saying = (task, text) => (task?.comments || []).filter(c => (!c.by || c.by === people.me) && c.text.trim() === text).length;
// A comment of task to be kept (keepText), should its save not be taken.
const toKeep = (task, comment, cid, was) => ({ key: nameSince(st.tasks, task.id), title: task.title, list: task.list || '', comment, cid, was, had: saying(task, comment) });
// Back in the field: an edit where its comment is there still, which may arrive
// yet. False: it has arrived, though its answer was lost.
function takeComment({ comment, cid, was, had }) {
  const task = taskOf(st.commentsTaskId);
  if (saying(task, comment) > had) return false;
  const edited = findComment(task, cid) ?? commentSince(task, cid);
  openCommentBox(edited && commentKey(edited), comment, false);
  if (edited) Object.assign(app.lastOpening(), { commentWas: was, commentSent: comment });
  return true;
}
function closeCommentBox() {
  emptyCommentBox();
  // The comments may have changed while one was edited in its place.
  if (taskOf(st.commentsTaskId)) renderComments(taskOf(st.commentsTaskId));
}
function emptyCommentBox() {
  commentItem(app.lastOpening().editingCid)?.classList.remove('task-comment-editing');
  Object.assign(app.lastOpening(), { editingCid: null, commentWas: '', commentSent: null });
  commentSurface.setText('');
  commentBox.hidden = true;
  commentList.before(commentBox);
  commentOpenBtn.hidden = false;
  commentOpenBtn.setAttribute('aria-expanded', 'false');
  app.syncPanel();
}
// Cancel and Esc. Not while a comment is being saved: refused, its text
// would be nowhere. One whose Add waits for a file is dropped with it, and who
// waits for that save is let go at once, before another comment is begun.
function putAway() {
  const opening = app.lastOpening();
  if (opening.commenting) return;
  if (commentWait?.opening === opening) commentWait.dropped = true;
  skipCommentUploads(name => `“${name}” wasn’t attached: you cancelled the comment.`);
  closeCommentBox();
  commentOpenBtn.focus();
}
// Add (or Save) is a stop for Tab only with a comment to add.
function syncCommentAdd() { commentAddBtn.tabIndex = commentSurface.getText().trim() ? 0 : -1; }
commentSurface.onInput(syncCommentAdd);

// A comment of a task (by its name, or as it was held) written, a new one
// without cid, its key: the route answers
// with the task, which is taken in and drawn. Null
// when it refused or gave no answer (the network gone), false when the task or the comment isn't there, with a notice
// ("not deleted" for a DELETE). was: what an edit began from (editStart).
// quiet: undefined, without a notice, where it is refused as changed since.
async function commentWrite(of, method, text, cid, was = commentAsRead(cid), quiet = false) {
  const taskId = nameSince(st.tasks, typeof of === 'string' ? of : of.id);
  const failed = method === 'DELETE' ? 'Comment not deleted' : 'Comment not saved', mine = app.opening();
  // An edit that got no answer may be written all the same.
  const lost = () => { if (method === 'PUT' && mine) mine.commentSent = text; };
  let res;
  try {
    res = await sendJson(`/api/tasks/${encodeURIComponent(taskId)}/comments${cid ? `/${encodeURIComponent(commentId(cid))}` : ''}`,
      text || was ? { ...(text && { text }), ...(was && { was }) } : undefined, { method });
  } catch (_) { lost(); showNotice(`${failed}: no answer from Zonewiki`); return null; }
  if (res.status >= 500) lost();
  if (quiet && res.status === 409) return undefined;
  if (!res.ok) return saysGone(res, await noticeFromResponse(res, failed)) ? false : null;
  // A 200 that isn't the task (a proxy's page): as no answer.
  const updated = await res.json().catch(() => null);
  if (!updated?.id || bareTaskId(updated.id) !== bareTaskId(taskId)) { lost(); showNotice(`${failed}: no answer from Zonewiki`); return null; }
  await renderTexts(textsOf([updated]));
  const idx = app.takeAnswer(taskId, updated);
  if (idx !== -1) st.tasks[idx] = updated; else if (mine) keepComments(updated);
  if (mine && app.opening() === mine && st.commentsTaskId === updated.id) renderComments(updated);
  app.render();
  app.refreshOtherInstances(app.instanceId);
  return updated;
}
// Saves what the field holds (a new comment, or the edited one's text) and
// puts the field away; an empty or unchanged text only puts it away. False
// when the server refused or gave no answer, null when more was typed
// meanwhile: the field stays, with its text. False too when the dialog was closed
// meanwhile: it may be open on another task by now, whose field and Save
// this one's end leaves alone. 'dropped' when the field's Cancel ended it.
// A file still uploading into the field: the save waits for its link
// (commentWait), and goes on if the dialog is closed meanwhile, with the
// text as it was when Add was pressed (linksFor); Discard in the panel drops
// it. A second Add or Save meanwhile saves at once, without the files still
// uploading (pressed: no for a Save that asks again by itself, which waits).
// One pressed while the request is out waits for its end, then saves what was
// typed on.
// One too long is refused here, before it waits: the server's refusal could
// come once the dialog is closed, and the text be nowhere.
let commentWait = null;
async function saveComment(pressed = true) {
  const taskId = st.commentsTaskId;
  if (commentBox.hidden || !taskId) return true;
  const opening = app.opening();
  if (opening?.commenting) {
    const ok = await commentWait.done;
    return ok === null && app.opening() === opening ? saveComment() : ok;
  }
  if (commentWait?.opening === opening) {
    if (pressed) commentSurface.skipUploads();
    return commentWait.done;
  }
  const typed = commentSurface.getText(), { editingCid, commentWas, commentSent } = app.lastOpening();
  const tooLong = commentTyped() && TasksCore.commentTooLong(typed);
  if (tooLong) {
    showNotice(`Comment not saved: ${tooLong}`);
    if (opening?.host.mayFocus()) commentSurface.focus();
    return false;
  }
  const wait = { opening, done: null, dropped: false }, held = taskOf(taskId);
  commentWait = wait;
  const keeps = !!opening?.host.keeps;
  wait.done = commentSurface.linksFor(typed, { claim: !keeps }).then(texts => {
    if (wait.dropped) return 'dropped';
    if (app.opening() !== opening) return keeps ? false : writeClosed(held || { id: taskId }, texts, { cid: editingCid, known: [commentWas, commentSent] });
    return writeComment(st.commentsTaskId || taskId, opening);   // (by the name it has now)
  }).finally(() => { if (commentWait === wait) commentWait = null; });
  return wait.done;
}
// Add, on its own (the form's Save goes on after its comment).
async function addComment() {
  const opening = app.opening();
  let ok = false;
  try { ok = await saveComment(); } finally { if (opening && !opening.waits) app.saveEnded(opening, ok); }
  return ok;
}
// The task as the list holds it, or, gone from there, as the form took it in.
const taskOf = id => st.tasks.find(t => t.id === id) || (app.lastOpening().task?.id === id ? app.lastOpening().task : null);
// The comments of the opening's task, which the list no longer has.
function keepComments(task) {
  const { task: was } = app.lastOpening();
  if (was?.id === task.id) app.adopt({ ...was, comments: task.comments });
}
const editedComment = (taskId, cid) => findComment(taskOf(taskId), cid);
// Whether the field holds a text no one saved, or one whose save got no answer.
const commentTyped = () => !commentBox.hidden
  && (app.lastOpening().commentSent !== null || commentSurface.getText().trim() !== app.lastOpening().commentWas);
// The comment edited here, changed elsewhere (js/taskmerge.js): its text goes
// into the field while nothing is typed; else { comment: its text }, to be
// asked about.
function mergeComment() {
  const mine = app.lastOpening();
  const now = !commentBox.hidden && !mine.commenting && editedComment(st.commentsTaskId, mine.editingCid)?.text.trim();
  if (typeof now !== 'string' || now === mine.commentWas) return {};
  // The edit that got no answer had arrived: what was typed on stays.
  if (now === mine.commentSent) { settleComment(now, false); return {}; }
  if (commentTyped() && commentSurface.getText().trim() !== now) return { comment: now };
  settleComment(now, true);
  return {};
}
// The edit goes on from text, the comment as it is now; take: with it.
function settleComment(text, take) {
  Object.assign(app.lastOpening(), { commentWas: text, commentSent: null });
  if (take) commentSurface.applyText(text, { typed: false, scroller: app.lastOpening().host.scroller });
}
// The dialog closed or opened again while the comment waited for its
// files: saved all the same, as Add was pressed; the field (another
// opening's by now) is left alone. False: this opening is over; not taken, its
// text is kept (keepText). An edit (cid) only of the text it began from
// (known, with the one an edit without an answer had sent): the comment may
// have been edited again since, and that be on its way. Too long with its
// files' links, it is saved without them (bare): refused, its text would be
// nowhere.
async function writeClosed(task, { linked, bare }, { cid, known }) {
  const unlinked = TasksCore.commentTooLong(linked), text = (unlinked ? bare : linked).trim();
  const sayUnlinked = () => { if (unlinked) showNotice(`Comment saved without its file’s link: ${unlinked} with it`); };
  if (!text) return false;
  const { id } = task, kept = toKeep(task, text, cid, known[0]);
  const keep = gone => { app.keepText(kept, gone); return false; };
  let now;
  if (cid) {
    let why;
    do {
      if (app.lastOpening().commenting) await commentWait?.done;
      ({ task, why } = await app.loadFor(id));
    } while (app.lastOpening().commenting);
    // Given an id by another write meanwhile, it is told as it was read once
    // more: refused, the text would be nowhere.
    const comment = findComment(task, cid) ?? commentSince(task, cid);
    if (comment) cid = commentKey(comment);
    now = comment?.text.trim();
    if (now === text) sayUnlinked();
    if (now === text) return false;
    if (why === 'signed out') return keep();
    if (why || now !== undefined && !known.includes(now)) {
      showNotice(`Comment not saved: ${why ? 'no answer from Zonewiki' : 'it was changed meanwhile'}.`);
      return keep();
    }
  }
  // (An edit of no task found is sent: the answer tells one gone from one unread.)
  const add = !cid || task && now === undefined && !commentAsRead(cid);
  const saved = await (add ? commentWrite(id, 'POST', text) : commentWrite(id, 'PUT', text, cid, editStart(task, cid, now ?? known[0])));
  if (!saved) return keep(saved === false && (add || !task));
  sayUnlinked();
  return false;
}
async function writeComment(taskId, opening) {
  const text = commentSurface.getText().trim();
  if (!text || !commentTyped() || opening.commentSent === null && editedComment(taskId, opening.editingCid)?.text === text) { closeCommentBox(); return true; }
  const { editingCid: cid, commentWas: was } = opening, kept = toKeep(taskOf(taskId) || opening.task, text, cid, was);
  opening.commenting = true;
  app.syncPanel();
  let updated;
  try {
    updated = await sendComment(taskId, opening, text);
  } finally { opening.commenting = false; }
  if (app.opening() !== opening) {
    // (Of an edit, the comment isn't there, or its task: looked for.)
    if (updated === false && cid && !opening.host.keeps) return writeClosed(opening.task, { linked: text, bare: text }, { cid, known: [was] });
    if (!updated && !opening.host.keeps) app.keepText(kept, updated === false);
    return false;
  }
  if (updated === undefined) { app.outsideStops(); return false; }
  if (!updated) { if (opening.host.mayFocus()) commentSurface.focus(); return false; }
  // The field took what was typed on: locked, its keys would have been lost,
  // or in the panel the list's. That goes on as an edit of the comment saved.
  if (commentSurface.getText().trim() !== text) {
    const focused = commentSurface.hasFocus();
    opening.editingCid ||= updated.comments?.findLast(c => c.text === text)?.id || updated.comments?.at(-1)?.id || null;
    Object.assign(opening, { commentWas: text, commentSent: null });
    placeCommentBox();
    if (focused) commentSurface.focus();
    return null;
  }
  const hadFocus = commentBox.contains(document.activeElement);
  closeCommentBox();
  if (hadFocus) commentOpenBtn.focus();
  return true;
}
// The comment's request: the task then, null where it wasn't taken. An edit
// says the text it began from, and the server refuses it where the comment is
// another by now. In the panel, where a field stands open for long, the task is
// loaded first: undefined, and nothing is sent, where another text was saved
// elsewhere meanwhile, which the panel then asks about; one changed between the
// two is loaded once more (again). The dialog loads it where an edit got no
// answer: that one's text, if it arrived, is no one else's. Nor is it sent
// where no copy could be loaded to compare with: the opening's own says
// nothing. One deleted elsewhere is added as a new comment; one without an id
// that isn't there as it was read may only have changed: the server refuses
// its edit.
async function sendComment(taskId, opening, text, again = false) {
  const cid = opening.editingCid, { keeps } = opening.host;
  if (!cid) return commentWrite(taskId, 'POST', text);
  let task = taskOf(taskId), was = opening.commentWas;
  if (keeps || opening.commentSent !== null) {
    const loaded = await app.loadFor(taskId), { why } = loaded;
    task = loaded.task;
    if (app.opening() !== opening) return null;
    if (!task) {
      if (why !== 'signed out') showNotice(`Comment not saved: ${why ? 'no answer from Zonewiki' : 'this task is no longer in this list. Copy what you typed.'}`);
      return why ? null : false;
    }
    taskId = task.id;
    if (!st.tasks.some(t => t.id === taskId)) keepComments(task);
    const now = findComment(task, cid)?.text.trim();
    if (now === opening.commentSent || now === text) was = now;
    else if (keeps && now !== undefined && now !== was) return undefined;
  }
  if (!findComment(task, cid) && !commentAsRead(cid)) return commentWrite(taskId, 'POST', text);
  const updated = await commentWrite(taskId, 'PUT', text, cid, editStart(task, cid, was), !!keeps && !again);
  return updated === undefined ? sendComment(taskId, opening, text, true) : updated;
}
// After the surface's own keys (registered when it was made): the
// completion's Esc comes first.
commentSurface.element.addEventListener('keydown', e => {
  if (e.defaultPrevented) return;   // the completion's key
  // Esc puts the field away, not the modal. In the panel a text typed stays,
  // and Esc is the panel's (js/taskkeys.js).
  if (e.key === 'Escape') {
    if (app.lastOpening().host.keeps && commentSurface.getText().trim() && commentTyped()) return;
    e.preventDefault(); e.stopPropagation(); putAway();
  }
});
commentOpenBtn.addEventListener('click', () => openCommentBox());
commentAddBtn.addEventListener('click', addComment);
document.getElementById('task-edit-comment-cancel' + app.sfx).addEventListener('click', putAway);
commentList.addEventListener('click', async e => {
  const btn = e.target.closest('[data-comment-action]');
  const li = btn?.closest('[data-comment]');
  if (!li || !st.commentsTaskId) return;
  const at = app.opening();
  // What the field holds is saved before it is used for another comment.
  const ok = await addComment(), taskId = st.commentsTaskId;
  if (!ok || app.opening() !== at) return;
  // Cancelled while it waited: another one may be begun by now.
  if (ok === 'dropped' && btn.dataset.commentAction === 'edit') return;
  const task = st.tasks.find(t => t.id === taskId);
  const comment = findComment(task, li.dataset.comment) ?? commentSince(task, li.dataset.comment);
  if (!comment) return;
  const cid = commentKey(comment);
  if (!comment.id) givenIds.set(cid, newCommentId());
  if (btn.dataset.commentAction === 'delete') {
    app.dismissUndo();
    commentWrite(taskId, 'DELETE', '', cid).then(ok => {
      if (ok) app.showUndo('Comment deleted', () => {
        const mine = app.opening();
        return app.undoWrite(ok).then(t => {
          if (t && mine && app.opening() === mine && st.commentsTaskId === t.id) renderComments(t);
          return t;
        });
      });
    });
    return;
  }
  openCommentBox(cid, comment.text);
});

// A Save while files upload into the comment field goes on without them.
const skipCommentUploads = words => commentSurface.skipUploads(words);
const commentUploading = () => commentSurface.uploading();
// The dialog opens on a task (null: a new one).
function startComments(task) {
  emptyCommentBox();
  drawnComments = '';
  renderComments(task);
}
// A task that can only be read by now keeps the comment being written, to copy.
const setCommentReads = reads => commentSurface.setReadOnly(reads);
// The modal's Alt+C: to the field, opened if it isn't.
function toComment() {
  if (commentBox.hidden) openCommentBox(); else commentSurface.focus();
}
// The menu's Tell…: the field with the @ that offers the names (beside what is
// typed in it already, just the field).
function startTell() {
  if (commentTyped()) { commentSurface.focus(); return; }
  openCommentBox(null, '@');
  syncCommentAdd();
  commentSurface.updateCompletion();
}
// The comment field, or something in it.
const isCommentField = node => commentSurface.element.contains(node);

return { renderHistory, renderFollow, renderComments, saveComment, addComment, commentTyped, skipCommentUploads, commentUploading, startComments, takeComment, toComment, startTell, isCommentField, mergeComment, settleComment, setCommentReads };
}
