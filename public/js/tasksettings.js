// A task app's settings dialog (tasks.js initTasksInstance): List settings…
// in the list's ⋯ menu in the toolbar. It changes the settings where they
// are kept: a list's own (Plan, new tasks' tags, keep) in the lists' registry, wherever the
// list is shown; how a page looks at what it shows (the tab it opens on, the
// grouping, a filter) in that page's [[tasks: …]], and nothing else there;
// those of All tasks and My tasks in the registry too. The
// server names the places in data-settings-* (tasksembed.go
// buildTasksEmbed) and writes them (POST /api/tasks/settings, saveEach's
// routes); without them the ⋯ menu has no List settings….
// Only what was changed is sent, so the other settings stay as written.
// On a list's own page (/tasks?list=) the dialog also says the list's name and
// who sees it, with buttons to their dialogs and to Delete…, for who manages
// it, and has the user's own choices about it (data-own: the route that keeps
// each), for whoever has some.
// The menu's other items: the list's tasks as a file, Export (for whoever
// sees them) and Import… (for who may write them: data-writes).
import { sendWrite, whyNot } from './pagewrite.js';
import { closeOnBackdropClick, sendJson } from './util.js';
import { cleanList as listName } from './mdtext.js';
import { moveOn, showNotice } from './taskutil.js';
import { refreshDueBadge } from './chrome.js';

// The params of a [[tasks: …]] as written, a Map in their order, as
// ParseTasksParams (go/internal/tasksyntax/tasksyntax.go) reads them: key=value
// words; a word without `=` counts for nothing, a key written twice keeps
// its place and takes the last value. (Keys no longer read, legacyKeys there,
// are in it too: they stay as written.)
export function parseParams(raw) {
  const params = new Map();
  for (const word of raw.split(/\s+/)) {
    const at = word.indexOf('=');
    if (at > 0) params.set(word.slice(0, at).toLowerCase(), word.slice(at + 1));
  }
  return params;
}

const SAVED = 'The settings are saved: reload the page to see them.';
// How the server's words for a write that is saved, but not in the history,
// begin (savedNotCommitted in go/internal/web/tasksapi.go).
const UNCOMMITTED = 'Saved, but not committed';
const CANT_TELL = "Can't tell whether that was saved";   // as js/navedit.js says it

// What the Open tab shows, as group= names it (tasksGroups in go/internal/wiki/tasksyntax.go).
const GROUPS = ['none', 'day', 'person', 'list'];

const isTrue = v => ['1', 'true', 'yes', 'on'].includes((v || '').trim().toLowerCase());

// The views' names view= takes beside the tabs' (tasksViews in go/internal/tasksyntax/tasksyntax.go).
const VIEWS = ['open', 'closed'];

// What the dialog shows for params: its fields' values; view '' where
// none is set (the leftmost tab).
function fieldsOf(p) {
  const view = (p.view || '').toLowerCase();
  const group = (p.group || '').toLowerCase();
  return {
    // A tab's name as written (view=Next_2_days), matched to the tabs by fill.
    view: VIEWS.includes(view) ? view : (p.view || ''),
    // What the Open tab shows: group=, else the board by day.
    group: GROUPS.includes(group) ? group : 'day',
    new: p.new || '',
    tag: p.tag || '',
    assignee: p.assignee || '',
    // Which list it is: only where the dialog makes the embed (the editor).
    list: p.list || '',
    keep: isTrue(p.keep),
    // home=off: the list's tasks are left out of My tasks.
    home: String(p.home || '').toLowerCase() === 'off',
  };
}

