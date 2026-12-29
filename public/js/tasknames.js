// @ts-check
// A task is called by its id, or, where its reader sees that id in two spaces
// or a space can't be read, <id>@<space> (go/internal/tasks/taskname.go). So
// its name can change under an open page, both ways, and all names at once.
// What the page holds of a task then follows it to the new name: only to a
// task of the same id in the same space, never to another space's copy.
import { bareTaskId } from './mdtext.js';

/** @typedef {{id: string, space?: string}} Named */

// Its full name: that copy's, or none's.
/** @param {Named} t */
export const spaceName = t => `${bareTaskId(t.id)}@${t.space}`;

// Where the task `held` is in tasks: under its name, else under the one its
// copy in the same space has there. -1: not there, or it can't be told.
/** @param {Named[]} tasks @param {Named|null|undefined} held */
export function sameTask(tasks, held) {
  if (!held) return -1;
  const at = tasks.findIndex(t => t.id === held.id);
  if (at !== -1 || !held.space) return at;
  const name = spaceName(held);
  return tasks.findIndex(t => !!t.space && spaceName(t) === name);
}

// The tasks `held` that go by another name in `now`: old name → new.
/** @param {(Named|null|undefined)[]} held @param {Named[]} now @returns {Map<string, string>} */
export function newNames(held, now) {
  const ids = new Set(now.map(t => t.id)), names = new Map();
  const copies = new Map(now.filter(t => t.space).map(t => [spaceName(t), t.id]));
  for (const t of held) {
    const id = t?.space && !ids.has(t.id) && copies.get(spaceName(t));
    if (t && id) names.set(t.id, id);
  }
  return names;
}

// Whether tasks hold another of id's bare id: which one an id without a task
// of its own there meant can't be told then.
/** @param {Named[]} tasks @param {string} id */
export const idElsewhere = (tasks, id) => tasks.some(t => t.id !== id && bareTaskId(t.id) === bareTaskId(id));

// A task's place in an order kept by names (My tasks'), which may be older
// than its name; none: null.
/** @param {Map<string, number>} order @param {Named} t */
export const placeIn = (order, t) => order.get(t.id) ?? order.get(spaceName(t)) ?? order.get(bareTaskId(t.id)) ?? null;

// What the task app holds by the old names (newNames) goes by the new ones:
// the selection, the ticked tasks, the news, the open form. The list itself is
// its caller's to replace, and to draw.
/** @param {{st: any, renameForm: (now: (id: string) => string) => void}} app @param {Map<string, string>} names */
export function takeNames(app, names) {
  if (![...names].some(([from, to]) => from !== to)) return;
  const { st } = app, now = id => names.get(id) ?? id;
  for (const k of ['selectedId', 'anchorId', 'expandedId']) st[k] = now(st[k]);
  for (const k of ['selectedIds', 'mustDraw']) st[k] = new Set([...st[k]].map(now));
  for (const t of st.ticked.values()) t.id = now(t.id);
  for (const k of ['ticked', 'news']) st[k] = new Map([...st[k]].map(([id, v]) => [now(id), v]));
  app.renameForm(now);
}
