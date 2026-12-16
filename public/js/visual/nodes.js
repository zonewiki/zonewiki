// ── The visual editor's nodes ────────────────────────────────────────────────
// Tiptap's StarterKit, with what Zonewiki's pages need written as they
// were: the wikilink ([[page]], [[page|Label]], [[page#Section]]) is a node
// of its own; every other piece of syntax that marked would read wrongly
// or the serializer would escape (math, a footnote mark, an embed or task
// reference, inline HTML and comments, a sized image, an autolink) is an
// inline atom keeping its source; a top-level block the editor has no node
// for is a box keeping its source (blocks.js decides which). Emphasis,
// hard breaks, reference links and code fences keep how they were written
// in attributes, and a paragraph's line breaks are softBreak nodes.
import { CodeBlock, Extension, ListItem, Node, StarterKit, TaskItem, TaskList, TableKit, mergeAttributes }
  from '../../vendor/tiptap/tiptap.js';
import { wikilinkHref } from '../mdtext.js';
import { embedPatterns } from './blocks.js';

// A wikilink's | inside a table's cell must be written \| (GFM splits the
// row at it first): the serializer writes this mark, the surface turns it
// into \| in a table and | elsewhere.
export const WIKILINK_PIPE = '\uE010';

// A block's number (attribute blk) is kept on every block node (the
// surface reads it on the top-level ones); a list says if it is loose.
const INLINE_NODES = new Set(['doc', 'text', 'hardBreak', 'wikilink', 'inlineRaw', 'autolink', 'softBreak']);

const BlockId = Extension.create({
  name: 'blockId',
  addGlobalAttributes() {
    const types = this.extensions.filter(e => e.type === 'node' && !INLINE_NODES.has(e.name)).map(e => e.name);
    return [{ types, attributes: { blk: { default: null, rendered: false, keepOnSplit: false } } },
      { types: ['bulletList', 'orderedList', 'taskList'], attributes: { loose: { default: false, rendered: false } } }];
  },
});

// ── Inline atoms ─────────────────────────────────────────────────────────────

function wikilinkNode(embeds) {
  return Node.create({
    name: 'wikilink',
    group: 'inline',
    inline: true,
    atom: true,
    selectable: true,
    addAttributes() { return { inner: { default: '' } }; },
    parseHTML() { return [{ tag: 'a[data-wikilink]', getAttrs: el => ({ inner: el.getAttribute('data-wikilink') }) }]; },
    renderHTML({ node, HTMLAttributes }) {
      const { href, label } = wikilinkHref(node.attrs.inner);
      return ['a', mergeAttributes(HTMLAttributes, { href, class: 'wikilink zv-chip', 'data-wikilink': node.attrs.inner,
        contenteditable: 'false' }), label];
    },
    renderText: ({ node }) => `[[${node.attrs.inner}]]`,
    markdownTokenName: 'wikilink',
    markdownTokenizer: {
      name: 'wikilink',
      level: 'inline',
      start: src => src.indexOf('[['),
      tokenize(src) {
        const m = /^\[\[([^[\]\n]+)\]\]/.exec(src);
        if (!m || embeds.inline.test(m[0])) return undefined;
        // In a table's cell marked has already turned \| into |.
        return { type: 'wikilink', raw: m[0], inner: m[1].replace(/\\\|/g, '|') };
      },
    },
    parseMarkdown: token => ({ type: 'wikilink', attrs: { inner: token.inner } }),
    renderMarkdown: node => `[[${node.attrs.inner.replace(/\|/g, WIKILINK_PIPE)}]]`,
  });
}

// Inline syntax kept as written. Order matters: an embed before a
// wikilink would be, a comment before any tag.
function inlineRawKinds(embeds) {
  return [
    { kind: 'embed', re: embeds.inline },
    { kind: 'footnote', re: /^\[\^[^\]\s]+\]/ },
    { kind: 'image', re: /^!\[[^\]\n]*\]\([^)\n]*\)/ },
    { kind: 'comment', re: /^<!--[\s\S]*?-->/ },
    { kind: 'html', re: /^<\/?[A-Za-z][A-Za-z0-9-]*(?:\s+[^<>]*)?\/?>/ },
    // Pandoc's rule as goldmark's math reads it: no space inside either $, no digit after the closing one.
    { kind: 'math', re: /^\$(?![\s$])(?:\\.|[^$\\\n])*?(?<![\s\\])\$(?!\d)/ },
  ];
}

