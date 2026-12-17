// How a task app shows its list (tasks.js initTasksInstance), as this browser
// remembers it per list and tab: the Plan board's folded sections, the sort of
// Open and Plan, Open as the board or as one list; and a line's expansion. What it uses of the app comes in
// app (its state in app.st).

import TasksCore from '../tasks-core.js';
import { html } from './html.js';
import { people, todayStr } from './taskutil.js';
import { renderTexts, textsOf } from './tasktexts.js';

const { SORTS } = TasksCore;

export function initTaskView(app) {
const { st } = app;

// Folded Plan sections: a section's header can hide its cards (its count
// and drop target stay). Remembered per task list in this browser, by section
// (`foldId`: a day by its distance from today, so "Tomorrow" stays folded
// as the days go by). A filter shows every section, and a task that has to
// be seen (a ?task= link, a new task, the due list) unfolds its own.
const foldKey = () => 'zone-tasks-folded:' + [location.pathname, app.appEl?.dataset.initList || '',
  app.appEl?.dataset.initTag || '', app.instanceId].join('|');
function loadFolded() {
  try { return new Set(JSON.parse(localStorage.getItem(foldKey()) || '[]')); } catch (_) { return new Set(); }
}
st.folded = loadFolded();
function saveFolded() {
  try { localStorage.setItem(foldKey(), JSON.stringify([...st.folded])); } catch (_) {}
}
function foldId(key, today = todayStr()) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(key)) return key;
  return 'day' + Math.round((new Date(key + 'T00:00:00') - new Date(today + 'T00:00:00')) / 86400000);
}
function toggleFold(id) {
  if (st.folded.has(id)) st.folded.delete(id); else st.folded.add(id);
  saveFolded();
  app.render();
}
// Unfold the Plan section task `id` sits in; true when that changed anything.
function unfoldFor(id) {
  const task = st.tasks.find(t => t.id === id);
  // In a long section it may be past what is drawn: its section shows whole.
  if (task && !st.mustDraw.has(id)) {
    st.mustDraw.add(id);
    if (!app.listEl?.querySelector(`.task-item[data-id="${CSS.escape(id)}"]`) && app.listEl?.querySelector('[data-draw-more]')) app.render();
  }
  if (st.activeView !== 'plan' || !task) return false;
  const key = app.boardBuckets([task]).find(b => b.tasks.length)?.key;
  if (!key) return false;
  const fid = foldId(key);
  if (!st.folded.delete(fid)) return false;
  saveFolded();
  app.render();
  return true;
}

// Open and Today sorted by deadline or by creation (the Order dropdown; o
// cycles it) instead of the manual order (TasksCore.SORTS), as a list or
// grouped. Nothing reorders in them: ordering is done back in the manual
// order. Each tab's sort is remembered for this browser tab only
// (sessionStorage), as the grouping and the active tab are: a sort answers a
// passing question, and a fresh load is back in the manual order, which is
// the one that is dragged in. The dropdown's first entry says which manual
// order the tab shows (My order in My tasks), on the tab one lands on too.
const SORT_MODES = ['manual', 'due', 'created'];
const SORT_TITLES = { manual: 'the manual order', due: 'by deadline', created: 'newest first' };
const sortKey = () => 'zone-tasks-sort:' + [location.pathname, app.appEl?.dataset.initList || '',
  app.appEl?.dataset.initTag || '', app.instanceId].join('|');
