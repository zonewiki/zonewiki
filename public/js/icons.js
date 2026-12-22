// @ts-check
// The icons of Zonewiki's own interface in the browser, safe markup for
// html`` and putHtml: ICONS.due is the sign, hidden from a screen reader,
// for a place whose words say it; named('due', 'Due') the same sign read by
// that name, where nothing beside it does. The server's are the templates of
// partials/icons.html (sign_…, icon_…), the stylesheet's the --sign-…
// variables: change a drawing in all of them (tests/test_js_icons.py).
// Where only text can stand (an <option>, a title, a CSS attr(), a
// completion's label) a character is written there.

import { attrs, html } from './html.js';

// The drawings, on 16×16. overdue is due's clock filled: told by its shape
// too, not by its colour alone.
const DRAWN = {
  // a due date
  due: html`<circle cx="8" cy="8" r="5.5"/><path d="M8 5v3l2 1.5"/>`,
  // a due date past
  overdue: html`<path fill="currentColor" stroke="none" fill-rule="evenodd" d="M8 1.75a6.25 6.25 0 1 0 0 12.5a6.25 6.25 0 0 0 0-12.5zM7.25 5a.75.75 0 0 1 1.5 0v2.6l1.7 1.3a.75.75 0 0 1-.9 1.2l-2-1.5a.75.75 0 0 1-.3-.6z"/>`,
  // a start date
  start: html`<rect x="2.5" y="3.5" width="11" height="10" rx="1.5"/><path d="M2.5 6.75h11M5.5 2v2.5M10.5 2v2.5"/>`,
  // a repeating task
  repeats: html`<path d="M13 8a5 5 0 1 1-1.6-3.65M13 2.5v2.75h-2.75"/>`,
  // a keep task, back when ticked off
  keep: html`<path d="M3 8a5 5 0 1 0 1.6-3.65M3 2.5v2.75h2.75"/>`,
  // skip this occurrence
  skip: html`<path d="M4 4l5.5 4L4 12zM12 4v8"/>`,
  // tasks, subtasks done
  tasks: html`<rect x="2.5" y="2.5" width="11" height="11" rx="2"/><path d="M5.25 8.25l2 2L10.75 6"/>`,
  // has a description
  description: html`<path d="M3 5h10M3 8h10M3 11h6"/>`,
  // comments, with their number
  comments: html`<path d="M2.5 3.5h11v7.5H7.5L4.75 13.5V11H2.5z"/>`,
  // done, chosen, last done
  done: html`<path d="M3.5 8.5l3 3 6-7"/>`,
  // won't do
  wontDo: html`<path d="M4 4l8 8M12 4l-8 8"/>`,
  // only its user sees it
  private: html`<rect x="3" y="7" width="10" height="7" rx="1.5"/><path d="M5.25 7V5a2.75 2.75 0 0 1 5.5 0v2"/>`,
  // a space's or a group's
  people: html`<circle cx="6" cy="5.5" r="2.25"/><path d="M1.75 13.5c0-2.4 1.9-4 4.25-4s4.25 1.6 4.25 4M10.5 3.4a2.25 2.25 0 0 1 0 4.2M12 9.8c1.4.5 2.25 1.9 2.25 3.7"/>`,
  // who follows it
  watching: html`<path d="M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8 12.1 12.5 8 12.5 1.5 8 1.5 8z"/><circle cx="8" cy="8" r="2"/>`,
  // over a limit, not saved, a clash
  warning: html`<path d="M8 2.5L14.25 13.5H1.75zM8 6.5v3.25M8 11.5h.01"/>`,
  // edit
  edit: html`<path d="M3 13l.75-3 6.75-6.75a1.4 1.4 0 0 1 2 0l.25.25a1.4 1.4 0 0 1 0 2L6 12.25z"/>`,
  // opens a menu; open
  caret: html`<path d="M4.5 6.5L8 10l3.5-3.5"/>`,
  // folded
  caretFolded: html`<path d="M6.5 4.5L10 8l-3.5 3.5"/>`,
  // more: a menu, or the rest of a bar
  dots: html`<path stroke-width="2" d="M3.5 8h.01M8 8h.01M12.5 8h.01"/>`,
};

/** The name of a sign that is drawn. @typedef {keyof typeof DRAWN} SignName */

// A caret takes the room its character took, not a whole square.
const CARET = { box: '3.5 0 9 16', width: 9 };
/** The sign name, read by a screen reader as label, hidden with ''.
 *  @type {(name: SignName, label: string) => import('./html.js').Html} */
export const named = (name, label) => {
  const { box, width } = name === 'caret' || name === 'caretFolded' ? CARET : { box: '0 0 16 16', width: 16 };
  return html`<svg class="ic" data-ic="${name}" width="${width}" height="16" viewBox="${box}" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"${attrs(label ? { role: 'img', 'aria-label': label } : { 'aria-hidden': 'true' })}>${DRAWN[name]}</svg>`;
};

/** label, a person's text, after its place's sign: 'private', 'people' or ''
 *  for none, which is known of the place and never read out of the label. A
 *  lock before "Private" isn't read as well.
 *  @param {string|undefined} sign @param {string} label */
export function placeLabel(sign, label) {
  if (sign === 'people') return html`${named('people', 'Shared')} ${label}`;
  if (sign === 'private') return html`${named('private', /^Private(\/| · | \(|$)/.test(label) ? '' : 'Private')} ${label}`;
  return html`${label}`;
}

const SIGNS = /** @type {Record<SignName, import('./html.js').Html>} */ (
  Object.fromEntries(Object.keys(DRAWN).map(name => [name, named(/** @type {SignName} */ (name), '')])));

