// ── The visual editor's block map (pure) ─────────────────────────────────────
// A page is cut into its top-level blocks, as marked's lexer reads them
// (the one @tiptap/markdown uses): each block keeps its source (raw) and
// the blank lines after it (after), so the surface (surface.js) writes an
// untouched block back byte for byte. What the editor has no node for, or
// Zonewiki reads otherwise than marked (rawKind), is a box kept as written.
// Nothing here knows Tiptap: the lexer and the parser are handed in.
import { toggleCheckboxText } from '../mdtext.js';

// CantRead: the page can't be shown in the visual editor without changing
// it (its blocks don't add up to its text, or a block makes no valid node);
// the caller keeps the markdown surface.
export class CantRead extends Error {
  constructor(why) {
    super(`The visual editor can't read this page: ${why}`);
    this.name = 'CantRead';
    this.why = why;
  }
}

// A leading frontmatter block, as mdtext.ParseFrontmatter finds it: [it, the rest].
export function splitFrontmatter(text) {
  const m = /^---[ \t]*\r?\n[\s\S]*?\r?\n---[ \t]*(?:\r?\n|$)/.exec(text);
  return m ? [m[0], text.slice(m[0].length)] : ['', text];
}

// The patterns of the embeds (go/internal/embeds, data-embed-kinds), from
// their kinds' names: alone on its line an embed is a box, inline a chip.
export function embedPatterns(kinds = []) {
  const names = kinds.map(k => k.replace(/[^\w-]/g, '')).filter(Boolean);
  const any = names.length ? `(?:${names.join('|')})` : '(?!)';
  return {
    block: new RegExp(`^\\s*\\[\\[${any}:[^\\[\\]\\n]*\\]\\]\\s*$`, 'i'),
    inline: new RegExp(`^\\[\\[(${any}):[^\\[\\]\\n]*\\]\\]`, 'i'),
    start: new RegExp(`\\[\\[${any}:`, 'i'),
  };
}

// Why a top-level token is kept as a box ('' if it isn't): a kind of block
// the editor has no node for, or one whose text Zonewiki reads otherwise
// than marked.
export function rawKind(token, embeds = embedPatterns()) {
  const raw = token.raw;
  if (token.type === 'html') return /^\s*<!--/.test(raw) ? 'comment' : 'HTML';
  if (token.type === 'def') return 'link definition';
  if (/^\s*\$\$/.test(raw)) return 'math';
  if (/^\s*\[\^[^\]]+\]:/.test(raw)) return 'footnote';
  if (token.type === 'blockquote' && /^\s*>\s*\[!\w+\]/.test(raw)) return 'callout';
  if (embeds.block.test(raw)) return 'embed';
  if (token.type === 'paragraph' && /\n:[ \t]/.test(raw)) return 'definition list';
  if (token.type === 'table' && /\[\[[^\]\n]*[^\\]\|[^\]\n]*\]\]/.test(raw) && !/\\\|/.test(raw)) return 'table';
  return '';
}

// A paragraph's lines without a blank line between them are one paragraph,
// as the page shows them: each newline of its text becomes a softBreak
// node, which shows as a space and writes the newline (nodes.js). Not in
// code, whose newlines are its text.
export function splitSoftBreaks(node) {
  if (!node || !Array.isArray(node.content) || node.type === 'codeBlock') return node;
  const content = [];
  for (const child of node.content) {
    if (child.type !== 'text' || !child.text.includes('\n')) {
      content.push(splitSoftBreaks(child));
      continue;
    }
    child.text.split('\n').forEach((text, i) => {
      if (i) content.push({ type: 'softBreak', ...(child.marks ? { marks: child.marks } : {}) });
      if (text) content.push({ ...child, text });
    });
  }
  return { ...node, content };
}

// A textblock's breaks as markdown can write them: a line break after
// another (or at its start or end) would write an empty line, which ends
// the paragraph. A soft one there is left out; a hard one after another
// is written with a backslash (a line of two spaces is an empty one).
export function tidyBreaks(node) {
  if (!node || !Array.isArray(node.content) || node.type === 'codeBlock') return node;
  const isBreak = n => n && (n.type === 'softBreak' || n.type === 'hardBreak');
  const content = [];
  node.content.forEach((child, i) => {
    const before = content[content.length - 1];
    if (child.type === 'softBreak' && (!before || isBreak(before) || i === node.content.length - 1)) return;
    if (child.type === 'hardBreak' && isBreak(before)) child = { ...child, attrs: { ...child.attrs, delim: '\\' } };
    content.push(tidyBreaks(child));
  });
  return { ...node, content };
}

