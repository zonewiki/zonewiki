// @ts-check
// The task app's tasks, read and written (tasks.js initTasksInstance): the
// list fetched and kept in app.st.tasks, a task created, changed, completed,
// skipped or closed undone through /api/tasks, each change redrawn and told to the
// page's other task lists, and the Undo toast that takes one back. What it
// uses of the app comes in app (its state in app.st).

import TasksCore from '../tasks-core.js';
import { pageScopes, refreshDueBadge } from './chrome.js';
import { answeredOf, askedWrite, formatDate, loadPeople, manyTasks, NO_ANSWER, NOT_THERE, noticeFromResponse, people, placeToast, plainTitle, saysGone, setPeople, showNotice, signedOut, startsAfterDeadline, todayStr } from './taskutil.js';
import { keepRendered, renderTexts, textsOf } from './tasktexts.js';
import { bareTaskId } from './mdtext.js';
import { movesSoFar, namedAgain, nameSince, noteMoves, takeNames } from './tasknames.js';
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
 * @property {boolean} [part] the open tasks (Updates' too) lack some that couldn't be read
 * @property {boolean} [closedPart] so do the closed ones
 * @property {boolean} [yearsPart] and closedYears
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
 * @property {(key: string) => void} textsLost
 * @property {(ids: string[]|null) => void} setOwnOrder
 * @property {(t: Task) => boolean} inScope
 * @property {(t: Task) => News|null} newsOf
 * @property {(t: Task) => string|null} taskList
 * @property {(t: Task) => string} linkList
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
// (go/internal/render/rawhtml.go defuseHTML).
const INITIAL = '.tasks-app > script.tasks-initial[type="application/json"]';
/** @type {string|undefined} */
let initialJSON;   // undefined: not looked for yet; '': none
/** @type {string[]|null} */
let initialOrder = null;   // with them: what the user ranked in My tasks (ids), null for nothing
let initialPart = false;   // and whether some couldn't be read (tasksInitial's "part")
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
        initialPart = !!data.part;
      }
    } catch (_) {}
  }
  return initialJSON ? JSON.parse(initialJSON) : null;
}
export function forgetInitialTasks() { initialJSON = ''; }
// An answer of /api/tasks… lacks tasks that couldn't be read (sayTasksPart in
// go/internal/web/tasksapi.go).
/** @param {Response} res */
const lacksSome = res => res.headers.has('Zone-Tasks-Part');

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
/** @template T @param {string|((done: T) => string)} msg @param {() => Promise<T|null>} write @param {(done: T) => unknown} undoFn */
async function withUndo(msg, write, undoFn) {
  dismissUndo();
  const done = await write();
  if (done) showUndo(typeof msg === 'string' ? msg : msg(done), () => undoFn(done));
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
  let part = initialPart;
  const load = () => fetch('/api/tasks' + (query ? '?' + query : ''), { signal: forForm ? AbortSignal.timeout(20000) : undefined }).then(async res => {
    if (forForm && signedOut(res)) throw SIGNED_OUT;
    const word = res.headers.get('Zone-Tasks');
    if (word) document.body.dataset.tasksWord = word;
    part = lacksSome(res);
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
  let at, first = true;
  do {
    at = wrote;
    const since = movesSoFar();
    const [all] = await Promise.all([(first && initial) || load(), loadPeople()]);
    first = false;
    namedAgain(all, since);
    takeNames(app, id => nameSince(all, id));
    if (app.initUpdates) {
      // Updates: the tasks with news, open or closed, each with the news it
      // came with (st.news); and those shown before that have none anymore
      // (read since: the server no longer answers them), as they are held, so
      // a card stays until the page is left.
      fetched = all.filter(t => t.news);
      for (const t of fetched) st.news.set(t.id, t.news);
      const have = new Set(fetched.map(t => t.id));
      fetched.push(...st.tasks.filter(t => st.news.has(t.id)).filter(t => !have.has(t.id)));
    } else {
      fetched = all.filter(t => app.inScope(t) && !t.closed_at);
    }
    await lazyTexts(fetched);
  } while (at !== wrote);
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
  fetched.push(...st.tasks.filter(t => t.closed_at && holds(t) && !have.has(t.id)));
  st.tasks = fetched;
  st.part = part;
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
// now: null where neither the list nor the closed tasks have it. why: nothing
// was loaded; that the user is signed out has been said.
/** @param {string} id @returns {Promise<{task: Task|null, why?: 'signed out'|'no answer'}>} */
async function loadFor(id) {
  const year = heldTask(id)?.closed_at?.slice(0, 4);
  let at, task;
  try {
    do {
      await fetchTasks({ forForm: true });
      if (st.activeView === 'closed') await closedNeeded();
      at = wrote;
      id = nameSince(st.tasks, id);
      task = st.tasks.find(t => t.id === id && !t.closed_at) || await closedNow(id, year);
    } while (at !== wrote);
  } catch (e) { return { task: null, why: e === SIGNED_OUT ? 'signed out' : 'no answer' }; }
  return { task };
}
// The task id among the closed ones (of a year). A list may hold a closed task as
// it was (one ticked, one beyond Closed's page): this one goes in its place.
/** @param {string} id @param {string} [year] @returns {Promise<Task|null>} */
async function closedNow(id, year) {
  const since = movesSoFar();
  const res = await fetch('/api/tasks/closed?' + new URLSearchParams({ limit: '1', task: id, ...(year ? { year } : {}) }), { signal: AbortSignal.timeout(20000) });
  if (signedOut(res)) throw SIGNED_OUT;
  const task = (await closedPage(res, since)).tasks.find(t => t.id === id) || null;
  await renderTexts(textsOf([task]));
  const idx = st.tasks.findIndex(t => t.id === id && t.closed_at);
  if (idx !== -1) {
    if (task && app.inScope(task)) st.tasks[idx] = task; else st.tasks.splice(idx, 1);
    app.render();
  }
  return task;
}
// A page of closed tasks, asked for after the page's first `since` moves; thrown
// where the answer is none: that isn't "no closed tasks", and those held stay.
/** @param {Response} res @param {number} since @returns {Promise<{tasks: Task[], total?: number}>} */
async function closedPage(res, since) {
  const page = res.ok ? await res.json() : null;
  if (!Array.isArray(page?.tasks)) throw new Error('no closed tasks answered');
  namedAgain(page.tasks, since);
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
  let gen, asked, total = 0, part = false;
  // Only for the Closed view. If fetchTasks replaced `tasks` meanwhile (a
  // reload of the list while these were on their way), or the filter or
  // the number shown is another one by now, fetch again.
  loadClosedYears();
  do {
    gen = tasksGen;
    asked = closedQuery();
    const since = movesSoFar();
    const res = await fetch('/api/tasks/closed?' + asked, { signal: AbortSignal.timeout(20000) });
    const page = await closedPage(res, since);
    closed = page.tasks.filter(app.inScope);
    total = page.total || 0;
    part = lacksSome(res);
    await lazyTexts(closed);
  } while (gen !== tasksGen || asked !== closedQuery());
  // The page in the place of the closed tasks held.
  st.tasks = st.tasks.filter(t => !t.closed_at);
  const existingIds = new Set(st.tasks.map(t => t.id));
  for (const t of closed) {
    if (!existingIds.has(t.id)) st.tasks.push(t);
  }
  st.closedAsked = asked;
  st.closedTotal = total;
  st.closedPart = part;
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
    if (!res.ok) return;
    st.closedYears = (await res.json()).years;
    st.yearsPart = lacksSome(res);
    if (st.activeView === 'closed') app.render();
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

// A write that got no answer (the network gone, the server down, 20 s gone
// by: a form waits for it): said so, and taken as refused. A new task's create
// may have been made all the same, and one of several is made though a later
// one isn't: sent again, with the same id, it is refused as one there is
// already (any refusal of such an id counts). Then the task of that id is
// looked for, and found it is taken as made; what was typed since it was sent
// is then written to it.
/** A new task as its opening makes it: its id; all it was sent with that may be
 *  what is stored (none: it isn't made); whether it was found, not answered.
 *  @typedef {{id: string, sent: Record<string, unknown>[], found: boolean}} Create */
const madeMeanwhile = id => fetch('/api/tasks', { signal: AbortSignal.timeout(20000) }).then(r => r.ok ? r.json() : [])
  .then(ts => ts.find(t => bareTaskId(t.id) === id) || null).catch(() => null);
// The fields of data typed since: those that differ from any it was sent with.
// The repeat's three go together, and with a list whose it is, no one's too
// (changedFields in js/taskedit.js).
/** @param {Record<string, unknown>} data @param {Record<string, unknown>[]} sent @returns {Record<string, unknown>} */
function typedSince(data, sent) {
  const differs = k => sent.some(was => !TasksCore.sameField(k, data[k], was[k]));
  const rec = ['rec_type', 'rec_interval', 'rec_from'], repeat = rec.some(differs), listed = differs('list');
  return Object.fromEntries(Object.entries(data).filter(([k]) => differs(k) || repeat && rec.includes(k) || listed && k === 'assignee'));
}
// tell: says why there is none.
/** @param {Record<string, unknown>} data @param {Create} create @param {(words: string) => void} tell @returns {Promise<Task|null>} */
async function createTask(data, create, tell) {
  const { sent } = create;
  sent.push(data);
  let res;
  try {
    res = await sendJson('/api/tasks', { ...data, id: create.id }, { signal: AbortSignal.timeout(20000) });
  } catch (_) {
    tell(NO_ANSWER);
    return null;
  }
  const made = !res.ok && sent.length > 1 ? await madeMeanwhile(create.id) : null;
  if (made) {
    res.text().catch(() => {});
    create.found = true;
  }
  // A 200 that isn't the task (a proxy's page): as no answer, it may be made.
  const task = made || (res.ok ? await res.json().catch(() => null) : null);
  if (res.ok && !task?.id) {
    tell(NO_ANSWER);
    return null;
  }
  if (task) {
    create.id = bareTaskId(task.id);   // the server may give another
    await renderTexts(textsOf([task]));
    const msg = leftViewMessage(null, task);
    if (app.inScope(task) && !st.tasks.some(t => t.id === task.id)) st.tasks.push(task);
    if (msg && !app.headless) showNotice(msg);
    app.render();
    refreshDueBadge(); refreshClosedCount();
    app.refreshOtherInstances(app.instanceId);
    const since = made ? typedSince(data, sent) : {};
    return Object.keys(since).length ? (await writeTask(task, since, { tell, within: 20000 })).task : task;
  }
  if (res.status < 500) sent.pop();
  await noticeFromResponse(res, res.status >= 500 ? NO_ANSWER : 'Could not create task', tell);
  return null;
}
// The new tasks of a dialog given up: those made, or that may be, are deleted.
// (204 is the server's answer; a 200 is a proxy's page.)
/** @param {Create[]} creates */
async function deleteMade(creates) {
  const made = creates.filter(c => c.sent.length);
  if (!made.length) return;
  const res = await sendJson('/api/tasks/batch-delete', { ids: made.map(c => c.id) }, { signal: AbortSignal.timeout(20000), keepalive: true }).catch(() => null);
  if (res?.status !== 204) showNotice(`Not deleted, so maybe still in your tasks: ${made.map(c => `“${c.sent.at(-1)?.title}”`).join(', ')}`);
  await fetchTasks().catch(() => {});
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
  const ids = new Set(tasks.map(t => t.id));
  for (const key of [...seenSent]) if (ids.has(key.split('|')[0])) seenSent.delete(key);
  return setSeen(tasks, false);
}
/** @param {Task[]} tasks @param {boolean} on @returns {Promise<Task[]>} */
async function setSeen(tasks, on) {
  if (!tasks.length) return [];
  const answers = await Promise.all(tasks.map(t => putTask(nameSince(st.tasks, t.id), { seen: on }).catch(() => null)));
  const refused = answers.find(res => res && !res.ok);
  if (refused) await noticeFromResponse(refused, on ? 'Could not mark as read' : 'Could not mark as unread');
  else if (answers.includes(null)) showNotice(NO_ANSWER);
  const seen = await Promise.all(answers.map(res => res?.ok ? res.json().catch(() => null) : null));
  for (const t of seen) {
    const i = t ? st.tasks.findIndex(held => held.id === t.id) : -1;
    if (i !== -1) st.tasks[i] = t;
  }
  await renderTexts(textsOf(seen.filter(Boolean)));
  app.render();
  refreshDueBadge();
  app.refreshOtherInstances(app.instanceId);
  return tasks.filter((t, i) => seen[i]);
}

// Every task held: the list's, the ticked ones, the form's.
/** @param {string} id @returns {Task|null} */
const heldTask = id => [...st.tasks, ...st.ticked.values(), app.lastOpening().task].find(t => t?.id === id) || null;
// The place in the list of the task a write answered, sent by the name id. A
// write that moved it to another space gave it another name, which what is held
// of it takes. -1: it has none.
/** @param {string} id @param {Task} updated */
function takeAnswer(id, updated) {
  takeNames(app, noteMoves([id], [updated]));
  return st.tasks.findIndex(t => t.id === updated.id);
}

// The fields data of a task, by its name or as it was held (an undo); a move to
// another space asked first (askedWrite). The task as it is now, or null (refused, or not said yes to).
/** @param {string|Task} of @param {Record<string, unknown>} data @returns {Promise<Task|null>} */
const updateTask = async (of, data) => (await writeTask(of, data)).task;
// The same, and why there is no task:
//   conflict    a text of it, or its closing, is another one by now (409);
//               quiet: the caller says so (tell: any other reason, else a notice;
//               within: how long the request may take, for a form that waits, in ms)
//   gone        the server has none of that name, or none this user sees
//   refused     by the server, or signed out
//   unanswered  it may be written all the same: no answer, a page that isn't
//               the task, an error of the server's
//   no          the user didn't say yes to a move
/** @param {string|Task} of @param {Record<string, unknown>} data @param {{quiet?: boolean, tell?: (words: string) => void, within?: number}} [opts]
 *  @returns {Promise<{task: Task|null, why?: 'conflict'|'gone'|'refused'|'unanswered'|'no'}>} */
async function writeTask(of, data, { quiet = false, tell = showNotice, within = 0 } = {}) {
  const id = nameSince(st.tasks, typeof of === 'string' ? of : of.id);
  let res;
  try {
    res = await askedWrite(yes => putTask(id, yes[''] ? { ...data, confirm: yes[''] } : data, { signal: within ? AbortSignal.timeout(within) : undefined }), app.confirmMove);
  } catch (_) { tell(NO_ANSWER); return { task: null, why: 'unanswered' }; }
  if (!res) return { task: null, why: 'no' };
  // A 200 that isn't the task (a proxy's page): as no answer.
  const updated = res.ok ? await res.json().catch(() => null) : null;
  // (Its name has another space where this moved it.)
  if (res.ok && (!updated?.id || bareTaskId(updated.id) !== bareTaskId(id))) { tell(NO_ANSWER); return { task: null, why: 'unanswered' }; }
  if (updated) {
    await renderTexts(textsOf([updated]));
    wrote++;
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
  let said;
  if (conflict && quiet) res.text().catch(() => {});
  // (After an error of the server's it may be written: "rejected" would be untrue.)
  else said = await noticeFromResponse(res, res.status >= 500 ? NO_ANSWER : 'Update rejected', tell);
  if (saysGone(res, said)) { app.textsLost(id); return { task: null, why: 'gone' }; }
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
  const before = st.tasks.find(t => t.id === id);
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

// Several completed at once (completeMany), as the server answered them: the
// closed ones are held beside the open ones, as one ticked alone is. One the
// list has open still stays ticked there.
/** @param {Task[]} written */
function holdClosed(written) {
  for (const t of written) {
    if (!st.ticked.has(t.id) || st.tasks.some(held => held.id === t.id)) continue;
    if (t.closed_at) st.tasks.push(t);
    else st.ticked.delete(t.id);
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
  const held = { ...task };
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
      t.undoing = undoOfClosing((done || []).find(now => now.id === t.id));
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
// back: only where they are as `of` has their closing (takes_back). The
// tasks it changed, as the server answers them; false, and said why, where that
// didn't happen. Left out, and said: one gone, or closed (open) already though
// `of` has it otherwise.
/** @param {Task[]} of @param {boolean} completed @param {{wontDo?: boolean, back?: boolean}} [more]
 *  @returns {Promise<Task[]|false>} */
async function completeTasks(of, completed, { wontDo = false, back = false } = {}) {
  const ids = of.map(t => t.id);
  const more = { ...(wontDo && { wont_do: true }), ...(back && { takes_back: Object.fromEntries(of.map(t => [t.id, closingOf(t)])) }) };
  let res;
  try {
    res = await sendJson('/api/tasks/batch-complete', { ids, completed, ...more });
  } catch (_) { showNotice(NO_ANSWER); return false; }
  if (!res.ok) { await noticeFromResponse(res, `Could not ${completed ? 'complete' : 'reopen'} the tasks`); return false; }
  const changing = of.filter(t => completed === !t.closed_at);
  const tasks = await answeredOf(res, changing, `${completed ? 'closed' : 'open'} already, ${NOT_THERE}`);
  if (!tasks) return false;
  // Re-fetch to capture any spawned recurring tasks
  await afterBatchWrite();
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

// The undo of several closed at once: `closed`, as that write answered them,
// reopened, but those closed again since. How many those are; false where it
// didn't happen.
/** @param {Task[]} closed */
async function takeBackMany(closed) {
  const now = await completeTasks(closed, false, { back: true });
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
  const write = () => completeTasks(open, true, { wontDo: true }).then(closed => closed && closed.length ? closed : null);
  await withUndo(closed => `${manyTasks(closed)} marked won't do`, write, async closed => {
    const left = await takeBackMany(closed);
    if (left === false) return false;
    sayLeft(left, closed.length);
  });
}

return { takeAnswer, dismissUndo, showUndo, withUndo, triggerUndo, fetchTasks, refresh, loadFor, fetchClosed, setClosedYear, createTask, deleteMade, updateTask, writeTask, setFollow, markSeen, markUnseen, updatesNow, markAllSeen, closedStale, leftViewMessage, tickTask, untickTask, shownTasks, tickedHere, holdTicked, holdClosed, completeTasks, takeBackMany, sayLeft, tickSaved, afterBatchWrite, undoWrite, markWontDo, closedAs, reopenTask, wontDoMany, skipOccurrence, setStart };
}
