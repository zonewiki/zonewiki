// @ts-check
// ── Tasks core — pure task logic, no DOM ──────────────────────────────────────
// An ES module imported by tasks.js and the editor (Make task's quick-add
// parser), and by the Node tests (tests/test_tasks_core.py), which is why
// nothing here may touch the DOM, fetch, or per-instance state.
// The types below are read by tsc alone (// @ts-check; the files it checks
// are in tests/eslint/tsconfig.json, tests/test_js_guards.py runs it).

// A task as /api/tasks answers it: the fields of go/internal/taskmodel/task.go
// (JSON, HistoryEntry, Comment, Recurrence), those it leaves out when empty
// optional.
/** @typedef {{at: string, event: string, by?: string, from?: string|null, to?: string|null}} TaskEvent */
/** @typedef {{id: string, at: string, by?: string, text: string}} TaskComment */
/** @typedef {{type: string, interval: number, from: string, day?: number, lead?: number}} Recurrence */
/**
 * @typedef {object} Task
 * @property {string} id
 * @property {string} title
 * @property {string} description
 * @property {string[]} tags
 * @property {string} [list]  its list's address; none: the Inbox
 * @property {string} [assignee]
 * @property {string} [created_by]
 * @property {string[]} [followers]
 * @property {string|null} start_date
 * @property {string|null} due_date
 * @property {string|null} created_at
 * @property {string|null} closed_at
 * @property {boolean} wont_do
 * @property {boolean} keep
 * @property {'high'|'low'} [importance]  none: normal
 * @property {string|null} last_done
 * @property {number|null} sort_order
 * @property {Recurrence|null} recurrence
 * @property {string|null} spawned_from
 * @property {TaskEvent[]} history
 * @property {TaskComment[]} comments
 * @property {boolean} [private]
 * @property {string} [space]  a made space's task: its name (go/internal/tasks/taskalias.go)
 */
/** @typedef {{kind: string, by: string, at: string, text?: string}} News */
// Who is signed in and who a task can be given to (js/taskutil.js people);
// writers: by the space, who writes there, or who reads alone with readers;
// members: by a group's list, who sees it.
/**
 * @typedef {object} People
 * @property {string} me
 * @property {Set<string>|null} users  null: not known (yet)
 * @property {Record<string, {names: string[], readers?: boolean}>} [writers]
 * @property {Record<string, string[]>} [members]
 * @property {{ref: string, hidden?: boolean}[]} [lists]  the lists the user sees (a task app's data-lists)
 * @property {Set<string>} unfollowed
 * @property {(task: Task) => string} listSince
 */

function dateToStr(d) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function addDays(dateStr, n) {
  const d = new Date(dateStr + 'T00:00:00');
  d.setDate(d.getDate() + n);
  return dateToStr(d);
}

// Two dates, one meaning each:
//   due_date   — the deadline; only a past due date makes a task overdue.
//   start_date — the day the task becomes available; a past one just means
//                "available since", never overdue.
// The server counts by the same rule (taskFocus, taskOverdue in
// go/internal/web/tasksembed.go, for the Tasks links); both run through
// go/testdata/focus_cases.json.

/** @param {Task} t */
function isOverdue(t, today) {
  return !!t.due_date && t.due_date < today;
}

// Available now: started, or due today (or earlier). The Focus tab shows
// exactly these — on the board: Today (carried-over tasks included), and
// overdue tasks wherever their start date puts them.
/** @param {Task} t */
function isFocus(t, today) {
  return (!!t.start_date && t.start_date <= today) || (!!t.due_date && t.due_date <= today);
}

// The manual order of one space: Open's, also Focus's (Open filtered) and
// the order inside every Plan-board section (over several spaces each
// space's, openOrder). A task not yet placed (no sort_order: a
// file edited by hand, an import; a new task is placed on top when it is
// made) first, newest first, as the server places it at the next move
// (placeUnplaced in go/internal/wiki/tasks.go), then by sort_order. Every view that
// reorders edits this one order (placeInOrder).
/** @param {Task} a @param {Task} b */
function byOpenOrder(a, b) {
  if (a.sort_order == null && b.sort_order == null) return (b.created_at || '').localeCompare(a.created_at || '');
  if (a.sort_order == null) return -1;
  if (b.sort_order == null) return 1;
  return a.sort_order - b.sort_order;
}

// A task's space, as the manual order goes by it: '' the main space (its
// space "main", or none), '~' the asker's own (its JSON's private), else the
// made space's name (its space).
/** @param {Task} t */
function spaceOf(t) {
  if (t.private) return '~';
  return !t.space || t.space === 'main' ? '' : t.space;
}

// The manual order of a view over several spaces (All tasks, a tag's, a
// person's), as a comparator: space by space, each in its own order
// (byOpenOrder): the main space first, then the asker's own, then the made
// spaces in the order `spaces` names them (by title: the body's
// data-space-order), one it doesn't name after them, by name. A space's
// numbers say nothing of another's (each space has its own order on the
// server: manualOrder in go/internal/wiki/tasks.go). Its Go twin is OpenOrder
// there; both run through go/testdata/order_cases.json. My tasks has an
// order of its own and sorts with byOpenOrder.
function openOrder(spaces) {
  const rank = t => {
    const s = spaceOf(t);
    if (s === '') return [0, ''];
    if (s === '~') return [1, ''];
    const i = spaces.indexOf(s);
    return i >= 0 ? [2 + i, ''] : [2 + spaces.length, s];
  };
  return (a, b) => {
    const [ra, na] = rank(a), [rb, nb] = rank(b);
    return ra - rb || (na < nb ? -1 : na > nb ? 1 : 0) || byOpenOrder(a, b);
  };
}

// Nearest deadline first, then Open's order; tasks without one last, in
// Open's order. The Due sort of Open and Plan, and Unplanned's overdue list.
/** @param {Task} a @param {Task} b */
function byDeadline(a, b) {
  if (a.due_date && b.due_date) return a.due_date.localeCompare(b.due_date) || byOpenOrder(a, b);
  return a.due_date ? -1 : b.due_date ? 1 : byOpenOrder(a, b);
}

// Newest first: the Created sort of Open and Plan. Tasks created in the
// same second (created_at has no finer resolution) keep the order they
// come in, so callers reverse the list first, as for the manual order.
/** @param {Task} a @param {Task} b */
function byCreated(a, b) {
  return (b.created_at || '').localeCompare(a.created_at || '');
}

// The sorts Open and Plan can switch to instead of the manual order.
const SORTS = { due: byDeadline, created: byCreated };

// The manual order `old` (ids, by sort_order) after the tasks `moved` were
// placed among the visible sorted tasks `shown`, in the order shown. Every
// other task keeps its place, hidden ones too: on Focus most of the order is
// hidden (a shopping list shows today's items of the shop's order). A moved
// task goes right after the visible task now above it, or right before the
// one below it when it is first. `moved` may name tasks not yet in `old`.
function placeInOrder(old, shown, moved) {
  const movedSet = new Set(moved);
  const order = old.filter(id => !movedSet.has(id));
  shown.forEach((id, i) => {
    if (!movedSet.has(id)) return;
    if (i > 0) order.splice(order.indexOf(shown[i - 1]) + 1, 0, id);
    else {
      const below = shown.slice(1).find(b => !movedSet.has(b));
      order.splice(below ? order.indexOf(below) : 0, 0, id);
    }
  });
  return order;
}

// What a reorder tells the server of the manual order `order` in which the
// tasks `moved` changed place: for each moved task still in it, in the
// order's sequence, the task now right before it (after: null when it is
// first; that may be a moved task placed just before) and the next task
// after it that didn't move (before: null when none follows).
function orderMoves(order, moved) {
  const movedSet = new Set(moved);
  const out = [];
  order.forEach((id, i) => {
    if (!movedSet.has(id)) return;
    const next = order.slice(i + 1).find(o => !movedSet.has(o));
    out.push({ id, after: i > 0 ? order[i - 1] : null, before: next ?? null });
  });
  return out;
}

// The parts of a filter word, as written: `a|b` is a and b, `a\|b` one.
const filterParts = w => w.match(/(?:\\\||[^|])+/g) || [];
// What a part names, lower case, and a tag as a part says it.
const partName = (p, sigil) => (p.startsWith(sigil) ? p.slice(1) : p).replace(/\\\|/g, '|').toLowerCase();
const tagPart = tag => tag.replace(/\|/g, '\\|');