// A list with a blank line before one of its items (Tiptap's list token
// doesn't say).
function looseList(raw) {
  const lead = /^[ \t]*/.exec(raw)[0];
  return new RegExp(`\\n[ \\t]*\\n${lead}(?:[-*+]|\\d{1,9}[.)])[ \\t]`).test(raw);
}

// The blocks of a text: { head, blocks }, head the blank lines before the
// first block, each block { raw, after, kind, content } (content: its
// top-level nodes as JSON). lex(text) gives marked's tokens, parse(token)
// a token's nodes. Throws CantRead when the blocks don't add up.
export function readBlocks(text, { lex, parse, embeds = embedPatterns() }) {
  const [front, body] = splitFrontmatter(text);
  const tokens = lex(body);
  if (tokens.map(t => t.raw).join('') !== body) throw new CantRead('its blocks do not add up to its text');
  let head = '';
  const blocks = [];
  if (front) {
    const src = front.replace(/\r?\n$/, '');
    blocks.push({ raw: src, after: front.slice(src.length), kind: 'frontmatter',
      content: [{ type: 'blockRaw', attrs: { src, kind: 'frontmatter' } }] });
  }
  // Blank lines go after the block before (a task list's token takes
  // those before it too).
  const blank = s => {
    if (blocks.length) blocks[blocks.length - 1].after += s;
    else head += s;
  };
  for (const token of tokens) {
    if (token.type === 'space') {
      blank(token.raw);
      continue;
    }
    const before = /^\n*/.exec(token.raw)[0];
    blank(before);
    const after = /\n*$/.exec(token.raw.slice(before.length))[0];
    const raw = token.raw.slice(before.length, token.raw.length - after.length);
    let kind = rawKind(token, embeds);
    let content = kind ? [] : parse(token).map(splitSoftBreaks);
    if (!content.length) {
      kind = kind || `${token.type} (no node)`;
      content = [{ type: 'blockRaw', attrs: { src: raw, kind } }];
    }
    // A loose list (a blank line between its items) is written loose.
    if (token.type === 'list' && looseList(raw) && content[0].type !== 'blockRaw') content[0].attrs = { ...content[0].attrs, loose: true };
    blocks.push({ raw, after, kind: kind || token.type, content });
  }
  return { head, blocks };
}

// ── Line keeping ─────────────────────────────────────────────────────────────
// An edited block's lines, where the serializer wrote as many as there
// were: a line that says what its source said (a table's row without the
// padding, a list item with another marker or indent) keeps its source,
// an item keeps its marker (another one would start a new list), and a
// ticked or unticked checkbox records when, as the server does
// (toggleCheckboxText).

const ITEM_RE = /^([ \t]*(?:[-*+]|\d{1,9}[.)])[ \t]+)(.*)$/;
const CHECK_RE = /^([ \t]*[-*+][ \t]+\[)([ xX])(\][ \t]+.*)$/;
const STAMP_RE = /[ \t]*<!--(?:t:\S+(?:\s+d:\S+)?|d:\S+)-->/g;

const cellsOf = row => row.trim().slice(1, -1).split(/(?<!\\)\|/).map(c => c.trim());

// A line as it reads: table padding and list markers left out, a hard
// break at its end (two spaces) kept.
function sameLine(line) {
  const hard = /\S {2,}$/.test(line) ? '  ' : '';
  let t = line.trim();
  if (/^\|.*\|$/.test(t)) {
    t = '|' + cellsOf(t).map(c => (/^:?-+:?$/.test(c) ? c.replace(/-+/, '-') : c)).join('|') + '|';
  }
  const m = ITEM_RE.exec(t);
  if (m) t = (/\d/.test(m[1]) ? '1.' : '-') + ' ' + m[2];
  return t.replace(/\s+/g, ' ') + hard;
}

// What pairs a line with its old one: it reads the same, but for its
// checkbox (a ticked line still pairs, so toggled records when).
const pairKey = line => sameLine(line).replace(/^- \[[ xX]\] /, '- [ ] ');

// Each item line's nesting level among the block's items (0, 1, …), by
// the rank of its indent: a list nested by four spaces is level 1 as one
// nested by two.
function itemLevels(lines) {
  const leads = [...new Set(lines.map(l => ITEM_RE.exec(l)).filter(Boolean)
    .map(m => /^[ \t]*/.exec(m[1])[0].length))].sort((a, b) => a - b);
  return lines.map(l => { const m = ITEM_RE.exec(l); return m ? leads.indexOf(/^[ \t]*/.exec(m[1])[0].length) : -1; });
}

