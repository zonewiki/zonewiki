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

// The drawings, on 16×16.
const DRAWN = {
  // a due date
  due: html`<circle cx="8" cy="8" r="5.5"/><path d="M8 5v3l2 1.5"/>`,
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
  // the visual editor's toolbar (its others are the formatting bar's)
  undo: html`<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5.5 3 2.5 6l3 3"/><path d="M2.5 6h7a4 4 0 0 1 0 8H7"/></svg>`,
  redo: html`<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m10.5 3 3 3-3 3"/><path d="M13.5 6h-7a4 4 0 0 0 0 8H9"/></svg>`,
  // a task line's details
  expand: html`<svg viewBox="0 0 16 16" width="1em" height="1em" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6l4 4 4-4"/></svg>`,
};
