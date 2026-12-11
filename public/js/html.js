// @ts-check
// HTML for the browser built as text, escaped by default: html`<b>${name}</b>`
// escapes every value it is handed; trusted() marks HTML the server made
// safe (rendered markdown, hljs's or mermaid's output), and each call says
// beside it who did; putHtml is the one setter of innerHTML.
// Rules and reasons: HTML in the browser is escaped by default in docs/spec/security.md.

const MADE = Symbol('html');

// A trusted() part's place in an html``'s text, filled by putHtml with the
// part parsed on its own: what the part leaves open (a tag, an attribute,
// a comment) can't take in the template around it.
let lastPart = 0;
const placeholder = (/** @type {string} */ id) => `<template data-trusted="${id}"></template>`;

/** @type {(h: Html) => {text: string, parts: Map<string, string>, lone: boolean}} */
let partsOf;

/** HTML that is safe to insert: made by html`` or trusted(), never by hand.
 *  Its text holds a placeholder for each trusted() part, kept beside it. */
export class Html {
  #text;
  #parts;
  #lone;
  /** @param {symbol} token @param {string} text
   *  @param {Map<string, string>} parts the trusted() texts by placeholder id
   *  @param {boolean} [lone] made by trusted(), the one part alone */
  constructor(token, text, parts, lone = false) {
    if (token !== MADE) throw new TypeError('Html is made by html`` or trusted()');
    this.#text = text;
    this.#parts = parts;
    this.#lone = lone;
  }
  static { partsOf = h => ({ text: h.#text, parts: h.#parts, lone: h.#lone }); }
  /** The HTML as text, for one without trusted() parts: with them, it
   *  would be placeholders, not the HTML. */
  toString() {
    if (this.#parts.size) throw new TypeError('An Html with trusted() in it goes in with putHtml or htmlNodes, not as text');
    return this.#text;
  }
}

/** Attributes a tag has only sometimes, made by attrs(): the one thing
 *  html`` takes in tag position. */
export class Attrs {
  #text;
  /** @param {symbol} token @param {string} text */
  constructor(token, text) {
    if (token !== MADE) throw new TypeError('Attrs are made by attrs()');
    this.#text = text;
  }
  toString() { return this.#text; }
}

/** @typedef {string|number|Html|Attrs|null|undefined|false|readonly HtmlValue[]} HtmlValue */

// A link to anything but the web, mail or this wiki (javascript:, data:, …)
// is not one: such a href, src, … becomes '#'.
export const SAFE_HREF_RE = /^(?:https?:|mailto:|\/|#|(?![a-z][a-z0-9+.-]*:))/i;
const URL_ATTRS = new Set(['href', 'src', 'action', 'formaction', 'xlink:href', 'data']);
// What a browser drops from a URL before reading its scheme.
const safeUrl = (/** @type {string} */ url) => SAFE_HREF_RE.test(url.replace(/[\t\n\r]/g, '').replace(/^[\x00-\x20]+/, ''));
// Whether `value` is safe in the attribute `name` (lower case): a URL
// attribute's link, each of a srcset's (its entries' first words).
const safeIn = (/** @type {string} */ name, /** @type {string} */ value) => name === 'srcset'
  ? value.split(',').every(entry => safeUrl(entry.trim().split(/\s+/)[0]))
  : !URL_ATTRS.has(name) || safeUrl(value);
// Attributes whose value is script, CSS or a document: entities don't make
// a value safe there, so html`` and attrs() put none in.
const UNESCAPABLE = (/** @type {string} */ name) => /^on/.test(name) || name === 'style' || name === 'srcdoc';

// The browser's spaces in a tag: \s would take NBSP and others for one.
const SPACE = /[\t\n\f\r ]/;

/** @param {string} s */
const escape = s => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
  .replace(/"/g, '&quot;').replace(/'/g, '&#39;');

// Where a hole stands in the markup, read from the template's fixed text.
const TEXT = 0, TAG_NAME = 1, IN_TAG = 2, ATTR_NAME = 3, AFTER_NAME = 4, BEFORE_VALUE = 5,
  UNQUOTED = 6, QUOTED = 7, RAW = 8, COMMENT = 9, RCDATA = 10;

class Scan {
  state = TEXT;
  tag = '';         // the tag's name, lower case
  closing = false;  // </tag
  attr = '';        // the attribute's name, lower case
  quote = '';       // the quoted value's quote
  value = '';       // the quoted value so far, unescaped (for URL attributes)
  rest = '';        // what is left of the fixed text to read
  /** @type {Map<string, string>} */
  parts = new Map(); // the trusted() parts put in, by placeholder id

  /** Read a piece of fixed text. @param {string} s */
  read(s) {
    let i = 0;
    while (i < s.length) {
      const c = s[i];
      switch (this.state) {
        case TEXT:
          if (s.startsWith('<!--', i)) { this.state = COMMENT; i += 4; continue; }
          // A '<' right before a hole starts a tag too: <${name}> is refused.
          if (c === '<' && (i + 1 === s.length || /[a-zA-Z/]/.test(s[i + 1]))) {
            this.closing = s[i + 1] === '/';
            this.state = TAG_NAME; this.tag = '';
            i += this.closing ? 2 : 1; continue;
          }
          break;
        case COMMENT:
          if (s.startsWith('-->', i)) { this.state = TEXT; i += 3; continue; }
          break;
        case RAW: case RCDATA: {
          // Only </style followed by a space, / or > ends it: </stylex is text.
          let end = i - 1;
          do end = s.toLowerCase().indexOf('</' + this.tag, end + 1);
          while (end >= 0 && !/^[\t\n\f\r />]/.test(s.slice(end + 2 + this.tag.length, end + 3 + this.tag.length)));
          if (end < 0) return;
          this.state = TAG_NAME; this.closing = true; this.tag = '';
          i = end + 2; continue;
        }
        case TAG_NAME:
          if (SPACE.test(c) || c === '/') this.state = IN_TAG;
          else if (c === '>') this.endTag();
          else this.tag += c.toLowerCase();
          break;
        case IN_TAG:
        case AFTER_NAME:
          if (c === '>') this.endTag();
          else if (c === '=' && this.state === AFTER_NAME) this.state = BEFORE_VALUE;
          // A '/' ends a name: in <a href/="x"> the browser starts a new one at '='.
          else if (c === '/') this.state = IN_TAG;
          else if (!SPACE.test(c)) { this.state = ATTR_NAME; this.attr = c.toLowerCase(); }
          break;
        case ATTR_NAME:
          if (c === '=') this.state = BEFORE_VALUE;
          else if (c === '>') this.endTag();
          else if (c === '/') this.state = IN_TAG;
          else if (SPACE.test(c)) this.state = AFTER_NAME;
          else this.attr += c.toLowerCase();
          break;
        case BEFORE_VALUE:
          if (c === '"' || c === "'") { this.state = QUOTED; this.quote = c; this.value = ''; }
          else if (c === '>') this.endTag();
          else if (!SPACE.test(c)) this.state = UNQUOTED;
          break;
        case UNQUOTED:
          if (SPACE.test(c)) this.state = IN_TAG;
          else if (c === '>') this.endTag();
          break;
        case QUOTED:
          if (c === this.quote) this.state = IN_TAG;
          else this.value += c;
          break;
      }
      i++;
    }
  }

  endTag() {
    this.state = this.closing ? TEXT
      : this.tag === 'script' || this.tag === 'style' ? RAW
      : this.tag === 'textarea' || this.tag === 'title' ? RCDATA : TEXT;
  }

  /** The text a hole's value stands for here. @param {HtmlValue} v @returns {string} */
  put(v) {
    if (v === null || v === undefined || v === false) return '';
    if (Array.isArray(v)) return v.map(item => this.put(item)).join('');
    if (!(v instanceof Html) && !(v instanceof Attrs) && typeof v !== 'string' && typeof v !== 'number') {
      throw new TypeError(`html\`\`: a ${typeof v === 'boolean' ? 'true' : typeof v} is not text`);
    }
    // Only a plain value goes into an attribute value: an Html's quotes
    // would end it, and its link would go unchecked.
    if (this.state === QUOTED && (v instanceof Html || v instanceof Attrs)) {
      throw new Error('html``: an html, trusted() or attrs() in an attribute value; put a plain value there');
    }
    const inTag = [TAG_NAME, IN_TAG, ATTR_NAME, AFTER_NAME].includes(this.state);
    if (v instanceof Attrs && !inTag) throw new Error('html``: attrs() only in tag position');
    switch (this.state) {
      case UNQUOTED: case BEFORE_VALUE:
        throw new Error('html``: a value in an unquoted attribute value; write the quotes');
      case RAW: case COMMENT:
        throw new Error(`html\`\`: a value inside <${this.state === RAW ? this.tag : '!--'}>, where escaping means nothing`);
      case TAG_NAME: case IN_TAG: case ATTR_NAME: case AFTER_NAME:
        // Not an Html either: it was made reading ` href="${x}"` as text,
        // so its link was never checked.
        if (v === '') return '';
        if (v instanceof Attrs) {
          // What follows a non-empty one starts a new attribute, as the
          // browser reads it after a closing quote; an empty one joins
          // its two sides (<scr${attrs({})}ipt> is a script).
          if (String(v)) this.state = IN_TAG;
          return String(v);
        }
        throw new Error('html``: text or html in tag position; put attributes in with attrs()');
    }
    if (this.state === RCDATA) {
      // Text only: an html's placeholders would be text, not filled.
      if (v instanceof Html) throw new Error(`html\`\`: an html or trusted() inside <${this.tag}>, which holds text only`);
      return escape(String(v));
    }
    if (this.state === TEXT) {
      if (!(v instanceof Html)) return escape(String(v));
      const { text, parts } = partsOf(v);
      for (const [id, part] of parts) this.parts.set(id, part);
      return text;
    }
    // In a quoted attribute value.
    if (UNESCAPABLE(this.attr)) {
      throw new Error(`html\`\`: a value inside the ${this.attr} attribute, where escaping means nothing`);
    }
    let s = String(v);
    if (!safeIn(this.attr, this.value + s)) s = '#';
    this.value += s;
    return escape(s);
  }
}

/** html`<b>${name}</b>`: every value escaped; an Html goes in as it is (in text); an
 *  array is joined; null, undefined and false are nothing. Refuses (throws)
 *  a value in an unquoted attribute value, text in tag position, a value in
 *  script, style or a comment, true or an object, and a template that ends
 *  inside a tag, script, style or comment. In tag position only attrs()
 *  (or '') goes in; in an attribute value only a plain value, and none in
 *  an on…, style or srcdoc attribute. A
 *  plain-text href, src, action, formaction, xlink:href, data or srcset
 *  link that isn't the web, mail or this wiki becomes '#'.
 *  A trusted() goes in as a placeholder that putHtml fills with it parsed
 *  on its own; none in <textarea> or <title>, which hold text only.
 *  @param {TemplateStringsArray} strings @param {...HtmlValue} values @returns {Html} */
export function html(strings, ...values) {
  const scan = new Scan();
  let out = strings[0];
  scan.read(strings[0]);
  for (let i = 0; i < values.length; i++) {
    out += scan.put(values[i]) + strings[i + 1];
    scan.read(strings[i + 1]);
  }
  // Put into another html``, its end would be read as text, and that one's
  // holes with it: html`${html`<b title=`}${x}>` would let x in unquoted.
  if (scan.state !== TEXT) throw new Error('html``: it ends inside a tag, a script, a style or a comment');
  return new Html(MADE, out, scan.parts);
}

/** attrs({disabled: off, title: name}): the attributes a tag has only
 *  sometimes, for tag position in html``. Each value escaped, a link
 *  checked as html`` does; true is a bare attribute, false, null and
 *  undefined leave it out. Refuses (throws) a name that isn't
 *  [a-zA-Z][a-zA-Z0-9:-]*, on…, style and srcdoc, and a value that isn't text.
 *  @param {Record<string, string|number|boolean|null|undefined>} map @returns {Attrs} */
export function attrs(map) {
  let out = '';
  for (const [name, v] of Object.entries(map)) {
    const lower = name.toLowerCase();
    if (!/^[a-zA-Z][a-zA-Z0-9:-]*$/.test(name) || UNESCAPABLE(lower)) {
      throw new Error(`attrs(): the attribute name ${JSON.stringify(name)} is refused`);
    }
    if (v === null || v === undefined || v === false) continue;
    if (v === true) { out += ` ${name}`; continue; }
    if (typeof v !== 'string' && typeof v !== 'number') throw new TypeError(`attrs(): ${name}'s ${typeof v} is not text`);
    const s = String(v);
    out += ` ${name}="${escape(safeIn(lower, s) ? s : '#')}"`;
  }
  return new Attrs(MADE, out);
}

/** Server HTML meant as HTML (rendered markdown, an excerpt, hljs's or
 *  mermaid's output). Say beside the call who sanitized it.
 *  @param {string} text @returns {Html} */
export function trusted(text) {
  const id = String(++lastPart);
  return new Html(MADE, placeholder(id), new Map([[id, String(text)]]), true);
}

/** The one setter: el.innerHTML from an Html, never from a string. The
 *  placeholders found in that parse, collected first, then each get the
 *  nodes of their trusted() part, parsed on its own (a placeholder in a
 *  part is never filled); throws if one is never found. A trusted()
 *  alone is a plain innerHTML.
 *  @param {Element} el @param {Html} h */
export function putHtml(el, h) {
  if (!(h instanceof Html)) throw new TypeError('putHtml takes html`` or trusted(), not a string');
  const { text, parts, lone } = partsOf(h);
  if (lone) { el.innerHTML = [...parts.values()][0]; return; }
  el.innerHTML = text;
  if (!parts.size) return;
  const unfilled = new Set(parts.keys());
  for (const holder of [...el.querySelectorAll('template[data-trusted]')]) {
    const id = holder.getAttribute('data-trusted') ?? '';
    const part = parts.get(id);
    if (part === undefined) continue;
    const own = document.createElement('template');
    own.innerHTML = part;
    holder.replaceWith(own.content);
    unfilled.delete(id);
  }
  // In <xmp>, <noscript>, <iframe>, … the placeholder is text, in a
  // <template> inert: its part would be dropped without a word.
  if (unfilled.size) throw new Error('putHtml: a trusted() inside an element that holds text only or a <template>');
}

/** The nodes of an Html, to append, insert or replace with. Parsed in a
 *  <div> as innerHTML would, so a script in it runs no more than there.
 *  @param {Html} h @returns {DocumentFragment} */
export function htmlNodes(h) {
  const holder = document.createElement('div');
  putHtml(holder, h);
  const nodes = document.createDocumentFragment();
  nodes.append(...holder.childNodes);
  return nodes;
}
