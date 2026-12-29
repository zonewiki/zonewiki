// ── What a page would lose ───────────────────────────────────────────────────
// Asked before a page goes without its user having said so: at Sign out
// (js/editcopy.js), and before a tab follows sharing mode turned on in
// another (js/followsharing.js).
import { writing } from './pagewrite.js';

// Whether something here isn't saved, so that the browser would ask before
// leaving: found out by the event it would send (the editor's text, the task
// form's, a comment kept, a report being sent, a box being saved).
export const asksToLeave = () => !window.dispatchEvent(new Event('beforeunload', { cancelable: true }));

// A form the browser posts itself: a reload would drop the way to its answer.
let posting = false;
if (typeof window !== 'undefined') {
  window.addEventListener('submit', e => {
    if (!e.defaultPrevented && /** @type {HTMLFormElement} */ (e.target).method === 'post') posting = true;
  });
  window.addEventListener('pageshow', () => { posting = false; });
}

// What a field holds, and what its HTML says it holds.
const isBox = field => field.type === 'checkbox' || field.type === 'radio';
const held = field => isBox(field) ? field.checked : field.type === 'file' ? field.files.length : field.value;
function byHtml(field) {
  if (field instanceof window.HTMLSelectElement) return ([...field.options].find(o => o.defaultSelected) || field.options[0])?.value ?? '';
  return isBox(field) ? field.defaultChecked : field.type === 'file' ? 0 : field.defaultValue;
}

// The fields that held something else than their HTML says as the page's
// scripts had run, and what (a script may write a list its own way, or choose
// what the HTML doesn't); null for one filled in before they ran (typed
// while they loaded, or before a reload): it counts against its HTML.
const came = new Map();
const fields = () => [...document.forms].flatMap(form => [...form.elements]).filter(field => field.matches('input, select, textarea'));
function note(of) {
  for (const field of fields()) if (!came.has(field) && held(field) !== byHtml(field)) came.set(field, of(field));
}
if (typeof document !== 'undefined' && document.forms) {
  note(() => null);
  document.addEventListener('DOMContentLoaded', () => note(held));
}

// A field that holds something else now (a box's save makes it its HTML's: defaultChecked).
const changed = field => held(field) !== (came.get(field) ?? byHtml(field));

// Forms filled in on the page (Settings, Spaces, Groups, Import …). Not one in
// a closed dialog, which a script may have filled, nor a task's or the
// editor's, which say so themselves and differ from the page's once saved.
const formChanged = () => fields().some(field =>
  !field.form.matches('.task-edit-form, #editor-form') && !field.closest('dialog:not([open])') && changed(field));

// What a module alone knows of: name's fn says whether a reload could lose
// something of its. The editor's until js/editor.js has said more: yes.
const asked = new Map([['editor', () => document.body.classList.contains('editing')]]);
/** @param {string} name @param {() => boolean} fn */
export function askBefore(name, fn) { asked.set(name, fn); }

// Whether a reload could lose anything typed or on its way: more than the
// browser asks about, and in doubt yes. An open dialog counts whatever it
// holds; not those that only show and find.
export function mayLose() {
  return !!document.querySelector('dialog[open]:not(.search-modal, .shortcuts-modal)')
    || document.documentElement.dataset.posted !== undefined   // the answer to a form: what was typed is in it, and a reload would post it again
    || posting || writing() || [...asked.values()].some(fn => fn()) || asksToLeave() || formChanged();
}
