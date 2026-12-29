// Notes and comments, rendered as pages are (for every task app on the page).
// The server renders them (POST /api/render-notes, renderNotes in go/internal/web/render.go: the
// page renderer, so headings, lists, tables, code, wikilinks and task chips
// look as on a page). The HTML is kept per text for the page's life and
// shared by every task list app on it, so each text is fetched once.

import { HIGHLIGHT_CODE } from './figures.js';
import { putHtml, trusted } from './html.js';
import { spaceName } from './tasknames.js';
import { sendJson } from './util.js';

export const renderedHtml = { notes: new Map(), comments: new Map() };
// The keys of the checkboxes in each of the notes (render.TaskLineKeys), by
// the same textKey: they come and are kept with its HTML, so a card carries
// the keys of the boxes it shows (data-task-keys).
export const noteKeys = new Map();
// Until its HTML is here, a text shows as it is (line breaks kept).
export const plainHtml = text => String(text).replace(/&/g, '&amp;').replace(/</g, '&lt;')
  .replace(/>/g, '&gt;').replace(/\n/g, '<br>');
// Math and diagrams are not kept rendered: renderFigures draws them in
// the live list after each draw (from its caches, so without a flash), and
// a library that failed to load is tried again then. Code likewise
// (highlightIn): the HTML kept is the server's as it came, never put
// through a <template> and back into a string, a parse and a serialization
// a browser needn't agree on (the HTML the second parse makes may not be
// the HTML the server sent, nor what its defusing held for).
const highlighted = new Map();   // a block's class and text → hljs's class and HTML of it
export function highlightIn(root) {
  if (!window.hljs) return;
  root.querySelectorAll(HIGHLIGHT_CODE).forEach(el => {
    if (el.classList.contains('hljs')) return;
    const key = el.className + '\n' + el.textContent;
    const done = highlighted.get(key);
    if (done) {
      putHtml(el, trusted(done.html));   // hljs's own, its text escaped
      el.className = done.cls;
      return;
    }
    hljs.highlightElement(el);
    if (highlighted.size > 200) highlighted.delete(highlighted.keys().next().value);
    highlighted.set(key, { html: el.innerHTML, cls: el.className });
  });
}
// A text's key in renderedHtml: of a text ({ id, space, text }), its
// task's id and space and the text, as the server renders a text from its
// task's space (note_tasks, comment_tasks of POST /api/render-notes), so
// the same words in two tasks are two, and a task moved to another space
// renders anew.
export const textKey = e => `${e.id || ''}\n${e.space || ''}\n${e.text}`;
// A text of `task` ({ id, space, text }), for textKey and renderTexts.
export const textOf = (task, text) => ({ id: task.id, space: task.space, text });
// The notes and comments of `taskList`, each with its task's id and
// space, for renderTexts.
export function textsOf(taskList) {
  const tasks = taskList.filter(Boolean);
  return {
    notes: tasks.filter(t => t.description).map(t => textOf(t, t.description)),
    comments: tasks.flatMap(t => (t.comments || []).map(c => textOf(t, c.text))),
  };
}
// HTML the page brought along for `texts` (initialTasks in taskdata.js), in
// their order; texts and HTML that don't pair up are left to renderTexts.
export function keepRendered(texts, html) {
  for (const kind in renderedHtml) {
    const list = texts[kind] || [], out = html[kind];
    if (!Array.isArray(out) || out.length !== list.length) continue;
    list.forEach((e, i) => {
      const key = textKey(e);
      if (renderedHtml[kind].has(key)) return;
      renderedHtml[kind].set(key, String(out[i]));
      if (kind === 'notes') noteKeys.set(key, html.keys[i]);
    });
  }
}
// A text is asked for by its task's name with its space where that is known: the
// page may not know yet of another space's task of the id, whose files it would
// show.
const nameOf = e => e.id && e.space ? spaceName(e) : e.id || '';
// Fetch the HTML of the texts ({ id, space, text }) not rendered yet; true when
// there is new. Texts another task list app is fetching already are
// waited for, not asked again. A failed request caches nothing: the next
// render asks again.
const renderInFlight = { notes: new Map(), comments: new Map() };
export async function renderTexts({ notes = [], comments = [] }) {
  const want = {}, waits = [];
  for (const [kind, texts] of Object.entries({ notes, comments })) {
    want[kind] = new Map();
    for (const e of texts) {
      const key = textKey(e);
      if (!e.text || renderedHtml[kind].has(key) || want[kind].has(key)) continue;
      const pending = renderInFlight[kind].get(key);
      if (pending) waits.push(pending);
      else want[kind].set(key, e);
    }
  }
  let fresh = false;
  if (want.notes.size || want.comments.size) {
    const list = kind => [...want[kind].values()];
    const body = {
      notes: list('notes').map(e => e.text), note_tasks: list('notes').map(nameOf),
      comments: list('comments').map(e => e.text), comment_tasks: list('comments').map(nameOf),
    };
    const req = (async () => {
      try {
        const res = await sendJson('/api/render-notes', body);
        if (!res.ok) return false;
        const out = await res.json();
        [...want.notes.keys()].forEach((key, i) => noteKeys.set(key, out.keys[i]));
        for (const kind in want) [...want[kind].keys()].forEach((key, i) => renderedHtml[kind].set(key, String(out[kind][i])));
        return true;
      } catch (_) {
        return false;
      }
    })();
    for (const kind in want) want[kind].forEach((_, key) => renderInFlight[kind].set(key, req));
    try { fresh = await req; } finally {
      for (const kind in want) want[kind].forEach((_, key) => renderInFlight[kind].delete(key));
    }
  }
  if (waits.length) fresh = (await Promise.all(waits)).some(Boolean) || fresh;
  return fresh;
}
