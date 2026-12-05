// A list's Moved out (docs/spec/tasks.md, Moved out): what the space a
// task or a list left keeps of it, under the list it left (the Tasks
// page's footer, and the line of a list that isn't there any more). Each
// element with data-moved-out (the list's address) asks the server
// (GET /api/tasks/moved-out) and shows its entries, each with Restore for
// who writes in the space and Remove for who may take it out for good, and
// Remove all I may where they may take out more than one of the space's.
// A title is its writer's free text and a line names a space by its
// title: every word goes in as text, never as HTML.

import { showToast } from './util.js';

const post = (url, body) => fetch(url, {
  method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
});

// errorText: what a refused write says (its JSON's error, or its text).
async function errorText(resp) {
  const text = await resp.text();
  try { return JSON.parse(text).error || text; } catch { return text; }
}

// show: the entries of the list ref in el, as a folded section; removable:
// how many of the space's entries (of every list) the asker may remove.
function show(el, ref, entries, removable) {
  el.replaceChildren();
  el.hidden = entries.length === 0;
  if (!entries.length) return;
  const box = document.createElement('details');
  box.className = 'tasks-moved-out-box';
  const summary = document.createElement('summary');
  summary.textContent = `Moved out (${entries.length})`;
  box.appendChild(summary);
  if (removable > 1) {
    // Remove all I may: every entry of the space's the asker may remove,
    // under every list, in one write; asked first.
    const row = document.createElement('div');
    row.className = 'tasks-moved-out-entry';
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'btn tasks-moved-out-remove-all';
    b.textContent = `Remove all I may (${removable})`;
    b.title = 'Take every entry of this space\'s Moved out you may remove out for good, under every list';
    b.addEventListener('click', async () => {
      if (!confirm(`Remove the ${removable} entries of this space's Moved out you may remove, under every list, for good? The space's history keeps them.`)) return;
      b.disabled = true;
      const resp = await post('/api/tasks/moved-out/remove', { list: ref, all: true });
      if (!resp.ok) {
        b.disabled = false;
        showToast(await errorText(resp));
        return;
      }
      document.querySelectorAll('[data-moved-out]').forEach(load);
    });
    row.appendChild(b);
    box.appendChild(row);
  }
  const ul = document.createElement('ul');
  ul.className = 'tasks-moved-out-list';
  for (const e of entries) {
    const li = document.createElement('li');
    li.className = 'tasks-moved-out-entry';
    li.dataset.entry = e.id;
    const line = document.createElement('span');
    line.className = 'tasks-moved-out-line';
    line.textContent = e.line;
    line.title = e.at;
    li.appendChild(line);
    if (e.kind === 'list' && e.tasks.length) {
      const n = document.createElement('span');
      n.className = 'tasks-moved-out-count';
      n.textContent = ` (${e.tasks.length} ${e.tasks.length === 1 ? 'task' : 'tasks'})`;
      li.appendChild(n);
    }
    const act = (label, title, url, done) => {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'btn tasks-moved-out-' + label.toLowerCase();
      b.textContent = label;
      b.title = title;
      b.addEventListener('click', async () => {
        b.disabled = true;
        const resp = await post(url, { list: ref, id: e.id });
        if (!resp.ok) {
          b.disabled = false;
          showToast(await errorText(resp));
          return;
        }
        done(resp);
      });
      li.appendChild(b);
    };
    if (e.can_restore) {
      // A restore whose files didn't all come back says which, as text,
      // before the page shows the task.
      act('Restore', 'Bring it back here as it was when it left, as a task of its own', '/api/tasks/moved-out/restore',
        async (resp) => {
          const { missing } = await resp.json();
          if (!missing) { location.reload(); return; }
          load(el);
          showToast(missing, () => location.reload(), 'Show it');
        });
    }
    if (e.can_remove) {
      act('Remove', 'Take it out of Moved out for good (the history keeps it)', '/api/tasks/moved-out/remove',
        () => load(el));
    }
    ul.appendChild(li);
  }
  box.appendChild(ul);
  el.appendChild(box);
}

// load: el's list's Moved out, asked again.
async function load(el) {
  const ref = el.dataset.movedOut;
  if (!ref) return;
  const resp = await fetch('/api/tasks/moved-out?list=' + encodeURIComponent(ref));
  if (!resp.ok) { el.hidden = true; return; }
  const data = await resp.json();
  show(el, ref, data.entries || [], data.removable || 0);
}

document.querySelectorAll('[data-moved-out]').forEach(load);
