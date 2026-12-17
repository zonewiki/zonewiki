// The tabs of My tasks, the Inbox, All tasks and a list as the viewer changes them (tasks.js
// initTasksInstance): Save as tab… (the ⋯ menu, and the filter field while
// it holds the viewer's words), and a tab's own menu (a click on the tab
// shown, its ▾, or a right-click or the menu key on any tab):
// Rename…, Edit…, Move left, Move right, Delete; on All tasks and a list,
// Use everyone's tabs. The server says which sets the viewer may save
// (data-tabs-whose on the tab control: mine, inbox, own, shared) and each
// set as a save's was_tabs wants it (data-tabs-mine, -inbox, -shared, -own). A change sends
// the whole set (TasksCore.tabsAfter, which pre-checks it) to POST
// /api/tasks/settings, which decides: offering is no check. After a save
// the page loads again and forgets what this browser tab chose
// (forgetSession), so no tab index outlives its set.
// A + at the end of the tabs adds one from presets (Today, Tomorrow, Next 7
// days) or Save the filter…; a new tab asks who it is for (Just me /
// Everyone) where both sets may be saved, Just me at first.
// All tasks shows everyone's tabs, then the viewer's own (data-tab-own), one
// of theirs taking the place of everyone's of its name: who may not change
// everyone's set edits one of its tabs as their own of that name. A list
// (its page, a list= box: data-tabs-list, its address) works the same way
// with its sets: shared the list's, changed by who manages it, own the
// viewer's of it; its saves name the list ({list}), never All tasks'.
import TasksCore from '../tasks-core.js';
import { closeOnBackdropClick } from './util.js';
import { showNotice } from './taskutil.js';
import { sharingOn } from './actions.js';

const { tabsAfter } = TasksCore;
const parse = text => { try { return JSON.parse(text || 'null'); } catch (_) { return null; } };
const same = (a, b) => String(a).trim().toLowerCase() === String(b).trim().toLowerCase();
const NOT_SAVED = 'The tabs couldn’t be saved.';
const WHOSE_WORDS = { mine: 'a tab of My tasks', inbox: 'a tab of your Inbox', shared: 'a tab of All tasks, for everyone', own: 'a tab of yours on All tasks' };
const LIST_WORDS = { shared: 'a tab of this list, for everyone', own: 'a tab of yours on this list', private: 'a tab of this list, which only you see' };
// The +'s presets: a name and its filter.
const PRESETS = [['Today', 'by:today'], ['Tomorrow', 'by:tomorrow'], ['Next 7 days', 'by:+7']];

