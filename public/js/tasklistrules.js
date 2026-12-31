// @ts-check
// ── The task lists' rules ────────────────────────────────────────────────────
// What a page knows of the lists its user sees: whose they are, who sees and
// writes their tasks, and what each is called.
// Pure: no DOM, and only tasks-core.js imported, so Node runs it
// (tests/test_task_list_rules.py). tasks.js puts these functions on `app`.
//
// It decides nothing about access: it reads what the server says of each list
// (reads, owns, members) and of each space (people.writers), and the server
// refuses what isn't allowed.

import TasksCore from '../tasks-core.js';
import { bareTaskId } from './mdtext.js';

// A list as the page has it (data-lists: listChoice in
// go/internal/web/tasksembed.go).
/**
 * @typedef {object} ListChoice
 * @property {string} ref  its address
 * @property {string} [name]
 * @property {boolean} [private]
 * @property {string} [space]
 * @property {string} [space_title]
 * @property {string} [group]
 * @property {string[]} [members]
 * @property {boolean} [owns]
 * @property {boolean} [reads]
 * @property {string} [following]  since when the user follows it
 */

// The rules over the lists `choices` (kept, and added to: add), with who is
// signed in and who a task can be given to (people, read as it is when asked),
// whether a task in no list is its user's alone (inboxPrivate).
/**
 * @param {{choices: ListChoice[], people: import('../tasks-core.js').People,
 *   inboxPrivate?: boolean}} given
 */
