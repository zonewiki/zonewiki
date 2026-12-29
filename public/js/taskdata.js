// @ts-check
// The task app's tasks, read and written (tasks.js initTasksInstance): the
// list fetched and kept in app.st.tasks, a task created, changed, completed,
// skipped or closed undone through /api/tasks, each change redrawn and told to the
// page's other task lists, and the Undo toast that takes one back. What it
// uses of the app comes in app (its state in app.st).

import TasksCore from '../tasks-core.js';
import { pageScopes, refreshDueBadge } from './chrome.js';
import { askedWrite, formatDate, loadPeople, noticeFromResponse, people, placeToast, plainTitle, setPeople, showNotice, signedOut, startsAfterDeadline, todayStr } from './taskutil.js';
import { keepRendered, renderTexts, textsOf } from './tasktexts.js';
import { bareTaskId } from './mdtext.js';
import { idElsewhere, newNames, sameTask, spaceName, takeNames } from './tasknames.js';
import { closingOf, notUndone, putTask, sendJson, toast, undoOfClosing } from './util.js';

/** @typedef {import('../tasks-core.js').Task} Task */
/** @typedef {import('../tasks-core.js').News} News */
// A list the user sees (the task app's data-lists: listChoice in
// go/internal/web/tasksembed.go).
/** @typedef {{ref: string, name: string, private: boolean, space: string, space_title: string, group?: string, members?: string[], following?: string, owns?: boolean, reads?: boolean}} ListChoice */
// What this file uses of the app's state and of the app, by name: one more
// of either is added here, and a misspelled one is found by tsc.
/**
 * @typedef {object} TaskTab a filter tab (tasktabs.js tabs)
 * @property {number} index
 * @property {string} name
 * @property {string} words
 * @property {number|null} limit
 * @property {string} group
 * @property {string} sort
 * @property {boolean} own
 *
 * @typedef {object} TaskState
 * @property {Task[]} tasks
 * @property {Map<string, Task>} ticked
 * @property {Map<string, News|undefined>} news
 * @property {(() => unknown)|null} pendingUndo
 * @property {string} activeView
 * @property {TaskTab|null} tab
 * @property {string} cut
 * @property {number} [loadedAt]
 * @property {boolean} closedLoaded
 * @property {number|null} closedCount
 * @property {number} closedLimit
 * @property {number} [closedTotal]
 * @property {string} [closedAsked]
 * @property {string} closedYear
 * @property {string[]} closedYears
 */
/**
 * @typedef {object} TaskApp
 * @property {TaskState} st
 * @property {HTMLElement} appEl
 * @property {HTMLElement} listEl
 * @property {string} instanceId
 * @property {boolean} headless
 * @property {boolean} initUpdates
 * @property {boolean} ownsOrder
 * @property {string} listHome
 * @property {string} thisYear
 * @property {ListChoice[]} listChoices
 * @property {() => void} render
 * @property {() => void} syncClosedLink
 * @property {(exceptId: string) => void} refreshOtherInstances
 * @property {() => boolean} busy
 * @property {() => {task: Task|null}} lastOpening
 * @property {(now: (id: string) => string) => void} renameForm
 * @property {(ids: string[]|null) => void} setOwnOrder
 * @property {(t: Task) => boolean} inScope
 * @property {(t: Task) => News|null} newsOf
 * @property {(t: Task) => string|null} taskList
 * @property {(ref: string) => string} listLabel
 * @property {() => string} scopeQuery
 * @property {() => string} filterQuery
 * @property {() => string} closedTabWords
 * @property {() => string|null} activeSort
 * @property {(id: string, day: string) => Promise<unknown>} planOnDay
 * @property {(question: string) => Promise<boolean>} confirmMove
 * @property {(tasks: Task[]) => Promise<boolean>} confirmOpenSubtasks
 */

const { matchesFilter, parseFilter } = TasksCore;

// The open tasks a page view brings along (go/internal/web/tasksembed.go tasksInitial),
// with their notes' and comments' HTML: the task lists the page starts with
// draw from them, with no request. Each gets its own copy, as each would
// from /api/tasks. Only at the page's start (tasks.js forgets them once its
// lists have started): a list that starts later asks the server, which may
// know more by then. The block is a <script> of JSON, the first child of the
// first list's own element: never looked up by an id, which a page's raw HTML
// could give one of its elements first (with "rendered" notes of its own,
// which would go into the cards as HTML), and raw HTML makes no <script>
// (go/markdown.go defuseHTML).
const INITIAL = '.tasks-app > script.tasks-initial[type="application/json"]';
/** @type {string|undefined} */
let initialJSON;   // undefined: not looked for yet; '': none
/** @type {string[]|null} */
let initialOrder = null;   // with them: what the user ranked in My tasks (ids), null for nothing
/** @returns {Task[]|null} */
function initialTasks() {
  if (initialJSON === undefined) {
    initialJSON = '';
    try {
      const data = JSON.parse(/** @type {Element} */ (document.querySelector(INITIAL)).textContent);   // none: thrown, caught below
      if (data.people) setPeople(data.people);
      if (data.word) document.body.dataset.tasksWord = data.word;
      if (Array.isArray(data.order)) initialOrder = data.order;
      if (Array.isArray(data.tasks)) {
        keepRendered(textsOf(data.tasks), data);
        initialJSON = JSON.stringify(data.tasks);
      }
    } catch (_) {}
  }
  return initialJSON ? JSON.parse(initialJSON) : null;
}
export function forgetInitialTasks() { initialJSON = ''; }