// A checkbox ticked or unticked, the rest the same: the old line, with
// when it was ticked recorded (or taken out).
function toggled(old, line) {
  const a = CHECK_RE.exec(old), b = CHECK_RE.exec(line);
  if (!a || !b || (a[2] === ' ') === (b[2] === ' ')) return null;
  const text = t => sameLine(t.replace(STAMP_RE, ''));
  if (text(a[3]) !== text(b[3])) return null;
  return toggleCheckboxText(old, a[1].length);
}

function keepLine(old, line, levelOld, levelNew) {
  if (line === old) return line;
  const flip = toggled(old, line);
  if (flip !== null) return flip;
  const a = ITEM_RE.exec(old), b = ITEM_RE.exec(line);
  const sameItem = a && b && levelOld === levelNew && /\d/.test(a[1]) === /\d/.test(b[1]);
  if (sameLine(line) === sameLine(old) && (!a === !b) && (!a || sameItem)) return old;
  if (sameItem) return a[1] + b[2];
  // A table's row without Tiptap's padding, as the pages write it.
  if (/^\s*\|.*\|\s*$/.test(line)) {
    return /^\s*/.exec(line)[0] + '|' + cellsOf(line).map(c => (c ? ` ${c} ` : ' ')).join('|') + '|';
  }
  return line;
}

// The pairs of lines (old index, new index) that read the same, in order:
// a longest common subsequence of their sameLine, so a line added or taken
// out leaves the others paired. Too long a block pairs none.
function pairLines(was, now) {
  if (was.length * now.length > 250000) return [];
  const a = was.map(pairKey), b = now.map(pairKey);
  const len = Array.from({ length: a.length + 1 }, () => new Uint16Array(b.length + 1));
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) len[i][j] = a[i] === b[j] ? len[i + 1][j + 1] + 1 : Math.max(len[i + 1][j], len[i][j + 1]);
  }
  const pairs = [];
  for (let i = 0, j = 0; i < a.length && j < b.length;) {
    if (a[i] === b[j]) pairs.push([i++, j++]);
    else if (len[i + 1][j] >= len[i][j + 1]) i++;
    else j++;
  }
  return pairs;
}

// The serializer's md for a block whose source was raw, its lines kept
// where they say the same. Between two such lines, as many old lines as
// new are taken as each other's (an edited line keeps its item marker).
export function keepLines(raw, md) {
  const was = raw.split('\n'), now = md.split('\n');
  const lvOld = itemLevels(was), lvNew = itemLevels(now);
  const out = [...now], kept = new Set();
  // kept: the item lines whose marker is their source's.
  const keep = (i, j) => {
    out[j] = keepLine(was[i], now[j], lvOld[i], lvNew[j]);
    if (ITEM_RE.exec(out[j])?.[1] === ITEM_RE.exec(was[i])?.[1]) kept.add(j);
  };
  let i0 = 0, j0 = 0;
  for (const [i, j] of [...pairLines(was, now), [was.length, now.length]]) {
    if (i - i0 === j - j0) for (let k = 0; k < i - i0; k++) keep(i0 + k, j0 + k);
    if (i < was.length) keep(i, j);
    i0 = i + 1; j0 = j + 1;
  }
  return markersKept(out, kept, lvNew).join('\n');
}

// An item written anew (added, or moved to another level) with its list's
// marker: the serializer writes - and 1., which in a list of * or 1) would
// start a list of its own. The marker
// is that of the nearest kept item of its level and kind, above it or else
// below, in the same list (no item of a lower level between them).
function markersKept(lines, kept, levels) {
  const ordered = m => /\d/.test(m[1]);
  const donor = (j, step) => {
    const m = ITEM_RE.exec(lines[j]);
    for (let k = j + step; k >= 0 && k < lines.length; k += step) {
      if (levels[k] < 0) continue;
      if (levels[k] < levels[j]) return null;
      const d = ITEM_RE.exec(lines[k]);
      if (levels[k] === levels[j] && kept.has(k) && ordered(d) === ordered(m)) return d;
    }
    return null;
  };
  return lines.map((line, j) => {
    const m = kept.has(j) ? null : ITEM_RE.exec(line);
    const d = m && (donor(j, -1) || donor(j, 1));
    if (!d) return line;
    const mark = ordered(m) ? m[1].replace(/[.)]/, /[.)]/.exec(d[1])[0]) : m[1].replace(/[-*+]/, /[-*+]/.exec(d[1])[0]);
    return mark + m[2];
  });
}