// The filter (its chips, whole words, and the text typed after them) made to
// require the tag: { chips, text }, null where it does already. A word that
// leaves the tag out (`-#a`, `-#a|b`) lets go of it alone; one that asks for
// either of several (`#a|b`) doesn't require it, and stays beside the new chip.
/** @param {string[]} chips @param {string} text @param {string} tag */
function requireTag(chips, text, tag) {
  const want = tag.toLowerCase();
  const without = w => {
    if (!w.startsWith('-#')) return w;
    const parts = filterParts(w.slice(1)), left = parts.filter(p => partName(p, '#') !== want);
    if (left.length === parts.length) return w;
    return left.length ? '-#' + left.join('|').replace(/^#/, '') : '';
  };
  const cut = words => words.map(without).filter(Boolean);
  const typed = text.split(/\s+/).filter(Boolean), kept = cut(chips), left = cut(typed);
  const same = [...kept, ...left].join(' ') === [...chips, ...typed].join(' ');
  const required = parseFilter([...kept, ...left].join(' ')).tagGroups.some(g => g.every(t => t === want));
  if (same && required) return null;
  return { chips: required ? kept : [...kept, '#' + tagPart(tag)], text: same ? text : left.join(' ') };
}

// The tasks' single filter field: words starting with '#' filter by tag, the
// rest is a text search over title + description. Separate tag words must
// all match (`#a #b`); a pipe inside one word means any of them (`#a|b`),
// and `\|` is a pipe of the tag's own (filterParts, tagPart).
// A word starting with '-#' excludes its tags (`-#mary`, `-#a|b`: neither).
// `!high` (or `!`) and `!low` filter by importance.
// With `people` ({ me, users }, the signed-in user and the Set of users a
// task can be assigned to; without it, not known yet, '@' is text), words starting
// with '@' filter by assignee the same way: `@anna`, `@anna|bob`, `-@anna`,
// `@me` (whoever is signed in) and `@none` (assigned to no one).
// `list:shop` filters by the list a task is in, by its address
// (listAddress: `list:recipes/todo`, `list:private/todo`, `list:main/todo`;
// a leading '#' dropped, listWord; a plain name is the list of the space
// `home`, the main space unless given: the space of the page an embed is
// on; `list:a|b` either,
// `-list:shop` not in it, `list:inbox` in no list: the Inbox; `list:none`
// says the same).
// `by:`, `start:` and `due:` filter by date (dateWord), their day read on
// `today` (YYYY-MM-DD, the day the list counts as today).
// Returns { text, tagGroups, excludeTags, importance, assigneeGroups,
// excludeAssignees, listGroups, excludeLists, dates, people } — every group must
// have at least one match, every date word must hold, and nothing excluded may be present.
function parseFilter(q, people, home = '', today = '') {
  const words = (q || '').trim().split(/\s+/).filter(Boolean);
  const tagGroups = [];
  const excludeTags = [];
  const assigneeGroups = [];
  const excludeAssignees = [];
  const listGroups = [];
  const excludeLists = [];
  const fromGroups = [];
  const excludeFrom = [];
  const dates = [];
  const text = [];
  // from:anna: the tasks anna made; from:me the user's own.
  const fromOf = w => w.replace(/^from:/i, '').split('|').map(n => n.replace(/^@/, '').toLowerCase()).filter(Boolean);
  const listsOf = w => w.replace(/^list:/i, '').split('|').map(listWord).filter(Boolean)
    .map(n => n === 'inbox' || n === 'none' ? n : listAddress(n, home));
  const partsOf = (w, sigil) => filterParts(w).map(p => partName(p, sigil)).filter(Boolean);
  const tagsOf = w => partsOf(w, '#');
  const users = !!people?.users;
  let importance = '';
  let updated = false;   // is:updated: the tasks with news for the user
  let following = false; // is:following: the tasks the user follows
  for (const w of words) {
    if (/^is:updated$/i.test(w)) updated = true;
    else if (/^is:following$/i.test(w)) following = true;
    else if (importanceWord(w)) importance = importanceWord(w);
    else if (/^-list:./i.test(w)) excludeLists.push(...listsOf(w.slice(1)));
    else if (/^list:./i.test(w)) listGroups.push(listsOf(w));
    else if (users && /^-from:./i.test(w)) excludeFrom.push(...fromOf(w.slice(1)));
    else if (users && /^from:./i.test(w)) fromGroups.push(fromOf(w));
    else if (/^(by|start|due):/i.test(w)) dates.push(dateWord(w, today));
    else if (w.startsWith('-#')) excludeTags.push(...tagsOf(w.slice(1)));
    else if (w.startsWith('#')) {
      const group = tagsOf(w);
      if (group.length) tagGroups.push(group);
    } else if (users && w.startsWith('-@')) excludeAssignees.push(...partsOf(w.slice(1), '@'));
    else if (users && w.startsWith('@')) {
      const group = partsOf(w, '@');
      if (group.length) assigneeGroups.push(group);
    } else {
      text.push(w);
    }
  }
  return { text: text.join(' ').toLowerCase(), tagGroups, excludeTags, importance, assigneeGroups, excludeAssignees, listGroups, excludeLists, fromGroups, excludeFrom, dates, updated, following, people };
}

// A date word of the filter (takeDateWord on the server), its day read on
// today as quick-add reads one (parseDateWord): `by:D` today's rule up to
// D (isFocus: started or due by then), `start:D` and `due:D` that date on
// D, `start:<D` (<=, >, >=) compared with D, where a task without the date
// doesn't match, `start:none` and `due:none` without it. The prefix is of
// any case; a leading '-' leaves it text. { field, op, day }: day null for
// a word that names no day, which matches nothing.
function dateWord(w, today) {
  const at = w.indexOf(':');
  const field = w.slice(0, at).toLowerCase();
  let rest = w.slice(at + 1);
  let op = '=';
  if (field !== 'by' && rest.toLowerCase() === 'none') op = 'none';
  else if (field !== 'by') {
    op = /^[<>]=?/.exec(rest)?.[0] || '=';
    rest = rest.slice(op === '=' ? 0 : op.length);
  }
  return { field, op, day: op === 'none' || !today ? null : parseDateWord(rest, today) };
}

// The task passes the date word d (dateWord).
/** @param {Task} t */
function dateHolds(t, d) {
  if (d.field === 'by') return !!d.day && isFocus(t, d.day);
  const v = (d.field === 'due' ? t.due_date : t.start_date) || '';
  if (d.op === 'none' || !v || !d.day) return d.op === 'none' && !v;
  return d.op === '<' ? v < d.day : d.op === '<=' ? v <= d.day : d.op === '>' ? v > d.day : d.op === '>=' ? v >= d.day : v === d.day;
}

// The days a tab with the date words `dates` (parseFilter's) covers: from
// the earliest day, today or later, to the latest (null: no end) that the
// words admit for a task's start, every word narrowing it. `by:D` today to
// D; `start:` words as they compare; `due:` words leave the start free.
// It is the range a new task's start is drawn from, not every task the words
// match: `by:D` also takes a task due by D whatever its start.
// { from, to, dated }: not dated, from null, without a start word or by:,
// with `start:none`, a word that names no day, or days that don't meet.
function tabDays(dates, today) {
  const none = { from: null, to: null, dated: false };
  let from = today, to = null, dated = false;
  for (const d of dates || []) {
    if (d.op === 'none' && d.field === 'start') return none;
    if (d.op === 'none') continue;
    if (!d.day) return none;   // matches nothing
    if (d.field === 'due') continue;
    dated = true;
    const op = d.field === 'by' ? '<=' : d.op;
    const lo = op === '=' || op === '>=' ? d.day : op === '>' ? addDays(d.day, 1) : null;
    const hi = op === '=' || op === '<=' ? d.day : op === '<' ? addDays(d.day, -1) : null;
    if (lo && lo > from) from = lo;
    if (hi && (to === null || hi < to)) to = hi;
  }
  return dated && (to === null || from <= to) ? { from, to, dated } : none;
}

// A new task's start on a tab covering `days` (tabDays): its first day.
const tabStartDay = days => days.dated ? days.from : null;
// The tab covers one day alone: no Plan board on it (an undated tab covers
// every day, as Open does).
const oneDay = days => days.dated && days.to === days.from;
// The tab's first day is today (its tasks are swiped there as on Today
// where it is today alone: oneDay).
const takesToday = (days, today) => days.dated && days.from === today;

// What an empty tab covering `days` (tabDays) says, its days written by
// fmt: Today's own words on one day that is today, another single day's;
// the last day it covers, or the first of an open-ended one; an undated
// tab no day at all.
function tabEmptyWords(days, today, fmt) {
  if (!days.dated) return 'Nothing here';
  if (days.from === today && days.to === today) return 'Nothing planned for today';
  if (days.to === days.from) return `Nothing planned for ${fmt(days.to)}`;
  return days.to ? `Nothing planned up to ${fmt(days.to)}` : `Nothing planned from ${fmt(days.from)}`;
}

// The words `q` without its date words (by:, start:, due:, as parseFilter
// reads them): a tab's tags, lists and people, which Closed takes over.
const undatedWords = q => (q || '').trim().split(/\s+/).filter(w => w && !/^(by|start|due):/i.test(w)).join(' ');

// The filter tab a link's ?view=<name> names, of the tabs' names in order:
// its index, -1 none. `_` stands for a space, a run of them for one, the
// case doesn't count (OpenedTab in go/internal/tasksyntax/tasksyntax.go).
function tabNamed(names, word) {
  const key = n => String(n).replace(/[_\s]+/g, ' ').trim().toLowerCase();
  const w = key(word);
  return w ? names.findIndex(n => key(n) === w) : -1;
}

// tabMark: a mark of a tab's name (FNV-1a of it in lower case, base 36), '' for
// none: what the browser tab remembers of a filter tab (the tab shown, its
// grouping) in sessionStorage instead of its name or its place in the set.
function tabMark(name) {
  if (name == null) return '';
  let h = 0x811c9dc5;
  for (const c of String(name).toLowerCase()) h = Math.imul(h ^ (c.codePointAt(0) ?? 0), 0x01000193);
  return (h >>> 0).toString(36);
}

// ── A set of tabs, as the browser changes it ──
// The pre-check of a save (POST /api/tasks/settings with tabs), in the
// server's words: checkTab and CheckTabs in go/internal/tasksyntax/tasktabs.go,
// the same cases (go/testdata/tab_cases.json). The server decides.
const TAB_GROUPS = ['none', 'day', 'person', 'list'];
const TAB_SORTS = ['manual', 'due', 'created'];
const TABS_MAX = 12;
const TAB_WORDS = {
  name: 'A tab’s name has 1 to 30 characters, without [ ] ` or a line break',
  open: 'The Open tab shows every open task: it has a name and a WIP limit, nothing else',
  filter: 'A tab’s filter has at most 300 characters, without [ ] ` or a line break',
  limit: 'The limit is a number from 1 to 99',
  ownOpen: 'Your own tabs of All tasks are filter tabs: the Open tab is everyone’s',
  openOnce: 'A set of tabs has the Open tab once',
  none: 'No tab of that name',
};
const value = (k, v) => `Not a value for ${k}: "${v}"`;
// s has at most n characters, no control character, no [ ] or backtick.
const tabText = (s, n) => [...s].length <= n && !/[[\]`\u0000-\u001f\u007f-\u009f]/.test(s);

/** @typedef {{name?: string, open?: string, filter?: string, group?: string, sort?: string, limit?: string, error?: string}} TabChecked */
// A tab as a set keeps it (trimmed, group and sort lower case, what is
// empty left out), or { error } why it can't be one.
/** @returns {TabChecked} */
function checkTab(t) {
  const s = k => String(t[k] ?? '').trim();
  const tab = { name: s('name'), ...(t.open && t.open !== '0' ? { open: '1' } : {}), filter: s('filter'),
    group: s('group').toLowerCase(), sort: s('sort').toLowerCase(), limit: s('limit') };
  const n = Number(tab.limit);
  const error = !tab.name || !tabText(tab.name, 30) ? TAB_WORDS.name
    : tab.open && tab.filter + tab.group + tab.sort ? TAB_WORDS.open
    : !tabText(tab.filter, 300) ? TAB_WORDS.filter
    : tab.group && !TAB_GROUPS.includes(tab.group) ? value('group', tab.group)
    : tab.sort && !TAB_SORTS.includes(tab.sort) ? value('sort', tab.sort)
    : tab.limit && !(/^\d+$/.test(tab.limit) && n >= 1 && n <= 99) ? TAB_WORDS.limit : '';
  if (error) return { error };
  for (const k of ['filter', 'group', 'sort', 'limit']) if (!tab[k]) delete tab[k];
  return tab;
}

// A set of tabs as a save takes it ({ tabs }), or { error }: each tab as
// checkTab says, names unique in any case; own (one's own of All tasks):
// filter tabs only, none too; else Open once, with filter tabs or none.
function checkTabs(set, own = false) {
  const tabs = [], names = new Set();
  for (const t of set) {
    const tab = checkTab(t);
    if (tab.error) return tab;
    const name = String(tab.name);
    if (names.has(name.toLowerCase())) return { error: `Two tabs are called ${name}: each tab has a name of its own` };
    names.add(name.toLowerCase());
    tabs.push(tab);
  }
  const opens = tabs.filter(t => t.open).length;
  const error = own && opens ? TAB_WORDS.ownOpen
    : !own && opens !== 1 ? TAB_WORDS.openOnce
    : tabs.length - opens > TABS_MAX ? `A set has at most ${TABS_MAX} tabs besides Open` : '';
  return error ? { error } : { tabs };
}

// The set after op ({ tabs } or { error }), set as the page has it (data-tabs-*):
// 'add' arg.tab last; 'rename' the tab arg.name to arg.to; 'edit' the tab
// arg.name replaced by arg.tab (Open stays Open); 'move' it arg.by places
// (-1 left, 1 right); 'delete' it, any filter tab (Open stays: checkTabs).
// Tabs are found by name, in any case. own: as checkTabs.
function tabsAfter(op, set, arg = {}, own = false) {
  const tabs = (set || []).map(t => ({ ...t }));
  const at = tabs.findIndex(t => String(t.name).toLowerCase() === String(arg.name ?? '').trim().toLowerCase());
  if (op !== 'add' && at < 0) return { error: TAB_WORDS.none };
  if (op === 'add') tabs.push({ ...arg.tab });
  else if (op === 'rename') tabs[at].name = arg.to;
  else if (op === 'edit') tabs[at] = tabs[at].open ? { name: arg.tab.name, open: '1', limit: arg.tab.limit } : { ...arg.tab };
  else if (op === 'move') {
    const to = at + arg.by;
    if (to < 0 || to >= tabs.length) return { tabs: set };
    [tabs[at], tabs[to]] = [tabs[to], tabs[at]];
  } else if (op === 'delete') tabs.splice(at, 1);
  return checkTabs(tabs, own);
}

// A list word's part as an address is read: cleaned as a list's name is
// (cleanList in js/mdtext.js, CleanList on the server, which ParseTaskFilter
// reads it with): lowercase, a leading '#' dropped (a '#' is a tag's, no part
// of a list's address), hyphens at either end trimmed; '' names no list.
const listWord = n => String(n).trim().replace(/^#+/, '').trim().toLowerCase()
  .replace(/[\s\v\p{Z}\u0085]+/gu, '-').replace(/^-+|-+$/g, '');

// A list's address (ref) read in the space home ('' or 'main' the main
// space, 'private' one's own, else a space's name), as a task's `list` and
// a list choice's `ref` write it where there is no page (ListRefIn in
// go/internal/wiki/taskaddress.go): a plain name is home's list,
// main/<name> the main space's plain name, any other as written; a slash
// with no space before it (/todo) leaves a plain name, as ParseListAddress
// reads it.
function listAddress(ref, home = '') {
  let r = String(ref || '').toLowerCase();
  const at = r.indexOf('/');
  if (at === 0) r = r.slice(1);
  if (at <= 0) return home && home !== 'main' ? `${home}/${r}` : r;
  return r.slice(0, at) === 'main' ? r.slice(at + 1) : r;
}

// The address ref (as listAddress writes it) as a filter word read in the
// space home writes it, so that it reads back to ref there: the main
// space's plain name main/<name> where home is another space, any other as
// it is (never shortened: the Closed view's server reads it where there is
// no page).
function listWordAt(ref, home = '') {
  const r = String(ref || '');
  return !home || home === 'main' || r.includes('/') ? r : `main/${r}`;
}

// The filter q with its list words (list:, -list:) read in the space home
// and written as the server reads them where there is no page
// (listAddress): what the Closed view sends of an embed's filter.
function filterAddresses(q, home = '') {
  return (q || '').trim().split(/\s+/).filter(Boolean).map(w => {
    const m = /^(-?list:)(.+)$/i.exec(w);
    if (!m) return w;
    // A part that names no list ('' cleaned, or main/ alone) is sent as
    // written: the server reads it as naming none too, where a bare list:
    // would be text.
    return m[1] + m[2].split('|').map(n => {
      const c = listWord(n);
      return !c ? n : /^(inbox|none)$/.test(c) ? c : listAddress(c, home) || c;
    }).join('|');
  }).join(' ');
}

// Whether a filter (parseFilter) leaves anything out.
function filterActive(f) {
  return !!(f.text || f.tagGroups.length || f.excludeTags.length || f.importance ||
    f.assigneeGroups?.length || f.excludeAssignees?.length || f.listGroups?.length || f.excludeLists?.length ||
    f.fromGroups?.length || f.excludeFrom?.length || f.dates?.length || f.updated || f.following);
}

// The task's assignee no longer has it: someone who can no longer be given
// tasks (disabled, removed, a viewer now), who is none of those its list
// is in (people.members: a group's list's members by the list's ref; a
// list narrowed since, a group they left): they don't see the task; or who
// doesn't write in its space (people.writers: by the space, as the list's
// address names it, who writes there, or who reads alone with readers).
// The name stays on it, so when they write there again it is theirs as
// before.
/** @param {Task} t @param {People|null} [people] */
function assigneeGone(t, people) {
  const a = (t.assignee || '').toLowerCase();
  if (!a || !people?.users) return false;
  const members = people.members?.[t.list || ''];
  return !people.users.has(a) || !!members && !members.includes(a) || !writesIn(t.list || '', a, people);
}

// A name a private space can have (privateSpaceName in
// go/internal/access/spacefile.go): a space's name (GroupNameRE, none of the
// words that name a place), and not index.
const privateSpaceName = n => /^[a-z0-9][a-z0-9-]{0,39}$/.test(n) &&
  !['private', 'main', 'everyone', 'admins', 'shared', 'index'].includes(n);

// The list address ref taken apart as the server reads it
// (ParseListAddress in go/internal/wiki/taskaddress.go; both run through
// go/testdata/address_cases.json): { space, name }, space '' for a plain
// name, both cleaned as a list's name is (listWord). private/<space>/<name>
// is one of the user's private spaces' lists where it is strictly three
// parts, the middle one a name a private space can have (privateSpaceName)
// and the first two as typed but for ASCII case; every other address is
// cut at its first slash, never at its last (dev/x/todo is the space dev's
// "x/todo", private/my journal/b the personal "my-journal/b": names no
// list has).
function listParts(ref) {
  const r = listWord(ref ?? '');
  const parts = r.split('/');
  const head = `private/${parts[1]}/`;
  const typed = String(ref ?? '').trim().replace(/^#+/, '').trim().slice(0, head.length).replace(/[A-Z]/g, c => c.toLowerCase());
  if (parts.length === 3 && parts[0] === 'private' && privateSpaceName(parts[1]) && parts[2] && typed === head) {
    return { space: `private/${parts[1]}`, name: parts[2] };
  }
  const at = r.indexOf('/');
  return at < 0 ? { space: '', name: r } : { space: r.slice(0, at), name: r.slice(at + 1) };
}

// The user name writes in the space of the list ref (people.writers, which
// names only the spaces where some read alone): who its tasks are given to.
/** @param {string} ref @param {string} name @param {People|null} [people] */
function writesIn(ref, name, people) {
  const w = people?.writers?.[listParts(ref).space || 'main'];
  return !w || !!w.readers !== w.names.includes(name);
}

// Whether the task's assignee is what a filter word names: a user, `me`
// (the signed-in user) or `none`. A task whose assignee no longer has it
// (assigneeGone) counts as no one's too, so it comes up where the team
// looks for what nobody has; it still matches the name, so it can be found
// and handed on.
/** @param {Task} t @param {string} word @param {People|null} [people] */
function assigneeIs(t, word, people) {
  const a = (t.assignee || '').toLowerCase();
  // A private task has no assignee and is its user's own: theirs, not no one's.
  if (word === 'none') return !t.private && (!a || assigneeGone(t, people));
  if (word === 'me') return !!people?.me && (a === people.me || !!t.private);
  return a === word;
}

// My tasks, the home view the Tasks links open and count (mineFilter in
// go/internal/wiki/tasklists.go; go/testdata/mine_cases.json runs through both): what is
// the user's. A task of their own (a private one: in their Inbox or a
// private list) unless its list is left out of My tasks, and a shared task
// assigned to them, wherever it is, while it is theirs (one that counts as
// no one's, assigneeGone, is nobody's); an unassigned shared task is its
// list's. out: the task's list is left out (its setting home=off); who:
// { me, people (who has a task: assigneeGone) }. Only who can be given
// tasks has My tasks (no viewer).
/** @param {Task} t */
function inMine(t, out, who) {
  if (!t.private) return (t.assignee || '').toLowerCase() === who?.me && !assigneeGone(t, who?.people);
  return !out;
}

// What a shared task has for the user that they haven't seen (newsFor in
// go/internal/wiki/tasklogic.go, which counts such tasks on the Tasks links;
// go/testdata/news_cases.json runs through both): { kind, by, at }, or
// null. The user has to do with a task they are assigned, that they made
// (created_by) or that they follow (followers: who follows is told what
// who made it is told); a mention reaches them whatever the task. What counts is
// someone else's and after the last thing the user did on the task
// (anything of theirs in its history, "seen" among it, which the app logs
// when they open the task: markSeen in js/taskdata.js; or a comment of
// theirs): it was given to them ('given': its card says "new"), a comment
// ('comment'), a mention of them ('mention'), it was closed or reopened
// ('closed', 'reopened'), its due date set, moved or taken away ('due') or
// its description changed ('described'), for its assignee its start date
// changed ('start'), not when it came with giving the
// task to them (one write, one minute), nor the news after it was given
// (it stays 'given'), and for who made it or follows it
// that it was given to someone else ('handed'). Not a tag, nor the start date to anyone but the assignee,
// the title or the order; no time takes
// it away. The latest is the news. History entries are in order, comments
// are, and between the two the minute decides: within one minute a comment
// of the user's own, or their look at the task ("seen"), counts as the
// later one. A look says which comment was the last one then (its `to`: a
// comment's id, '-' for none), and every comment after that one is news,
// whatever the minute; a look whose comment is gone goes by the minute.
// people (the page's, as assigneeGone reads them): an assignee for whom
// the task counts as no one's is told nothing as the one who has it.
// A change of the task's dates or description: comes with giving it, and
// doesn't take the place of 'given' (lesserNews in go/internal/wiki/tasklogic.go).
const LESSER = new Set(['due', 'described', 'start']);
/** @param {Task} t @param {string} me @param {string} [since] @param {People|null} [people] @returns {News|null} */
function newsFor(t, me, since = '', people = null) {
  const all = newsAll(t, me, since, people);
  if (!all.length) return null;
  // The latest, except that a due date or description changed after the
  // task was given leaves it given: its card still says "new" (headline in
  // go/internal/wiki/tasklogic.go).
  let i = all.length - 1;
  while (i >= 0 && LESSER.has(all[i].kind)) i--;
  const { kind, by, at } = i >= 0 && all[i].kind === 'given' ? all[i] : all[all.length - 1];
  return { kind, by, at };
}

// Everything the task has for the user that they haven't seen, the oldest
// first (newsAll in go/internal/wiki/tasklogic.go; the same cases): newsFor's rule, which
// keeps the last of them. Each is { kind, by, at }, a comment with its text.
// What Updates says on a card: all that happened since the user last looked.
// since: the minute the user began to follow the task's list ('' not, or
// they unfollowed the task; listSince in go/internal/wiki/listfollow.go): they are told
// what who follows the task is told, and that someone else added it
// ('added'), of what came from then on.
/** @param {Task} t @param {string} me @param {string} [since] @param {People|null} [people] @returns {News[]} */
function newsAll(t, me, since = '', people = null) {
  if (!me || !t || t.private) return [];
  const minute = at => String(at || '').slice(0, 16);
  const history = t.history || [], comments = t.comments || [];
  const open = !t.closed_at;
  const has = (t.assignee || '').toLowerCase() === me && !assigneeGone(t, people);
  const made = (t.created_by || '') === me || (t.followers || []).includes(me);
  const told = at => has || made || (!!since && at >= since);
  let mine = -1, myAct = '', sawIt = false, sawComment = '', lastAssigned = -1;
  history.forEach((e, i) => {
    if (e.by === me) { mine = i; myAct = minute(e.at); sawIt = e.event === 'seen'; sawComment = sawIt ? e.to || '' : ''; }
    if (e.event === 'assigned') lastAssigned = i;
  });
  let myComment = -1, said = '';
  comments.forEach((c, i) => { if (c.by === me) { myComment = i; said = minute(c.at); } });
  /** @type {News[]} */
  const all = [];
  const take = (kind, by, at, text) => { all.push(text === undefined ? { kind, by, at } : { kind, by, at, text }); };
  for (let i = mine + 1; i < history.length; i++) {
    const e = history[i], at = minute(e.at);
    if (!e.by || e.by === me || (said && at <= said)) continue;
    const to = (e.to || '').toLowerCase();
    if (e.event === 'assigned') {
      if (has && to === me && i === lastAssigned && open) take('given', e.by, at);
      else if ((made || (since && at >= since)) && to && to !== me) take('handed', e.by, at);
    } else if (e.event === 'created') {
      if (has && lastAssigned < 0 && open) take('given', e.by, at);
      else if (since && at >= since) take('added', e.by, at);
    } else if (e.event === 'done' || e.event === 'wontdo') {
      if (told(at) && !open) take('closed', e.by, at);
    } else if (e.event === 'reopened') {
      if (told(at) && open) take('reopened', e.by, at);
    } else if (e.event === 'mentioned') {
      if (to === me) take('mention', e.by, at);
    } else if (e.event === 'due' || e.event === 'described') {
      if (told(at)) take(e.event, e.by, at);
    } else if (e.event === 'start') {
      if (has) take('start', e.by, at);   // the assignee's alone: someone else planned it for them
    }
  }
  // A date or description that came with giving the task to the user (by
  // the same person, in the same minute) is part of the task given.
  const given = new Set(all.filter(n => n.kind === 'given').map(n => `${n.by}|${n.at}`));
  for (let i = all.length - 1; i >= 0; i--) {
    if (LESSER.has(all[i].kind) && given.has(`${all[i].by}|${all[i].at}`)) all.splice(i, 1);
  }
  if (has || made || since) {
    let from = myComment + 1, after = sawComment === '-';
    const saw = sawComment ? comments.findIndex(c => c.id && c.id === sawComment) : -1;
    if (saw >= 0) { from = Math.max(from, saw + 1); after = true; }
    for (const c of comments.slice(from)) {
      const at = minute(c.at);
      if (c.by && c.by !== me && told(at) && (after || !myAct || at > myAct || (at === myAct && !sawIt))) take('comment', c.by, at, c.text || '');
    }
  }
  // By the minute; within one, the history's before the comments, each in
  // its order (the sort is stable), so the last is the news.
  return all.sort((a, b) => a.at < b.at ? -1 : a.at > b.at ? 1 : 0);
}

// What newsAll's list says, in words: "bob commented twice · anna closed
// it" (newsText in go/internal/wiki/tasklogic.go; the same cases). What one person did
// several times in a row is said once with how often; a comment that
// mentions the user is the mention alone (both are logged, in one minute).
// you: how the user is called ("you" on their card, "the user" to their
// assistant); sep: what stands between two things.
const NEWS_WORDS = { given: 'gave it to YOU', comment: 'commented', mention: 'mentioned YOU', closed: 'closed it',
  reopened: 'reopened it', handed: 'gave it to someone else', due: 'changed the due date', described: 'changed the description',
  added: 'added it', start: 'moved the start' };
function newsText(all, you = 'you', sep = ' · ') {
  const said = [];
  for (const n of all || []) {
    if (n.kind === 'comment' && all.some(m => m.kind === 'mention' && m.by === n.by && m.at === n.at)) continue;
    const last = said[said.length - 1];
    if (last && last.kind === n.kind && last.by === n.by) last.n++;
    else said.push({ kind: n.kind, by: n.by, n: 1 });
  }
  return said.map(s => `${s.by} ${(NEWS_WORDS[s.kind] || s.kind).replace('YOU', you)}` +
    (s.n === 2 ? ' twice' : s.n > 2 ? ` ${s.n} times` : '')).join(sep);
}

// A task someone else gave the user that they haven't opened: the news its
// card calls "new". Returns who gave it and when ({ at, by }), or null.
/** @param {Task} t @param {string} me */
function givenToMe(t, me) {
  const news = newsFor(t, me);
  return news && news.kind === 'given' ? { at: news.at, by: news.by } : null;
}

// A task's importance: 'high', 'low', or '' for normal (what most are).
// As a word, in the filter and at the end of a new task's title: `!` or
// `!high`, `!low`.
function importanceWord(w) {
  const m = /^!(high|low)?$/i.exec(w);
  return m ? (m[1] || 'high').toLowerCase() : '';
}

/** @param {Task} t */
function matchesFilter(t, f) {
  if (f.importance && (t.importance || '') !== f.importance) return false;
  if (f.updated && !newsFor(t, f.people?.me, f.people?.listSince?.(t), f.people)) return false;
  if (f.following && !(f.people?.me && ((t.followers || []).includes(f.people.me) || f.people.listSince?.(t)))) return false;
  if (f.text && !(t.title || '').toLowerCase().includes(f.text) &&
      !(t.description || '').toLowerCase().includes(f.text)) return false;
  const tags = (t.tags || []).map(tg => tg.toLowerCase());
  if ((f.excludeTags || []).some(tag => tags.includes(tag))) return false;
  const is = w => assigneeIs(t, w, f.people);
  if ((f.excludeAssignees || []).some(is)) return false;
  if (!(f.assigneeGroups || []).every(g => g.some(is))) return false;
  // Who made it (created_by): a private task is its user's own making.
  const maker = (t.created_by || (t.private ? f.people?.me : '') || '').toLowerCase();
  const from = n => (n === 'me' ? f.people?.me || '' : n) === maker && !!maker;
  if ((f.excludeFrom || []).some(from)) return false;
  if (!(f.fromGroups || []).every(g => g.some(from))) return false;
  // An address that names no list ('', as main/ alone reads) holds no task.
  const inList = n => n === 'inbox' || n === 'none' ? !t.list : !!t.list && t.list.toLowerCase() === n;
  if ((f.excludeLists || []).some(inList)) return false;
  if (!(f.listGroups || []).every(g => g.some(inList))) return false;
  if (!(f.dates || []).every(d => dateHolds(t, d))) return false;
  return f.tagGroups.every(g => g.some(tag => tags.includes(tag)));
}

// The tasks a tab shows, of `tasks`: those passing the filter f (parseFilter)
// that are the tab's kind. Closed: the closed (done or won't do); Open and
// the Plan board: every open task (one still waiting for a day is in the
// board's Unplanned section).
// Updates ('updates', a view of its own with no tabs): every task it
// holds, the closed ones too: what it holds is the news.
// Closed holds the page the server filtered (GET /api/tasks/closed) on the
// wiki's today: its date words aren't read again on the browser's, which
// may be another day.
// tab: a filter tab's own words (parseFilter), which a task of the Open tab
// passes too to be on it (a saved tab: view 'open'); null none.
/** @param {Task[]} tasks */
function tasksInView(tasks, f, view, tab = null) {
  const filtering = filterActive(f);
  const g = view === 'closed' ? { ...f, dates: [] } : f;
  return tasks.filter(t => (!filtering || matchesFilter(t, g)) && (!tab || matchesFilter(t, tab)) &&
    (view === 'updates' ? true
      : view === 'closed' ? !!t.closed_at
      : !t.closed_at));
}

// The [[tasks: tag=…]] / ?tag= form ("a,b" = all, "a|b" = any) as filter words.
// sigil '@': the assignee= / ?assignee= form the same way (me, none, names).
function tagParamToQuery(raw, sigil = '#') {
  raw = (raw || '').trim();
  if (sigil === '@') raw = raw.toLowerCase().replace(/@/g, '');
  if (!raw) return '';
  if (raw.includes('|')) return sigil + raw.split('|').map(s => s.trim()).filter(Boolean).join('|');
  // A leading '-' excludes the tag (`tag=work,-mary`).
  return raw.split(',').map(s => s.trim()).filter(Boolean)
    .map(t => t.startsWith('-') ? '-' + sigil + t.slice(1) : sigil + t).join(' ');
}

function tagMatchScore(q, tag) {
  const ql = q.toLowerCase(), tl = tag.toLowerCase();
  if (tl.startsWith(ql)) return 2;
  if (tl.includes(ql))   return 1;
  let qi = 0;
  for (let i = 0; i < tl.length && qi < ql.length; i++) {
    if (tl[i] === ql[qi]) qi++;
  }
  return qi === ql.length ? 0 : -1;
}

// Tag fields never hold a space: tags are one word each (the filter field
// splits on spaces). Applied on every input event of the edit modal's Tags
// field (list=true, comma-separated) and the bulk tag dialog (list=false):
// whitespace inside a tag becomes "-", whitespace after a comma or at the
// start goes, commas are followed by one space, and a finished tag loses a
// trailing "-". Returns the new value and where the caret should go.
function sanitizeTagInput(value, caret, list) {
  const clean = v => {
    if (!list) return v.trimStart().replace(/\s+/g, '-');
    const segs = v.split(',');
    return segs.map((seg, i) => {
      const t = seg.trimStart().replace(/\s+/g, '-');
      return i < segs.length - 1 ? t.replace(/-+$/, '') : t;
    }).join(', ');
  };
  const out = clean(value);
  const at = caret == null ? out.length : Math.min(clean(value.slice(0, caret)).length, out.length);
  return { value: out, caret: at };
}

// How many tasks carry each tag — the tie-breaker for suggestions.
/** @param {Task[]} tasks */
function tagCounts(tasks) {
  const counts = {};
  for (const t of tasks) for (const tag of t.tags || []) counts[tag] = (counts[tag] || 0) + 1;
  return counts;
}

// The tags a selection of tasks carries (the bulk tag dialog): each with
// how many of the tasks have it, case ignored (the first spelling seen),
// most common first, then A–Z.
/** @param {Task[]} tasks */
function selectionTags(tasks) {
  const byLower = new Map();
  for (const t of tasks) {
    const seen = new Set();
    for (const tag of t.tags || []) {
      const key = tag.toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);
      const row = byLower.get(key) || byLower.set(key, { tag, count: 0 }).get(key);
      row.count++;
    }
  }
  return [...byLower.values()].sort((a, b) => b.count - a.count || a.tag.localeCompare(b.tag));
}

// What the bulk tag dialog sends to batch-tag. `states` maps each of the
// selection's tags to 'all' (every task gets it), 'none' (it goes) or
// 'some' (left as it is); `added` are tags typed in. A tag both typed and
// set to none goes.
function bulkTagChange(states, added) {
  const remove = Object.keys(states).filter(t => states[t] === 'none');
  const gone = new Set(remove.map(t => t.toLowerCase()));
  const add = [];
  const seen = new Set();
  for (const tag of [...Object.keys(states).filter(t => states[t] === 'all'), ...added]) {
    const key = tag.toLowerCase();
    if (gone.has(key) || seen.has(key)) continue;
    seen.add(key);
    add.push(tag);
  }
  return { add, remove };
}

// Tag suggestions, best first — every tag field completes to the first one
// on Tab/Enter. Exact match, then prefix, substring and in-order letters
// (tagMatchScore); within a level the most-used tag wins, then A–Z. An empty
// partial lists the most-used tags.
function rankTags(partial, counts, limit = 8) {
  const q = (partial || '').toLowerCase();
  return Object.keys(counts)
    .map(tag => ({ tag, score: !q ? 0 : tag.toLowerCase() === q ? 3 : tagMatchScore(q, tag) }))
    .filter(x => x.score >= 0)
    .sort((a, b) => b.score - a.score || counts[b.tag] - counts[a.tag] || a.tag.localeCompare(b.tag))
    .slice(0, limit)
    .map(x => x.tag);
}

// Carried over: started on an earlier day and still open. Such a task is
// on Today (it is in Focus, today's load), its card saying since when, and
// Today's header counts them (`carried`), so a plan that keeps slipping
// stays visible.
/** @param {Task} t */
function isCarried(t, today) {
  return !!t.start_date && t.start_date < today && !t.closed_at;
}

// Which board section a task belongs in: an exact YYYY-MM-DD for
// today..+6 (a start in the past: today), 'later', or 'unplanned'. The
// start date decides, overdue or not (a missed deadline shows on the card,
// and Unplanned's header counts its overdue tasks); only a deadline today
// puts an unplanned task on Today.
/** @param {Task} t */
function bucketKey(t, today) {
  if (t.start_date && t.start_date < today) return today;
  if (!t.start_date) return t.due_date === today ? today : 'unplanned';
  return t.start_date > addDays(today, 6) ? 'later' : t.start_date;
}

// ── Locale ─────────────────────────────────────────────────────────────────
// Dates read the way the locale setting says (<body data-locale>, a BCP 47 tag like
// de-AT); without one, US English with weeks from Monday, as before the
// setting. date-format = iso (<body data-date-format>) writes the dates
// themselves as YYYY-MM-DD; weekday and month names still follow the locale.
// Only dates: the UI's words stay English. `dates` below is dateSettings().

const DEFAULT_LOCALE = 'en-US';

// { locale, iso } from <body>'s dataset (or any object with those keys).
function dateSettings(data) {
  return { locale: (data && data.locale) || '', iso: !!data && data.dateFormat === 'iso' };
}

// A date in `locale` (default US English); `opts` as toLocaleDateString's.
function localeDate(d, locale, opts) {
  return new Date(d + 'T00:00:00').toLocaleDateString(locale || DEFAULT_LOCALE, opts);
}

// "Sep 21" / "21. Sept." (plus the year when it isn't today's year), or
// "2026-09-21" in ISO, for "since …" labels, history and task chips.
function shortDate(d, today, dates = {}) {
  if (dates.iso) return d.slice(0, 10);
  const opts = { month: 'short', day: 'numeric' };
  if (d.slice(0, 4) !== today.slice(0, 4)) opts.year = 'numeric';
  return localeDate(d, dates.locale, opts);
}

// The Plan board's days: "Wed 21", or "Wed 2026-10-21" in ISO.
function fullDayLabel(d, dates = {}) {
  if (dates.iso) return `${localeDate(d, dates.locale, { weekday: 'short' })} ${d}`;
  return localeDate(d, dates.locale, { weekday: 'short', day: 'numeric' });
}

// "Mon, Oct 5", or "Mon 2026-10-05" in ISO: the date picker's tooltips.
function longDayLabel(d, dates = {}) {
  if (dates.iso) return fullDayLabel(d, dates);
  return localeDate(d, dates.locale, { weekday: 'short', month: 'short', day: 'numeric' });
}

// The day a week starts on in `locale`, as getDay() counts (0 = Sunday,
// 1 = Monday): Intl's week info where the engine has it, else Monday.
function weekStart(locale) {
  if (!locale) return 1;
  try {
    const loc = new Intl.Locale(locale);
    const info = loc.getWeekInfo ? loc.getWeekInfo() : /** @type {any} */ (loc).weekInfo;   // the older name, not in tsc's library
    if (info && info.firstDay) return info.firstDay % 7;
  } catch (e) { /* not a locale this engine knows: Monday */ }
  return 1;
}

// The calendar's column heads, from the week's first day: two letters each
// ("Mo", "Di"), a short form's trailing dot dropped.
function weekdayNames(locale, start) {
  // 2023-01-01 was a Sunday, so day i of that week has getDay() === i.
  return Array.from({ length: 7 }, (_, i) =>
    localeDate(addDays('2023-01-01', (start + i) % 7), locale, { weekday: 'short' })
      .replace(/\.$/, '').slice(0, 2));
}

// "October 2026", the calendar's title.
function monthTitle(year, month, locale) {
  return new Date(year, month, 1).toLocaleDateString(locale || DEFAULT_LOCALE, { month: 'long', year: 'numeric' });
}

// Group Plan-tab tasks into ordered day sections for the board. Date sections
// (today..+6), Later, and Unplanned are droppable (dropping sets or clears the
// start date). Dropping on Later opens a date picker in the UI layer.
// Unplanned also lists its overdue tasks (`overdue`) and Today its
// carried-over ones (`carried`), the longest-slipping first, for their
// headers. `sort` ('due' or
// 'created', see SORTS) sorts every section by it instead, and then none is
// `ordered`: the manual order is only edited where it is shown. Days past
// tomorrow are labelled as `dates` says (dateSettings). `open`: the manual
// order the view shows (openOrder over several spaces).
/** @param {Task[]} list */
function boardBuckets(list, today, sort, dates, open = byOpenOrder) {
  const by = SORTS[sort];
  /** @type {Record<string, Task[]>} */
  const groups = {};
  // Reversed first, so tasks created in the same second (created_at has no
  // finer resolution) keep newest-first too, as on Open.
  [...list].reverse().forEach(t => {
    const key = bucketKey(t, today);
    (groups[key] = groups[key] || []).push(t);
  });
  // Days and Later are in Open's order (byOpenOrder), and reordering them
  // (`ordered`) edits that order, as on Open.
  const sections = [];
  // Each day also names the tasks due on it, wherever they sit (`due`): the
  // board places cards by start date, so a deadline is otherwise invisible
  // until its day.
  for (let i = 0; i < 7; i++) {
    const d = addDays(today, i);
    const label = i === 0 ? 'Today' : i === 1 ? 'Tomorrow' : fullDayLabel(d, dates);
    const due = list.filter(t => t.due_date === d).sort(open);
    const tasks = (groups[d] || []).sort(by || open);
    const carried = i === 0
      ? tasks.filter(t => isCarried(t, today)).sort((a, b) => /** @type {string} */ (a.start_date).localeCompare(/** @type {string} */ (b.start_date)) || open(a, b))
      : undefined;
    sections.push({ key: d, label, date: d, droppable: true, ordered: !by, tasks, due, carried });
  }
  // Later and Unplanned are always present, even when empty: they are the
  // only drop targets for "start beyond this week" and "unplan", so hiding
  // them when empty would strand every task on a dated day.
  sections.push({ key: 'later', label: 'Later', date: null, droppable: true, ordered: !by, tasks: (groups['later'] || []).sort(by || open) });
  // Unplanned: in Open's order like a day, and reorderable: it is the
  // backlog, ranked while planning. Its overdue tasks are named in its
  // header (`overdue`), the most overdue first.
  // Unplanned goes first: it is where planning starts (cards are dragged
  // from it onto the days), so it sits next to them, not past Later.
  const unplanned = (groups['unplanned'] || []).sort(by || open);
  sections.unshift({ key: 'unplanned', label: 'Unplanned', date: null, droppable: true, ordered: !by, tasks: unplanned,
    overdue: unplanned.filter(t => isOverdue(t, today)).sort(byDeadline) });
  return sections;
}

// The Open tab By person (in a team): a section per assignee, as the board
// has one per day, and a drop on one assigns. Unassigned first (what no one
// has, a former assignee's included: assigneeIs none), then the user's own
// (the tasks assigned to them and their private ones), then everyone else
// who has tasks here, A–Z. Unassigned and the user's own are always there:
// they are where a task is let go and taken. Each names its overdue tasks
// (`overdue`), the most overdue first. `sort` and `open` as for boardBuckets.
// people: { me, users (a Set of who can be assigned) }.
/** @param {Task[]} list */
function personBuckets(list, today, sort, people, open = byOpenOrder) {
  const by = SORTS[sort];
  const me = people?.me || '';
  /** @type {Map<string, Task[]>} */
  const groups = new Map([['', []], [me, []]]);
  [...list].reverse().forEach(t => {
    const name = assigneeIs(t, 'none', people) ? '' : t.private ? me : (t.assignee || '').toLowerCase();
    if (!groups.has(name)) groups.set(name, []);
    /** @type {Task[]} */ (groups.get(name)).push(t);
  });
  const names = [...groups.keys()].filter(n => n && n !== me).sort((a, b) => a.localeCompare(b));
  return ['', ...(me ? [me] : []), ...names].map(name => {
    const tasks = /** @type {Task[]} */ (groups.get(name)).sort(by || open);
    return { key: 'p:' + name, person: name, label: !name ? 'Unassigned' : name === me ? 'You' : '@' + name,
      date: null, droppable: true, ordered: !by, tasks,
      overdue: tasks.filter(t => isOverdue(t, today)).sort(byDeadline) };
  });
}

// A list's name with its space before it, as its address has them.
function spacedName(ref) {
  const { space, name } = listParts(ref);
  return space ? `${space} / ${name}` : name;
}

// The Open tab By list (My tasks, All tasks): a section per list, and a drop
// on one moves the task there. The Inbox first, always (ref ''), then the
// lists that have tasks here in the order `lists` gives them ([{ ref,
// label }]: the user's own before the shared ones); listOf(t) is a task's
// list as the user names it, '' for the Inbox.
// A list not in `lists` (renamed, made or moved here since the page got its
// lists) is a section of its own after them, A–Z, named as the task names
// it (labelOf(ref): the page's listLabel; here its space, if any, before
// its name, so two of one name read apart); it takes no drop, since the
// page doesn't know who sees it.
/** @param {Task[]} list */
function listBuckets(list, today, sort, lists, listOf, open = byOpenOrder, labelOf = spacedName) {
  const by = SORTS[sort];
  /** @type {Map<string, Task[]>} */
  const groups = new Map([['', []]]);
  [...list].reverse().forEach(t => {
    const ref = listOf(t) || '';
    if (!groups.has(ref)) groups.set(ref, []);
    /** @type {Task[]} */ (groups.get(ref)).push(t);
  });
  const known = lists.filter(l => l.ref && groups.has(l.ref));
  const unknown = [...groups.keys()].filter(r => r && !lists.some(l => l.ref === r)).sort()
    .map(r => ({ ref: r, label: labelOf(r), unknown: true }));
  return [{ ref: '', label: 'Inbox' }, ...known, ...unknown].map(l => {
    const tasks = /** @type {Task[]} */ (groups.get(l.ref)).sort(by || open);
    return { key: 'l:' + l.ref, list: l.ref, label: l.label, date: null, droppable: !l.unknown, ordered: !by, tasks,
      overdue: tasks.filter(t => isOverdue(t, today)).sort(byDeadline) };
  });
}

// ── Quick-add shorthand ────────────────────────────────────────────────────
// A new task's title may end in shorthand that fills its fields:
//   Call Bob tomorrow #work due:fri
// Only trailing words are read (a date word inside a sentence stays text),
// and the edit modal previews what was recognised before saving.
//   start:  today · tomorrow/tmrw · mon…sun (the next one, never today) ·
//           +3 / +3d / +2w · 2026-10-03
//   due:    due:<any of the above>
//   tags:   #tag (starting with a letter, so "Fix #3" keeps its number)
const WEEKDAYS = ['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'];

function parseDateWord(word, today) {
  const w = word.trim().toLowerCase();
  if (w === 'today') return today;
  if (w === 'tomorrow' || w === 'tmrw') return addDays(today, 1);
  let m = w.match(/^\+(\d{1,3})([dw]?)$/);
  if (m) return addDays(today, Number(m[1]) * (m[2] === 'w' ? 7 : 1));
  m = w.match(/^(\d{4})-(\d{2})-(\d{2})$/);
  if (m) {
    const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
    return dateToStr(d) === w ? w : null;   // rejects 2026-02-31
  }
  if (w.length >= 3) {
    const wd = WEEKDAYS.findIndex(name => name.startsWith(w));
    if (wd >= 0) {
      const cur = new Date(today + 'T00:00:00').getDay();
      return addDays(today, ((wd - cur + 6) % 7) + 1);   // 1..7 days ahead
    }
  }
  return null;
}

// The user a quick-add word assigns the task to: `@name` of a user who can
// be assigned, or `@me`; '' for any other word (bob@example.org, @home, a
// name that is no user), which stays in the title.
function quickAssignee(w, people) {
  const m = /^@([a-z0-9-]+)$/i.exec(w);
  if (!m || !people?.users) return '';
  const name = m[1].toLowerCase() === 'me' ? people.me : m[1].toLowerCase();
  return people.users.has(name) ? name : '';
}

// The shorthand at the end of a new task's title, word by word from its
// end: [{ field, value, index }], field one of 'tag', 'importance',
// 'assignee', 'due_date', 'start_date', index the word's place among the
// title's words. It ends at the first word that is none (or a second of a
// kind that is taken once), and never takes the first word: a title is
// never only shorthand.
function quickWords(words, today, people) {
  const found = [], has = {};
  for (let i = words.length - 1; i > 0; i--) {
    const w = words[i];
    let field = '', value = '';
    if (/^#\p{L}[\p{L}\p{N}_-]*$/u.test(w)) {
      field = 'tag'; value = w.slice(1).toLowerCase();
    } else if (!has.importance && importanceWord(w)) {
      field = 'importance'; value = importanceWord(w);
    } else if (!has.assignee && quickAssignee(w, people)) {
      field = 'assignee'; value = quickAssignee(w, people);
    } else if (/^due:/i.test(w) && !has.due_date && parseDateWord(w.slice(4), today)) {
      field = 'due_date'; value = parseDateWord(w.slice(4), today);
    } else if (!has.start_date && parseDateWord(w, today)) {
      field = 'start_date'; value = parseDateWord(w, today);
    } else {
      break;
    }
    has[field] = true;
    found.push({ field, value, index: i });
  }
  return found;
}
const titleWords = input => (input || '').trim().split(/\s+/).filter(Boolean);

// Returns { title, start_date, due_date, tags, importance, assignee, found }.
// Unrecognised input (or shorthand that would leave no title) comes back
// unchanged, found=false. `people` ({ me, users }, once known): `@name`
// assigns the task (quickAssignee); one name only, a second stays text.
/** @param {string} input @param {string} today @param {People|null} [people] */
function parseQuickAdd(input, today, people) {
  const words = titleWords(input);
  /** @type {{title: string, start_date: string|null, due_date: string|null, tags: string[], importance: string, assignee: string, found: boolean}} */
  const out = { title: words.join(' '), start_date: null, due_date: null, tags: [], importance: '', assignee: '', found: false };
  const found = quickWords(words, today, people);
  if (!found.length) return out;
  for (const { field, value } of found) {
    if (field !== 'tag') out[field] = value;
    else if (!out.tags.includes(value)) out.tags.unshift(value);
  }
  out.title = words.slice(0, words.length - found.length).join(' ');
  out.found = true;
  return out;
}

// The title without the shorthand word that gives `field` (for 'tag': the
// tag `value`, each time it is there): what a field changed by hand leaves
// of a new task's title, so the title and the field never say two things.
// A title without such a word comes back as it is.
function dropQuickWord(input, today, people, field, value) {
  const words = titleWords(input);
  const drop = new Set(quickWords(words, today, people)
    .filter(f => f.field === field && (field !== 'tag' || f.value === value)).map(f => f.index));
  return drop.size ? words.filter((_, i) => !drop.has(i)).join(' ') : input;
}

// ── The edit form and its task ────────────────────────────────────────────────

/**
 * The fields of the edit form (readFields in js/taskfields.js), which leaves
 * out list or assignee where it has no such field.
 * @typedef {object} TaskForm
 * @property {string} title
 * @property {string} description
 * @property {string|null} due_date
 * @property {string|null} start_date
 * @property {string[]} tags
 * @property {string|null} rec_type  null too for a keep task, which never repeats
 * @property {number} rec_interval
 * @property {string} rec_from
 * @property {boolean} keep
 * @property {string} importance
 * @property {string} [list]
 * @property {string|null} [assignee]  undefined: what is typed names no one
 */

// What the form reads (readFields) once it is filled with `task`: an absent
// value as the form says it, the texts trimmed and with the line ends a field
// gives them. Null without a task: one that is gone is no empty form.
/** @param {Task|null|undefined} task @returns {TaskForm|null} */
function formOf(task) {
  if (!task) return null;
  const rec = task.keep ? null : task.recurrence;
  return {
    title: (task.title || '').replace(/[\r\n]/g, '').trim(),
    description: (task.description || '').replace(/\r\n?/g, '\n').trim(),
    due_date: task.due_date || null,
    start_date: task.start_date || null,
    tags: task.tags || [],
    rec_type: rec?.type || null,
    rec_interval: rec?.interval || 1,
    rec_from: rec?.from === 'completion' ? 'completion' : 'due',
    keep: !!task.keep,
    importance: task.importance || 'normal',
    list: task.list || '',
    assignee: task.assignee || null,
  };
}

// Repeat's fields and Keep after done answer one question, so they are one
// field here. Every and From done say nothing without a repeat.
const REPEAT_FIELDS = ['rec_type', 'rec_interval', 'rec_from', 'keep'];
/** @param {Partial<TaskForm>|null|undefined} form @returns {Partial<TaskForm>} */
const plainRepeat = form => form && 'rec_type' in form && !form.rec_type
  ? { ...form, rec_interval: 1, rec_from: 'due' } : form || {};

// What becomes of the form of an open task whose task changed from outside.
// Each field that did is in one of the three, with its value now:
//   write     nobody touched it: the form takes the value; base is then what
//             the form reads, seen the value
//   move      it was typed here too, or saved from here: base and seen take
//             the value, what is typed stays
//   conflict  something else is typed: base, seen and the form stay
// base: what the form read as it was filled; seen: formOf(task) of then;
// typed: what it reads now; now: formOf(task) as it is, null for a task no
// longer there, which changes nothing; sent: the fields a save without an
// answer had sent (changedFields in js/taskedit.js), only those: a field it
// didn't send isn't this form's. "Touched" is what changedFields sends, or
// had sent. The caller takes a field out of `sent` once it was answered in
// write or move, or its conflict settled: a value of then, found again later,
// would pass for this form's. Not earlier, as a save may arrive late.
// A field the form or `now` doesn't have is left out.
/**
 * @param {TaskForm|null} base @param {TaskForm|null} seen @param {TaskForm} typed
 * @param {TaskForm|null} now @param {Partial<TaskForm>|null} [sent]
 * @returns {{write: Partial<TaskForm>, move: Partial<TaskForm>, conflict: Partial<TaskForm>}}
 */
function mergeOpened(base, seen, typed, now, sent) {
  const out = { write: {}, move: {}, conflict: {} };
  if (!base || !now) return out;
  const meant = plainRepeat(typed), arrived = plainRepeat(sent);
  const single = Object.keys(typed).filter(k => !REPEAT_FIELDS.includes(k)).map(k => [k]);
  for (const field of [...single, REPEAT_FIELDS]) {
    const keys = field.filter(k => k in typed && k in now);
    const same = (a, b) => keys.every(k => JSON.stringify(a?.[k]) === JSON.stringify(b?.[k]));
    if (same(now, seen)) continue;
    const saved = same(now, { ...seen, ...arrived });
    // Typed back to base after a save had sent it, it is touched all the same.
    const untouched = same(typed, base) && same({ ...base, ...arrived }, base);
    const to = saved || same(meant, now) ? out.move : untouched ? out.write : out.conflict;
    for (const k of keys) to[k] = now[k];
  }
  return out;
}

const TasksCore = {
  dateToStr, addDays, isOverdue, isFocus, isCarried, byOpenOrder, spaceOf, openOrder, byDeadline, byCreated, SORTS, placeInOrder, tagMatchScore, tagCounts, selectionTags, bulkTagChange,
  rankTags, sanitizeTagInput,
  parseFilter, tagPart, requireTag, matchesFilter, filterActive, listAddress, listParts, listWordAt, filterAddresses, assigneeIs, assigneeGone, writesIn, inMine, newsFor, newsAll, newsText, givenToMe, orderMoves, tasksInView, tagParamToQuery, importanceWord,
  bucketKey, fullDayLabel, boardBuckets, personBuckets, listBuckets, parseQuickAdd, dropQuickWord, parseDateWord,
  tabDays, tabStartDay, oneDay, takesToday, tabEmptyWords, undatedWords, tabNamed, tabMark, checkTab, checkTabs, tabsAfter,
  dateSettings, localeDate, shortDate, longDayLabel, weekStart, weekdayNames, monthTitle,
  formOf, mergeOpened,
};

export default TasksCore;