// A list's name as the dialog's field gives it: what a [[tasks: …]] can't
// hold taken out, then the name as everywhere (cleanList in js/mdtext.js).
const cleanList = name => listName(name.replace(/[[\]`]/g, ''));

// A tag filter or a list of tags as a param: one word.
const oneWord = s => s.replace(/[[\]`]/g, '').replace(/\s*([,|])\s*/g, '$1').trim().replace(/\s+/g, '-');

// The params to change (key → value, '' takes it out) for the fields now,
// given those the dialog opened with and the params they came from.
export function changedParams(was, now, p) {
  const set = {};
  if ('list' in now && now.list !== was.list) set.list = now.list;
  // view= says the tab, group= what the Open tab shows; each is written
  // when it was changed, or was written already.
  if (now.view !== was.view || p.view) set.view = now.view;
  if (now.group !== was.group || p.group) set.group = now.group;
  if (set.view?.toLowerCase() === (p.view || '').toLowerCase()) delete set.view;
  if (set.group === (p.group || '').toLowerCase()) delete set.group;
  for (const k of ['new', 'tag']) if (now[k] !== was[k]) set[k] = oneWord(now[k]);
  if ('assignee' in now && now.assignee !== was.assignee) set.assignee = oneWord(now.assignee).toLowerCase().replace(/@/g, '');
  if ('keep' in now && now.keep !== was.keep) set.keep = now.keep ? '1' : '';
  if ('home' in now && now.home !== was.home) set.home = now.home ? 'off' : '';
  return set;
}

// The dialog's form (partials/tasks_embed.html task_settings_dialog), for a
// list's ⋯ menu and for the editor's Task list button (js/tasklist.js), whose
// form says which list the embed shows. It shows what is changed most
// (Opens on, Plan); the other fields ([data-field]) only when set, or once
// asked for in the line of words under them ([data-more]), as the task
// dialog's rarer fields are. (A list is pinned in the sidebar, not here.)
// fill(params, mode): the fields as the params have them; mode says what
// the dialog is for: all (All tasks: no filter, no pin), mine (My tasks:
// as All tasks, less the tags of a new task, which are its list's), list
// (a list: its pin, keep), embed (an embed on a page:
// its filter).
// Returns what read() then gives.
// The settings that are a list's own, wherever it shows (the fields' names).
export const LIST_OWN = ['new', 'keep'];
// tabsOffered: the tabs Opens on offers, in the tabs' order, as
// [value, name]: Open as 'open', a filter tab as its name ("_" for a
// space); just Open where the dialog makes an embed, which knows no tabs.
export function settingsForm(form, tabsOffered = () => [['open', 'Open']]) {
  const f = form.elements;
  const moreEl = form.querySelector('.task-add-fields');
  const fieldEl = name => form.querySelector(`[data-field="${name}"]`);
  // (What a click needs later is the form's own: the handlers are wired once.)
  const mode = () => ({ all: form.dataset.all === '1', mine: form.dataset.mine === '1', list: form.dataset.list === '1', embed: form.dataset.embed === '1', home: form.dataset.home === '1' });
  // Which fields the dialog has here: a filter where there is an embed to
  // write it in (the editor's always is one), keep where a list is named
  // or made.
  const has = name => {
    const m = mode();
    // The editor's dialog with a list named: the embed says how the page
    // looks at the list (its tab, grouping and filter); the list's own
    // settings are set in the list's dialog, and written here they would
    // mean nothing.
    // What the tasks shown are (a new task's tags, keep) is said where
    // they are: a list's, All tasks' or My tasks' own, never a page's
    // [[tasks: …]], which the editor's dialog writes alone. A WIP limit
    // and the tabs' names are no field: each tab's (js/taskeditabs.js).
    if (LIST_OWN.includes(name) && (f.list || (m.embed && !m.list))) return false;
    if (name === 'tag' || name === 'assignee') return !!f.list || m.embed;
    if (name === 'keep') return m.list;
    // Left out of My tasks: on a list that is the user's own (a private
    // one), whose tasks are in My tasks by the list.
    if (name === 'home') return m.list && m.home;
    if (name === 'new') return !m.mine;
    return true;
  };
  // Which + words the line has: those of the fields not shown.
  function syncMore() {
    let any = false;
    for (const btn of moreEl.querySelectorAll('[data-more]')) {
      const el = fieldEl(btn.dataset.more);
      btn.hidden = !el || !el.hidden || !has(btn.dataset.more);
      any = any || !btn.hidden;
    }
    moreEl.hidden = !any;
  }
  function showField(name, show = true) {
    const el = fieldEl(name);
    if (el) el.hidden = !show || !has(name);
  }
  // Wired once per form: the editor's dialog is opened again and again.
  if (!form.dataset.wired) {
    form.dataset.wired = '1';
    const changed = () => form.dispatchEvent(new Event('input', { bubbles: true }));   // the editor's preview follows
    moreEl.addEventListener('click', e => {
      const name = e.target.closest('[data-more]')?.dataset.more;
      if (!name) return;
      showField(name);
      // Keep tasks is a box: asked for, it is ticked.
      if (name === 'keep') { f[name].checked = true; changed(); }
      if (name === 'home') { f.homeout.checked = true; changed(); }
      syncMore();
      fieldEl(name).querySelector('input')?.focus();
    });
  }
  const read = () => ({
    view: f.view.value, group: f.group.value,
    new: f.new.value.trim(),
    tag: f.tag.value.trim(), keep: f.keep.checked,
    ...(f.list ? { list: cleanList(f.list.value) } : {}),
    ...(f.homeout ? { home: f.homeout.checked } : {}),
    ...(f.assignee ? { assignee: f.assignee.value.trim() } : {}),
  });
  const fill = (params, { all = false, mine = false, list = false, embed = false, home = false, ownList = false } = {}) => {
    const fields = fieldsOf(params);
    form.dataset.home = home ? '1' : '';
    form.dataset.all = all ? '1' : '';
    form.dataset.mine = mine ? '1' : '';
    form.dataset.list = list ? '1' : '';
    form.dataset.embed = embed ? '1' : '';
    // Opens on: none ('': on a page the source's Opens on, else the
    // leftmost tab), then the tabs offered here in their order (Open as
    // open, a filter tab as its name, "_" for a space: view=Next_2_days);
    // Closed only where a page says so. A view= no tab offered has is as
    // none; where it is written
    // in a page (an embed's, the editor's, which knows no tabs), it stays as
    // written, but for an old name, so that a Save leaves it unless Opens on
    // is changed (a list=mine box's view= names the writer's own tab, which
    // its dialog doesn't offer).
    const tabs = tabsOffered(), key = v => v.replace(/[_\s]+/g, ' ').trim().toLowerCase();
    const named = tabs.some(([v]) => key(v) === key(fields.view));
    const kept = (tabs.length < 2 || embed) && fields.view && !named && ![...VIEWS, 'focus', 'plan'].includes(key(fields.view))
      && [fields.view, fields.view.replace(/_/g, ' ')];
    f.view.replaceChildren(...[['', embed || f.list ? 'Default' : 'The leftmost tab'], ...tabs, kept,
      fields.view === 'closed' && ['closed', 'Closed']].filter(Boolean).map(([v, name]) => new Option(name, v)));
    fields.view = [...f.view.options].find(o => key(o.value) === key(fields.view))?.value || '';
    for (const k of ['view', 'new', 'tag']) f[k].value = fields[k];
    // By person where tasks have assignees (in a team; not My tasks nor a
    // list of the user's own), By list where the view holds several lists;
    // what is set stays to be seen.
    const team = document.body.dataset.team === '1';
    const offered = { none: true, day: true, person: team && !mine && !ownList, list: !list };
    for (const o of f.group.options) o.hidden = o.disabled = !offered[o.value] && o.value !== fields.group;
    f.group.value = fields.group;
    f.keep.checked = fields.keep;
    if (f.homeout) f.homeout.checked = fields.home;
    if (f.list) f.list.value = fields.list;
    if (f.assignee) f.assignee.value = fields.assignee;
    // The rarer fields: shown when set.
    showField('new', !!fields.new);
    showField('tag', !!fields.tag);
    showField('assignee', !!fields.assignee);
    showField('keep', fields.keep);
    showField('home', fields.home);
    syncMore();
    return read();
  };
  return { read, fill };
}

const sentence = said => said.replace(/[^.!?]$/, '$&.');

// Why an answer that isn't the route's own yes says that nothing was saved
// (refused, where the server gives no reason), or that it can't be told.
const notSaved = (res, refused) => whyNot(res, res.status >= 400 && res.status < 500 ? refused : CANT_TELL);

// The writes of one Save, a list's own settings (list) and the page's
// (page), either null: '' when all went through, else why not (post's
// message), and which of two was not saved.
export async function saveParts(post, list, page) {
  const why = list ? await post(list) : '';
  if (why) return page ? `${sentence(why)} This page’s settings were not saved.` : why;
  const pageWhy = page ? await post(page) : '';
  if (!pageWhy || !list) return pageWhy;
  return pageWhy.startsWith(CANT_TELL) ? `The list’s settings are saved. This page’s: ${pageWhy}` : `The list’s settings are saved, this page’s are not: ${pageWhy}`;
}

// The writes of one Save on a list's own page, each { what, send, kept }: all
// are sent, one refused or not. kept() follows one that was saved, committed
// or not, so a second Save doesn't send it again. '' when there is nothing to
// say, else what the server says of which.
export async function saveEach(writes) {
  const said = [];
  let refused = 0;
  for (const { what, send, kept } of writes) {
    const why = await send();
    if (!why || why.startsWith(UNCOMMITTED)) kept(); else refused++;
    if (why) said.push(writes.length > 1 ? `${what}: ${sentence(why)}` : why);
  }
  if (refused && refused < writes.length) said.push('The rest is saved.');
  return said.join(' ');
}

export function initTaskSettings(app) {
  const { appEl, sfx } = app;
  const moreBtn = document.getElementById('task-more-btn' + sfx);
  if (!moreBtn) return {};   // no ⋯ menu: sharing mode, the headless app
  const dialog = document.getElementById('task-settings-modal' + sfx);
  const form = document.getElementById('task-settings-form' + sfx);
  // List settings… where the server says where they go; Import… where the
  // user may write tasks.
  const writes = appEl.dataset.writes === '1';
  const page = appEl.dataset.settingsPage || '';
  const index = parseInt(appEl.dataset.settingsIndex, 10);
  const raw = appEl.dataset.settingsRaw || '';
  // What the dialog is for: a list (its own settings), an embed on a page
  // (how the page looks at what it shows; a list's own settings too, for who
  // manages it), All tasks (data-settings-all, everyone's), My tasks or the
  // Inbox (each the user's own: data-settings-mine, -inbox). Each by its
  // marker alone: without one there is no dialog, so nothing goes to All
  // tasks for want of another.
  const list = appEl.dataset.settingsList || '';
  const embed = appEl.dataset.settingsEmbed === '1';
  const own = !list && !embed;
  const mine = own && appEl.dataset.settingsMine === '1';
  const inbox = own && !mine && appEl.dataset.settingsInbox === '1';
  const all = own && !mine && !inbox && appEl.dataset.settingsAll === '1';
  const sets = !!(dialog && form) && appEl.dataset.settingsIndex !== undefined && (!!list || embed || mine || inbox || all);
  // The user's own choices about the list whose page this is: boxes, whose
  // default is what is kept. And the buttons to the list's other dialogs, which
  // load the page again.
  const choices = [...(form?.querySelectorAll('[data-own]') || [])];
  const leaving = [...(form?.querySelectorAll('button[data-dialog]') || [])];
  const listPage = !embed && (!!list || choices.length > 0);
  const hasSettings = sets || choices.length > 0;
  let listSet = {};
  try { listSet = JSON.parse(appEl.dataset.settingsListSet || '{}'); } catch (_) {}
  // What of an embed is the page's own: the tab, the grouping and the filter.
  const PAGE_KEYS = ['view', 'group', 'tag', 'assignee'];
  const written = Object.fromEntries(parseParams(raw));
  // The params the fields start from: a list's settings, with the page's
  // own over them; else what the embed (or All tasks) has. On a page the
  // tab is the page's alone: with no view= there Opens on is "Default"
  // (where the list opens), not the tab the list's Opens on names, so the
  // page can be set to that tab too.
  const pageOwn = Object.fromEntries(PAGE_KEYS.filter(k => k in written).map(k => [k, written[k]]));
  const params = !list ? written
    : embed ? { ...Object.fromEntries(Object.entries(listSet).filter(([k]) => k !== 'view')), ...pageOwn }
    : listSet;
  // Opens on offers the tabs every viewer of the setting has, in their
  // order: a user's own only on My tasks, theirs alone; one in the place of
  // everyone's of its name (over) is everyone's name. A list=mine embed on
  // a page draws the viewer's own My tasks tabs (data-tabs-mine), a
  // list=inbox one their Inbox's (data-tabs-inbox), which its other readers
  // don't have: it offers Open alone, by that word.
  const mineEmbed = !mine && !inbox && (app.tabsEl?.dataset.tabsMine !== undefined || app.tabsEl?.dataset.tabsInbox !== undefined);
  const offered = () => (mineEmbed ? [['open', 'Open']] : app.tabButtons().flatMap(b => {
    if (b.dataset.view === 'open') return [['open', b.textContent.trim()]];
    const t = app.tabOf(app.wordOf(b));
    const word = t?.name.trim().replace(/\s+/g, '_');
    return t && (mine || inbox || !t.own || t.over) && !VIEWS.includes(word.toLowerCase()) ? [[word, t.name]] : [];
  }));
  const errorEl = document.getElementById('task-settings-error' + sfx);
  const whereEl = document.getElementById('task-settings-where' + sfx);
  const { read, fill } = sets ? settingsForm(form, offered) : {};
  // What the dialog started from as it was opened: fields, the params they came
  // from, and the user's own choices (box → ticked). Each opening has its own,
  // so an answer to a Save of the one before changes nothing in this one.
  /** @type {{fields: any, params: any, own: Map<any, boolean>}|null} */
  let was = null;
  let stale = false;   // part of a Save went through: the page shows it once loaded again

  const listChanged = () => {
    const now = sets ? read() : {};
    return Object.keys(now).some(k => now[k] !== was.fields[k]);
  };
  const changedChoices = () => choices.filter(box => box.checked !== was.own.get(box));
  function syncLeaving() {
    const unsaved = listChanged() || changedChoices().length > 0;
    for (const btn of leaving) {
      btn.disabled = unsaved;
      btn.title = unsaved ? 'Save your changes first' : '';
    }
  }

  function open() {
    was = { fields: sets ? openFields() : {}, params: { ...params }, own: new Map(choices.map(box => [box, box.defaultChecked])) };
    for (const box of choices) box.checked = box.defaultChecked;
    syncLeaving();
    errorEl.hidden = true;
    dialog.showModal();
  }
  function openFields() {
    // The Inbox's fields are My tasks' (MineSettingKeys: no new task's tags).
    const fields = fill(params, { all, mine: mine || inbox, list: !!list, embed, ownList: !!list && app.privateLists.has(list), home: appEl.dataset.settingsHome === '1' });
    const who = app.privateLists.has(list) ? 'which only you see' : 'for everyone';
    whereEl.textContent = mine ? 'For My tasks: yours alone.'
      : inbox ? 'For your Inbox: yours alone.'
      : all ? 'For All tasks, for everyone.'
      : list && embed ? `The list’s settings hold wherever it shows, ${who}; the tab, the grouping and the filter are this page’s.`
      : list ? `For this list, ${who}.`
      : 'Written in this [[tasks: …]] on this page.';
    return fields;
  }

  // One write: the settings of a place ({list, set}, {page, index, was, set},
  // {all, was, set}, {mine, was, set} or {inbox, was, set}); its error's message, '' when it
  // went through: any other answer than the route's own (a proxy's page) doesn't say so.
  async function post(body) {
    const res = await sendJson('/api/tasks/settings', body).catch(() => null);
    if (!res) return `${CANT_TELL}: no answer from Zonewiki`;
    if (res.ok && (await res.clone().json().catch(() => null))?.ok === true) return '';
    return notSaved(res, 'The settings couldn’t be saved.');
  }

  // What a Save on the list's own page sends (saveEach): the list's settings
  // when one was changed, and each choice of the user's own that was.
  function listPageWrites() {
    const asked = was, writes = [];
    if (listChanged()) {
      const now = read(), set = changedParams(asked.fields, now, asked.params);
      if (Object.keys(set).length) writes.push({ what: 'The list’s settings', send: () => post({ list, set }), kept() {
        for (const p of [params, asked.params]) for (const [k, v] of Object.entries(set)) if (v) p[k] = v; else delete p[k];
        asked.fields = now;
      } });
    }
    for (const box of changedChoices()) {
      const on = box.checked;
      writes.push({ what: `“${box.closest('label').querySelector('.task-settings-label').textContent}”`,
        send: () => postChoice(box, on), kept() { box.defaultChecked = on; asked.own.set(box, on); } });
    }
    return writes;
  }
  // One of them, by the route its box names, which answers with the list's
  // page: any other answer (a proxy's page) doesn't say that it was saved.
  async function postChoice(box, on) {
    const of = appEl.dataset.initList;
    const res = await sendWrite(box.dataset.own, { body: new URLSearchParams({ list: of, [box.name]: on ? '1' : '0' }) }).catch(() => null);
    if (!res) return `${CANT_TELL}: no answer from Zonewiki`;
    const at = new URL(res.url || location.href);
    if (res.redirected && at.origin === location.origin && at.pathname === '/tasks' && at.searchParams.get('list') === of) {
      res.text().catch(() => {});   // left unread, the page would hold its connection
      return '';
    }
    return notSaved(res, 'It couldn’t be saved.');
  }
  async function saveListPage() {
    const asked = was, writes = listPageWrites();
    if (!writes.length) { dialog.close(); return; }
    let part = false;
    const message = await saveEach(writes.map(w => ({ ...w, kept() { w.kept(); part = true; } })));
    stale ||= part;   // not before all are sent: loading the page again would drop the rest
    if (!message) {
      stale = false;
      moveOn(was === asked ? dialog : null, SAVED, () => app.openAnew());
    } else if (!dialog.open || was !== asked) showNotice(message);
    else {
      syncLeaving();
      errorEl.textContent = message;
      errorEl.hidden = false;
    }
  }

  async function save() {
    const now = read();
    const set = changedParams(was.fields, now, params), asked = was;
    if (!Object.keys(set).length) { dialog.close(); return; }
    let message = '';
    try {
      if (!list) {
        message = await post(mine ? { mine: true, was: raw, set }
          : inbox ? { inbox: true, was: raw, set }
          : all ? { all: true, was: raw, set } : { page, index, was: raw, set });   // embed (hasSettings)
      } else {
        // A list on a page: its own settings to the registry, the page's to
        // its embed.
        const ofPage = {}, ofList = {};
        for (const [k, v] of Object.entries(set)) (PAGE_KEYS.includes(k) ? ofPage : ofList)[k] = v;
        const some = o => Object.keys(o).length > 0;
        message = await saveParts(post, some(ofList) ? { list, set: ofList } : null,
          some(ofPage) ? { page, index, was: raw, set: ofPage } : null);
      }
      if (!message) {
        // The new defaults count from now, not what was chosen on the page.
        moveOn(was === asked ? dialog : null, SAVED,
          () => app.openAnew());
        return;
      }
    } catch (_) { message = 'The settings couldn’t be saved.'; }
    // Closed meanwhile, or opened again: said beside it.
    if (!dialog.open || was !== asked) { showNotice(message); return; }
    errorEl.textContent = message;
    errorEl.hidden = false;
  }

  // The ⋯ menu. List settings… opens the dialog. Export, Import…: the tasks this app shows (its list= and
  // tag=), as a file (tasksapi.go apiExport, apiImport). An imported task goes
  // into the list shown here and gets the tags a new task here would.
  const importFile = document.getElementById('task-import-file' + sfx);
  const importDialog = document.getElementById('task-import-modal' + sfx);
  const importTitle = document.getElementById('task-import-title' + sfx);
  const importTag = document.getElementById('task-import-tag' + sfx);
  const importWhere = document.getElementById('task-import-where' + sfx);
  const importError = document.getElementById('task-import-error' + sfx);
  // The export's list is the view's source (list=mine on My tasks); an
  // import goes into the list shown, none on My tasks.
  const scope = { list: appEl.dataset.initList || '',
                  tag: appEl.dataset.initTag || '',
                  ...(appEl.dataset.initAssignee ? { assignee: appEl.dataset.initAssignee } : {}) };
  const n = count => `${count} task${count === 1 ? '' : 's'}`;
  let picked = null;   // the file's content, while the dialog asks for the tag

  // What the menu offers: List settings…, the tabs' (js/taskeditabs.js), Export, Import.
  const actions = () => [
    ...(hasSettings ? [['settings', 'List settings…']] : []),
    ...(app.tabActions?.() || []),
    ['export', 'Export tasks'],
    ...(writes ? [['import', 'Import tasks…']] : []),
  ];
  function run(action) {
    if (action === 'settings') { open(); return; }
    if (app.runTabAction?.(action)) return;
    if (action === 'import') { importFile.click(); return; }
    const a = document.createElement('a');
    a.href = '/api/tasks/export?' + new URLSearchParams(appEl.dataset.initMine ? { ...scope, list: 'mine' } : scope);
    a.download = '';
    document.body.append(a);
    a.click();
    a.remove();
  }
  // On the Tasks page they are the page's ⋯ menu's (beside the heading,
  // with the list's own actions: templates/tasks_page.html), so the page has
  // one such menu; an embed on a wiki page has no heading of the list's, and
  // keeps the ⋯ of its toolbar.
  const pageItems = location.pathname === '/tasks' && app.instanceId === '0'
    ? [...document.querySelectorAll('#page-menu [data-tasks-action]')] : [];
  if (pageItems.length) {
    moreBtn.hidden = true;
    const sync = () => {
      const now = actions().map(([action]) => action);
      for (const item of pageItems) item.hidden = !now.includes(item.dataset.tasksAction);
    };
    sync();
    document.querySelector('.page-menu-btn')?.addEventListener('click', sync, true);
    for (const item of pageItems) item.addEventListener('click', () => run(item.dataset.tasksAction));
  } else {
    moreBtn.addEventListener('click', () => app.showMenu('This list', actions(), run, moreBtn));
  }

  // A file is picked: what it holds, and a tag of your own for its tasks.
  importFile?.addEventListener('change', async () => {
    const chosen = importFile.files[0];
    importFile.value = '';   // the same file can be picked again
    if (!chosen) return;
    let tasks;
    try {
      const file = JSON.parse(await chosen.text());
      tasks = Array.isArray(file) ? file : file?.tasks;
      picked = file;
    } catch (_) {}
    if (!Array.isArray(tasks)) { showNotice('That isn\u2019t a file of tasks exported from Zonewiki.'); return; }
    if (!tasks.length) { showNotice('Nothing imported: the file has no tasks.'); return; }
    importTitle.textContent = `Import ${n(tasks.length)} from \u201c${chosen.name}\u201d`;
    // Only a view of no list sends each task to its own, and only a user of the wiki has an Inbox.
    importWhere.hidden = !!scope.list || !app.inboxPrivate;
    importTag.value = '';
    importError.hidden = true;
    importDialog.showModal();
    importTag.focus();
  });

  async function runImport() {
    let message = 'The tasks couldn\u2019t be imported.';
    const asked = picked;
    try {
      const res = await sendJson('/api/tasks/import',
        { file: picked, list: scope.list, tag: scope.tag, new: appEl.dataset.newTags || '', also: importTag.value });
      if (res.ok) {
        const out = await res.json();
        if (picked === asked) importDialog.close();   // else it asks for another file by now
        // Private tasks are left out for one with no private folder to keep them in.
        const kept = out.private
          ? `${out.private === 1 ? '1 private task was' : `${out.private} private tasks were`} left out: sign in to keep private tasks` : '';
        // Files under a task's id are in another space's folder, or that can't be told: never which space.
        const elsewhere = out.elsewhere
          ? `${out.elsewhere === 1 ? '1 was left out: files under its id' : `${out.elsewhere} were left out: files under their ids`} may be elsewhere in the wiki` : '';
        const left = [out.skipped ? `${out.skipped} already here` : '', elsewhere, kept].filter(Boolean).join('; ');
        if (!out.added) {
          showNotice(elsewhere || kept ? `Nothing imported: ${left}.`
            : out.skipped ? 'Nothing imported: the tasks are already here.' : 'Nothing imported: the file has no tasks.');
          return;
        }
        const reload = () => { app.refresh(); app.refreshOtherInstances(app.instanceId); refreshDueBadge(); };
        reload();
        // Undo (the toast's button, Ctrl+Z): the imported tasks go again.
        const lost = out.unassigned
          ? `; ${out.unassigned === 1 ? '1 lost its' : `${out.unassigned} lost their`} assignee` : '';
        // Last, for its colon: what follows is of these tasks alone.
        const inbox = out.inbox ? `; ${out.inbox} went to your Inbox, tagged #imported: private, assigned to no one` : '';
        app.showUndo(`Imported ${n(out.added)}${left ? `; ${left}` : ''}${lost}${inbox}.`, async () => {
          const gone = await sendJson('/api/tasks/batch-delete', { ids: out.ids }).catch(() => null);
          if (gone?.ok) { reload(); return true; }
          showNotice(gone ? await whyNot(gone, 'The import couldn\u2019t be undone.')
            : 'The import couldn\u2019t be undone: no answer from Zonewiki');
          return false;
        });
        return;
      }
      message = await whyNot(res, message);
    } catch (_) {}
    // Closed meanwhile, or another file's by now: said beside it.
    if (!importDialog.open || picked !== asked) { showNotice(message); return; }
    importError.textContent = message;
    importError.hidden = false;
  }
  document.getElementById('task-import-form' + sfx)?.addEventListener('submit', e => { e.preventDefault(); runImport(); });
  document.getElementById('task-import-cancel' + sfx)?.addEventListener('click', () => importDialog.close());
  closeOnBackdropClick(importDialog);

  if (!hasSettings) return {};
  form.addEventListener('submit', e => { e.preventDefault(); if (listPage) saveListPage(); else save(); });
  form.addEventListener('input', syncLeaving);
  dialog.addEventListener('close', () => { if (stale) moveOn(null, SAVED, () => app.openAnew()); });
  document.getElementById('task-settings-cancel' + sfx).addEventListener('click', () => dialog.close());
  closeOnBackdropClick(dialog);
  return {};
}
