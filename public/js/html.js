// @ts-check
// HTML for the browser built as text, escaped by default: html`<b>${name}</b>`
// escapes every value it is handed; trusted() marks HTML the server made
// safe (rendered markdown, hljs's or mermaid's output), and each call says
// beside it who did; putHtml is the one setter of innerHTML.
// Rules and reasons: HTML in the browser is escaped by default in docs/spec/security.md.

const MADE = Symbol('html');

/** HTML that is safe to insert: made by html`` or trusted(), never by hand. */
export class Html {
  #text;
  /** @param {symbol} token @param {string} text */
  constructor(token, text) {
    if (token !== MADE) throw new TypeError('Html is made by html`` or trusted()');
    this.#text = text;
  }
  toString() { return this.#text; }
}

/** @typedef {string|number|Html|null|undefined|false|readonly HtmlValue[]} HtmlValue */

// A link to anything but the web, mail or this wiki (javascript:, data:, …)
// is not one: such a href or src becomes '#'.
export const SAFE_HREF_RE = /^(?:https?:|mailto:|\/|#|(?![a-z][a-z0-9+.-]*:))/i;
const URL_ATTRS = new Set(['href', 'src', 'action', 'formaction']);
// What a browser drops from a URL before reading its scheme.
const safeUrl = (/** @type {string} */ url) => SAFE_HREF_RE.test(url.replace(/[\t\n\r]/g, '').replace(/^[\x00-\x20]+/, ''));

/** @param {string} s */
const escape = s => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
  .replace(/"/g, '&quot;').replace(/'/g, '&#39;');

// Where a hole stands in the markup, read from the template's fixed text.
const TEXT = 0, TAG_NAME = 1, IN_TAG = 2, ATTR_NAME = 3, AFTER_NAME = 4, BEFORE_VALUE = 5,
  UNQUOTED = 6, QUOTED = 7, RAW = 8, COMMENT = 9;

class Scan {
  state = TEXT;
  tag = '';         // the tag's name, lower case
  closing = false;  // </tag
  attr = '';        // the attribute's name, lower case
  quote = '';       // the quoted value's quote
  value = '';       // the quoted value so far, unescaped (for URL attributes)
  rest = '';        // what is left of the fixed text to read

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
        case RAW: {
          const end = s.toLowerCase().indexOf('</' + this.tag, i);
          if (end < 0) return;
          this.state = TAG_NAME; this.closing = true; this.tag = '';
          i = end + 2; continue;
        }
        case TAG_NAME:
          if (/[\s/]/.test(c)) this.state = IN_TAG;
          else if (c === '>') this.endTag();
          else this.tag += c.toLowerCase();
          break;
        case IN_TAG:
        case AFTER_NAME:
          if (c === '>') this.endTag();
          else if (c === '=' && this.state === AFTER_NAME) this.state = BEFORE_VALUE;
          else if (!/[\s/]/.test(c)) { this.state = ATTR_NAME; this.attr = c.toLowerCase(); }
          break;
        case ATTR_NAME:
          if (c === '=') this.state = BEFORE_VALUE;
          else if (c === '>') this.endTag();
          else if (/[\s/]/.test(c)) this.state = AFTER_NAME;
          else this.attr += c.toLowerCase();
          break;
        case BEFORE_VALUE:
          if (c === '"' || c === "'") { this.state = QUOTED; this.quote = c; this.value = ''; }
          else if (c === '>') this.endTag();
          else if (!/\s/.test(c)) this.state = UNQUOTED;
          break;
        case UNQUOTED:
          if (/\s/.test(c)) this.state = IN_TAG;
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
    this.state = !this.closing && (this.tag === 'script' || this.tag === 'style') ? RAW : TEXT;
  }

  /** The text a hole's value stands for here. @param {HtmlValue} v @returns {string} */
  put(v) {
    if (v === null || v === undefined || v === false) return '';
    if (Array.isArray(v)) return v.map(item => this.put(item)).join('');
    if (!(v instanceof Html) && typeof v !== 'string' && typeof v !== 'number') {
      throw new TypeError(`html\`\`: a ${typeof v === 'boolean' ? 'true' : typeof v} is not text`);
    }
    switch (this.state) {
      case UNQUOTED: case BEFORE_VALUE:
        throw new Error('html``: a value in an unquoted attribute value; write the quotes');
      case RAW: case COMMENT:
        throw new Error(`html\`\`: a value inside <${this.state === RAW ? this.tag : '!--'}>, where escaping means nothing`);
      case TAG_NAME: case IN_TAG: case ATTR_NAME: case AFTER_NAME:
        if (v instanceof Html || v === '') return String(v);
        throw new Error('html``: text in tag position; put attributes in with html`` or trusted()');
    }
    if (v instanceof Html) {
      if (this.state === QUOTED) this.value += String(v);
      return String(v);
    }
    let s = String(v);
    if (this.state === QUOTED && URL_ATTRS.has(this.attr) && !safeUrl(this.value + s)) s = '#';
    if (this.state === QUOTED) this.value += s;
    return escape(s);
  }
}

/** html`<b>${name}</b>`: every value escaped; an Html goes in as it is; an
 *  array is joined; null, undefined and false are nothing. Refuses (throws)
 *  a value in an unquoted attribute value, text in tag position, a value in
 *  script, style or a comment, true or an object, and a template that ends
 *  inside a tag, script, style or comment. A plain-text href,
 *  src, action or formaction that isn't the web, mail or this wiki becomes '#'.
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
  return new Html(MADE, out);
}

/** Server HTML meant as HTML (rendered markdown, an excerpt, hljs's or
 *  mermaid's output). Say beside the call who sanitized it.
 *  @param {string} text @returns {Html} */
export function trusted(text) { return new Html(MADE, String(text)); }

/** The one setter: el.innerHTML from an Html, never from a string.
 *  @param {{innerHTML: string}} el @param {Html} h */
export function putHtml(el, h) {
  if (!(h instanceof Html)) throw new TypeError('putHtml takes html`` or trusted(), not a string');
  el.innerHTML = String(h);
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