export function listRules({ choices: listChoices, people, inboxPrivate = false }) {
const listSet = new Set(listChoices.map(l => l.ref));
const privateLists = new Set(listChoices.filter(l => l.private).map(l => l.ref));
// One more list the user sees, made while the page is open. False for one
// the page has.
/** @param {ListChoice} list */
function add({ ref, private: isPrivate, space = '', space_title: spaceTitle = '', group = '', members }) {
  if (!ref || listSet.has(ref)) return false;
  listChoices.push({ ref, name: listName(ref), private: !!isPrivate, space, space_title: spaceTitle, ...(group ? { group, members } : {}) });
  listChoices.sort((a, b) => listName(a.ref).localeCompare(listName(b.ref)) || a.ref.localeCompare(b.ref));
  listSet.add(ref);
  if (isPrivate) privateLists.add(ref);
  return true;
}
// The list a task is in, as a ref (TaskListRef in go/internal/tasksyntax/tasklists.go): its `list`,
// the list's address; null for none (and for a list this user doesn't see).
function taskList(t) {
  return t.list && listSet.has(t.list) ? t.list : null;
}
// The list a link to a task opens it in, '' for none: its list, or the Inbox
// for one of the user's own in none, which keeps out a copy in another space.
function linkList(t) {
  return taskList(t) || (t.private && !t.list && !listSet.has('inbox') ? 'inbox' : '');
}
// The list ref, or the Inbox (''), is the user's alone.
function isPrivateList(ref) { return ref ? privateLists.has(ref) : inboxPrivate; }
// A group's list: its members, who see it (a Set of names); null for a
// list that is everyone's.
function listMembers(ref) {
  const members = listChoices.find(l => l.ref === ref)?.members;
  return members ? new Set(members) : null;
}
// The group whose list ref is ('' for any other).
function listGroup(ref) { return listChoices.find(l => l.ref === ref)?.group || ''; }
// What the screen calls the space of the list ref (its space's title:
// "Recipes", one's own "Private", the main space's; with its name where
// titles meet, "Private (home)", as the server says it: MarkLabelTo), for a
// list the page doesn't know the title of a known list of its space, else the
// space's name; '' for no list.
function spaceTitleOf(ref) {
  if (!ref) return '';
  const space = TasksCore.listParts(ref).space || 'main';
  const l = listChoices.find(c => c.ref === ref) || listChoices.find(c => c.space === space && c.space_title);
  return l?.space_title || l?.space || space;
}
// The task would leave a group's list for a list that is everyone's: more
// people see it than now (the dialogs say so, a drop asks). The lists'
// addresses say it (no space: the main space's, or the Inbox), not their
// members: a list the page doesn't know, as its space couldn't be read, has
// none and would pass for everyone's.
function widens(task, ref) {
  const spaced = r => !!TasksCore.listParts(r).space;
  return !task.private && spaced(task.list) && !isPrivateList(ref) && !spaced(ref);
}
// The task would go to a list that some who see it now are none of: fewer
// people see it than now. Their names (null: none lose it, or who sees it now
// can't be told: a list of a space none of whose members the page knows); the
// dialogs say so, and the server asks first (Moving a task or a list to
// another space).
function narrows(task, ref) {
  const to = listMembers(ref);
  if (task.private || isPrivateList(ref) || !to) return null;
  const { space } = TasksCore.listParts(task.list);
  const now = space ? listChoices.find(l => l.space === space && l.members)?.members : people.users;
  const lost = [...(now || [])].filter(name => !to.has(name));
  return lost.length ? lost : null;
}
// The user owns the space of the task's list (listChoices' owns: OwnsTasksAt
// in go/internal/access/taskaccess.go): its tasks are theirs to delete for good and
// its comments to remove, whoever made them.
function ownsSpaceOf(task) { return !!listChoices.find(l => l.ref === taskList(task))?.owns; }
// The user writes the task: its list is none they only read (listChoices'
// reads: not CanWriteList in go/internal/access/taskaccess.go; a task in no list
// is in their own Inbox). One they only read is there to read: no tick,
// edit, comment, drag, assign or follow of its own on its card, in its
// menu or dialog, by a key or a swipe, nor in a selection (the server
// refuses those anyway). A view of one such list offers no New either
// (data-reads, tasks.css).
function writesTask(task) { return !!task && !listChoices.find(l => l.ref === taskList(task))?.reads; }
// Since when the user follows the task with its list ('': not so): not one of
// it they unfollowed (people.unfollowed: bare ids).
function listSince(t) {
  if (!t || t.private || people.unfollowed.has(bareTaskId(t.id))) return '';
  const ref = taskList(t);
  return (ref && listChoices.find(l => l.ref === ref)?.following) || '';
}
// Who a task in the list ref can be given to.
function assignableIn(ref) {
  const all = listMembers(ref) || people.users || new Set();
  return new Set([...all].filter(name => TasksCore.writesIn(ref, name, people)));
}
// A list's name: its address without its space (TasksCore.listParts: a
// private space's list private/<space>/<name> too).
function listName(ref) { return TasksCore.listParts(ref).name; }
// A list as a person reads it (its chip, the List field, the dialogs, the
// notices): its name, and for every list but the main space's its space's
// title before it ("Recipes / todo", one's own "Private / todo"), told apart
// from another of that title (spaceTitleOf), so two lists of one name in
// different spaces read apart. Where a list is typed or linked it is its
// address (the ref).
// A list the page doesn't know (made or renamed since it got its lists) is
// read the same way, with the title of a known list of its space.
function listLabel(ref) {
  const space = listChoices.find(c => c.ref === ref)?.space || TasksCore.listParts(ref).space;
  return space && space !== 'main' ? `${spaceTitleOf(ref)} / ${listName(ref)}` : listName(ref);
}
// The order the pickers offer lists in: the main space's first, then the
// others by space and name, as listLabel reads them.
function byListLabel(a, b) {
  const main = r => (listChoices.find(c => c.ref === r)?.space || 'main') === 'main' ? 0 : 1;
  return main(a) - main(b) || listLabel(a).localeCompare(listLabel(b)) || a.localeCompare(b);
}
// The tooltip of a list's chip (cards, the filter).
function listTooltip(ref) {
  const r = String(ref).replace(/^-?list:/, '').toLowerCase();
  if ((r === 'inbox' || r === 'none') && !listSet.has(r)) return inboxPrivate ? 'In your Inbox: only you see it' : 'In the Inbox: in no list';
  if (listGroup(r)) return `The group ${spaceTitleOf(r)}'s list: only its members (${[...(listMembers(r) || [])].join(', ')}) see it and its tasks`;
  return privateLists.has(r) ? 'List (private: only you see it)' : 'List';
}

return {
  listChoices, listSet, privateLists, add,
  taskList, linkList, isPrivateList, listMembers, listGroup, spaceTitleOf,
  widens, narrows, ownsSpaceOf, writesTask, listSince, assignableIn,
  listLabel, byListLabel, listTooltip,
};
}