function rawChipText(kind, src) {
  if (kind === 'comment') {
    const d = src.match(/d:(\d{4}-\d\d-\d\d)/);
    return d ? `✓ ${d[1]}` : '<!-- -->';
  }
  return src;
}

function inlineRawNode(embeds) {
  const kinds = inlineRawKinds(embeds);
  const start = new RegExp(`${embeds.start.source}|\\[\\^|!\\[|<!--|<\\/?[A-Za-z]|\\$`, 'i');
  return Node.create({
    name: 'inlineRaw',
    group: 'inline',
    inline: true,
    atom: true,
    addAttributes() { return { src: { default: '' }, kind: { default: 'html' } }; },
    parseHTML() {
      return [{ tag: 'span[data-zv-raw]', getAttrs: el => ({ src: el.getAttribute('data-zv-raw'), kind: el.getAttribute('data-kind') }) }];
    },
    renderHTML({ node }) {
      return ['span', { class: `zv-chip zv-raw zv-raw-${node.attrs.kind}`, 'data-zv-raw': node.attrs.src,
        'data-kind': node.attrs.kind, title: node.attrs.src, contenteditable: 'false' }, rawChipText(node.attrs.kind, node.attrs.src)];
    },
    renderText: ({ node }) => node.attrs.src,
    markdownTokenName: 'inlineRaw',
    markdownTokenizer: {
      name: 'inlineRaw',
      level: 'inline',
      start: src => { const m = start.exec(src); return m ? m.index : -1; },
      tokenize(src) {
        for (const { kind, re } of kinds) {
          const m = re.exec(src);
          if (m) return { type: 'inlineRaw', raw: m[0], kind: kind === 'embed' ? m[1].toLowerCase() : kind };
        }
        return undefined;
      },
    },
    parseMarkdown: token => ({ type: 'inlineRaw', attrs: { src: token.raw, kind: token.kind } }),
    renderMarkdown: node => node.attrs.src,
  });
}

// An autolink (<https://…> or a bare URL), as written: the serializer
// would make it [url](url) and escape its _.
const Autolink = Node.create({
  name: 'autolink',
  group: 'inline',
  inline: true,
  atom: true,
  addAttributes() { return { src: { default: '' }, href: { default: '' } }; },
  parseHTML() { return [{ tag: 'a[data-zv-autolink]', getAttrs: el => ({ src: el.getAttribute('data-zv-autolink'), href: el.getAttribute('href') }) }]; },
  renderHTML({ node }) {
    return ['a', { href: node.attrs.href, class: 'zv-autolink', 'data-zv-autolink': node.attrs.src, contenteditable: 'false' },
      node.attrs.src.replace(/^<|>$/g, '')];
  },
  renderText: ({ node }) => node.attrs.src,
  renderMarkdown: node => node.attrs.src,
});

// A paragraph's line break without a blank line: shows as a space (the
// page joins the lines), writes the newline, so an edited paragraph keeps
// its lines.
const SoftBreak = Node.create({
  name: 'softBreak',
  group: 'inline',
  inline: true,
  selectable: false,
  parseHTML() { return [{ tag: 'span.zv-soft' }]; },
  renderHTML() { return ['span', { class: 'zv-soft' }, ' ']; },
  renderText: () => ' ',
  renderMarkdown: () => '\n',
});

// A top-level block kept as written: made by the surface, never by marked.
const BlockRaw = Node.create({
  name: 'blockRaw',
  group: 'block',
  atom: true,
  addAttributes() { return { src: { default: '' }, kind: { default: '' } }; },
  parseHTML() { return [{ tag: 'pre[data-zv-block]', getAttrs: el => ({ src: el.textContent, kind: el.getAttribute('data-zv-block') }) }]; },
  renderHTML({ node }) {
    const label = `${node.attrs.kind}, kept as written`;
    return ['div', { class: 'zv-block', contenteditable: 'false', role: 'group', 'aria-label': label },
      ['div', { class: 'zv-block-label', 'aria-hidden': 'true' }, label],
      ['pre', { 'data-zv-block': node.attrs.kind }, node.attrs.src]];
  },
  renderMarkdown: node => node.attrs.src,
});

