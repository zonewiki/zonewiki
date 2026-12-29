// ── The frontmatter's form in the visual editor ─────────────────────────────
// A page's frontmatter (a blockRaw node of kind frontmatter, nodes.js) as a
// small form: its tags as chips (added, removed) and its tldr, one line
// that wraps.
// What the form writes replaces only the lines of that key; every other
// line, and the frontmatter's text around them, stays byte for byte. Read
// as go/internal/mdtext's ParseFrontmatter reads it (keys case ignored,
// `tags:` a list of `a, b`, `[a, b]` or `- item` lines, `tldr:` a value
// with the indented lines after it), and written so it reads back so.
// A form a key can't be shown in one line (two `tags:` keys, a tldr of
// paragraphs) is left to "Edit as markdown".

import { goTrim } from './blocks.js';
import { putHtml } from '../html.js';
import { ICONS } from '../icons.js';
import { composing } from '../util.js';

const ITEM_RE = /^\s*-\s+(.*?)\s*$/;
const VALUE_RE = /(?:\[[^\]]*\]|\([^)]*\)|[^,])+/g;
const BLOCK_RE = /^([>|])[+-]?\d?[+-]?$/;
const unquote = v => v.replace(/^["']+|["']+$/g, '');

// `a, b` or `[a, b]`: a comma inside [...] or (...) doesn't split.
function flowValues(value) {
  if (value.startsWith('[') && value.endsWith(']') && !value.startsWith('[[')) value = value.slice(1, -1);
  return (value.match(VALUE_RE) || []).map(v => unquote(v.trim())).filter(v => v.trim());
}

// Indentation all lines share, taken off (blank lines emptied).
function dedent(lines) {
  const indents = lines.filter(l => l.trim()).map(l => /^[ \t]*/.exec(l)[0].length);
  const margin = indents.length ? Math.min(...indents) : 0;
  return lines.map(l => (l.trim() ? l.slice(margin) : ''));
}

// A text value: `>` folded, `|` literal, else a folded plain value.
function textValue(value, more) {
  const block = BLOCK_RE.exec(value);
  if (block && block[1] === '|') return dedent(more).join('\n').replace(/^\n+|\n+$/g, '');
  const text = (block ? more : [value, ...more]).join('\n').split(/\n[ \t]*\n/)
    .map(p => p.split(/\s+/).filter(Boolean).join(' ')).filter(Boolean).join('\n');
  return block ? text : unquote(text).trim();
}

// The frontmatter's text (from --- to ---, no newline after) read:
// { lines, eol, tags, tldr, other }. tags: { start, end, values, style,
// items, key, gap } or null; tldr: { start, end, value, key, gap, header,
// indent, quote } or null; each null-or-unusual one has unusual: true.
// start/end: the lines the key takes (end after its last). other: the
// frontmatter has lines of other keys.
export function readFront(src) {
  const lines = src.split('\n');
  const eol = lines[0].endsWith('\r') ? '\r' : '';
  const plain = lines.map(l => l.replace(/\r$/, ''));
  const close = lines.length - 1;
  let key = '', tags = null, tldr = null, open = null;
  const spans = [];
  for (let i = 1; i <= close; i++) {
    const line = plain[i];
    if (open) {
      if (i < close && (/^[ \t]/.test(line) || !line.trim())) {
        if (line.trim()) { open.more.push(line); open.end = i + 1; } else open.more.push(line);
        continue;
      }
      open.more = open.more.slice(0, open.end - open.start - 1);
      open.value = textValue(open.raw, open.more);
      open = null;
    }
    if (i === close) break;
    const item = ITEM_RE.exec(line);
    if (item) {
      if (key === 'tags' && tags && !tags.second) { tags.items.push({ at: i, value: unquote(item[1]) }); tags.end = i + 1; }
      continue;
    }
    const c = line.indexOf(':');
    if (c < 0) continue;
    key = line.slice(0, c).trim().toLowerCase();
    const rest = line.slice(c + 1);
    const at = { start: i, end: i + 1, key: line.slice(0, c + 1), gap: /^[ \t]*/.exec(rest)[0] || ' ', raw: rest.trim() };
    if (key === 'tags') {
      if (tags) { tags.unusual = tags.second = true; continue; }
      tags = { ...at, items: [] };
      spans.push(tags);
    } else if (key === 'tldr') {
      if (tldr) { tldr.unusual = true; continue; }
      tldr = open = { ...at, more: [] };
      spans.push(tldr);
    }
  }
  if (tags) {
    const items = tags.items.map(it => it.value).filter(v => v.trim());
    tags.values = tags.raw ? [...flowValues(tags.raw), ...items] : items;
    if (tags.raw && tags.items.length) tags.unusual = true;
    // A line in the list that is no item (a comment, a blank line): the
    // form would lose it, so it leaves the list to markdown.
    if (plain.slice(tags.start + 1, tags.end).some(l => !ITEM_RE.test(l))) tags.unusual = true;
    tags.style = tags.items.length ? 'block' : tags.raw.startsWith('[') && tags.raw.endsWith(']') && !tags.raw.startsWith('[[') ? 'bracket' : 'plain';
  }
  if (tldr) {
    const block = BLOCK_RE.exec(tldr.raw);
    tldr.header = block ? tldr.raw : null;
    tldr.indent = (tldr.more.find(l => l.trim()) || '').match(/^[ \t]*/)[0] || '  ';
    tldr.quote = !block && /^(["']).*\1$/.test(tldr.raw) ? tldr.raw[0] : '';
    if (tldr.value.includes('\n')) tldr.unusual = true;
  }
  const inSpan = i => spans.some(s => i >= s.start && i < s.end);
  const other = plain.slice(1, close).some((l, k) => l.trim() && !inSpan(k + 1));
  return { lines, eol, tags, tldr, other };
}

// A value as a plain YAML scalar when it reads as one, else quoted (the
// reader takes quotes off a value's ends and nothing else, so a value
// with both kinds of quote is left plain).
function scalar(v, quote = '') {
  if (quote && !v.includes(quote)) return quote + v + quote;
  if (!/^[\s\-?:,[\]{}#&*!|>'"%@`]|: | #|:$|\s$/.test(v)) return v;
  if (!v.includes('"')) return `"${v}"`;
  return v.includes("'") ? v : `'${v}'`;
}

// lines with [start, end) replaced by fresh (each given the eol).
function splice(front, start, end, fresh) {
  const out = [...front.lines];
  out.splice(start, end - start, ...fresh.map(l => l + front.eol));
  return out.join('\n');
}

// The frontmatter with these tags, written in the form its tags are: a
// block list keeps its items' lines and prefix, a flow list its brackets,
// separator and each kept tag as written. No tags takes the key out; a
// new key goes after the opening ---, as `tags: a, b` (as
// mdtext.AddFrontmatterTags writes it).
// Each writer gives null for what it can't write so it reads back as the
// form had it (a tag with a quote at an end, an unpaired bracket, a key
// the form leaves to markdown).
export function writeTags(src, values) {
  const next = tagsWritten(src, values);
  return next !== null && readsBack(next) && same(readFront(next).tags?.values || [], values) ? next : null;
}

export function writeTldr(src, value) {
  value = value.replace(/\s+/g, ' ').trim();
  const next = tldrWritten(src, value);
  return next !== null && readsBack(next) && (readFront(next).tldr?.value || '') === value ? next : null;
}

const same = (a, b) => a.length === b.length && a.every((v, i) => v === b[i]);
// No line inside that Go would take for the closing --- (mdtext.frontmatterEnd).
const readsBack = src => src.split('\n').slice(1, -1).every(l => goTrim(l) !== '---');

function tagsWritten(src, values) {
  const front = readFront(src);
  const t = front.tags;
  if (t?.unusual) return null;
  if (!t) return values.length ? splice(front, 1, 1, [`tags: ${values.map(v => scalar(v)).join(', ')}`]) : src;
  if (!values.length) return splice(front, t.start, t.end, []);
  if (t.style === 'block') {
    const first = front.lines[t.items[0].at].replace(/\r$/, '');
    const prefix = /^\s*-\s+/.exec(first)[0];
    const byValue = new Map(t.items.map(it => [it.value, front.lines[it.at].replace(/\r$/, '')]));
    return splice(front, t.start, t.end, [front.lines[t.start].replace(/\r$/, ''),
      ...values.map(v => byValue.get(v) ?? prefix + scalar(v))]);
  }
  const tokens = new Map();
  const inner = t.style === 'bracket' ? t.raw.slice(1, -1) : t.raw;
  for (const tok of inner.match(VALUE_RE) || []) tokens.set(unquote(tok.trim()), tok.trim());
  const sep = /,(?! )/.test(inner) && !/, /.test(inner) ? ',' : ', ';
  const list = values.map(v => tokens.get(v) ?? scalar(v)).join(sep);
  return splice(front, t.start, t.end, [`${t.key}${t.gap}${t.style === 'bracket' ? `[${list}]` : list}`]);
}

// The frontmatter with this tldr: a block scalar (`>`, `|`) keeps its
// header and indent, a quoted value its quotes. An empty one takes the key
// out; a new one goes after the tags (or the opening ---).
function tldrWritten(src, value) {
  const front = readFront(src);
  const t = front.tldr;
  if (t?.unusual) return null;
  if (!t) {
    if (!value) return src;
    const at = front.tags ? front.tags.end : 1;
    return splice(front, at, at, [`tldr: ${scalar(value)}`]);
  }
  if (!value) return splice(front, t.start, t.end, []);
  // A block's --- on a line of its own would end the frontmatter: plain.
  const fresh = t.header && value !== '---' ? [`${t.key}${t.gap}${t.header}`, t.indent + value] : [`${t.key}${t.gap}${scalar(value, t.quote)}`];
  return splice(front, t.start, t.end, fresh);
}

// What the frontmatter holds, said on its box's line while the box is
// closed: "Properties: 2 tags, TL;DR, other keys" (each part when it has it).
export function frontSummary(src) {
  const front = readFront(src);
  const n = front.tags?.values.length || 0;
  const parts = [n && `${n} ${n === 1 ? 'tag' : 'tags'}`, front.tldr?.value && 'TL;DR', front.other && 'other keys'].filter(Boolean);
  return parts.length ? `Properties: ${parts.join(', ')}` : 'Properties';
}

// ── The form ─────────────────────────────────────────────────────────────────

function el(tag, attrs = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === 'text') e.textContent = v;
    else if (v !== null && v !== undefined && v !== false) e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...kids);
  return e;
}

// The form for src, into box: write(next) puts the frontmatter's new text
// (one undoable edit; the form is made again from it), type(next) what a
// field typed in makes of it so far, editable() says if the editor may be
// changed now.
export function frontForm(src, { write, type, editable }) {
  const front = readFront(src);
  const form = el('div', { class: 'zv-front-form' });
  const off = !editable();
  // A text the writers refuse (null) is not written: the note says so,
  // and the field keeps what was typed.
  const note = el('p', { class: 'zv-front-note', role: 'status', hidden: true });
  const writable = next => {
    note.hidden = next !== null;
    note.textContent = next === null ? 'Zonewiki can’t write this so that it reads back the same (a quote at its end, a bracket not closed): edit it as markdown.' : '';
    return next !== null;
  };
  // True when written.
  const put = (next, refocus) => {
    if (!writable(next)) return false;
    if (next !== src) write(next, refocus);
    return true;
  };
  const typed = next => type(writable(next) ? next : src);

  // Tags: chips, each with its ×, and an input that adds one on Enter or a comma.
  const tags = front.tags?.values || [];
  const tagsFixed = !!front.tags?.unusual;
  const chips = el('ul', { class: 'zv-front-tags', 'aria-label': 'Tags' });
  tags.forEach((tag, i) => {
    const rm = el('button', { type: 'button', class: 'zv-front-tag-rm', 'aria-label': `Remove tag ${tag}`, title: 'Remove',
      disabled: off || tagsFixed });
    putHtml(rm, ICONS.close);
    rm.addEventListener('click', () => put(writeTags(src, tags.filter((_, k) => k !== i))));
    chips.append(el('li', { class: 'zv-front-tag' }, el('span', { text: tag }), rm));
  });
  const add = el('input', { type: 'text', class: 'zv-front-tag-add', 'aria-label': 'Add a tag',
    placeholder: tags.length ? 'Add a tag' : 'Add tags', disabled: off || tagsFixed, autocomplete: 'off' });
  const withTyped = () => {
    const fresh = add.value.split(',').map(v => v.trim()).filter(Boolean)
      .filter((v, i, all) => all.findIndex(w => w.toLowerCase() === v.toLowerCase()) === i)
      .filter(v => !tags.some(t => t.toLowerCase() === v.toLowerCase()));
    return fresh.length ? writeTags(src, [...tags, ...fresh]) : src;
  };
  const commitTag = () => { if (put(withTyped(), '.zv-front-tag-add')) add.value = ''; };
  add.addEventListener('input', () => typed(withTyped()));
  add.addEventListener('keydown', e => {
    if (composing(e)) return;
    if (e.key === 'Enter' || e.key === ',') { e.preventDefault(); commitTag(); }
    else if (e.key === 'Backspace' && !add.value && tags.length) { e.preventDefault(); put(writeTags(src, tags.slice(0, -1)), '.zv-front-tag-add'); }
  });
  add.addEventListener('blur', () => { if (add.value.trim()) commitTag(); });
  chips.append(el('li', { class: 'zv-front-tag-new' }, add));
  form.append(el('div', { class: 'zv-front-row' }, el('span', { class: 'zv-front-label', 'aria-hidden': 'true', text: 'Tags' }), chips));

  // The tldr: a field that wraps and grows with its text, its value one
  // line (a line break put in is a space), written when it changes (Enter
  // or leaving it).
  const tldr = front.tldr?.value || '';
  const line = el('textarea', { class: 'zv-front-tldr', rows: 1, 'aria-label': 'TL;DR', placeholder: 'A one-line summary',
    disabled: off || !!front.tldr?.unusual, autocomplete: 'off' });
  line.value = tldr;
  // Where the browser can't size it to its text (field-sizing), its height
  // is set: as it is shown, as its text changes, and as its width does (a
  // window's resize, a phone turned) while it is shown.
  const sized = !!globalThis.CSS?.supports?.('field-sizing', 'content');
  const fit = () => {
    if (sized) return;
    line.style.height = 'auto';
    line.style.height = `${line.scrollHeight}px`;
  };
  if (!sized && globalThis.ResizeObserver) {
    let width = -1;
    const resized = new ResizeObserver(([entry]) => {
      if (!line.isConnected) { resized.disconnect(); return; }
      if (entry.contentRect.width === width) return;
      width = entry.contentRect.width;
      fit();
    });
    resized.observe(line);
  } else requestAnimationFrame(fit);
  const withTldr = () => (line.value.replace(/\s+/g, ' ').trim() === tldr ? src : writeTldr(src, line.value));
  const commitTldr = () => put(withTldr(), '.zv-front-tldr');
  line.addEventListener('keydown', e => {
    if (e.key === 'Enter') { e.preventDefault(); commitTldr(); }
    else if (e.key === 'Escape') { line.value = tldr; typed(src); fit(); }
  });
  line.addEventListener('input', () => {
    if (/[\r\n]/.test(line.value)) {
      const breaks = /\r\n|[\r\n]/g, at = line.value.slice(0, line.selectionEnd).replace(breaks, ' ').length;
      line.value = line.value.replace(breaks, ' ');
      line.setSelectionRange(at, at);
    }
    typed(withTldr());
    fit();
  });
  line.addEventListener('change', commitTldr);
  form.append(el('label', { class: 'zv-front-row' }, el('span', { class: 'zv-front-label', text: 'TL;DR' }), line));
  form.append(note);
  return { form, other: front.other || tagsFixed || !!front.tldr?.unusual };
}
