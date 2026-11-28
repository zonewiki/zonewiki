// Updates (templates/updates.html): what the page keeps true while it is
// open. Its own rows (the mentions on pages, the watched pages that
// changed): Mark read on a row, which Mark unread takes back; the tasks'
// cards the task app reads itself (js/taskrender.js) and says how many it
// shows ('zone:updates-tasks'). Mark all read, beside the heading, reads
// all three and becomes Undo, which puts back what it read. A section
// shows while it has a row, its heading says how many are unread, and with
// no row at all the page says that there is nothing new. A row read stays
// where it was, dimmed, until the page is left, as a task read does. When
// the bell's number says the rows changed (js/chrome.js: 'zone:counts'),
// they are asked for again.
import { refreshDueBadge } from './chrome.js';

// With fewer cards than this, the tasks have no filter field.
const FILTER_FROM = 8;

const page = document.querySelector('.updates-page');
const button = document.getElementById('updates-read-btn');
const rowsEl = document.getElementById('updates-rows');

if (page && button && rowsEl) {
  const clear = document.getElementById('updates-clear');
  const tasksSection = page.querySelector('.updates-tasks');
  const taskNews = Number(page.dataset.taskNews) || 0;
  // What the task app shows: its cards, how many are unread, and whether
  // the user may read them here (who can't write tasks can't).
  const tasks = { shown: taskNews, unread: taskNews, writes: !!page.querySelector('.tasks-app[data-writes="1"]') };
  // What the last Mark all read read, for Undo: { mention, watched, tasks }.
  let undo = null;
  let busy = false;

  const rows = (unread, kind) => [...rowsEl.querySelectorAll(
    `.updates-row${kind ? `[data-kind="${kind}"]` : ''}${unread ? ':not(.updates-read)' : ''}`)];
  const slugs = list => list.map(row => row.dataset.slug);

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
      tasksSection.hidden = !tasks.shown;
      tasksSection.toggleAttribute('data-few', tasks.shown < FILTER_FROM);
      showCount(tasksSection, tasks.unread);
    }
    if (clear) clear.hidden = rows().length + tasks.shown > 0;
    if (busy) return;
    const unread = rows(true).length + (tasks.writes ? tasks.unread : 0);
    if (unread) undo = null;   // something else to read: the button reads again
    button.hidden = !unread && !undo;
    button.textContent = unread ? 'Mark all read' : 'Undo';
    button.title = unread ? 'Mark every update as read' : 'Mark as unread again what Mark all read just read';
  }

  // POST /updates/read or /updates/unread for the rows named.
  async function send(path, mention, watched) {
    if (!mention.length && !watched.length) return true;
    const body = new URLSearchParams();
    mention.forEach(slug => body.append('mention', slug));
    watched.forEach(slug => body.append('watched', slug));
    try {
      return (await fetch(path, { method: 'POST', body })).ok;
    } catch (e) {
      return false;
    }
  }

  // The task app's part: it reads (or puts back) its tasks' news and
  // answers with the tasks' ids.
  async function askTasks(name, detail = {}) {
    const wait = [];
    document.dispatchEvent(new CustomEvent(name, { detail: { ...detail, wait } }));
    return (await Promise.all(wait)).flat().filter(Boolean);
  }

  rowsEl.addEventListener('click', async e => {
    const btn = e.target.closest('.updates-row-read');
    const row = btn?.closest('.updates-row');
    if (!row || busy) return;
    const read = !row.classList.contains('updates-read');
    const named = [row.dataset.slug];
    const ok = await send(read ? '/updates/read' : '/updates/unread',
      row.dataset.kind === 'mention' ? named : [], row.dataset.kind === 'watched' ? named : []);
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
        const was = undo;
        undo = null;
        if (await send('/updates/unread', was.mention, was.watched)) {
          rows().filter(row => was[row.dataset.kind]?.includes(row.dataset.slug)).forEach(row => setRead(row, false));
        }
        if (was.tasks.length) await askTasks('zone:updates-unread', { tasks: was.tasks });
      } else {
        const mention = rows(true, 'mention'), watched = rows(true, 'watched');
        const read = { mention: slugs(mention), watched: slugs(watched), tasks: [] };
        if (await send('/updates/read', read.mention, read.watched)) [...mention, ...watched].forEach(row => setRead(row, true));
        else read.mention = read.watched = [];
        read.tasks = await askTasks('zone:updates-read');
        if (read.mention.length + read.watched.length + read.tasks.length) undo = read;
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
          if (old.classList.contains('updates-read') && !have.has(old.dataset.slug)) now.append(old);
        }
        list.replaceWith(document.adoptNode(now));
        const more = section.querySelector('.updates-more'), moreNow = from.querySelector('.updates-more');
        if (more && moreNow) more.replaceWith(document.adoptNode(moreNow));
      }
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
