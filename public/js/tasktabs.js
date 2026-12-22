// A task app's tabs and its filter field (tasks.js initTasksInstance): Open
// and the filter tabs (Open with a saved filter), each as one list or a board, the Closed
// view behind its link, and the filter's chips and text. What it uses of the app comes in
// app (its state in app.st).

import TasksCore from '../tasks-core.js';
import { putHtml } from './html.js';
import { ICONS } from './icons.js';
import { scrollTabs } from './scrollhint.js';
import { people, todayStr } from './taskutil.js';

const { parseFilter, tagParamToQuery } = TasksCore;

export function initTaskTabs(app) {
const { st } = app;

// ── Tabs ───────────────────────────────────────────────────────────────────
// Segmented control: one button per tab (tasks_embed.html): Open
// (data-view="open"), then each filter tab, a saved filter, by its count
// among them (data-tab="<i>", from 0) with its words, grouping, sort and limit.

const tabButtons = () => Array.from(app.tabsEl.querySelectorAll('[data-view], [data-tab]'));
// The filter tabs, in order: { index, name, words (as typed), limit (null
// none), group, sort ('' the view's), own (one of the user's own), over
// (one of those in the place of everyone's of its name) }.
const tabs = Array.from(app.tabsEl.querySelectorAll('[data-tab]')).map(b => ({
  index: Number(b.dataset.tab), name: b.textContent.trim(), words: b.dataset.tabFilter || '',
  limit: parseInt(b.dataset.tabLimit, 10) || null, group: b.dataset.tabGroup || '', sort: b.dataset.tabSort || '',
  own: b.dataset.tabOwn === '1', over: b.dataset.tabOver === '1' }));
// A view is two things, as view= and group= say them: which tasks (st.tab:
// a filter tab, the Open tab's tasks that pass its words; null the Open
// tab, every open one) and how they are drawn (st.activeView: 'open' one
// list, 'plan' the board by what st.cut says, 'closed' the Closed view).
// A filter tab is Open with a filter: every tab draws the same way, grouped
// or not. A tab is asked for, and remembered, by a word: 'tab:<i>' a filter
// tab, 'open' or 'plan' the Open tab drawn that way, 'closed'.
const tabOf = word => tabs[/^tab:\d+$/.test(word || '') ? Number(word.slice(4)) : -1] || null;
const isWord = word => ['open', 'plan', 'closed'].includes(word) || !!tabOf(word);
// The days a filter tab covers (TasksCore.tabDays of its date words, read
// on today's date each time: by:+1 moves on at midnight), which its rules
// go by: a new task's start, swipes, Plan, the empty state. Open's none.
const daysOf = (tab = st.tab) => TasksCore.tabDays(tab ? parseFilter(tab.words, people, app.listHome, todayStr()).dates : [], todayStr());
// The shown tab's, while it is shown (not in Closed).
const shownDays = () => daysOf(st.activeView === 'closed' ? null : st.tab);
// The words Closed takes over from the tab it was opened from: its tags,
// lists and people, not its days ('' from Open).
const closedTabWords = () => st.activeView === 'closed' && st.tab ? TasksCore.undatedWords(st.tab.words) : '';
// shown: the word of what is shown now; tabWord: of the tab button marked.
const shown = () => st.activeView !== 'closed' && st.tab ? `tab:${st.tab.index}` : st.activeView;
const tabWord = () => st.activeView === 'closed' ? 'closed' : st.tab ? `tab:${st.tab.index}` : 'open';
const wordOf = b => b.dataset.tab != null ? `tab:${b.dataset.tab}` : b.dataset.view;
// The leftmost tab's word, Open's 'open' (a page opens on it where
// nothing else says: tasks.js); Open's WIP limit, null none (LIMIT).
const leftmost = () => { const b = tabButtons()[0]; return b ? wordOf(b) : 'open'; };
const openLimit = parseInt(app.tabsEl.querySelector('[data-view="open"]')?.dataset.tabLimit, 10) || null;
// The tab to return to from Closed (the link's "back" state).
st.lastTab = leftmost();

// While the filter field is in use (or the embed has a tag), the link has
// no number: the total would read as the number of closed tasks the filter
// leaves. Those aren't counted either: that took every closed task of the
// year, loaded behind each filtered list only for this link; the filter
// carries over into Closed, which shows them.
// The view is called Closed: it holds what is done and what was closed
// undone (won't do). So are its param (view=closed), routes and files.
const scopeWord = app.initList ? ('list:' + TasksCore.listWordAt(app.initList, app.listHome)).toLowerCase() : '';
function syncClosedLink() {
  if (!app.closedLink) return;
  // Any word of the filter: list:, from:, ! and is:updated too; but not the
  // view's own list (a list's or the Inbox's locked list: chip): the count
  // is of that list already (scopeQuery).
  // A tab's own words count too: Closed takes them over (closedTabWords).
  const tabWords = st.tab ? TasksCore.undatedWords(st.tab.words) : '';
  const filtering = TasksCore.filterActive(parseFilter(`${filterQuery(scopeWord)} ${tabWords}`, people, app.listHome));
  app.closedLink.textContent = st.activeView === 'closed' ? `← Back to ${app.tabLabel(st.lastTab)}`
    : filtering ? 'Closed →'
    : `Closed${st.closedCount != null ? ` (${st.closedCount})` : ''} →`;
}

// Mark the view's button active (no side effects — used during init too).
function markActiveTab(view) {
  // Closed: the lines above the list that are about its open tasks ("4
  // unassigned", Given to others, what the view is for) aren't shown (CSS).
  app.appEl?.closest('.page-content')?.classList.toggle('tasks-shows-closed', view === 'closed');
  const tab = tabWord();
  tabButtons().forEach(b => {
    const on = wordOf(b) === tab;
    b.classList.toggle('active', on);
    b.setAttribute('aria-selected', on ? 'true' : 'false');
  });
}

// switchTab('tab:<i>'): that filter tab, drawn as its grouping says;
// switchTab('open' | 'plan'): the Open tab, drawn that way; 'closed': the
// Closed view. keepTab: only how the tab shown draws its tasks changes (the
// grouping control).
function switchTab(view, keepTab = false) {
  if (app.initUpdates || !isWord(view)) return;   // Updates has no tabs
  if (st.selectMode) app.exitSelectMode();
  if (tabOf(view)) {
    st.tab = tabOf(view);
    view = app.filterTabView(st.tab);
  } else if (view !== 'closed' && !keepTab) {
    st.tab = null;
  }
  st.activeView = view;
  if (view !== 'closed') st.lastTab = shown();
  app.collapseAll();
  app.applySort();
  app.applyGroup();
  // Back from an earlier year: the other views count this year's matches.
  if (view !== 'closed' && st.closedYear) app.setClosedYear('');
  markActiveTab(view);   // Closed has no tab: none is marked
  syncClosedLink();
  // Keyboard focus follows the active view (Tab-cycling from a focused tab
  // would otherwise leave the focus ring on the previous one).
  if (app.tabsEl.contains(document.activeElement)) {
    tabButtons().find(b => wordOf(b) === tabWord())?.focus();
  }
  app.saveActiveTab(shown());
  if (st.activeView === 'closed') app.fetchClosed();
  app.render();
}

scrollTabs(app.tabsEl);   // a phone's row; elsewhere they fold (js/taskfit.js)
app.tabsEl.addEventListener('click', e => {
  const btn = e.target.closest('[data-view], [data-tab]');
  // Not where the click opened the tab's menu (js/taskeditabs.js).
  if (btn && !e.defaultPrevented) switchTab(app.tabView(wordOf(btn)));
});
app.closedLink?.addEventListener('click', () => {
  switchTab(st.activeView === 'closed' ? st.lastTab : 'closed');
  if (st.activeView === 'closed') app.tabsEl.scrollIntoView({ block: 'nearest' });
});

// The filter: its chips (completed tag words) plus the text typed after them.
// The embed's own filter words (list= and tag=) are locked: the page says
// what it shows. A URL ?tag= (e.g. g t) gives ordinary chips.
const embedFilterWords = [
  ...(app.initList ? ['list:' + TasksCore.listWordAt(app.initList, app.listHome)] : []),
  ...tagParamToQuery(app.appEl?.dataset.initTag || '').split(' ').filter(Boolean),
  // [[tasks: assignee=…]]: whose tasks the page shows.
  ...tagParamToQuery(app.appEl?.dataset.initAssignee || '', '@').split(' ').filter(Boolean),
];
// A chip that names a list (list:groceries) is marked as a list.
const filterChips = app.filterSearch && app.chipField(app.filterSearch, {
  onChange: () => app.render(), locked: embedFilterWords,
  label: w => app.inboxView && /^list:inbox$/i.test(w) ? 'Inbox' : /^list:/i.test(w) ? w.slice(5) : w,
  listWord: w => /^list:./i.test(w) });
// but: a chip word left out (lower case).
function filterQuery(but = '') {
  return [...(filterChips?.words() || []).filter(w => !but || w.toLowerCase() !== but), app.filterSearch?.value || ''].join(' ').trim();
}
// Whether the viewer filters: words beyond the embed's locked ones (a
// list= tasks always has its list's tag in the field, and isn't filtered).
function userFiltering() {
  const locked = new Set(embedFilterWords.map(w => w.toLowerCase()));
  return (filterChips?.words() || []).some(w => !locked.has(w.toLowerCase())) || !!app.filterSearch?.value.trim();
}

// On a phone the filter field is behind the header's 🔍 (tasks.css): shown
// once it is asked for (the button; / # @, which go to the field:
// showFilter), and for as long as the viewer filters (syncFilterShown, with
// each draw), so what narrows the list is never out of sight.
const headerEl = app.appEl?.querySelector('.tasks-header');
const filterBtn = app.appEl?.querySelector('.tasks-filter-btn');
function showFilter(show = true) {
  headerEl?.classList.toggle('tasks-filter-open', show);
  filterBtn?.setAttribute('aria-expanded', String(show));
}
const syncFilterShown = () => headerEl?.classList.toggle('tasks-filtered', userFiltering());
filterBtn?.addEventListener('click', () => {
  const open = !headerEl.classList.contains('tasks-filter-open');
  showFilter(open);
  if (open) app.filterSearch?.focus();
});
// Left empty, it is put away again.
app.filterSearch?.addEventListener('blur', () => { if (!userFiltering()) showFilter(false); });

if (app.filterSearch) {
  // Debounced — render() rebuilds the whole list, too heavy per keystroke.
  let searchTimer = null;
  app.filterSearch.addEventListener('input', () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(app.render, 150);
  });
  // The tooltip names the '@' words too.
  app.filterSearch.title += ' · @name = assigned to them · @me = to you · @none = to no one · -@name = not theirs';
  // ×, at the field's end while it holds something of the viewer's (text, or
  // a chip that isn't the page's: tasks.css shows it): clears all of it.
  const clear = document.createElement('button');
  clear.type = 'button';
  clear.className = 'chip-input-clear';
  clear.tabIndex = -1;
  putHtml(clear, ICONS.close);
  clear.title = 'Clear the filter';
  clear.setAttribute('aria-label', 'Clear the filter');
  clear.addEventListener('mousedown', e => e.preventDefault());   // keep the caret in the field
  clear.addEventListener('click', () => {
    clearTimeout(searchTimer);
    app.filterSearch.value = '';
    filterChips.set([]);   // the page's own words stay (locked); draws the list
    app.filterSearch.focus();
  });
  app.filterSearch.after(clear);
  // Esc leaves the field (an open tag dropdown takes the first Esc).
  app.filterSearch.addEventListener('keydown', e => {
    if (e.key === 'Escape') { e.preventDefault(); app.filterSearch.blur(); }
  });
}

return { tabButtons, tabs, leftmost, openLimit, tabOf, isWord, daysOf, shownDays, closedTabWords, tabWord, wordOf, syncClosedLink, markActiveTab, switchTab, embedFilterWords, filterChips, filterQuery, userFiltering, shown, showFilter, syncFilterShown };
}
