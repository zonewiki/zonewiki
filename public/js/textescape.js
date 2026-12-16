// ── Text written as markdown text ────────────────────────────────────────────
// What a text needs escaped so that it reads as that text in a page, no
// more: the visual editor's text writer (js/visual/nodes.js) and an
// upload's link text (js/uploads.js). No Tiptap and no imports, so the
// markdown editor loads it alone.

// Pandoc's rule as goldmark's math reads it: no space inside either $, no digit after the closing one.
export const MATH_RE = /^\$(?![\s$])(?:\\.|[^$\\\n])*?(?<![\s\\])\$(?!\d)/;
// An entity (&copy;, &#32;): an atom, so it is written as it was, not as
// the character it stands for (&nbsp; would become an invisible one).
export const ENTITY_RE = /^&(?:#\d{1,7}|#[xX][\da-fA-F]{1,6}|[A-Za-z][A-Za-z\d]{1,31});/;

export const OBJ = '￼';   // an inline node that isn't text, in a textblock's text
const PUNCT = /[!-/:-@[-`{-~]/;
const WORD = /[\p{L}\p{N}]/u;

// What the line from p (a line's start) would start as a block: the
// offset of the character to escape so it doesn't, or -1.
function lineStartEscape(text, p) {
  const end = text.indexOf('\n', p);
  const line = text.slice(p, end < 0 ? text.length : end);
  const ws = /^[ \t]*/.exec(line)[0].length;
  const rest = line.slice(ws);
  const ordered = /^(\d{1,9})[.)](?:[ \t]|$)/.exec(rest);
  if (ordered) return p + ws + ordered[1].length;
  if (/^(?:#{1,6}|[-+*]|:)(?:[ \t]|$)|^>/.test(rest)
    || /^(?:[-*_][ \t]*){3,}$/.test(rest) || /^(?:=+|-+)[ \t]*$/.test(rest)) return p + ws;
  return -1;
}

// The characters of a textblock's text to write otherwise: offset → what.
// A line starts a block only where the text starts it: not in a heading,
// not after a mark's delimiter (marked: the offsets of marked text). A
// heading's text ending in #s would end it (its closing sequence).
export function escapesOf(text, edges, { heading = false, marked = new Set() } = {}) {
  const out = new Map();
  const pairs = text.includes('[') && text.includes(']');
  const tildes = (text.match(/~/g) || []).length > 1;
  // A neighbour across a text node's edge is another node or a mark's
  // delimiter (not a space, not a letter), unless it is a line's end.
  const near = (i, d) => {
    const c = text[i + d];
    if (c === undefined || c === '\n') return ' ';
    return edges.has(d < 0 ? i : i + 1) ? OBJ : c;
  };
  for (let i = 0; i < text.length; i++) {
    const lineStart = i === 0 || text[i - 1] === '\n';
    if (lineStart && !heading && !marked.has(i + /^[ \t]*/.exec(text.slice(i))[0].length)) {
      if (/^(?: {4}|\t)/.test(text.slice(i)) && i === 0) out.set(0, '&#32;');   // not indented code
      const at = lineStartEscape(text, i);
      if (at >= 0) out.set(at, '\\' + text[at]);
    }
    if (out.has(i)) continue;
    const c = text[i], prev = near(i, -1), next = near(i, 1);
    if (c === '&') {
      if (ENTITY_RE.test(text.slice(i))) out.set(i, '&amp;');
    } else if (c === '<') {
      // What could start a tag, an autolink, a comment, a processing
      // instruction, a declaration or CDATA, or at a line's start an HTML
      // block: escaped without looking for its end (a quoted value may hold
      // a < or a >, and a cell's lines join into one).
      if (/[A-Za-z/!?]/.test(text[i + 1] ?? '')) out.set(i, '&lt;');
    } else if (c === '\\') {
      if (edges.has(i + 1) || PUNCT.test(text[i + 1])) out.set(i, '\\\\');
    } else if (c === '`') {
      out.set(i, '\\`');
    } else if (c === '*') {
      if (!(/\s/.test(prev) && /\s/.test(next))) out.set(i, '\\*');
    } else if (c === '_') {
      if (!((/\s/.test(prev) && /\s/.test(next)) || (WORD.test(prev) && WORD.test(next)))) out.set(i, '\\_');
    } else if ((c === '[' || c === ']') && pairs) {
      out.set(i, `\\${c}`);
    } else if (c === '~' && tildes) {
      out.set(i, '\\~');
    } else if (c === '$') {
      // Both ends of what would read as math ($x$), and $$.
      const m = MATH_RE.exec(text.slice(i));
      if (text[i + 1] === '$' || text[i - 1] === '$') out.set(i, '\\$');
      else if (m) { out.set(i, '\\$'); out.set(i + m[0].length - 1, '\\$'); }
    }
  }
  const closing = heading && /(?:^|[ \t])(#+)[ \t]*$/.exec(text);
  if (closing) out.set(closing.index + closing[0].indexOf('#'), '\\#');
  return out;
}

// A text as written alone in its textblock.
export function escapeText(text) {
  const plan = escapesOf(text, new Set([0, text.length]));
  let out = '';
  for (let i = 0; i < text.length; i++) out += plan.get(i) ?? text[i];
  return out;
}

// A name (a file's, an image's alt) as a link's or an image's text:
// labelText without [ ] \ or a line break (they could close it or its
// line), escapeLabel that escaped as text.
export const labelText = name => String(name).replace(/[[\]\\\r\n]/g, ' ').replace(/\s+/g, ' ').trim();
export const escapeLabel = name => escapeText(labelText(name));
