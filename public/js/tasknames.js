// @ts-check
// A task's name in the browser is always <id>@<space>
// (go/internal/tasks/taskalias.go Full), which reaches that copy or none. So it
// changes only when the task moves to another space. A move made on this page is
// followed by what the page holds of the task; one made elsewhere isn't: under
// the old name the task is gone.
import { bareTaskId } from './mdtext.js';

/** @typedef {{id: string}} Named */

// The moves made on this page: the name before → the name since.
/** @type {Map<string, string>} */
const moved = new Map();

// The writes of the tasks `ids` answered `written`: one there under another
// space was moved by it.
/** @param {string[]} ids @param {Named[]} written */
export function noteMoves(ids, written) {
  const left = ids.filter(id => !written.some(t => t.id === id));
  for (const id of left) {
    const same = other => bareTaskId(other) === bareTaskId(id);
    const now = written.find(t => same(t.id) && !ids.includes(t.id));
    if (!now || left.filter(same).length > 1) continue;   // (two of one id: not to be told which)
    moved.set(id, now.id);
    moved.delete(now.id);
  }
}

// The name of the task held as id: that, where tasks have it, else the one it
// was moved to here.
/** @param {Named[]} tasks @param {string} id */
export function nameSince(tasks, id) {
  let now = id;
  while (!tasks.some(t => t.id === now) && moved.has(now)) now = /** @type {string} */ (moved.get(now));
  return now;
}

// What the task app holds goes by the names `now` gives: the list, the
// selection, the ticked tasks, the news, the open form. To draw is its caller's.
/** @param {{st: any, renameForm: (now: (id: string) => string) => void}} app @param {(id: string) => string} now */
export function takeNames(app, now) {
  if (!moved.size) return;
  const { st } = app;
  for (const k of ['selectedId', 'anchorId', 'expandedId']) if (st[k]) st[k] = now(st[k]);
  for (const k of ['selectedIds', 'mustDraw']) st[k] = new Set([...st[k]].map(now));
  for (const t of [...st.tasks, ...st.ticked.values()]) t.id = now(t.id);
  for (const k of ['ticked', 'news']) st[k] = new Map([...st[k]].map(([id, v]) => [now(id), v]));
  app.renameForm(now);
}
