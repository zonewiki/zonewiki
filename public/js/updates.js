// Updates (templates/updates.html): what the page keeps true while it is
// open. Its own rows (the asks to join a space of yours, the mentions on
// pages, the guides and the watched pages that changed): Mark read on a row, which Mark unread takes back; the tasks'
// cards the task app reads itself (js/taskrender.js) and says how many it
// shows ('zone:updates-tasks'). Mark all read, beside the heading, reads
// all of it and becomes Undo, which puts back what it read. A section
// shows while it has a row, its heading says how many are unread, and with
// no row at all the page says that there is nothing new. A row read stays
// where it was, dimmed, until the page is left, as a task read does. When
// the bell's number says the rows changed (js/chrome.js: 'zone:counts'),
// they are asked for again.
import { refreshDueBadge } from './chrome.js';
import { sendWrite, whyNot } from './pagewrite.js';
import { showToast } from './util.js';

// With fewer cards than this, the tasks have no filter field.
const FILTER_FROM = 8;

const page = document.querySelector('.updates-page');
const button = document.getElementById('updates-read-btn');
const rowsEl = document.getElementById('updates-rows');

if (page && button && rowsEl) {
  const clear = document.getElementById('updates-clear');
  // The lines of what couldn't be read (watched pages, guides): then nothing says that all is read.
  const unreadLine = from => from.querySelector('.updates-unread');
  const tasksSection = page.querySelector('.updates-tasks');
  const taskNews = Number(page.dataset.taskNews) || 0;
  // What the task app shows: its cards, how many are unread, and whether
  // the user may read them here (who can't write tasks can't).
  const tasks = { shown: taskNews, unread: taskNews, writes: !!page.querySelector('.tasks-app[data-writes="1"]'),
    part: !!tasksSection && !tasksSection.hidden && !taskNews };   // part: some couldn't be read, which its line says
  // The kinds of the page's own rows, each a field of /updates/read.
  const KINDS = ['ask', 'mention', 'guide', 'watched'];
  // What the last Mark all read read, for Undo: { ask, mention, guide, watched, tasks }.
  let undo = null;
  let busy = false;

  const rows = (unread, kind) => [...rowsEl.querySelectorAll(
    `.updates-row${kind ? `[data-kind="${kind}"]` : ''}${unread ? ':not(.updates-read)' : ''}`)];
  // What a row names itself by, and what it sends: a space's guides each
  // page in it, with the change it was shown with.
  const slugs = list => list.map(row => row.dataset.slug);
  const sent = row => row.dataset.kind !== 'guide' ? [row.dataset.slug]
    : [row, ...row.querySelectorAll('[data-guide]')].map(el => el.dataset.guide).filter(Boolean);

  function showCount(section, n) {
    const el = section?.querySelector('.updates-count');
    if (!el) return;
    el.textContent = n || '';
    el.hidden = !n;
  }

  function setRead(row, read) {
    row.classList.toggle('updates-read', read);
    const btn = row.querySelector('.updates-row-read');
    if (!btn) return;
    btn.textContent = read ? 'Mark unread' : 'Mark read';
    btn.title = read ? 'Mark as unread again' : 'Mark as read, without opening the page';
  }

  function sync() {
    for (const section of rowsEl.querySelectorAll('.updates-section')) {
      section.hidden = !section.querySelector('.updates-row');
      showCount(section, section.querySelectorAll('.updates-row:not(.updates-read)').length);
    }
    if (tasksSection) {
      tasksSection.hidden = !tasks.shown && !tasks.part;
      tasksSection.toggleAttribute('data-few', tasks.shown < FILTER_FROM);
      showCount(tasksSection, tasks.unread);
    }
    if (clear) clear.hidden = rows().length + tasks.shown > 0 || tasks.part || unreadLine(rowsEl)?.hidden === false;
    if (busy) return;
    const unread = rows(true).length + (tasks.writes ? tasks.unread : 0);
    if (unread) undo = null;   // something else to read: the button reads again
    button.hidden = !unread && !undo;
    button.textContent = unread ? 'Mark all read' : 'Undo';
    button.title = unread ? 'Mark every update as read' : 'Mark as unread again what Mark all read just read';
  }

  // POST /updates/read or /updates/unread for the rows named, by kind; false,
  // and said why, where it didn't go through.
  async function send(path, named) {
    const body = new URLSearchParams();
    KINDS.forEach(kind => (named[kind] || []).forEach(slug => body.append(kind, slug)));
    if (![...body.keys()].length) return true;
    try {
      const res = await sendWrite(path, { body });
      if (!res.ok) showToast(await whyNot(res, 'Not saved'));
      return res.ok;
    } catch (e) {
      showToast('Not saved: no answer from Zonewiki');
      return false;
    }
  }

  // The task app's part: it reads (or puts back) its tasks' news and
  // answers with the tasks it was done to.
  async function askTasks(name, detail = {}) {
    const wait = [];
    document.dispatchEvent(new CustomEvent(name, { detail: { ...detail, wait } }));
    return (await Promise.all(wait)).flat().filter(Boolean);
  }

  rowsEl.addEventListener('click', async e => {
    const btn = e.target.closest('.updates-row-read');
    const row = btn?.closest('.updates-row');
    if (!row || busy || btn.getAttribute('aria-disabled')) return;
    const read = !row.classList.contains('updates-read');
    btn.setAttribute('aria-disabled', 'true');   // one press, one answer; disabled, it would lose the focus
    const ok = await send(read ? '/updates/read' : '/updates/unread', { [row.dataset.kind]: sent(row) });
    btn.removeAttribute('aria-disabled');
    if (!ok) return;
    setRead(row, read);
    undo = null;
    sync();
    refreshDueBadge();
  });

  button.addEventListener('click', async () => {
    if (busy) return;
    busy = true;
    try {
      if (undo) {
        // What wasn't put back stays in it, to be tried again.
        const was = undo, left = { ...undo };
        if (await send('/updates/unread', was)) {
          rows().filter(row => sent(row).some(name => was[row.dataset.kind]?.includes(name))).forEach(row => setRead(row, false));
          KINDS.forEach(kind => { left[kind] = []; });
        }
        if (was.tasks.length) {
          const back = await askTasks('zone:updates-unread', { tasks: was.tasks });
          left.tasks = was.tasks.filter(t => !back.includes(t));
        }
        undo = KINDS.some(kind => left[kind].length) || left.tasks.length ? left : null;
      } else {
        const unread = rows(true).filter(row => KINDS.includes(row.dataset.kind));
        const read = { tasks: [] };
        KINDS.forEach(kind => { read[kind] = unread.filter(row => row.dataset.kind === kind).flatMap(sent); });
        if (await send('/updates/read', read)) unread.forEach(row => setRead(row, true));
        else KINDS.forEach(kind => { read[kind] = []; });
        read.tasks = await askTasks('zone:updates-read');
        if (KINDS.some(kind => read[kind].length) || read.tasks.length) undo = read;
      }
    } finally {
      busy = false;
    }
    sync();
    refreshDueBadge();
  });

  // The task app drew its cards.
  document.addEventListener('zone:updates-tasks', e => {
    tasks.shown = e.detail.shown;
    tasks.unread = e.detail.unread;
    tasks.part = e.detail.part;
    sync();
  });

  // The rows as the server has them now, in the place of those shown: a
  // row read here stays, dimmed, after them; one read somewhere else (its
  // page opened in another tab) goes.
  let asking = false;
  async function refreshRows() {
    if (asking || busy) return;
    asking = true;
    try {
      const res = await fetch('/updates?rows=1');
      if (!res.ok || busy) return;
      const fresh = new DOMParser().parseFromString(await res.text(), 'text/html');
      for (const from of fresh.querySelectorAll('.updates-section')) {
        const section = rowsEl.querySelector(`.updates-section[data-kind="${from.dataset.kind}"]`);
        const list = section?.querySelector('.updates-list'), now = from.querySelector('.updates-list');
        if (!list || !now) continue;
        const have = new Set(slugs([...now.children]));
        for (const old of [...list.children]) {
          if (old.querySelector('details[open]')) {   // the guides of a space, unfolded: still so
            const again = [...now.children].find(row => row.dataset.slug === old.dataset.slug)?.querySelector('details');
            if (again) again.open = true;
          }
          if (old.classList.contains('updates-read') && !have.has(old.dataset.slug)) now.append(old);
        }
        list.replaceWith(document.adoptNode(now));
        const more = section.querySelector('.updates-more'), moreNow = from.querySelector('.updates-more');
        if (more && moreNow) more.replaceWith(document.adoptNode(moreNow));
      }
      const line = unreadLine(rowsEl), lineNow = unreadLine(fresh);
      if (line && lineNow) line.replaceWith(document.adoptNode(lineNow));
      sync();
    } catch (e) {
    } finally {
      asking = false;
    }
  }

  // The bell's number is everything unread; without the tasks' it is the
  // rows'. Another number than the page shows: the rows changed.
  document.addEventListener('zone:counts', e => {
    const c = e.detail || {};
    const more = Number(rowsEl.querySelector('.updates-more')?.dataset.more) || 0;   // watched pages past those listed
    if ((c.updates || 0) - (c.new || 0) !== rows(true).length + more) refreshRows();
  });

  // Back on the page after opening something from it (the browser kept the
  // page as it was): what was opened is read, so the page is asked again.
  window.addEventListener('pageshow', e => { if (e.persisted) window.location.reload(); });

  sync();
}