// ── StarterKit's parts, written as they were ─────────────────────────────────

// StarterKit's extensions, by name, configured as the editor has them.
function kitParts() {
  const kit = StarterKit.configure({ underline: false, link: { openOnClick: false, autolink: false } });
  const parts = kit.config.addExtensions.call({ name: kit.name, options: kit.options, storage: {}, parent: null, editor: null });
  return Object.fromEntries(parts.map(e => [e.name, e]));
}

// A mark written with the delimiter it was read with (_x_ stays _x_).
function delimited(mark, token, fallback) {
  return mark.extend({
    addAttributes() { return { ...this.parent?.(), delim: { default: fallback, rendered: false } }; },
    parseMarkdown: (t, h) => h.applyMark(mark.name, h.parseInline(t.tokens || []), { delim: t.raw.slice(0, fallback.length) }),
    renderMarkdown: (n, h) => {
      const d = /^(\*+|_+)$/.test(n.attrs?.delim || '') ? n.attrs.delim : fallback;
      return `${d}${h.renderChildren(n)}${d}`;
    },
  });
}

// A link, inline or by reference ([text][ref], kept as written); an
// autolink is the node above.
function zoneLink(link) {
  return link.extend({
    addAttributes() { return { ...this.parent?.(), refTail: { default: null, rendered: false } }; },
    parseMarkdown: (t, h) => {
      if (t.raw[0] !== '[') return { type: 'autolink', attrs: { src: t.raw, href: t.href } };
      const label = `[${t.text}]`;
      const tail = t.raw.startsWith(label) && !t.raw.slice(label.length).startsWith('(') ? t.raw.slice(label.length) : null;
      return h.applyMark('link', h.parseInline(t.tokens || []), { href: t.href, title: t.title || null, refTail: tail });
    },
    renderMarkdown: (n, h) => {
      const { href = '', title, refTail } = n.attrs || {};
      const text = h.renderChildren(n);
      if (refTail !== null && refTail !== undefined) return `[${text}]${refTail}`;
      return title ? `[${text}](${href} "${title}")` : `[${text}](${href})`;
    },
  });
}

// A hard break as written: a backslash or two spaces before the newline.
function zoneHardBreak(br) {
  return br.extend({
    addAttributes() { return { delim: { default: '  ', rendered: false } }; },
    parseMarkdown: t => ({ type: 'hardBreak', attrs: { delim: t.raw.startsWith('\\') ? '\\' : '  ' } }),
    renderMarkdown: n => `${n.attrs?.delim === '\\' ? '\\' : '  '}\n`,
  });
}

// A list item's text (after a blank line in a loose list), its lines after the first indented under the text
// (Tiptap's own writes them with one space or none, which the next save
// reads otherwise), and its nested blocks under that too. An ordered
// item's text starts after "1. ", three columns (the bundle's
// contentIndent patch reads it so).
function renderItem(node, h, ctx, prefix, padWidth = prefix.length) {
  const gap = ctx?.meta?.parentAttrs?.loose && ctx.index ? '\n' : '';
  if (!node.content || !node.content.length) return gap + prefix.trimEnd();
  const [first, ...rest] = node.content;
  const pad = ' '.repeat(padWidth);
  const main = h.renderChildren([first]).split('\n')
    .map((line, i) => (i && line.trim() ? pad + line.replace(/^[ \t]+/, '') : line)).join('\n');
  let out = gap + prefix + main;
  rest.forEach((child, i) => {
    const text = h.renderChild ? h.renderChild(child, i + 1) : h.renderChildren([child]);
    const indented = text.replace(/^\n+|\n+$/g, '').split('\n').map(line => (line ? pad + line : '')).join('\n');
    out += /List$/.test(child.type) ? `\n${indented}` : `\n\n${indented}`;
  });
  return out;
}

const ZoneListItem = ListItem.extend({
  renderMarkdown(node, h, ctx) {
    const start = ctx?.meta?.parentAttrs?.start || 1;
    const prefix = ctx?.parentType === 'orderedList' ? `${start + (ctx.index || 0)}. ` : '- ';
    return renderItem(node, h, ctx, prefix);
  },
});

// Nested under the bullet's text, as Zonewiki's pages write it.
const ZoneTaskItem = TaskItem.extend({
  renderMarkdown: (node, h, ctx) => renderItem(node, h, ctx, `- [${node.attrs?.checked ? 'x' : ' '}] `, 2),
});