export const ICONS = {
  ...SIGNS,
  // Characters, one-coloured, or what one types.
  important: html`!`,         // high importance
  unimportant: html`↓`,       // low importance
  close: html`×`,             // close, clear, take out
  up: html`↑`,                // the match before
  down: html`↓`,              // the match after
  before: html`‹`,            // further left, the month before
  after: html`›`,             // further right, the month after
  // Line icons.
  // folds a section of a page
  chevron: html`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 6l4 4 4-4"/></svg>`,
  // copied
  check: html`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3.5 8.5l3 3 6-7"/></svg>`,
  // a heading's link
  link: html`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6.5 9.5a3 3 0 0 0 4.2 0l2-2a3 3 0 0 0-4.2-4.2l-.8.8"/><path d="M9.5 6.5a3 3 0 0 0-4.2 0l-2 2a3 3 0 0 0 4.2 4.2l.8-.8"/></svg>`,
  // discuss this section
  bubble: html`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 3.5h11v7.5h-6l-3 2.5v-2.5h-2z"/></svg>`,
  // a task line's details
  expand: html`<svg viewBox="0 0 16 16" width="1em" height="1em" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6l4 4 4-4"/></svg>`,
};

// The formatting bar's, as the markdown editor's bar has them
// (partials/format_bar.html).
const formatIcon = (/** @type {import('./html.js').Html} */ body) => html`<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
export const FORMAT_ICONS = {
  bold: formatIcon(html`<path d="M4.5 2.5h4.25a2.75 2.75 0 0 1 0 5.5H4.5z" stroke-width="2"/><path d="M4.5 8h5a2.75 2.75 0 0 1 0 5.5h-5z" stroke-width="2"/>`),
  italic: formatIcon(html`<line x1="6.5" y1="2.5" x2="12.5" y2="2.5"/><line x1="3.5" y1="13.5" x2="9.5" y2="13.5"/><line x1="9.75" y1="2.5" x2="6.25" y2="13.5"/>`),
  strike: formatIcon(html`<path d="M10.7 2.7H6.3a2.2 2.2 0 0 0-1.6 3.7"/><path d="M9.3 8a2.7 2.7 0 0 1 0 5.3H4"/><line x1="2.5" y1="8" x2="13.5" y2="8"/>`),
  link: formatIcon(html`<path d="M6.5 9.5a3 3 0 0 0 4.2 0l2.3-2.3a3 3 0 0 0-4.2-4.2l-.9.9"/><path d="M9.5 6.5a3 3 0 0 0-4.2 0L3 8.8A3 3 0 0 0 7.2 13l.9-.9"/>`),
  bulletList: formatIcon(html`<line x1="6" y1="4" x2="14" y2="4"/><line x1="6" y1="8" x2="14" y2="8"/><line x1="6" y1="12" x2="14" y2="12"/><circle cx="2.5" cy="4" r=".6" fill="currentColor"/><circle cx="2.5" cy="8" r=".6" fill="currentColor"/><circle cx="2.5" cy="12" r=".6" fill="currentColor"/>`),
  orderedList: formatIcon(html`<line x1="6" y1="4" x2="14" y2="4"/><line x1="6" y1="8" x2="14" y2="8"/><line x1="6" y1="12" x2="14" y2="12"/><path d="M1.8 2.8 2.8 2.2v3.3"/><path d="M1.8 10.4c.3-.5 1.7-.6 1.7.4 0 .7-1.7 1.4-1.7 2.2h1.8"/>`),
  taskList: formatIcon(html`<rect x="1.5" y="2.5" width="4" height="4" rx=".8"/><path d="m2.4 4.5 1 1 1.4-2"/><rect x="1.5" y="9.5" width="4" height="4" rx=".8"/><line x1="8" y1="4.5" x2="14.5" y2="4.5"/><line x1="8" y1="11.5" x2="14.5" y2="11.5"/>`),
  table: formatIcon(html`<rect x="1.5" y="2.5" width="13" height="11" rx="1.2"/><line x1="1.5" y1="6.2" x2="14.5" y2="6.2"/><line x1="1.5" y1="9.9" x2="14.5" y2="9.9"/><line x1="8" y1="2.5" x2="8" y2="13.5"/>`),
  undo: formatIcon(html`<path d="M5.5 3 2.5 6l3 3"/><path d="M2.5 6h7a4 4 0 0 1 0 8H7"/>`),
  redo: formatIcon(html`<path d="m10.5 3 3 3-3 3"/><path d="M13.5 6h-7a4 4 0 0 0 0 8H9"/>`),
  attach: formatIcon(html`<path d="M13.5 7.5 8 13a3.5 3.5 0 0 1-5-5l5.6-5.6a2.3 2.3 0 0 1 3.3 3.3L6.3 11.3a1.2 1.2 0 0 1-1.7-1.7L9.8 4.4"/>`),
  maketask: formatIcon(html`<rect x="1.5" y="2.5" width="13" height="11" rx="2"/><line x1="8" y1="5.25" x2="8" y2="10.75"/><line x1="5.25" y1="8" x2="10.75" y2="8"/>`),
  tasklist: formatIcon(html`<rect x="1.5" y="1.5" width="13" height="13" rx="2"/><path d="m4 5 1 1 1.5-2"/><line x1="8.5" y1="5" x2="12" y2="5"/><path d="m4 10.5 1 1 1.5-2"/><line x1="8.5" y1="10.5" x2="12" y2="10.5"/>`),
};
