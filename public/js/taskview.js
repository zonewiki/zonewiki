// How a task app shows its list (tasks.js initTasksInstance): the Plan
// board's folded sections, as this browser remembers them per list; the sort
// of Open and Plan, Open as the board or as one list, and the address that
// holds both with the tab shown; and a line's expansion. What it uses of the
// app comes in app (its state in app.st).

import TasksCore from '../tasks-core.js';
import { todayStr } from './taskutil.js';
import { renderTexts, textsOf } from './tasktexts.js';

const { SORTS } = TasksCore;

export function initTaskView(app) {
const { st } = app;

// Folded Plan sections: a section's header can hide its cards (its count
// and drop target stay). Remembered per task list in this browser, by section
// (`foldId`: a day by its distance from today, so "Tomorrow" stays folded
// as the days go by). A filter shows every section, and a task that has to
// be seen (a ?task= link, a new task, the due list) unfolds its own.
const foldKey = () => 'zone-tasks-folded:' + app.sourceKey;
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

// Open and Today sorted by deadline or by creation (the Order menu; o
// cycles it) instead of the manual order (TasksCore.SORTS), as a list or
// grouped. Nothing reorders in them: ordering is done back in the manual
// order. Each tab's sort is its own while the page is open, and the shown
// tab's is in the address (keepAddress): a sort answers a passing question,
// and a page opened anew is back in the manual order, which is
// the one that is dragged in. The dropdown's first entry says which manual
// order the tab shows (My order in My tasks), on the tab one lands on too.
const SORT_MODES = ['manual', 'due', 'created'];
const SORT_TITLES = { manual: 'the manual order', due: 'by deadline', created: 'newest first' };
const sorted = new Map();   // sortTab() → 'manual' | 'due' | 'created'; missing: the tab's own
// The shown tab's sort, when not the manual order. A filter tab's is its
// own, however it is drawn, and starts as the tab says (its sort); Open has
// one for its list and one for its board: Open sorted by deadline
// leaves Today, which is worked top to bottom, in its order.
const sorts = () => st.activeView === 'open' || st.activeView === 'plan';
const sortTab = () => st.tab || st.activeView;
const sortOf = () => sorted.get(sortTab()) ?? st.tab?.sort;
const activeSort = () => sorts() && SORTS[sortOf()] ? sortOf() : null;
function applySort() {
  if (!app.sortSel) return;
  app.sortSel.hidden = !sorts();
  app.sortSel.value = activeSort() || 'manual';
  // A sort shows: the Order, an icon in the manual order, is tinted and
  // says its name (tasks.css), so a task that doesn't drag has its reason
  // on the screen; its first entry is the way back.
  app.sortSel.classList.toggle('tasks-sort--on', !!activeSort());
}
function setSort(mode) {
  if (!sorts()) return;
  // Manual where the tab sorts by itself is said, so it isn't the tab's sort again.
  if (SORTS[mode] || SORTS[st.tab?.sort]) sorted.set(sortTab(), mode); else sorted.delete(sortTab());
  keepAddress();
  applySort();
  app.render();
}
// o: Manual → Due date → Created → Manual.
function cycleSort() {
  const mode = activeSort() || 'manual';
  setSort(SORT_MODES[(SORT_MODES.indexOf(mode) + 1) % SORT_MODES.length]);
}
app.sortSel?.addEventListener('change', () => setSort(app.sortSel.value));

// The Open tab shows every open task one of a few ways, which the control
// beside the tabs picks (.tasks-cut; d goes through them): as one list
// (Flat: view 'open', the manual order, where it is ranked
// across everything), or in sections (view 'plan', the board), by what
// st.cut says: by start date (Plan: 'day'), a section per assignee (By
// person: 'person') or per list (By list: 'list'). A drop on a section
// sets what it stands for. Plan was a tab of its own until 2026-10 and a
// switch until 2026-11, and view=plan named the board). The Open tab
// opens what group= says (the settings dialog's "The Open tab shows"; Plan
// without it); a choice made here is the tab's while the page is open, and
// the shown tab's is in the address (keepAddress).
const isOpenTab = view => view === 'open' || view === 'plan';
const groups = new Map();   // a filter tab, null for Open → its grouping, once shown or asked for
const initGroup = app.appEl?.dataset.initGroup || '';   // [[tasks: group=none|day|person|list]]
// The choices this view offers: Flat always, Plan (by day) but on a filter
// tab of one day (Today's: every task is today's); By person where tasks have assignees
// (in a team, not in My tasks, a list of the user's own or their Inbox,
// where every task is theirs); By list where the view holds several lists
// (My tasks, All tasks) and the wiki has one.
function groupsOffered(tab = st.tab) {
  const own = app.initMine || (app.inboxView ? app.inboxPrivate : !!app.initList && app.isPrivateList(app.initList));
  const several = app.initMine || (!app.initList && !app.inboxView);
  return ['none', ...(TasksCore.oneDay(app.daysOf(tab)) ? [] : ['day']),
    ...document.body.dataset.team === '1' && !own ? ['person'] : [],
    ...(several && app.listSet.size ? ['list'] : [])];
}
// The grouping a tab opens with: what was chosen there, else
// a filter tab's own, else the view's (group=) on the tab the page opened
// on (st.openedOn: tasks.js) and one list on another; Open's the view's,
// else Plan; one the tab doesn't offer is Plan on Open and one list on a
// filter tab.
function defaultGroup(tab = null) {
  const group = groups.get(tab) || (tab ? tab.group || (tab === st.openedOn && initGroup) || 'none' : initGroup || 'day');
  return groupsOffered(tab).includes(group) ? group : tab ? 'none' : 'day';
}
const viewOf = group => group === 'none' ? 'open' : 'plan';
// What the board's sections stand for; set whenever a tab is shown grouped.
st.cut = 'day';
// viewFor: how a tab (null: Open) draws its tasks, the board's sections set with it.
function viewFor(tab) {
  const group = defaultGroup(tab);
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
// The view a tab opens: Open its remembered grouping; a filter tab is asked
// for as 'tab:<i>' (switchTab). A click on the tab shown changes nothing.
const tabView = tab => tab !== 'open' ? tab : !st.tab && isOpenTab(st.activeView) ? st.activeView : viewFor(null);

// ── The address ──
// On the Tasks page the address holds the tab shown (view=), its grouping
// (group=) and its sort (order=), and in Closed the tab it was opened from
// (back=), so a reload, Back and a copied link open the same. A filter tab
// is there by the mark of its name (TasksCore.tabMark), never the name,
// which its owner alone may know. Once the user chose a tab, a grouping or
// an order, a link's task= goes: that task may not be on the tab shown. The
// rest of the address stays as written. A list on a wiki page writes nothing there.
const markOf = tab => tab ? TasksCore.tabMark(tab.name) : 'open';
function addressWith(words) {
  const rest = location.search.slice(1).split('&').filter(p => p && !Object.hasOwn(words, p.split('=')[0]));
  const ours = Object.entries(words).filter(([, v]) => v).map(([k, v]) => `${k}=${v}`);
  const query = [...rest, ...ours].join('&');
  return location.pathname + (query && `?${query}`) + location.hash;
}
let moved = false;
// chosen: by the user, not by the link the page opened from.
function keepAddress(chosen = true) {
  const closed = st.activeView === 'closed';
  if (!closed) groups.set(st.tab, st.activeView === 'plan' ? st.cut : 'none');
  if (app.headless || location.pathname !== '/tasks') return;
  moved ||= chosen;
  const group = defaultGroup(st.tab), tab = markOf(st.tab);
  const to = addressWith({ view: closed ? 'closed' : tab, group, order: sorted.get(st.tab || viewOf(group)), back: closed && tab, ...moved && { task: '' } });
  // (A browser refuses too many in a row: the tab changes all the same.)
  try { history.replaceState(history.state, '', to); } catch (_) {}
}
// Back within the page (out of selection mode, js/taskselect.js) is at an
// entry from before the tab was chosen.
window.addEventListener('popstate', () => { if (moved) keepAddress(); });
// What an address asks of the tab it names (null: Open).
function askedOf(tab, group, order) {
  if (['none', 'day', 'person', 'list'].includes(group)) groups.set(tab, group);
  if (SORT_MODES.includes(order)) sorted.set(tab || viewOf(defaultGroup()), order);
}
// The page again after its settings or tabs were saved, as they are now: on
// the tab called name ('open': Open, whatever its name), else as it opens; a
// wiki page as it opens.
function openAnew(name = '') {
  const to = addressWith({ view: name && markOf(name === 'open' ? null : { name: name.trim() }), group: '', order: '', back: '', task: '' });
  if (location.pathname !== '/tasks' || to === location.pathname + location.search + location.hash) location.reload(); else location.replace(to);
}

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
  // Closing keeps the whole title (a short one looks the same as its line).
  const show = () => { st.detailsMode = open; setExpanded(id, open); };
  if (st.selectedIds.size === 1 && st.selectedId === id) show(); else app.chooseTask(id, show);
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

return { foldId, toggleFold, unfoldFor, SORT_TITLES, activeSort, applySort, cycleSort, isOpenTab, applyGroup, setGroup, cycleGroup, tabView, viewFor, keepAddress, askedOf, openAnew, collapseAll, setExpanded, toggleDetails, expandSelected };
}