// A code block: its text as it is, in the fence it was read with (or
// indented, if it was), made longer than any run of its characters in the
// text (a fenced example of a fence would close it early).
const ZoneCodeBlock = CodeBlock.extend({
  addAttributes() { return { ...this.parent?.(), fence: { default: '```', rendered: false } }; },
  parseMarkdown: t => {
    const fence = t.codeBlockStyle === 'indented' ? '' : (/^[ \t]*(`{3,}|~{3,})/.exec(t.raw) || [, '```'])[1];
    return { type: 'codeBlock', attrs: { language: t.lang || null, fence }, content: t.text ? [{ type: 'text', text: t.text }] : [] };
  },
  renderMarkdown(node) {
    const text = (node.content || []).map(c => c.text || '').join('');
    const fence = node.attrs?.fence ?? '```';
    if (fence === '' && text.trim()) return text.split('\n').map(line => (line ? `    ${line}` : '')).join('\n');
    const ch = fence[0] === '~' ? '~' : '`';
    const longest = Math.max(fence.length - 1, 2, ...[...text.matchAll(ch === '~' ? /~+/g : /`+/g)].map(m => m[0].length));
    const f = ch.repeat(longest + 1);
    return `${f}${node.attrs?.language || ''}\n${text}\n${f}`;
  },
});

// The editor's extensions, the embeds' patterns built from embedKinds.
export function zoneExtensions({ embedKinds = [] } = {}) {
  const embeds = embedPatterns(embedKinds);
  const kit = kitParts();
  const own = { italic: delimited(kit.italic, 'em', '*'), bold: delimited(kit.bold, 'strong', '**'),
    link: zoneLink(kit.link), hardBreak: zoneHardBreak(kit.hardBreak), listItem: ZoneListItem, codeBlock: ZoneCodeBlock,
    // Code inside a link or bold (**`x`**, [`x`](y)), as the pages have it.
    code: kit.code.extend({ excludes: '' }) };
  return [...Object.values({ ...kit, ...own }), TableKit, TaskList, ZoneTaskItem.configure({ nested: true }),
    wikilinkNode(embeds), inlineRawNode(embeds), Autolink, SoftBreak, BlockRaw, BlockId];
}

// ── Text as written ──────────────────────────────────────────────────────────

// Tiptap's text writer escapes every \ ` * _ [ ] ~ and writes & < > as
// entities. Zonewiki's pages write them literally: only what would be read
// as syntax is escaped (an & that would start an entity, a < a tag, a _
// or * that isn't inside a word or between spaces, brackets that pair).
export function escapeText(text) {
  const pairs = text.includes('[') && text.includes(']');
  const tildes = (text.match(/~/g) || []).length > 1;
  let out = '';
  for (let i = 0; i < text.length; i++) {
    const c = text[i], prev = text[i - 1] || ' ', next = text[i + 1] || ' ';
    if (c === '&') out += /^&(?:#\d+|#x[\da-f]+|\w+);/i.test(text.slice(i)) ? '&amp;' : '&';
    else if (c === '<') out += /[A-Za-z/!?]/.test(next) ? '&lt;' : '<';
    else if (c === '\\') out += /[!-/:-@[-`{-~]/.test(next) || i === text.length - 1 ? '\\\\' : '\\';
    else if (c === '`') out += '\\`';
    else if (c === '*') out += /\s/.test(prev) && /\s/.test(next) ? '*' : '\\*';
    else if (c === '_') out += (/\s/.test(prev) && /\s/.test(next)) || (/[\p{L}\p{N}]/u.test(prev) && /[\p{L}\p{N}]/u.test(next)) ? '_' : '\\_';
    else if ((c === '[' || c === ']') && pairs) out += `\\${c}`;
    else if (c === '~' && tildes) out += '\\~';
    else out += c;
  }
  return out;
}

// The markdown manager's text writer, made escapeText (code as it is).
export function writeTextAsWritten(manager) {
  manager.encodeTextForMarkdown = (text, node, parent) => {
    const code = (parent?.type != null && manager.codeTypes.has(parent.type))
      || (node.marks || []).some(m => manager.codeTypes.has(typeof m === 'string' ? m : m.type));
    return code ? text : escapeText(text);
  };
}
