// @ts-check
// A task's name in the browser is always <id>@<space>
// (go/internal/tasks/taskalias.go Full), which reaches that copy or none. So it
// changes only when the task moves to another space. A move made on this page is
// followed by what the page holds of the task; one made elsewhere isn't: under
// the old name the task is gone.
import { bareTaskId } from './mdtext.js';

/** @typedef {{id: string}} Named */

// The moves made on this page: the name before → the name since, and which move
// of the page's it was.
/** @type {Map<string, {to: string, nth: number}>} */
const moved = new Map();
let moves = 0;
export const movesSoFar = () => moves;

// The writes of the tasks `ids` answered `written`: one there under another
// space was moved by it. Answers what those writes made of a name (takeNames).
/** @param {string[]} ids @param {Named[]} written @returns {(id: string) => string} */
export function noteMoves(ids, written) {
  const now = new Map();
  const left = ids.filter(id => !written.some(t => t.id === id));
  for (const id of left) {
    const same = other => bareTaskId(other) === bareTaskId(id);
    const to = written.find(t => same(t.id) && !ids.includes(t.id))?.id;
    if (!to || left.filter(same).length > 1) continue;   // (two of one id: not to be told which)
    now.set(id, to);
    moved.set(id, { to, nth: ++moves });
    moved.delete(to);
  }
  return id => now.get(id) ?? id;
}

// The server names `tasks`, asked after the page's first `since` moves: one it
// names as it was before a move is there again, or a copy of it is.
/** @param {Named[]} tasks @param {number} since */
export function namedAgain(tasks, since) {
  for (const { id } of tasks) if ((moved.get(id)?.nth ?? Infinity) <= since) moved.delete(id);
}

// The name of the task held as id: that, where tasks have it, else the one it
// was moved to here.
/** @param {Named[]} tasks @param {string} id */
export function nameSince(tasks, id) {
  let now = id;
  for (let next; !tasks.some(t => t.id === now) && (next = moved.get(now));) now = next.to;
  return now;
}

// What the task app holds goes by the names `now` gives: the list, the
// selection, the ticked tasks, the news, the form and the texts kept for one. To
// draw is its caller's.
/** @param {{st: any, renameForm: (now: (id: string) => string) => void}} app @param {(id: string) => string} now */
export function takeNames(app, now) {
  if (!moved.size) return;
  const { st } = app;
  app.renameForm(now);   // first: its task is one of the list's, renamed below
  for (const k of ['selectedId', 'anchorId', 'expandedId']) if (st[k]) st[k] = now(st[k]);
  for (const k of ['selectedIds', 'mustDraw']) st[k] = new Set([...st[k]].map(now));
  for (const t of [...st.tasks, ...st.ticked.values()]) t.id = now(t.id);
  for (const k of ['ticked', 'news']) st[k] = new Map([...st[k]].map(([id, v]) => [now(id), v]));
}