const sortReset = app.sortSel?.parentElement.querySelector('.tasks-sort-reset');
let sortModes = {};   // sortTab() → 'manual' | 'due' | 'created'; missing: the tab's own
try { sortModes = JSON.parse(sessionStorage.getItem(sortKey())) || {}; } catch (_) {}
// Today's sort was kept as 'focus' until 2026-12: the first filter tab's.
if ('focus' in sortModes) { sortModes['tab:0'] ??= sortModes.focus; delete sortModes.focus; }
// The shown tab's sort, when not the manual order. A filter tab's is its
// own ('tab:<i>'), however it is drawn, and starts as the tab says (its
// sort): Open sorted by deadline leaves Today, which is worked top to
// bottom, in its order.
const sorts = () => st.activeView === 'open' || st.activeView === 'plan';
const sortTab = () => st.tab ? `tab:${st.tab.index}` : st.activeView;
const sortOf = () => sortModes[sortTab()] ?? st.tab?.sort;
const activeSort = () => sorts() && SORTS[sortOf()] ? sortOf() : null;
function applySort() {
  if (!app.sortSel) return;
  app.sortSel.hidden = !sorts();
  app.sortSel.value = activeSort() || 'manual';
  // A sort shows: the dropdown is tinted and has the click back beside it,
  // so a task that doesn't drag has its reason on the screen.
  app.sortSel.classList.toggle('tasks-sort--on', !!activeSort());
  if (sortReset) sortReset.hidden = !activeSort();
}
function setSort(mode) {
  if (!sorts()) return;
  // Manual where the tab sorts by itself is said, so it isn't the tab's sort again.
  if (SORTS[mode] || SORTS[st.tab?.sort]) sortModes[sortTab()] = mode; else delete sortModes[sortTab()];
  try { sessionStorage.setItem(sortKey(), JSON.stringify(sortModes)); } catch (_) {}
  applySort();
  app.render();
}
// o: Manual → Due date → Created → Manual.
function cycleSort() {
  const mode = activeSort() || 'manual';
  setSort(SORT_MODES[(SORT_MODES.indexOf(mode) + 1) % SORT_MODES.length]);
}
app.sortSel?.addEventListener('change', () => setSort(app.sortSel.value));
sortReset?.addEventListener('click', () => { setSort('manual'); app.sortSel.focus(); });

// The Open tab shows every open task one of a few ways, which the control
// beside the tabs picks (.tasks-cut; d goes through them): as one list
// (Flat: view 'open', the manual order, where it is ranked
// across everything), or in sections (view 'plan', the board), by what
// st.cut says: by start date (Plan: 'day'), a section per assignee (By
// person: 'person') or per list (By list: 'list'). A drop on a section
// sets what it stands for. Plan was a tab of its own until 2026-10 and a
// switch until 2026-11, and view=plan named the board). The Open tab
// opens what group= says (the settings dialog's "The Open tab shows"; Plan
// without it); a choice made here is remembered for this browser tab only
// (sessionStorage), as the active tab is, so a fresh load is back at the
// default.
const isOpenTab = view => view === 'open' || view === 'plan';
// A tab's choice is remembered for itself: each filter tab's and Open's.
const groupKey = (tab = st.tab) => 'zone-tasks-group:' + [location.pathname, app.appEl?.dataset.initList || '',
  app.appEl?.dataset.initTag || '', app.instanceId].join('|') + (tab ? `|tab:${tab.index}` : '');