/** @param {TaskApp} app */
export function initTaskData(app) {
const { st } = app;

// ── Undo toast ────────────────────────────────────────────────────────────

/** @type {number|null} */
let undoTimer = null;
/** @type {HTMLElement|null} */
let undoToastEl = null;
let undoMsg = '';

function dismissUndo() {
  if (undoTimer) { clearTimeout(undoTimer); undoTimer = null; }
  if (undoToastEl) { undoToastEl.remove(); undoToastEl = null; }
  st.pendingUndo = null;
}

// An action that writes first and arms its undo after the response calls
// dismissUndo() before the write: until its own undo is armed, Ctrl+Z (or
// the old toast's button) would otherwise undo the action before it.
/** @param {string} msg @param {() => unknown} undoFn */
function showUndo(msg, undoFn) {
  dismissUndo();
  st.pendingUndo = undoFn;
  undoMsg = msg;
  undoToastEl = toast(msg, triggerUndo);
  placeToast(undoToastEl);
  undoTimer = setTimeout(dismissUndo, 6000);
}

// An action that is one write: `write` answers what it came to, and only
// what went through (true, a task) is said as done, with its undo, which is
// given that answer.
/** @template T @param {string} msg @param {() => Promise<T|null>} write @param {(done: T) => unknown} undoFn */
async function withUndo(msg, write, undoFn) {
  dismissUndo();
  const done = await write();
  if (done) showUndo(msg, () => undoFn(done));
  return done;
}

// An undo that answers false or null didn't happen, and has said why: it is
// offered again, unless another action's is by now.
async function triggerUndo() {
  const fn = st.pendingUndo, msg = undoMsg;
  if (!fn) return;
  dismissUndo();
  const done = await fn();
  if ((done === false || done === null) && !st.pendingUndo) showUndo(msg, fn);
}

// ── API ────────────────────────────────────────────────────────────────────

// /api/tasks returns only open tasks, so replacing `tasks` drops the
// closed ones: they count as not loaded again (tasksGen tells a closed
// load in flight that its merge target is gone).
// The notes' and comments' HTML of a list's tasks, before it is drawn, so no
// card shows plain text. Not of a long list (over LAZY_FROM tasks): there
// each card's texts are fetched when its details are opened
// (taskview.js setExpanded), and the list is there without every
// description of the wiki rendered and sent. (The page does the same with
// the tasks it brings along: tasksInitial in go/internal/web/tasksembed.go.)
const LAZY_FROM = 150;
const lazyTexts = list => list.length > LAZY_FROM ? Promise.resolve(false) : renderTexts(textsOf(list));
let tasksGen = 0;
let wrote = 0;   // the answers to this list's writes of one task so far
let started = false;
// forForm (loadFor): signed out is said, and thrown apart from other failures.
const SIGNED_OUT = new Error('signed out');
async function fetchTasks({ forForm = false } = {}) {
  // The first time, the tasks the page came with. Who can be
  // assigned comes with them (or is asked for once): the cards and the
  // filter's @me and @none go by it.
  const initial = !started && initialTasks();
  started = true;
  // The word of the tasks held (the Zone-Tasks header; js/chrome.js compares
  // it with the server's every minute).
  // A list asks for the tasks of its scope (the server's rule is the one
  // inScope has); My tasks for its own order with them (app.ownsOrder).
  // held=: what the page's lists hold, so the word is of all of them.
  const query = [app.scopeQuery().slice(1), app.ownsOrder ? 'with=order' : '',
    pageScopes() ? 'held=' + encodeURIComponent(pageScopes()) : ''].filter(Boolean).join('&');
  const load = () => fetch('/api/tasks' + (query ? '?' + query : '')).then(async res => {
    if (forForm && signedOut(res)) throw SIGNED_OUT;
    const word = res.headers.get('Zone-Tasks');
    if (word) document.body.dataset.tasksWord = word;
    const data = await res.json();
    if (!app.ownsOrder) return data;
    app.setOwnOrder(data.order);
    return data.tasks;
  });
  if (initial && app.ownsOrder) app.setOwnOrder(initialOrder);
  // An answer that a write of this list overtook (updateTask's, answered
  // while the tasks were on their way: `wrote`) is from before it, and
  // would put the task back as it was: asked again.
  /** @type {Task[]} */
  let fetched;
  /** @type {Map<string, string>} */
  let names;
  const named = t => names.has(t.id) ? { ...t, id: names.get(t.id) } : t;
  let at, first = true;
  do {
    at = wrote;
    const [all] = await Promise.all([(first && initial) || load(), loadPeople()]);
    first = false;
    names = newNames(held(), all);
    if (app.initUpdates) {
      // Updates: the tasks with news, open or closed, each with the news it
      // came with (st.news); and those shown before that have none anymore
      // (read since: the server no longer answers them), as they are held, so
      // a card stays until the page is left.
      fetched = all.filter(t => t.news);
      for (const t of fetched) st.news.set(t.id, t.news);
      const have = new Set(fetched.map(t => t.id));
      fetched.push(...st.tasks.filter(t => st.news.has(t.id)).map(named).filter(t => !have.has(t.id)));
    } else {
      fetched = all.filter(t => app.inScope(t) && !t.closed_at);
    }
    await lazyTexts(fetched);
  } while (at !== wrote);
  takeNames(app, names);
  // A ticked task that is open again (reopened somewhere else) is as the
  // server says. (A keep task stays open when ticked.)
  for (const [id, was] of st.ticked) {
    if (!was.keep && !tickSaves.has(was) && fetched.some(t => t.id === id)) st.ticked.delete(id);
  }
  // The ticked tasks are closed, which the server didn't answer: they stay
  // held as they are, for what acts on their cards (the menu, Space, the
  // dialog).
  const have = new Set(fetched.map(t => t.id));
  // On Closed all closed ones do, until loadClosed puts the new page in their
  // place: the list doesn't blink, and the selection stays.
  const holds = t => st.activeView === 'closed' || st.ticked.has(t.id);
  fetched.push(...st.tasks.map(named).filter(t => t.closed_at && holds(t) && !have.has(t.id)));
  st.tasks = fetched;
  st.loadedAt = Date.now();
  tasksGen++;
  st.closedLoaded = false;
  app.render();
  // The list shows its tasks (data-loaded; on Closed once those are there
  // too). The browser tests wait for it before they act; nothing else
  // reads it.
  const loaded = () => { app.appEl.dataset.loaded = '1'; };
  if (st.activeView === 'closed') fetchClosed().then(loaded, loaded);
  else loaded();
  refreshClosedCount();
}

// Closed is not a tab: a link under the list opens it, labelled with the
// number of closed tasks. The count comes from the server because the
// closed tasks themselves are only loaded when the view is opened.
st.closedCount = null;
async function refreshClosedCount() {
  if (app.initUpdates) return;   // no Closed view
  try {
    const res = await fetch('/api/tasks/closed-count' + app.scopeQuery());
    if (res.ok) { st.closedCount = (await res.json()).count; app.syncClosedLink(); }
  } catch (_) {}
}

// Reload this instance from the server, honoring its current tab. Used to
// pull in changes made by another embed on the same page.
async function refresh() {
  await fetchTasks();
  if (st.activeView === 'closed') await fetchClosed();
}
// The same for a form that goes on by it, with its task id as the server has it
// now (its name may be another): null where neither the list nor the closed
// tasks have it. why: another task has its id, so it can't be told (not sure);
// or nothing was loaded; that the user is signed out has been said.
/** @param {string} id @returns {Promise<{task: Task|null, why?: 'signed out'|'no answer'|'not sure'}>} */
async function loadFor(id) {
  const was = heldTask(id) || { id };
  let at, task;
  try {
    do {
      await fetchTasks({ forForm: true });
      if (st.activeView === 'closed') await closedNeeded();
      at = wrote;
      const open = st.tasks.filter(t => !t.closed_at);
      task = open[sameTask(open, was)] || await closedNow(was);
    } while (at !== wrote);
  } catch (e) { return { task: null, why: e === SIGNED_OUT ? 'signed out' : 'no answer' }; }
  return task || !idElsewhere(st.tasks, id) ? { task } : { task, why: 'not sure' };
}
// The task `was` among the closed ones. A list may hold a closed task as it was
// (one ticked, one beyond Closed's page): this one goes in its place.
/** @param {{id: string, space?: string, closed_at?: string|null}} was @returns {Promise<Task|null>} */
async function closedNow(was) {
  const year = was.closed_at?.slice(0, 4);
  const ask = async id => {
    const res = await fetch('/api/tasks/closed?' + new URLSearchParams({ limit: '1', task: id, ...(year ? { year } : {}) }));
    if (signedOut(res)) throw SIGNED_OUT;
    return (await closedPage(res)).tasks;
  };
  let found = await ask(was.id);
  // A bare id two have by now is answered with the first: ours by its space.
  if (was.space && sameTask(found, was) === -1 && idElsewhere(found, was.id)) found = await ask(`${bareTaskId(was.id)}@${was.space}`);
  const task = found[sameTask(found, was)] || null;
  await renderTexts(textsOf([task]));
  if (task) takeNames(app, newNames(held(), [task]));
  const closed = st.tasks.map(t => t.closed_at ? t : { id: '' }), idx = sameTask(closed, was);
  if (idx !== -1) {
    if (task && app.inScope(task)) st.tasks[idx] = task; else st.tasks.splice(idx, 1);
    app.render();
  }
  return task;
}
// A page of closed tasks; thrown where the answer is none: that isn't "no
// closed tasks", and those held stay.
/** @param {Response} res @returns {Promise<{tasks: Task[], total?: number}>} */
async function closedPage(res) {
  const page = res.ok ? await res.json() : null;
  if (!Array.isArray(page?.tasks)) throw new Error('no closed tasks answered');
  return page;
}

/** @type {Promise<void>|null} */
let closedLoading = null;
// (Not to be had: the tasks held stay, and the next refresh asks again.)
const fetchClosed = () => closedNeeded().catch(() => {});
function closedNeeded() {
  if (st.closedLoaded) return Promise.resolve();
  // One request at a time.
  return closedLoading ||= loadClosed().finally(() => { closedLoading = null; });
}
// What the Closed view asks the server for: the year, this list's scope,
// the filter field's words and the tab's it came from (closedTabWords), how many it shows (st.closedLimit) and the
// task a link names, which is among them however far down. The server
// answers that page and how many there are in all (st.closedTotal): a
// year of a team's closed tasks is far more than the view shows.
function closedQuery() {
  const q = new URLSearchParams(app.scopeQuery().slice(1));
  if (st.closedYear) q.set('year', st.closedYear);
  const words = `${app.filterQuery()} ${app.closedTabWords()}`.trim();
  if (words) q.set('q', TasksCore.filterAddresses(words, app.listHome));
  q.set('limit', String(st.closedLimit));
  const linked = new URLSearchParams(location.search).get('task');
  if (linked) q.set('task', linked);
  return q.toString();
}
async function loadClosed() {
  /** @type {Task[]} */
  let closed;
  let gen, asked, total = 0;
  // Only for the Closed view. If fetchTasks replaced `tasks` meanwhile (a
  // reload of the list while these were on their way), or the filter or
  // the number shown is another one by now, fetch again.
  loadClosedYears();
  do {
    gen = tasksGen;
    asked = closedQuery();
    const res = await fetch('/api/tasks/closed?' + asked);
    const page = await closedPage(res);
    closed = page.tasks.filter(app.inScope);
    total = page.total || 0;
    await lazyTexts(closed);
  } while (gen !== tasksGen || asked !== closedQuery());
  // The page in the place of the closed tasks held.
  takeNames(app, newNames(held(), closed));
  st.tasks = st.tasks.filter(t => !t.closed_at);
  const existingIds = new Set(st.tasks.map(t => t.id));
  for (const t of closed) {
    if (!existingIds.has(t.id)) st.tasks.push(t);
  }
  st.closedAsked = asked;
  st.closedTotal = total;
  st.closedLoaded = true;
  app.render();
}
// The Closed view shows what it asked for: when the filter, or how many it
// shows, is another one by now, it asks again (a moment after the last
// key).
/** @type {number|null} */
let closedSoon = null;
function closedStale() {
  if (st.activeView !== 'closed' || !st.closedLoaded || st.closedAsked === closedQuery()) return;
  clearTimeout(/** @type {number} */ (closedSoon));
  closedSoon = setTimeout(() => {
    if (st.activeView !== 'closed' || st.closedAsked === closedQuery()) return;
    st.closedLoaded = false;
    fetchClosed();
  }, 200);
}

async function loadClosedYears() {
  try {
    const res = await fetch('/api/tasks/closed-years' + app.scopeQuery());
    if (res.ok) { st.closedYears = (await res.json()).years; if (st.activeView === 'closed') app.render(); }
  } catch (_) {}
}

// Show another year in Closed: drop the loaded closed tasks (the
// match count in the other views counts whatever is loaded) and fetch that
// year's. tasksGen tells a load in flight that its year is gone.
/** @param {string} year */
function setClosedYear(year) {
  year = year === app.thisYear ? '' : year;
  if (year === st.closedYear) return;
  st.closedYear = year;
  st.tasks = st.tasks.filter(t => !t.closed_at);
  tasksGen++;
  st.closedLoaded = false;
  if (st.activeView === 'closed') fetchClosed();
  app.render();
}

// A write that got no answer (the network gone, the server down): said so,
// and taken as refused. A new task's create may have been made all the
// same: sent again, with the same id (withId in js/tasknotes.js), it is
// refused as one there is already (any refusal of such an id counts). Then
// the task of that id is looked for, and found it is taken as made, as an
// answer would have.
const NO_ANSWER = 'Not saved: no answer from Zonewiki';
const unanswered = new Set();
const madeMeanwhile = id => fetch('/api/tasks').then(r => r.ok ? r.json() : [])
  .then(ts => ts.find(t => bareTaskId(t.id) === id) || null).catch(() => null);
/** @param {Record<string, unknown>} data @returns {Promise<Task|null>} */
async function createTask(data) {
  let res;
  try {
    res = await sendJson('/api/tasks', data);
  } catch (_) {
    if (data.id) unanswered.add(data.id);
    showNotice(NO_ANSWER);
    return null;
  }
  const made = !res.ok && unanswered.has(data.id) ? await madeMeanwhile(data.id) : null;
  if (made) {
    res.text().catch(() => {});
    showNotice(`“${made.title}” was made when Zonewiki didn’t answer.`);
  }
  // A 200 that isn't the task (a proxy's page): as no answer, it may be made.
  const task = made || (res.ok ? await res.json().catch(() => null) : null);
  if (res.ok && !task?.id) {
    unanswered.add(data.id);
    showNotice(NO_ANSWER);
    return null;
  }
  if (task) {
    await renderTexts(textsOf([task]));
    const msg = leftViewMessage(null, task);
    if (app.inScope(task)) st.tasks.push(task);
    if (msg && !app.headless) showNotice(msg);
    app.render();
    refreshDueBadge(); refreshClosedCount();
    app.refreshOtherInstances(app.instanceId);
    return task;
  }
  await noticeFromResponse(res, 'Could not create task');
  return null;
}

// A task someone gave the user, which they now open (its dialog, its
// details): the server is told, once, and logs "seen" in its history. So
// it is no longer new to them (its news: its card's mark, the
// Tasks links' count), and whoever gave it sees that it arrived.
const seenSent = new Set();
/** @param {string} id */
function markSeen(id) {
  const news = st.tasks.find(t => t.id === id)?.news;
  if (!news) return null;
  // Once for one piece of news: a second look at the same news says nothing.
  const key = [id, news.kind, news.by, news.at].join('|');
  if (seenSent.has(key)) return null;
  seenSent.add(key);
  return updateTask(id, { seen: true });   // the task as it is now, for who shows its history
}
// The tasks with news for the user among those this list holds, and all of
// them seen at once (Updates' Mark all read): each as the server answers
// it, in the place of the one held, so its card stays, read. Answers those of
// the tasks given that it was done to; a refusal is said once for them all.
// markUnseen takes such looks back (Mark unread on a card, Undo after Mark all
// read): the tasks have their news again.
const updatesNow = () => st.tasks.filter(t => t.news);
const markAllSeen = () => setSeen(updatesNow(), true);
/** @param {Task[]} tasks */
function markUnseen(tasks) {
  const ids = new Set(tasks.map(t => bareTaskId(t.id)));
  for (const key of [...seenSent]) if (ids.has(bareTaskId(key.split('|')[0]))) seenSent.delete(key);
  return setSeen(tasks, false);
}
/** @param {Task[]} tasks @param {boolean} on @returns {Promise<Task[]>} */
async function setSeen(tasks, on) {
  const names = tasks.map(nameNow);
  if (!names.length || names.includes(null)) return [];
  const answers = await Promise.all(names.map(id => putTask(/** @type {string} */ (id), { seen: on }).catch(() => null)));
  const refused = answers.find(res => res && !res.ok);
  if (refused) await noticeFromResponse(refused, on ? 'Could not mark as read' : 'Could not mark as unread');
  else if (answers.includes(null)) showNotice(NO_ANSWER);
  const seen = await Promise.all(answers.map(res => res?.ok ? res.json().catch(() => null) : null));
  for (const t of seen) {
    const i = t ? sameTask(st.tasks, t) : -1;
    if (i !== -1) { takeNames(app, new Map([[st.tasks[i].id, t.id]])); st.tasks[i] = t; }
  }
  await renderTexts(textsOf(seen.filter(Boolean)));
  app.render();
  refreshDueBadge();
  app.refreshOtherInstances(app.instanceId);
  const others = await wentElsewhere(tasks, names, seen);
  return tasks.filter((t, i) => seen[i] && !others.includes(t));
}

// ── Names ─────────────────────────────────────────────────────────────────
// (What a task is called can change under the page: js/tasknames.js.)

// Every task held: the list's, the ticked ones, the form's.
const held = () => [...st.tasks, ...st.ticked.values(), app.lastOpening().task];
/** @param {string} id @returns {Task|null} */
const heldTask = id => held().find(t => t?.id === id) || null;
// The name to send for a task the page holds or held, asked right before each
// request and not kept, as a list may be read anew, and its names be others, while
// a dialog or an undo waits (an upload alone keeps it for all it sends: uploadTask
// in js/tasknotes.js). Its name in the list; gone from there while another
// space has its id, its full one, which reaches that copy or none. null, and
// said so, where its space isn't known: the server would take the first of that
// id, so nothing is to be sent.
/** @param {{id: string, space?: string}} task @returns {string|null} */
function nameNow(task) {
  const at = sameTask(st.tasks, task);
  if (at !== -1) return st.tasks[at].id;
  if (task.id !== bareTaskId(task.id) || !idElsewhere(st.tasks, task.id)) return task.id;
  if (task.space) return spaceName(task);
  showNotice('Not saved: another space has a task of this id now, and which one was meant can’t be told.');
  return null;
}
// Those of the tasks `was` whose bare id was sent (names: as each was) and
// which another space's copy answers under its full name: the page didn't know
// yet that there are two. The one held is as it was, so the answer isn't taken
// for it; the list is read anew, with the names, and it is said. Where only the
// one answered is there now, it is the one held, moved meanwhile, and only that
// is said. moves: the write may have moved it there itself.
/** @template {{id: string, space?: string}} T
 *  @param {T[]} was @param {(string|null)[]} names @param {(Task|null)[]} answers @param {boolean} [moves]
 *  @returns {Promise<T[]>} */
async function wentElsewhere(was, names, answers, moves = false) {
  const others = [], spaces = new Set();
  let moved = '', read;
  for (const [i, t] of was.entries()) {
    const id = names[i], now = answers.find(a => a && bareTaskId(a.id) === id);
    if (!t.space || !now || now.id === id || now.space === t.space) continue;
    read ??= await fetchTasks().then(() => true, () => false);
    const there = read ? await stillThere(t).catch(() => null) : null;
    if (there === false && (moves || !idElsewhere(st.tasks, now.id))) {
      if (!moves) moved = `The change went to the task in “${now.space}”; this page had it in “${t.space}”.`;
      continue;
    }
    // (Not to be read: it can't be said that there are two.)
    if (there === null) moved = `The change went to the task in “${now.space}”; this page has it in “${t.space}”. Look at both.`;
    else spaces.add(now.space);
    others.push(t);
  }
  if (moved) showNotice(moved);
  if (spaces.size) {
    const where = `in “${[...spaces].join('” and “')}”`;
    showNotice(was.length === 1 ? `Two spaces have a task of this id now, and the change went to the one ${where}, not to this one. Look at both.`
      : `Two spaces have a task of the same id now, and the change went to the one ${where}, not to the one chosen. Look at both.`);
  }
  if (others.length) app.render();
  return others;
}
// Whether the task is where it was, in its space, open (the list) or closed.
/** @param {{id: string, space?: string}} t */
async function stillThere(t) {
  const own = { ...t, id: spaceName(t) };
  return sameTask(st.tasks, own) !== -1 || !!await closedNow(own);
}
// Whether the fields sent may move a task to another space: its list, or that put back.
/** @param {Record<string, any>} data */
const movesTask = data => 'list' in data || 'list' in (data.undo?.fields || {});
// The answer to a write of the task id: what is held of it takes its name.
// Its row's place, -1 where it has none.
/** @param {string} id @param {Task} updated */
function takeAnswer(id, updated) {
  const at = st.tasks.findIndex(t => t.id === id);
  takeNames(app, new Map([[id, updated.id]]));
  return at !== -1 ? at : sameTask(st.tasks, updated);
}

// The fields data of a task, by its name now or as it was held (an undo, what
// waited for an answer: nameNow); a move to another space asked first
// (askedWrite). The task as it is now, or null (refused, or not said yes to).
/** @param {string|Task} of @param {Record<string, unknown>} data @returns {Promise<Task|null>} */
const updateTask = async (of, data) => (await writeTask(of, data)).task;
// The same, and why there is no task:
//   conflict    a text of it, or its closing, is another one by now (409);
//               quiet: the caller says so
//   refused     by the server, or signed out
//   unanswered  it may be written all the same: no answer, a page that isn't
//               the task, an error of the server's
//   no          the user didn't say yes to a move
/** @param {string|Task} of @param {Record<string, unknown>} data @param {{quiet?: boolean}} [opts]
 *  @returns {Promise<{task: Task|null, why?: 'conflict'|'refused'|'unanswered'|'no'}>} */
async function writeTask(of, data, { quiet = false } = {}) {
  const was = typeof of === 'string' ? heldTask(of) || { id: of } : of;
  let id = /** @type {string|null} */ (null), res;
  try {
    res = await askedWrite(yes => {
      id = nameNow(was);   // (another by the time a question is answered)
      return id && putTask(id, yes[''] ? { ...data, confirm: yes[''] } : data);
    }, app.confirmMove);
  } catch (_) { showNotice(NO_ANSWER); return { task: null, why: 'unanswered' }; }
  if (!id) return { task: null, why: 'refused' };
  if (!res) return { task: null, why: 'no' };
  // A 200 that isn't the task (a proxy's page): as no answer.
  const updated = res.ok ? await res.json().catch(() => null) : null;
  // (Its id may have a space now, or another: seen in two, or moved.)
  if (res.ok && (!updated?.id || bareTaskId(updated.id) !== bareTaskId(id))) { showNotice(NO_ANSWER); return { task: null, why: 'unanswered' }; }
  if (updated) {
    await renderTexts(textsOf([updated]));
    wrote++;
    if ((await wentElsewhere([was], [id], [updated], movesTask(data))).length) return { task: null, why: 'refused' };
    const idx = takeAnswer(id, updated);
    if (idx !== -1) {
      const before = st.tasks[idx];
      const msg = leftViewMessage(before, updated);
      if (app.inScope(updated)) st.tasks[idx] = updated;
      else st.tasks.splice(idx, 1);
      // (An undo has no undo of its own, and a status its action's.)
      if (msg && ('undo' in data || 'takes_back' in data)) showNotice(msg);
      else if (msg && !['completed', 'wont_do', 'skip'].some(k => k in data)) offerUndoLeave(msg, updated);
    }
    if (updated.kept) showNotice(notUndone(updated.kept));
    // Completion/skip/reopen of a recurring task spawns or removes an
    // instance server-side — re-fetch to pick it up.
    // A task reopened may have kept its place in My tasks, which the server
    // tells of open tasks alone.
    const reopened = app.ownsOrder && (data.completed === false || data.wont_do === false || 'takes_back' in data);
    if (reopened || updated.recurrence && (data.completed || data.skip || 'wont_do' in data)) {
      await fetchTasks();
    } else {
      app.render();
    }
    refreshDueBadge(); refreshClosedCount();
    app.refreshOtherInstances(app.instanceId);
    return { task: updated };
  }
  const conflict = res.status === 409 && ('was' in data || 'takes_back' in data);
  if (conflict && quiet) res.text().catch(() => {});
  // (After an error of the server's it may be written: "rejected" would be untrue.)
  else await noticeFromResponse(res, quiet && res.status >= 500 ? NO_ANSWER : 'Update rejected');
  // A status refused: the task was closed another way since the list was
  // drawn, and its card, still open, has no Reopen. Read anew.
  if (res.status === 400 && ['completed', 'wont_do', 'skip'].some(k => k in data)) await fetchTasks().catch(() => {});
  return { task: null, why: conflict ? 'conflict' : res.status >= 500 ? 'unanswered' : 'refused' };
}

// Follow the task, or no longer: the user is told of its news from now on
// (a comment, closed, reopened, given on) without it being theirs to do.
// Saved at once, with an undo; the task as it is then, or null.
/** @param {string} id @param {boolean} follow */
async function setFollow(id, follow) {
  const updated = await writeFollow(id, follow);
  if (updated) {
    showUndo(follow ? `You follow “${plainTitle(updated.title)}”: its news is under Updates` : `You no longer follow “${plainTitle(updated.title)}”`,
      () => writeFollow(updated, !follow));
  }
  return updated;
}
// In a list the user follows, the server keeps the task's Unfollow as
// theirs (setTaskUnfollowed in go/internal/wiki/listfollow.go): so does the page, before
// the write, so that the menu and is:following have it as it is then; put back
// when the write fails.
/** @param {string|Task} of @param {boolean} follow */
async function writeFollow(of, follow) {
  const id = typeof of === 'string' ? of : of.id;
  const before = st.tasks[sameTask(st.tasks, typeof of === 'string' ? { id } : of)];
  const byList = !!before && !!app.listChoices.find(l => l.ref === app.taskList(before))?.following;
  const bare = bareTaskId(id), had = people.unfollowed.has(bare);   // (kept by the bare id)
  const mark = on => { if (on) people.unfollowed.add(bare); else people.unfollowed.delete(bare); };
  if (byList) mark(!follow);
  const updated = await updateTask(of, { follow });
  if (!updated && byList) mark(had);
  return updated;
}

// A task saved out of a list view, into another list or none; say where it
// went.
/** @param {Task} task */
function listMovedNotice(task) {
  const ref = app.taskList(task);
  return ref ? `Saved to list “${app.listLabel(ref)}”.` : 'Saved; it no longer shows here.';
}

// Why a saved task left this view, or null if it still shows: it went
// into another list (or out of this one), or it no longer passes the
// filter (e.g. #sam removed on Sam's page). `before` null: a new task.
/** @param {Task|null} before @param {Task} after */
function leftViewMessage(before, after) {
  if (!app.inScope(after)) return listMovedNotice(after);
  const f = parseFilter(app.filterQuery(), people, app.listHome, todayStr());
  if ((!before || matchesFilter(before, f)) && !matchesFilter(after, f)) {
    return 'Saved; it no longer shows here.';
  }
  return null;
}

// A save took a task out of this view (`saved`: as it answered it): say where
// it went, with its undo. The task is no longer in `tasks`, so the tasks
// reload to bring it back.
/** @param {string} msg @param {Task} saved */
function offerUndoLeave(msg, saved) {
  if (app.headless) return;
  showUndo(msg, async () => {
    const back = await undoWrite(saved);
    if (back) await fetchTasks();
    return back;
  });
}

// ── Ticked tasks ──────────────────────────────────────────────────────────

// A task ticked off (its box, Space, Done on a selection) is done at once on
// the server, and its card stays where it was, ticked and struck through
// (st.ticked: id → the task as it was before), so the list doesn't move
// under the next tick and unticking takes it back. The cards go together:
// when the view shows something else (another tab, grouping, sort or
// filter: tickedHere, from render()), or TICKED_FOR after the last tick or
// untick, once nothing is in the user's hands (app.busy). The views draw
// shownTasks(): the tasks held, a ticked one as it was.
const TICKED_FOR = 10 * 60 * 1000;
/** @type {number|null} */
let tickedTimer = null;
let tickedIn = '';
const tickSaves = new Map();   // the task as ticked (st.ticked) → the tick's write, while it is on its way

function shownTasks() {
  if (!st.ticked.size) return st.tasks;
  const held = new Set(st.tasks.map(t => t.id));
  return [...st.tasks.map(t => st.ticked.get(t.id) || t),
          ...[...st.ticked.values()].filter(t => !held.has(t.id))];
}
// The ticked tasks stay TICKED_FOR from now.
function holdTicked() {
  clearTimeout(/** @type {number} */ (tickedTimer));
  tickedTimer = st.ticked.size ? setTimeout(letTickedGo, TICKED_FOR) : null;
}
function letTickedGo() {
  if (app.busy()) { tickedTimer = setTimeout(letTickedGo, 5000); return; }
  app.listEl.querySelectorAll('.task-item.task-completing').forEach(li => li.classList.add('task-completing-out'));
  tickedTimer = setTimeout(() => { dropTicked(); app.render(); }, 400);
}
function dropTicked() {
  clearTimeout(/** @type {number} */ (tickedTimer));
  tickedTimer = null;
  st.ticked.clear();
}
function tickedHere() {
  const key = [st.activeView, st.tab?.index, st.cut, app.activeSort(), app.filterQuery()].join('\n');
  if (key === tickedIn) return;
  tickedIn = key;
  if (st.ticked.size) dropTicked();
}

// Several completed at once (completeMany): the closed tasks, as the server
// has them, are held beside the open ones, as one ticked alone is (its PUT
// answers it). They are the latest closed; one that isn't among them (others
// closed more meanwhile) doesn't stay.
/** @param {string[]} ids */
async function holdClosed(ids) {
  ids = ids.filter(id => st.ticked.has(id) && !st.tasks.some(t => t.id === id));
  if (!ids.length) return;
  const were = new Set(ids.map(id => st.ticked.get(id)));
  const q = new URLSearchParams(app.scopeQuery().slice(1));
  q.set('limit', String(ids.length + 50));
  /** @type {Task[]} */
  let closed = [];
  try {
    const res = await fetch('/api/tasks/closed?' + q);
    if (res.ok) closed = (await res.json()).tasks || [];
  } catch (_) {}
  takeNames(app, newNames(ids.map(id => st.ticked.get(id)), closed));
  for (const [id, was] of [...st.ticked]) {
    if (!were.has(was) || st.tasks.some(t => t.id === id)) continue;
    const t = closed.find(c => c.id === id);
    if (t) st.tasks.push(t);
    else st.ticked.delete(id);
  }
  app.render();
}

// The task's box ticked (a click, Space), once the user has said so if
// subtasks are still open. False when they cancelled, or it wasn't saved.
// Updates holds closed tasks as they are, so there the card is the closed
// task's at once.
/** @param {string} id */
async function tickTask(id) {
  const task = st.tasks.find(t => t.id === id);
  if (!task || st.ticked.has(id)) return !!task;
  if (!(await app.confirmOpenSubtasks([task]))) return false;
  const name = nameNow(task);   // (another by the time the question is answered)
  if (!name) return false;
  id = name;
  const held = { ...task, id };
  if (!app.initUpdates) {
    st.ticked.set(id, held);
    holdTicked();
    const li = app.listEl.querySelector(`.task-item[data-id="${CSS.escape(id)}"]`);
    const cb = /** @type {HTMLInputElement|null|undefined} */ (li?.querySelector('.task-checkbox input'));
    if (cb) cb.checked = true;
    if (li) li.classList.add('task-completing');
  }
  const done = await tickSaved([held], updateTask(held, { completed: true }).then(t => t && [t]));
  if (!done && st.ticked.delete(held.id)) { holdTicked(); app.render(); }
  return !!done;
}

// The write that closes the ticked tasks `held`, on its way: unticking one
// waits for it (untickTask), then knows the closing it takes back.
/** @param {Task[]} held @param {Promise<Task[]|null|false>} write */
async function tickSaved(held, write) {
  const save = write.then(done => {
    for (const t of held) {
      const now = (done || [])[sameTask(done || [], t)];
      t.undoing = undoOfClosing(now);
      if (!now) continue;
      takeNames(app, new Map([[t.id, now.id]]));
      t.id = now.id;   // unticked meanwhile: no longer among the ticked
    }
    return done;
  });
  for (const t of held) tickSaves.set(t, save);
  const done = await save;
  for (const t of held) tickSaves.delete(t);
  return done;
}

// A ticked task unticked: open again as it was, with no trace in its
// history (a keep task gets its dates back; a repeating one's next
// occurrence goes, which the list is asked again for).
/** @param {string} id */
async function untickTask(id) {
  const before = st.ticked.get(id);
  if (!before) return;
  st.ticked.delete(id);
  holdTicked();
  await tickSaves.get(before);
  if (!await takeBack(before, before.keep ? {} : { completed: false }, before.undoing)) { st.ticked.set(before.id, before); holdTicked(); app.render(); }
  else if (before.recurrence) await fetchTasks();
}

// Complete the tasks `of`, or reopen them; wontDo: close them undone instead;
// closed: only where they are as that closing answered them (takes_back). The
// tasks it changed, as the server answers them; false, and said why, where that
// didn't happen.
/** @param {Task[]} of @param {boolean} completed @param {{wontDo?: boolean, closed?: Task[]}} [more]
 *  @returns {Promise<Task[]|false>} */
async function completeTasks(of, completed, { wontDo = false, closed } = {}) {
  const ids = of.map(nameNow);
  if (ids.includes(null)) return false;
  const more = { ...(wontDo && { wont_do: true }), ...(closed && { takes_back: Object.fromEntries(closed.map(t => [nameNow(t), closingOf(t)])) }) };
  let res;
  try {
    res = await sendJson('/api/tasks/batch-complete', { ids, completed, ...more });
  } catch (_) { showNotice(NO_ANSWER); return false; }
  if (!res.ok) { await noticeFromResponse(res, `Could not ${completed ? 'complete' : 'reopen'} the tasks`); return false; }
  const tasks = await res.json().catch(() => []);
  // Re-fetch to capture any spawned recurring tasks
  await afterBatchWrite();
  await wentElsewhere(of, ids, tasks);
  return tasks;
}

// The undo of a closing: the task gets the status in `fields` (none: a keep
// task, open still) and what the closing changed back (undoing: undoOfClosing),
// but where it was closed again since. Then the notice says so, and it answers
// undefined: the undo isn't offered again.
/** @param {Task} of @param {Record<string, unknown>} fields @param {ReturnType<typeof undoOfClosing>|undefined} undoing */
async function takeBack(of, fields, undoing = undoOfClosing(null)) {
  const { task, why } = await writeTask(of, { ...fields, ...undoing });
  return why === 'conflict' ? undefined : task;
}

// The undo of several closed at once (closed: as that write answered them):
// the tasks `of` reopened, but those closed again since. How many those are;
// false where it didn't happen.
/** @param {Task[]} of @param {Task[]} closed */
async function takeBackMany(of, closed) {
  const now = await completeTasks(of, false, { closed });
  return now && now.filter(t => t.closed_at).length;
}
/** @param {number} left @param {number} of */
function sayLeft(left, of) {
  if (left) showNotice(`Not undone, as closed again since: ${left} of ${of} tasks`);
}

async function afterBatchWrite() {
  await fetchTasks();
  refreshDueBadge(); refreshClosedCount();
  app.refreshOtherInstances(app.instanceId);
}

// ── Card actions (shared by buttons, the ⋯ menu and the keyboard) ────────

// The undo of a write that answered the task `done`: what it changed, sent
// back as the server said it (Undo takes back its own change in
// docs/spec/tasks.md), never a field as the page knew it.
/** @param {Task} done */
const undoWrite = done => updateTask(done, { undo: done.undo ?? null });

/** @param {string} id */
function markWontDo(id) {
  return withUndo("Marked won't do", () => updateTask(id, { wont_do: true }), done => takeBack(done, { wont_do: false }, undoOfClosing(done)));
}

// How the closed task id was closed, as PUT fields: what the undo of its
// reopening sends. (A skip makes the next occurrence again, which the
// reopening took away; the server refuses it where the task was closed
// another way since.)
/** @param {string} id */
function closedAs(id) {
  const task = st.tasks.find(t => t.id === id);
  if (!task?.wont_do) return { completed: true };
  return closingOf(task)?.event === 'skipped' ? { skip: true } : { wont_do: true };
}

// A closed task open again. (Its undo is logged: Undo leaves no trace in
// docs/spec/tasks.md.)
/** @param {string} id */
function reopenTask(id) {
  const fields = closedAs(id);
  return withUndo('Task reopened', () => updateTask(id, { completed: false }), done => updateTask(done, fields));
}

/** @param {string} id */
function skipOccurrence(id) {
  return withUndo('Occurrence skipped', () => updateTask(id, { skip: true }), done => takeBack(done, { wont_do: false }, undoOfClosing(done)));
}

// One task's start date (null: none), with an undo; a day past its deadline
// asks first (planOnDay). Whether it was written. What sets a start date
// quickly calls startOn (js/taskselect.js), which comes here for one task.
/** @param {string} id @param {string|null} startDate */
async function setStart(id, startDate) {
  const task = st.tasks.find(t => t.id === id);
  if (startsAfterDeadline(task, startDate)) return !!await app.planOnDay(id, /** @type {string} */ (startDate));
  return !!await withUndo(startDate ? `Starts ${formatDate(startDate)}` : 'Start date cleared',
    () => updateTask(id, { start_date: startDate }), undoWrite);
}

// Close the open tasks among `ids` undone (won't do), in one change with
// one undo, which reopens them. One task alone goes through markWontDo.
/** @param {string[]} ids */
async function wontDoMany(ids) {
  const open = ids.flatMap(id => st.tasks.find(t => t.id === id && !t.closed_at) || []);
  if (open.length === 1) return markWontDo(open[0].id);
  if (!open.length) return;
  await withUndo(`${open.length} tasks marked won't do`, () => completeTasks(open, true, { wontDo: true }), async closed => {
    const left = await takeBackMany(open, closed || []);
    if (left === false) return false;
    sayLeft(left, open.length);
  });
}

return { movesTask, wentElsewhere, takeAnswer, nameNow, dismissUndo, showUndo, withUndo, triggerUndo, fetchTasks, refresh, loadFor, fetchClosed, setClosedYear, createTask, updateTask, writeTask, setFollow, markSeen, markUnseen, updatesNow, markAllSeen, closedStale, leftViewMessage, tickTask, untickTask, shownTasks, tickedHere, holdTicked, holdClosed, completeTasks, takeBackMany, sayLeft, tickSaved, afterBatchWrite, undoWrite, markWontDo, closedAs, reopenTask, wontDoMany, skipOccurrence, setStart };
}