export function initTabEdit(app) {
const { st, sfx, tabsEl } = app;
const whose = new Set((tabsEl?.dataset.tabsWhose || '').split(/\s+/).filter(Boolean));
const dialog = document.getElementById('task-tab-modal' + sfx);
// The list whose sets these are (its address, as the page drew it), '' on
// My tasks, the Inbox and All tasks. A list's view (data-init-list) without
// it, the Inbox's too (list=inbox) without the Inbox's own set to save,
// offers nothing: its saves would go to All tasks' sets.
const list = tabsEl?.dataset.tabsList || '';
// One's own set alone, as the view shows it: My tasks' or the Inbox's.
const selfSet = whose.has('mine') ? 'mine' : whose.has('inbox') ? 'inbox' : '';
if (!whose.size || !dialog || (app.appEl.dataset.initList && !list && selfSet !== 'inbox')) return {};
const sets = { mine: parse(tabsEl.dataset.tabsMine), inbox: parse(tabsEl.dataset.tabsInbox), shared: parse(tabsEl.dataset.tabsShared), own: parse(tabsEl.dataset.tabsOwn) || [] };
// Who a new tab is for: a choice (Just me / Everyone) where both everyone's
// set and one's own may be saved, on All tasks and a shared list; else My
// tasks' or the Inbox's set, everyone's for who may change it but has no
// own (no private folder; a private list's, which is the list's alone),
// else one's own. whom: the choice, 'own' or 'shared'; any other value
// (no radio checked) is no set, and save() sends nothing for it.
const choice = !selfSet && whose.has('shared') && whose.has('own');
const newSet = whom => selfSet || (!choice ? (whose.has('shared') ? 'shared' : 'own') : whom === 'own' || whom === 'shared' ? whom : '');
const newWords = set => (list ? LIST_WORDS[set === 'shared' && app.privateLists.has(list) ? 'private' : set] : WHOSE_WORDS[set]) || 'a tab';
// An own tab named as one of everyone's (not Open) takes its place, for
// whoever saved it (MergeTabs): what the dialog says of a name before saving.
const hidesShared = (set, name) => set === 'own' && (sets.shared || []).some(x => !x.open && same(x.name, name));
const hidesWords = (set, name) => hidesShared(set, name)
  ? `Everyone’s tab “${name.trim()}” is then hidden for you: yours takes its place, and later changes to everyone’s don’t reach you.` : '';

// ── The dialog: a name, and for Edit the rest ──
const form = document.getElementById('task-tab-form' + sfx);
const f = form.elements;
const titleEl = document.getElementById('task-tab-title' + sfx);
const whereEl = document.getElementById('task-tab-where' + sfx);
const whomEl = form.querySelector('[data-tab-whom]');
const errorEl = document.getElementById('task-tab-error' + sfx);
let onSave = null;
// more: the filter, grouping and order; limit: the WIP limit (Open's Edit
// has it alone, a filter tab's with more); whom: Just me / Everyone shown
// (choice), Just me chosen; where: what the dialog says it saves, or a
// function of the set chosen; set: the set saved to where it is fixed (a
// tab renamed in its own), else the one whom chooses.
let whereOf = null, askSet = '';
function ask(title, tab, { more = false, limit = more, fixedName = false, where = '', whom = false, set = '' }, save) {
  titleEl.textContent = title;
  for (const k of ['name', 'filter', 'group', 'sort', 'limit']) f[k].value = tab[k] || '';
  f.name.readOnly = fixedName;
  for (const el of form.querySelectorAll('[data-tab-more]')) el.hidden = !more;
  for (const el of form.querySelectorAll('[data-tab-limit-field]')) el.hidden = !limit;
  for (const el of form.querySelectorAll('[data-tab-row]')) el.hidden = !more && !limit;
  whomEl.hidden = !whom;
  f.whom.value = 'own';
  whereOf = typeof where === 'function' ? where : null;
  askSet = set;
  sayWhere(where);
  errorEl.hidden = true;
  onSave = save;
  dialog.showModal();
  (fixedName ? f.filter : f.name).focus();
}
function sayWhere(where) {
  const set = askSet || newSet(f.whom.value);
  const text = whereOf ? [whereOf(set), hidesWords(set, f.name.value)].filter(Boolean).join(' ') : where;
  whereEl.textContent = text;
  whereEl.hidden = !text;
}
whomEl.addEventListener('change', () => sayWhere(''));
f.name.addEventListener('input', () => { if (whereOf) sayWhere(''); });
const read = () => ({ name: f.name.value, filter: f.filter.value, group: f.group.value, sort: f.sort.value, limit: f.limit.value, whom: f.whom.value });
// One save at a time: a second Enter while the first is on its way would
// send the same was_tabs and come back a conflict.
const saveBtn = form.querySelector('[type=submit]');
form.addEventListener('submit', async e => {
  e.preventDefault();
  if (saveBtn.disabled) return;
  saveBtn.disabled = true;
  let message;
  try { message = await onSave(read()); } finally { saveBtn.disabled = false; }
  errorEl.textContent = message;
  errorEl.hidden = !message;
});
document.getElementById('task-tab-cancel' + sfx).addEventListener('click', () => dialog.close());
closeOnBackdropClick(dialog);

// ── Saving ──
// The page again, on the tab named view (open: Open, whatever its name;
// none: as the view opens).
function reload(view) {
  app.forgetSession();
  const url = new URL(location.href);
  if (view) url.searchParams.set('view', view.trim().replace(/\s+/g, '_'));
  else url.searchParams.delete('view');
  if (url.href === location.href) location.reload(); else location.assign(url);
}
// Sends `after` (tabsAfter's) as set `which`, opening the tab named view;
// '' when it went (the page loads again), else why not, in the route's words.
async function save(which, after, view) {
  if (!['mine', 'inbox', 'shared', 'own'].includes(which)) return NOT_SAVED;
  if (after.error) return after.error;
  const body = { ...(which === 'mine' ? { mine: true } : which === 'inbox' ? { inbox: true } : list ? { list } : { all: true }), ...(which === 'own' ? { own: true } : {}),
    was_tabs: sets[which] || [], tabs: after.tabs };
  let res;
  try {
    res = await fetch('/api/tasks/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  } catch (_) { return NOT_SAVED; }
  if (res.status === 409) {
    // Saved elsewhere since this page was loaded: the page shows them as they are.
    dialog.close();
    showNotice('The tabs were changed elsewhere meanwhile: here they are as they are now.');
    setTimeout(() => reload(''), 1500);
    return '';
  }
  if (!res.ok) return (await res.json().catch(() => ({}))).error || NOT_SAVED;
  reload(view);
  return '';
}
const notify = async pending => { const message = await pending; if (message) showNotice(message); };

// ── Save as tab ──
// The viewer's words in the filter field: not the page's own (locked).
function userWords() {
  const locked = new Set((app.embedFilterWords || []).map(w => w.toLowerCase()));
  return app.filterQuery().split(/\s+/).filter(w => w && !locked.has(w.toLowerCase())).join(' ');
}
// Adds tab (named) to the set for whom, opening it.
const addTab = (whom, tab) => { const set = newSet(whom); return save(set, tabsAfter('add', sets[set] || [], { tab }, set === 'own'), tab.name); };
// Adds preset tab for whom at once, but asks first where it would hide
// everyone's tab of its name (hidesWords), with the name to change.
function addPreset(whom, tab) {
  if (!hidesShared(newSet(whom), tab.name)) return notify(addTab(whom, tab));
  ask('Add a tab', tab, { where: () => `${tab.name}: the filter “${tab.filter}”, as ${newWords(newSet(whom))}.` },
    v => addTab(whom, { ...tab, name: v.name }));
}
function saveAsTab(whom = 'own') {
  const tab = { filter: userWords(), group: st.activeView === 'plan' ? st.cut : 'none', sort: app.activeSort?.() || '' };
  const shows = tab.filter ? `The filter “${tab.filter}”` : 'Every open task';
  ask('Save as tab', tab, { whom: choice, where: set => `${shows}, grouped and in the order shown, as ${newWords(set)}.` },
    v => addTab(v.whom, { ...tab, name: v.name }));
  if (choice) { f.whom.value = whom; sayWhere(''); }
}

// ── The + at the end of the tabs: a preset, or Save the filter… ──
// Where the page offers a save (whose), not in sharing mode (nor on
// Updates, which has none). Just me / Everyone at the menu's top, where
// there is a choice: picking one opens the menu again with it chosen.
const plus = document.createElement('button');
plus.type = 'button';
plus.className = 'btn tasks-tabs-plus';
plus.textContent = '+';
plus.title = 'Add a tab';
plus.setAttribute('aria-label', 'Add a tab');
plus.setAttribute('aria-haspopup', 'menu');
const tabsPlus = !sharingOn() && !app.initUpdates ? plus : null;
tabsPlus && tabsEl.after(tabsPlus);
function plusMenu(whom = 'own') {
  const presets = PRESETS.map(([name], i) => [`preset:${i}`, name]);
  const items = [
    ...(choice ? [{ row: 'For', items: [['whom:own', 'Just me', 'Just me', '', whom === 'own'], ['whom:shared', 'Everyone', 'Everyone', '', whom === 'shared']] }, '-'] : []),
    ...presets,
    ...(userWords() ? ['-', ['savefilter', 'Save the filter…']] : []),
  ];
  app.showMenu('Add a tab', items, action => {
    if (action.startsWith('whom:')) plusMenu(action.slice(5));
    else if (action === 'savefilter') saveAsTab(whom);
    else {
      const [name, filter] = PRESETS[Number(action.slice(7))];
      addPreset(whom, { name, filter });
    }
  }, plus);
}
plus.addEventListener('click', () => plusMenu());

// ── A tab's menu ──
// The tab a button of the control stands for, the set it is in, and the
// tab as the button shows it (data-tab-*: the default's, where no set
// says it, as for who doesn't see everyone's).
function tabOf(btn) {
  const own = btn.dataset.tabOwn === '1', d = btn.dataset;
  const shown = { filter: d.tabFilter || '', group: d.tabGroup || '', sort: d.tabSort || '', limit: d.tabLimit || '' };
  return { name: btn.textContent.trim(), open: d.view === 'open', set: selfSet || (own ? 'own' : 'shared'), shown };
}
// Own tabs of All tasks in the place of everyone's of their name
// (MergeTabs: data-tab-over).
const overriding = () => new Set([...tabsEl.querySelectorAll('[data-tab-over]')].map(b => b.textContent.trim().toLowerCase()));
// What tab t offers: all of it in a set the viewer may save, but Delete
// on Open (any filter tab goes, the last too), Move where there is a
// neighbour in its set; Edit alone (as one's own) on a tab of everyone's to
// who may not. An own tab in everyone's place, and its neighbour, move
// nowhere one sees.
function tabItems(t) {
  if (!whose.has(t.set)) return t.set === 'shared' && whose.has('own') && !t.open ? [['edit', 'Edit…']] : [];
  const set = sets[t.set] || [];
  const at = set.findIndex(x => same(x.name, t.name));
  const fixed = t.set === 'own' ? overriding() : new Set();
  const moves = i => at >= 0 && i >= 0 && i < set.length && ![set[at], set[i]].some(x => fixed.has(x.name.trim().toLowerCase()));
  return [
    ['rename', 'Rename…'],
    ['edit', 'Edit…'],
    ...(moves(at - 1) ? [['left', 'Move left']] : []),
    ...(moves(at + 1) ? [['right', 'Move right']] : []),
    ...(t.open ? [] : [['delete', 'Delete']]),
  ];
}
function editTab(t) {
  // Everyone's, to who may not change it: saved as one's own of its name.
  const asOwn = !whose.has(t.set);
  const which = asOwn ? 'own' : t.set;
  const tab = (sets[t.set] || []).find(x => same(x.name, t.name)) || { name: t.name, ...t.shown };
  const where = asOwn ? 'Saved as a tab of yours of this name: it takes the place of everyone’s, for you.' : '';
  ask('Edit tab', tab, { more: !t.open, limit: true, fixedName: asOwn, where }, v => save(which,
    asOwn ? tabsAfter('add', sets.own, { tab: v }, true) : tabsAfter('edit', sets[which], { name: t.name, tab: v }, which === 'own'), t.open ? 'open' : v.name));
}
function runTab(t, action) {
  const set = sets[t.set] || [], own = t.set === 'own';
  if (action === 'rename') {
    // Says, as the name is typed, where it would hide everyone's (hidesWords).
    ask('Rename tab', { name: t.name }, { set: t.set, where: () => '' }, v => save(t.set, tabsAfter('rename', set, { name: t.name, to: v.name }, own), t.open ? 'open' : v.name));
  } else if (action === 'edit') {
    editTab(t);
  } else if (action === 'left' || action === 'right') {
    notify(save(t.set, tabsAfter('move', set, { name: t.name, by: action === 'left' ? -1 : 1 }, own), t.name));
  } else if (action === 'delete') {
    notify(save(t.set, tabsAfter('delete', set, { name: t.name }, own), ''));
  }
}
function tabMenu(btn, anchor, at) {
  const t = tabOf(btn);
  const items = tabItems(t);
  if (!items.length) {
    showNotice(list ? 'This tab is everyone’s: who manages the list changes it.' : 'This tab is everyone’s: the owners of the main space change it.');
    return;
  }
  app.showMenu(`Tab: ${t.name}`, items, action => runTab(t, action), anchor, at);
}
// A click on the tab shown, where it has a menu (data-menu, its ▾ in
// tasks.css): the menu, not a switch to it (js/tasktabs.js's click skips a
// click this capture marked). The page still sees the click, so its
// popups close as for any other.
tabsEl.dataset.tabMenu = '1';
function markMenus() {
  for (const b of tabsEl.querySelectorAll('[data-view], [data-tab]')) {
    b.toggleAttribute('data-menu', tabItems(tabOf(b)).length > 0);
  }
}
markMenus();
new MutationObserver(markMenus).observe(tabsEl, { childList: true, subtree: true, characterData: true });
tabsEl.addEventListener('click', e => {
  const btn = e.target.closest('[data-view], [data-tab]');
  if (!btn?.classList.contains('active') || !btn.hasAttribute('data-menu')) return;
  e.preventDefault();
  tabMenu(btn, btn);
}, true);
// A right-click, the menu key or Shift+F10 on a tab: its menu.
tabsEl.addEventListener('contextmenu', e => {
  const btn = e.target.closest('[data-view], [data-tab]');
  if (!btn) return;
  e.preventDefault();
  tabMenu(btn, btn, e.clientX || e.clientY ? { x: e.clientX, y: e.clientY } : undefined);
});

// ── Beside the filter field: Save as tab, while it holds the viewer's words (tasks.css) ──
if (app.filterSearch) {
  const inline = document.createElement('button');
  inline.type = 'button';
  inline.className = 'chip-input-save';
  inline.textContent = 'Save as tab';
  inline.title = 'Save this filter as a tab of its own';
  inline.addEventListener('mousedown', e => e.preventDefault());   // keep the caret in the field
  inline.addEventListener('click', () => saveAsTab());
  (app.filterSearch.parentElement.querySelector('.chip-input-clear') || app.filterSearch).after(inline);
}

// ── The ⋯ menu's (js/tasksettings.js) ──
const ownSet = !selfSet && whose.has('own') && sets.own.length > 0;
const tabActions = () => [['savetab', 'Save as tab…'], ...(ownSet ? [['everyones', 'Use everyone’s tabs']] : [])];
function runTabAction(action) {
  if (action === 'savetab') saveAsTab();
  else if (action === 'everyones') notify(save('own', { tabs: [] }, ''));
  else return false;
  return true;
}
return { tabActions, runTabAction, tabsPlus };
}