const initGroup = app.appEl?.dataset.initGroup || '';   // [[tasks: group=none|day|person|list]]
// Today's choice was kept under '|today' until 2026-12: the first filter tab's.
try {
  const old = groupKey(null) + '|today', was = sessionStorage.getItem(old);
  if (was !== null && sessionStorage.getItem(groupKey({ index: 0 })) === null) sessionStorage.setItem(groupKey({ index: 0 }), was);
  sessionStorage.removeItem(old);
} catch (_) {}
// What the session remembers, by the control's names ('days' and 'list'
// are from when it was the Plan switch).
const STORED = { list: 'none', days: 'day', person: 'person', lists: 'list' };
const storedAs = group => Object.keys(STORED).find(k => STORED[k] === group);
// The choices this view offers: Flat always, Plan (by day) but on a filter
// tab of one day (Today's: every task is today's); By person where tasks have assignees
// (in a team, not in My tasks, a list of the user's own or their Inbox,
// where every task is theirs; nor in sharing mode, where the people come
// without names: users []); By list where the view holds several lists
// (My tasks, All tasks) and the wiki has one.
function groupsOffered(tab = st.tab) {
  const own = app.initMine || (app.inboxView ? app.inboxPrivate : !!app.initList && app.isPrivateList(app.initList));
  const several = app.initMine || (!app.initList && !app.inboxView);
  const named = people.users ? people.users.size > 0 : true;   // not loaded yet: as the team says
  return ['none', ...(TasksCore.oneDay(app.daysOf(tab)) ? [] : ['day']),
    ...document.body.dataset.team === '1' && named && !own ? ['person'] : [],
    ...(several && app.listSet.size ? ['list'] : [])];
}
// The grouping a tab opens with: what this browser tab chose there, else
// a filter tab's own, the first one's else the view's (group=) and a
// later one's else one list; Open's the view's, else Plan; one the tab doesn't offer is Plan on Open and one
// list on a filter tab.
function defaultGroup(tab = null) {
  let stored = null;
  try { stored = sessionStorage.getItem(groupKey(tab)); } catch (_) {}
  const group = STORED[stored] || (tab ? tab.group || (tab.index === 0 ? initGroup : 'none') : initGroup || 'day');
  return groupsOffered(tab).includes(group) ? group : tab ? 'none' : 'day';
}
const viewOf = group => group === 'none' ? 'open' : 'plan';
// What the board's sections stand for; set whenever a tab is shown grouped.
st.cut = 'day';
// openView: the view the Open tab opens with, without opening it.
const openView = () => viewOf(defaultGroup());
function openGroup() {
  const group = defaultGroup();
  if (group !== 'none') st.cut = group;
  return viewOf(group);
}
// filterTabView: how filter tab draws its tasks (and the board's sections
// with it): its own choice, a link's ?view=<name>&group=, the tab's group,
// else one list.
function filterTabView(tab, group = defaultGroup(tab)) {
  if (!groupsOffered(tab).includes(group)) group = 'none';
  if (group !== 'none') st.cut = group;
  return viewOf(group);
}
function applyGroup() {
  if (!app.cutEl) return;
  const offered = groupsOffered();
  // Not where there is nothing to choose: Today of one person without lists.
  app.cutEl.hidden = !isOpenTab(st.activeView) || offered.length < 2;
  if (st.activeView === 'plan' && !offered.includes(st.cut)) {
    if (st.tab) st.activeView = 'open'; else st.cut = 'day';
  }
  const now = st.activeView === 'plan' ? st.cut : 'none';
  for (const b of app.cutEl.querySelectorAll('[data-group]')) {
    b.hidden = !offered.includes(b.dataset.group);
    b.setAttribute('aria-pressed', String(b.dataset.group === now));
  }
  app.cutEl.classList.toggle('tasks-cut--more', offered.length > 2);
}
function setGroup(group) {
  if (!isOpenTab(st.activeView) || !groupsOffered().includes(group)) return;
  try { sessionStorage.setItem(groupKey(), storedAs(group)); } catch (_) {}
  if (group !== 'none') st.cut = group;
  app.switchTab(viewOf(group), true);
}
// d: the next choice (with two, it flips, as the Plan switch did).
function cycleGroup() {
  const offered = groupsOffered();
  const now = st.activeView === 'plan' ? st.cut : 'none';
  setGroup(offered[(offered.indexOf(now) + 1) % offered.length]);
}
app.cutEl?.addEventListener('click', e => {
  const btn = e.target.closest('[data-group]');
  if (btn) setGroup(btn.dataset.group);
});
// The page opened on the Open tab's board (the embed's view, with its
// group=; a reload): its sections are what group= or this browser tab says.
// A link says by what (?view=open&group=person), where the view offers it.
function initCut(byLink, linkGroup = '') {
  const group = byLink ? (groupsOffered(null).includes(linkGroup) ? linkGroup : 'day') : defaultGroup();
  st.cut = group === 'none' ? 'day' : group;
}
// The view a tab opens: Open its remembered grouping; a filter tab is asked
// for as 'tab:<i>' (switchTab). A click on the tab shown changes nothing.
const tabView = tab => tab !== 'open' ? tab : !st.tab && isOpenTab(st.activeView) ? st.activeView : openGroup();

// Every task is one line (title, then tags, markers and dates; notes and
// comments hidden). One task at a time is expanded: the selected one (a
// click, arrows, j/k; setSelected), or on touch the one tapped first (a tap
// on it then opens the modal), shows its whole title, wrapped, when the
// line cuts it off (titleCut); notes and comments stay hidden. Its details
// (notes, latest comments) open on request only
// (detailsOpen): 📝, 💬 or the expand button on the line, or → / l;
// ← / h closes them, Esc closes both. Opened, they stay open while the
// selection moves on (detailsMode): the next selected task shows its
// details too, until they are closed. Enter opens the modal. Another tab
// starts with nothing expanded (collapseAll).
st.expandedId = null;
st.detailsOpen = false;
st.detailsMode = false;
function collapseAll() {
  st.expandedId = null;
  st.detailsOpen = st.detailsMode = false;
}
// The expand button of a line with details: a chevron, turned up
// while they are open.
const EXPAND_ICON = html`<svg viewBox="0 0 16 16" width="1em" height="1em" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6l4 4 4-4"/></svg>`;
// ⋯ on cards: three dots drawn, so they sit on the line's centre whatever
// the font (the ⋯ character sat low in some).
const MORE_ICON = html`<svg viewBox="0 0 16 16" width="1em" height="1em" aria-hidden="true" fill="currentColor"><circle cx="2.5" cy="8" r="1.1"/><circle cx="8" cy="8" r="1.1"/><circle cx="13.5" cy="8" r="1.1"/></svg>`;
const cardEl = id => app.listEl?.querySelector(`.task-item[data-id="${CSS.escape(id)}"]`);
// Whether the line cuts the task's title off (selecting it then shows it
// whole). One whose title fits stays a line.
function titleCut(id) {
  const title = cardEl(id)?.querySelector('.task-content');
  return !!title && title.scrollWidth > title.clientWidth + 1;
}
// Whether the task has details its line hides: notes or comments.
const hasDetails = id => !!cardEl(id)?.querySelector('.task-desc, .task-card-comments');
function setExpanded(id, details = false) {
  st.expandedId = id;
  st.detailsOpen = !!id && details;
  app.listEl?.querySelectorAll('.task-item').forEach(el => {
    const on = el.dataset.id === id;
    if (!on && el.classList.contains('task-expanded') && st.pressedCard && el !== st.pressedCard) collapseLater(el);
    else {
      el.classList.toggle('task-expanded', on);
      el.classList.toggle('task-details', on && st.detailsOpen);
      el.querySelector('.task-expand-btn')?.setAttribute('aria-expanded', String(on && st.detailsOpen));
    }
  });
  // Details whose texts aren't rendered yet (a long list fetches them when
  // they are asked for): fetched, and the list drawn again with them.
  if (id && st.detailsOpen) app.markSeen(id);   // a task someone gave you, opened: no longer new
  const opened = id && st.detailsOpen && cardEl(id);
  if (opened && opened.querySelector('[data-lazy]')) {
    const task = st.tasks.find(t => t.id === id);
    if (task) renderTexts(textsOf([task])).then(() => { if (st.expandedId === id && st.detailsOpen) app.render(); });
  }
}
// 📝, 💬 or →/←: open or close a task's details, selecting it.
function toggleDetails(id, open = !(st.expandedId === id && st.detailsOpen)) {
  if (!hasDetails(id)) return false;
  st.detailsMode = open;
  if (st.selectedIds.size !== 1 || st.selectedId !== id) app.setSelected(id);
  // Closing keeps the whole title (a short one looks the same as its line).
  setExpanded(id, open);
  return true;
}
// A task just selected: its details while they are open on the
// way through (detailsMode), else its whole title if the line cuts it off.
function expandSelected(id) {
  if (st.detailsMode && hasDetails(id)) setExpanded(id, true);
  else if (titleCut(id)) setExpanded(id);
}
// A mouse press on another card leaves the expanded one open until a
// double-click is over (pressedCard: the card a mousedown is selecting) and
// then closes it with a short animation. Collapsing at once would pull a
// card below it up under the pointer, so a double-click's second click hit
// another card; a card above closes the same way, for one behaviour.
const COLLAPSE_DELAY_MS = 400;
st.pressedCard = null;
let collapsing = null;   // { el, timer }
function collapseLater(el) {
  if (collapsing?.el === el) return;   // already waiting (the press runs setExpanded twice, a double-click two presses)
  finishCollapse(true);
  collapsing = { el, timer: setTimeout(() => finishCollapse(), COLLAPSE_DELAY_MS) };
}
function finishCollapse(now = false) {
  if (!collapsing) return;
  const { el, timer } = collapsing;
  clearTimeout(timer);
  // Nothing moves under a drag either, nor under a press that may become
  // one (st.pressed): it closes once the button is up and the drag over.
  if ((st.pressed || st.draggedId) && !now) { collapsing.timer = setTimeout(() => finishCollapse(), COLLAPSE_DELAY_MS); return; }
  collapsing = null;
  if (!el.isConnected || el.dataset.id === st.expandedId) return;
  const from = el.offsetHeight;
  el.classList.remove('task-expanded', 'task-details');
  el.querySelector('.task-expand-btn')?.setAttribute('aria-expanded', 'false');
  const to = el.offsetHeight;
  if (from > to && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
    el.animate([{ height: `${from}px`, overflow: 'hidden' }, { height: `${to}px`, overflow: 'hidden' }],
               { duration: 150, easing: 'ease-out' });
  }
}

return { foldId, toggleFold, unfoldFor, SORT_TITLES, activeSort, applySort, cycleSort, isOpenTab, groupKey, applyGroup, setGroup, cycleGroup, initCut, tabView, openView, filterTabView, collapseAll, EXPAND_ICON, MORE_ICON, setExpanded, toggleDetails, expandSelected };
}
