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
import { CodeBlock, DOMSerializer, Extension, ListItem, Node, StarterKit, Table, TaskItem, TaskList, TableKit, mergeAttributes }
  from '../../vendor/tiptap/tiptap.js';
import { wikilinkHref } from '../mdtext.js';
import { embedPatterns } from './blocks.js';
import { frontForm } from './frontform.js';

// A wikilink's | inside a table's cell must be written \| (GFM splits the
// row at it first): the serializer writes this mark, the surface turns it
// into \| in a table and | elsewhere.
export const WIKILINK_PIPE = '\uE010';

// A block's number (attribute blk) is kept on every block node (the
// surface reads it on the top-level ones); a list says if it is loose.
//
// What enters from HTML (a paste, a drop, the browser's own paste when one
// of these fails): every attribute the editor doesn't show takes its
// default (NO_HTML: Tiptap reads each attribute from the element's
// attribute of its name unless parseHTML says otherwise), and no node that
// keeps its source as written (a wikilink, a raw chip or box, an autolink)
// is made from HTML at all, so a page's HTML can't put raw HTML into the
// text unseen. The editor's own copies go as markdown (paste.js).
const INLINE_NODES = new Set(['doc', 'text', 'hardBreak', 'wikilink', 'inlineRaw', 'autolink', 'softBreak']);
const NO_HTML = () => null;

// The one door from clipboard HTML to an atom: paste.js puts a
// span[data-zv-paste=key] where a pasted image goes, and keeps what it
// stands for under that key (an image's markdown, made by paste.js from
// the image's address on this wiki; or a file to upload, uploads.js's
// chip) for that paste only. A key that isn't there (any other HTML, any
// other time) makes nothing.
const pasteMarks = new Map();
export function addPasteMark(entry) {
  const key = [...crypto.getRandomValues(new Uint32Array(4))].map(n => n.toString(36)).join('');
  pasteMarks.set(key, entry);
  return key;
}
export const pasteMark = el => pasteMarks.get(el.getAttribute('data-zv-paste') || '') || null;
export const clearPasteMarks = () => pasteMarks.clear();

const BlockId = Extension.create({
  name: 'blockId',
  addGlobalAttributes() {
    const types = this.extensions.filter(e => e.type === 'node' && !INLINE_NODES.has(e.name)).map(e => e.name);
    return [{ types, attributes: { blk: { default: null, rendered: false, keepOnSplit: false, parseHTML: NO_HTML } } },
      { types: ['bulletList', 'orderedList', 'taskList'], attributes: { loose: { default: false, rendered: false, parseHTML: NO_HTML } } }];
  },
});

// ── Inline atoms ─────────────────────────────────────────────────────────────

const ATOMS = new Set(['wikilink', 'inlineRaw', 'autolink']);

// An inline atom's markdown (a node or its JSON).
function atomMarkdown(node) {
  return node.type === 'wikilink' || node.type?.name === 'wikilink'
    ? `[[${node.attrs.inner.replace(/\|/g, WIKILINK_PIPE)}]]` : node.attrs.src;
}

// Tiptap's writer writes no marks around an inline node that isn't text
// (**[[Page]]** would lose its bold): a block's JSON with each marked atom
// made a text of one character HELD, marked so, and put, which puts the
// atoms' markdown back into the text written from it.
const HELD = '\uE011';
export function holdMarkedAtoms(json) {
  const held = [];
  const walk = node => {
    if (ATOMS.has(node.type) && node.marks?.length) {
      held.push(atomMarkdown(node));
      return { type: 'text', text: HELD, marks: node.marks };
    }
    return node.content ? { ...node, content: node.content.map(walk) } : node;
  };
  return { json: walk(json), put: text => text.replace(new RegExp(HELD, 'g'), () => held.shift()) };
}

function wikilinkNode(embeds) {
  return Node.create({
    name: 'wikilink',
    group: 'inline',
    inline: true,
    atom: true,
    selectable: true,
    addAttributes() { return { inner: { default: '' } }; },
    parseHTML() { return []; },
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
    renderMarkdown: atomMarkdown,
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
    { kind: 'math', re: MATH_RE },
    { kind: 'entity', re: ENTITY_RE },
  ];
}

// Pandoc's rule as goldmark's math reads it: no space inside either $, no digit after the closing one.
const MATH_RE = /^\$(?![\s$])(?:\\.|[^$\\\n])*?(?<![\s\\])\$(?!\d)/;
// An entity (&copy;, &#32;): an atom, so it is written as it was, not as
// the character it stands for (&nbsp; would become an invisible one).
const ENTITY_RE = /^&(?:#\d{1,7}|#[xX][\da-fA-F]{1,6}|[A-Za-z][A-Za-z\d]{1,31});/;

// What an entity shows: the character it stands for if a number or a
// common name says it, else the entity as written (only shown, never
// written).
const NAMED = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'", nbsp: '\u00a0', shy: '\u00ad', copy: '©', reg: '®',
  trade: '™', hellip: '…', mdash: '—', ndash: '–', laquo: '«', raquo: '»', bdquo: '„', ldquo: '“', rdquo: '”',
  lsquo: '‘', rsquo: '’', euro: '€', deg: '°', times: '×', sect: '§', para: '¶', middot: '·', bull: '•', szlig: 'ß',
  auml: 'ä', ouml: 'ö', uuml: 'ü', Auml: 'Ä', Ouml: 'Ö', Uuml: 'Ü' };
function entityChar(src) {
  const num = /^&#(x?)([\da-f]+);$/i.exec(src);
  if (num) {
    const n = parseInt(num[2], num[1] ? 16 : 10);
    return n > 0 && n <= 0x10ffff ? String.fromCodePoint(n) : '\ufffd';
  }
  return NAMED[src.slice(1, -1)] ?? src;
}

// A tick's stamp exactly as mdtext's toggleCheckboxText writes it (and
// the server's task meta): the only comment a chip shows otherwise than
// as written. Any other comment shows its text: a browser may end it
// earlier than the editor reads it (<!--d:… --!><img …> -->), so what
// follows would be live on the page.
const STAMP_TIME = '\\d{4}-\\d\\d-\\d\\dT\\d\\d:\\d\\d:\\d\\d';
const EXACT_STAMP = new RegExp(`^<!--(?:t:${STAMP_TIME}(?: d:(${STAMP_TIME}))?|d:(${STAMP_TIME}))-->$`);
export const isExactStamp = src => EXACT_STAMP.test(src);
function stampOf(src) {
  const m = EXACT_STAMP.exec(src);
  return m && { done: (m[1] || m[2] || '').slice(0, 10) };
}

function rawChipText(kind, src) {
  if (kind === 'comment') {
    const stamp = stampOf(src);
    if (stamp) return stamp.done ? `✓ ${stamp.done}` : '<!-- -->';
  }
  if (kind === 'entity') return entityChar(src);
  return src;
}

// What a screen reader says for a chip: what it is and what it holds (an
// image's alt text, a footnote's name, math or HTML as written); an entity
// is read as the character it shows; an embed's kind is its name.
const CHIP_NAMES = { footnote: 'Footnote', image: 'Image', comment: 'Comment', html: 'HTML', math: 'Math',
  tasks: 'Task list', task: 'Task' };
function rawChipLabel(kind, src) {
  if (kind === 'entity') return {};
  const stamp = kind === 'comment' && stampOf(src);
  if (stamp?.done) return { role: 'img', 'aria-label': `Done ${stamp.done}` };
  const held = kind === 'image' ? `: ${src.match(/^!\[([^\]]*)\]/)?.[1] || 'no description'}`
    : kind === 'footnote' ? ` ${src.slice(2, -1)}` : kind === 'math' || kind === 'html' || (kind === 'comment' && !stamp) ? `: ${src}`
      : CHIP_NAMES[kind] || kind === 'comment' ? '' : `: ${src}`;
  return { role: 'img', 'aria-label': `${CHIP_NAMES[kind] || 'Embed'}${held}, kept as written` };
}

function inlineRawNode(embeds) {
  const kinds = inlineRawKinds(embeds);
  const start = new RegExp(`${embeds.start.source}|\\[\\^|!\\[|<!--|<\\/?[A-Za-z]|\\$|&`, 'i');
  return Node.create({
    name: 'inlineRaw',
    group: 'inline',
    inline: true,
    atom: true,
    addAttributes() { return { src: { default: '' }, kind: { default: 'html' } }; },
    // Only a pasted image on this wiki (paste.js's mark), never any other HTML.
    parseHTML() { return [{ tag: 'span[data-zv-paste]', getAttrs: el => (pasteMark(el)?.md ? { src: pasteMark(el).md, kind: 'image' } : false) }]; },
    renderHTML({ node }) {
      return ['span', { class: `zv-chip zv-raw zv-raw-${node.attrs.kind}`, 'data-zv-raw': node.attrs.src,
        'data-kind': node.attrs.kind, title: node.attrs.src, contenteditable: 'false', ...rawChipLabel(node.attrs.kind, node.attrs.src) },
      rawChipText(node.attrs.kind, node.attrs.src)];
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
    renderMarkdown: atomMarkdown,
  });
}

// A link's href if it goes to a web page, a mail address or a path of
// this wiki; null (no href: not a live link) for any other scheme
// (<javascript:…> is an autolink to marked).
function safeHref(href) {
  const scheme = /^\s*([A-Za-z][\w+.-]*):/.exec(href || '');
  return !scheme || /^(https?|mailto)$/i.test(scheme[1]) ? href : null;
}

// An autolink (<https://…> or a bare URL), as written: the serializer
// would make it [url](url) and escape its _.
const Autolink = Node.create({
  name: 'autolink',
  group: 'inline',
  inline: true,
  atom: true,
  addAttributes() { return { src: { default: '' }, href: { default: '' } }; },
  parseHTML() { return []; },
  renderHTML({ node }) {
    return ['a', { href: safeHref(node.attrs.href), class: 'zv-autolink', 'data-zv-autolink': node.attrs.src, contenteditable: 'false' },
      node.attrs.src.replace(/^<|>$/g, '')];
  },
  renderText: ({ node }) => node.attrs.src,
  renderMarkdown: atomMarkdown,
});

// A paragraph's line break without a blank line: shows as a space (the
// page joins the lines), writes the newline, so an edited paragraph keeps
// its lines.
const SoftBreak = Node.create({
  name: 'softBreak',
  group: 'inline',
  inline: true,
  selectable: false,
  // None from HTML: it would show a space and write a line break.
  parseHTML() { return []; },
  renderHTML() { return ['span', { class: 'zv-soft' }, ' ']; },
  renderText: () => ' ',
  renderMarkdown: () => '\n',
});

// ── The frontmatter's and a callout's boxes ─────────────────────────────────

const CALLOUTS = ['NOTE', 'TIP', 'IMPORTANT', 'WARNING', 'CAUTION'];

// A callout's kind (as render's alertTransformer reads it: the marker
// alone on the first line) and its text without the > marks; kind null
// when the page shows it as a plain quote.
export function calloutParts(src) {
  const [first, ...rest] = src.split('\n');
  const m = /^[ \t]*>[ \t]*\[!(\w+)\][ \t]*\r?$/.exec(first);
  const kind = m && CALLOUTS.includes(m[1].toUpperCase()) ? m[1].toUpperCase() : null;
  const lines = kind ? rest : [first, ...rest];
  return { kind, body: lines.map(l => l.replace(/^[ \t]*>[ \t]?/, '')).join('\n') };
}

// Whether marked's tokens hold HTML, at any depth.
function hasHtml(tokens) {
  return (tokens || []).some(t => t.type === 'html' || hasHtml(t.tokens) || hasHtml(t.items)
    || (t.rows || []).flat().concat(t.header || []).some(c => hasHtml(c.tokens)));
}

// The callout's text as the editor reads it, shown (links don't go: a
// click in the box is the editor's).
function calloutBody(box, { node, editor }) {
  const { kind, body } = calloutParts(node.attrs.src);
  const out = document.createElement('div');
  out.className = kind ? `markdown-alert markdown-alert-${kind.toLowerCase()}` : 'zv-quote';
  if (kind) {
    const title = document.createElement('p');
    title.className = 'markdown-alert-title';
    title.textContent = kind[0] + kind.slice(1).toLowerCase();
    out.append(title);
  }
  try {
    // HTML in it shows as written: the box would show what the tags make
    // (a link, a styled block) and hide their attributes, written as they are.
    if (hasHtml(editor.markdown.createLexer().lex(body))) throw new Error('HTML in the callout');
    const doc = editor.schema.nodeFromJSON(editor.markdown.parse(body));
    out.append(DOMSerializer.fromSchema(editor.schema).serializeFragment(doc.content));
  } catch {
    const pre = document.createElement('pre');
    pre.textContent = body;
    out.append(pre);
  }
  out.addEventListener('click', e => { if (e.target.closest('a')) e.preventDefault(); });
  box.append(out);
  return { label: kind ? `${kind[0]}${kind.slice(1).toLowerCase()} callout` : 'Quote' };
}

// The frontmatter's form, and its text when it has more than the form
// shows (other keys, or a tag list or tldr the form can't hold).
function frontBody(box, { node, editable, write }) {
  // A frontmatter left with no line goes (the editor reads "---\n---" as none).
  const put = (next, refocus) => write(/^---[^\n]*\n(?:[ \t]*\r?\n)*---[ \t]*\r?$/.test(next) ? '' : next, refocus);
  const { form, other } = frontForm(node.attrs.src, { write: put, editable });
  box.append(form);
  if (other) {
    const pre = document.createElement('pre');
    pre.dataset.zvBlock = 'frontmatter';
    pre.textContent = node.attrs.src;
    box.append(pre);
  }
  return { label: 'Frontmatter' };
}

const BOXES = { frontmatter: frontBody, callout: calloutBody };

// A blockRaw's box with a body of its kind (BOXES) and "Edit as
// markdown": its source in a textarea, put back as the block's new source
// (one undoable edit) on Apply or Ctrl+Enter, left as it was on Cancel or Escape;
// emptied, the block goes.
class RawBoxView {
  constructor({ node, editor, getPos }, body) {
    Object.assign(this, { node, editor, getPos, body, editing: false, refocus: null });
    this.dom = document.createElement('div');
    this.dom.className = `zv-block zv-box zv-box-${node.attrs.kind}`;
    this.dom.contentEditable = 'false';
    this.dom.setAttribute('role', 'group');
    this.editable = editor.isEditable;
    this.onUpdate = () => { if (editor.isEditable !== this.editable && !this.editing) { this.editable = editor.isEditable; this.render(); } };
    editor.on('update', this.onUpdate);
    this.render();
  }

  // The block's source made next: one transaction, undoable.
  put(next) {
    const pos = this.getPos();
    if (typeof pos !== 'number' || !this.editor.isEditable) return false;
    const tr = this.editor.state.tr;
    if (next.trim()) tr.setNodeMarkup(pos, undefined, { ...this.node.attrs, src: next });
    else tr.delete(pos, pos + this.node.nodeSize);
    this.editor.view.dispatch(tr);
    return true;
  }

  render() {
    this.dom.replaceChildren();
    if (this.editing) return this.renderRaw();
    // A write from a form made for another text (its input's blur after
    // the box was made again) is no edit of this one.
    const shown = this.node.attrs.src;
    const write = (next, refocus) => {
      if (shown !== this.node.attrs.src) return;
      this.refocus = refocus || null;
      this.put(next);
    };
    const { label } = this.body(this.dom, { node: this.node, editor: this.editor, editable: () => this.editor.isEditable, write });
    this.dom.setAttribute('aria-label', label);
    const edit = document.createElement('button');
    edit.type = 'button';
    edit.className = 'btn btn-small zv-box-edit';
    edit.textContent = 'Edit as markdown';
    edit.disabled = !this.editor.isEditable;
    // The field being typed in keeps the focus until the click, then gives
    // its text (its change) before the source is shown.
    edit.addEventListener('mousedown', e => e.preventDefault());
    edit.addEventListener('click', () => {
      if (this.dom.contains(document.activeElement)) document.activeElement.blur();
      this.editing = true;
      this.refocus = 'textarea';
      this.render();
    });
    this.dom.prepend(edit);
    this.focusAgain();
  }

  renderRaw() {
    const area = document.createElement('textarea');
    area.className = 'zv-box-raw';
    area.value = this.node.attrs.src;
    area.rows = Math.min(20, this.node.attrs.src.split('\n').length + 1);
    area.spellcheck = false;
    area.setAttribute('aria-label', `${this.dom.getAttribute('aria-label') || 'Block'}, as markdown`);
    const bar = document.createElement('div');
    bar.className = 'zv-box-bar';
    const button = (text, cls, fn) => {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = cls;
      b.textContent = text;
      b.addEventListener('click', fn);
      bar.append(b);
    };
    const leave = () => { this.editing = false; this.render(); this.editor.commands.focus(); };
    const done = () => {
      const next = area.value.replace(/^(?:[ \t]*\r?\n)+|(?:\r?\n)+$/g, '');
      this.editing = false;
      if (next === this.node.attrs.src || !this.put(next)) this.render();
      this.editor.commands.focus();
    };
    button('Apply', 'btn btn-small btn-primary', done);
    button('Cancel', 'btn btn-small', leave);
    area.addEventListener('keydown', e => {
      if (e.key === 'Escape') { e.preventDefault(); leave(); }
      else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); done(); }
    });
    this.dom.append(area, bar);
    this.focusAgain();
  }

  focusAgain() {
    const sel = this.refocus;
    this.refocus = null;
    if (sel) queueMicrotask(() => this.dom.querySelector(sel)?.focus());
  }

  update(node) {
    if (node.type !== this.node.type || node.attrs.kind !== this.node.attrs.kind) return false;
    const changed = node.attrs.src !== this.node.attrs.src;
    this.node = node;
    if (changed && !this.editing) this.render();
    return true;
  }

  // The box's own controls take their events; the rest are the editor's.
  stopEvent(e) { return !!e.target.closest?.('input, textarea, button, select'); }
  ignoreMutation() { return true; }
  selectNode() { this.dom.classList.add('ProseMirror-selectednode'); }
  deselectNode() { this.dom.classList.remove('ProseMirror-selectednode'); }
  destroy() { this.editor.off('update', this.onUpdate); }
}

// A top-level block kept as written: made by the surface, never by marked.
const BlockRaw = Node.create({
  name: 'blockRaw',
  group: 'block',
  atom: true,
  addAttributes() { return { src: { default: '' }, kind: { default: '' } }; },
  parseHTML() { return []; },
  renderHTML({ node }) {
    const label = `${(node.attrs.kind === 'embed' && CHIP_NAMES[node.attrs.src.match(/^\s*\[\[([\w-]+):/)?.[1].toLowerCase()]) || node.attrs.kind}, kept as written`;
    return ['div', { class: 'zv-block', contenteditable: 'false', role: 'group', 'aria-label': label },
      ['div', { class: 'zv-block-label', 'aria-hidden': 'true' }, label],
      ['pre', { 'data-zv-block': node.attrs.kind }, node.attrs.src]];
  },
  renderMarkdown: node => node.attrs.src,
  // The frontmatter as its form, a callout as the page shows it (each
  // with "Edit as markdown"); any other kind as renderHTML has it.
  addNodeView() {
    return props => (BOXES[props.node.attrs.kind] ? new RawBoxView(props, BOXES[props.node.attrs.kind]) : null);
  },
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
    addAttributes() { return { ...this.parent?.(), delim: { default: fallback, rendered: false, parseHTML: NO_HTML } }; },
    parseMarkdown: (t, h) => h.applyMark(mark.name, h.parseInline(t.tokens || []), { delim: t.raw.slice(0, fallback.length) }),
    renderMarkdown: (n, h) => {
      const d = /^(\*+|_+)$/.test(n.attrs?.delim || '') ? n.attrs.delim : fallback;
      return `${d}${h.renderChildren(n)}${d}`;
    },
  });
}

// What a link's parts may be written as, so the link stays one link
// whatever its attributes hold: a reference's tail ([ref] or [] or none),
// a destination with nothing markdown would end it at (a space, a newline,
// an unpaired paren, < > \ or a backtick: percent-encoded, as linkHref
// does), a title on one line with its " and \ escaped.
const REF_TAIL = /^(?:\[[^[\]\n]*\])?$/;
export function linkDestination(href) {
  const h = String(href ?? '');
  let depth = 0;
  for (const c of h) {
    depth += c === '(' ? 1 : c === ')' ? -1 : 0;
    if (depth < 0) break;
  }
  return h.replace(depth === 0 ? /[\s\\<>`]/g : /[\s()\\<>`]/g,
    c => (c === '(' ? '%28' : c === ')' ? '%29' : encodeURIComponent(c)));
}
export function linkTitle(title) {
  if (title === null || title === undefined || title === '') return '';
  return String(title).replace(/\s*[\r\n]+\s*/g, ' ').replace(/\\(?=[!-/:-@[-`{-~]|$)/g, '\\\\').replace(/"/g, '\\"');
}

// A link, inline or by reference ([text][ref], kept as written); an
// autolink is the node above.
function zoneLink(link) {
  return link.extend({
    // A title isn't shown, so none comes from HTML.
    addAttributes() {
      const parent = this.parent?.() || {};
      return { ...parent, title: { ...parent.title, parseHTML: NO_HTML }, refTail: { default: null, rendered: false, parseHTML: NO_HTML } };
    },
    parseMarkdown: (t, h) => {
      if (t.raw[0] !== '[') return { type: 'autolink', attrs: { src: t.raw, href: t.href } };
      const label = `[${t.text}]`;
      const tail = t.raw.startsWith(label) && !t.raw.slice(label.length).startsWith('(') ? t.raw.slice(label.length) : null;
      return h.applyMark('link', h.parseInline(t.tokens || []), { href: t.href, title: t.title || null, refTail: tail });
    },
    renderMarkdown: (n, h) => {
      const { href, title, refTail } = n.attrs || {};
      const text = h.renderChildren(n);
      if (typeof refTail === 'string' && REF_TAIL.test(refTail)) return `[${text}]${refTail}`;
      const t = linkTitle(title);
      return t ? `[${text}](${linkDestination(href)} "${t}")` : `[${text}](${linkDestination(href)})`;
    },
  });
}

// A hard break as written: a backslash or two spaces before the newline.
function zoneHardBreak(br) {
  return br.extend({
    addAttributes() { return { delim: { default: '  ', rendered: false, parseHTML: NO_HTML } }; },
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

// An ordered list's first number as written: a whole number of at most
// nine digits (what markdown reads as one), else 1.
export function listStart(start) {
  const n = typeof start === 'string' && /^\d{1,9}$/.test(start) ? Number(start) : start;
  return Number.isInteger(n) && n >= 0 && n <= 999999999 ? n : 1;
}

const ZoneListItem = ListItem.extend({
  renderMarkdown(node, h, ctx) {
    const start = listStart(ctx?.meta?.parentAttrs?.start);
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
// A code block's language from HTML (a class language-x): a name alone;
// written: the fence line's info on one line, with no backtick (goldmark
// would then not read the fence, and the code's text would be live).
const LANGUAGE_TOKEN = /^[\w+#.-]{1,40}$/;
export const safeLanguage = lang => (typeof lang === 'string' && LANGUAGE_TOKEN.test(lang) ? lang : null);
export const codeLanguage = lang => (typeof lang === 'string' && /^[^\r\n`]*$/.test(lang) ? lang.trim() : '');

const ZoneCodeBlock = CodeBlock.extend({
  addAttributes() {
    const parent = this.parent?.() || {};
    const language = { ...parent.language, parseHTML: el => safeLanguage(parent.language?.parseHTML?.(el) ?? null) };
    return { ...parent, language, fence: { default: '```', rendered: false, parseHTML: NO_HTML } };
  },
  // No Ctrl+Alt+C: a code block holds text only, so it would drop a
  // block's chips; the toolbar's Code, refused where they are, stands in.
  addKeyboardShortcuts() { return { ...this.parent?.(), 'Mod-Alt-c': () => true }; },
  parseMarkdown: t => {
    const fence = t.codeBlockStyle === 'indented' ? '' : (/^[ \t]*(`{3,}|~{3,})/.exec(t.raw) || [, '```'])[1];
    return { type: 'codeBlock', attrs: { language: t.lang || null, fence }, content: t.text ? [{ type: 'text', text: t.text }] : [] };
  },
  renderMarkdown(node) {
    const text = (node.content || []).map(c => c.text || '').join('');
    const fence = /^(?:`{3,}|~{3,})?$/.test(node.attrs?.fence ?? '```') ? node.attrs?.fence ?? '```' : '```';
    if (fence === '' && text.trim()) return text.split('\n').map(line => (line ? `    ${line}` : '')).join('\n');
    const ch = fence[0] === '~' ? '~' : '`';
    const longest = Math.max(fence.length - 1, 2, ...[...text.matchAll(ch === '~' ? /~+/g : /`+/g)].map(m => m[0].length));
    const f = ch.repeat(longest + 1);
    return `${f}${codeLanguage(node.attrs?.language)}\n${text}\n${f}`;
  },
});

// A table whose cells are each written on one line: the writer joins a
// cell's blocks with <br>, so a cell of more than one block (from HTML, or
// Enter in a cell) is written as one paragraph, its blocks' lines joined by
// hard breaks, and its text escaped as one (a tag begun in one block and
// ended in the next would be live); a code block's text is text there, a
// list item's marker and tick and a rule (---) too. Every hard break is
// written the two-space way, which the writer makes a <br> (after a
// backslash it would be the text <br>).
// Not kept: a heading's level, a code block's language and its lines'
// indentation.
function oneLineCell(cell) {
  const blocks = cell.content || [];
  const plainBreaks = content => (content || []).map(n => (n.type === 'hardBreak' ? { ...n, attrs: { ...n.attrs, delim: '  ' } } : n));
  if (blocks.length < 2 && blocks.every(b => b.type === 'paragraph')) {
    return { ...cell, content: blocks.map(b => ({ ...b, content: plainBreaks(b.content) })) };
  }
  const lines = [];
  let marker = '';
  const line = nodes => {
    lines.push(marker ? [{ type: 'text', text: marker }, ...nodes] : nodes);
    marker = '';
  };
  const items = (list, markerOf) => (list.content || []).forEach((item, k) => {
    marker += markerOf(item, k);
    (item.content || []).forEach(walk);
    if (marker) line([]);
  });
  const walk = n => {
    if (n.type === 'codeBlock') (n.content || []).map(c => c.text || '').join('').split('\n').forEach(text => line(text ? [{ type: 'text', text }] : []));
    else if (n.type === 'paragraph' || n.type === 'heading') line(plainBreaks(n.content));
    else if (n.type === 'horizontalRule') line([{ type: 'text', text: '---' }]);
    else if (n.type === 'bulletList') items(n, () => '- ');
    else if (n.type === 'orderedList') items(n, (_, k) => `${listStart(n.attrs?.start) + k}. `);
    else if (n.type === 'taskList') items(n, item => `- [${item.attrs?.checked ? 'x' : ' '}] `);
    else if (n.attrs?.src) line([{ type: 'text', text: n.attrs.src }]);
    else (n.content || []).forEach(walk);
  };
  blocks.forEach(walk);
  const content = lines.flatMap((l, i) => (i ? [{ type: 'hardBreak' }, ...l] : l));
  return { ...cell, content: [{ type: 'paragraph', content }] };
}

const ZoneTable = Table.extend({
  renderMarkdown(node, h, ctx) {
    const rows = (node.content || []).map(row => ({ ...row, content: (row.content || []).map(oneLineCell) }));
    return this.parent({ ...node, content: rows }, h, ctx);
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
  return [...Object.values({ ...kit, ...own }), TableKit.configure({ table: false }), ZoneTable, TaskList, ZoneTaskItem.configure({ nested: true }),
    wikilinkNode(embeds), inlineRawNode(embeds), Autolink, SoftBreak, BlockRaw, BlockId];
}

// ── Text as written ──────────────────────────────────────────────────────────

// Tiptap's text writer escapes every \ ` * _ [ ] ~ and writes & < > as
// entities. Zonewiki's pages write them literally, so the writer escapes
// one thing: a character that would read as markdown at its place. It
// looks at the textblock's whole text (a text node's neighbours, the
// lines its breaks make), since syntax runs across marks: a [ in one node
// pairs with a ] in the next, and a line after a break starts a block.

const OBJ = '￼';   // an inline node that isn't text, in a textblock's text
const PUNCT = /[!-/:-@[-`{-~]/;
const WORD = /[\p{L}\p{N}]/u;

// A textblock's inline content as one text (a break '\n', another inline
// node OBJ), where each text node starts in it, the offsets where a text
// node starts or ends (a mark may open or close there) and those of marked
// text.
function blockText(content) {
  let text = '';
  const starts = new Map(), edges = new Set(), marked = new Set();
  for (const child of content) {
    if (child.type === 'text') {
      starts.set(child, text.length);
      edges.add(text.length);
      if (child.marks?.length) for (let k = 0; k < (child.text || '').length; k++) marked.add(text.length + k);
      text += child.text || '';
      edges.add(text.length);
    } else {
      text += child.type === 'softBreak' || child.type === 'hardBreak' ? '\n' : OBJ;
    }
  }
  return { text, starts, edges, marked };
}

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
function escapesOf(text, edges, { heading = false, marked = new Set() } = {}) {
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

// The markdown manager's text writer, made escapesOf (code as it is),
// each text node read in its textblock.
export function writeTextAsWritten(manager) {
  const blocks = new WeakMap();
  manager.encodeTextForMarkdown = (text, node, parent) => {
    const code = (parent?.type != null && manager.codeTypes.has(parent.type))
      || (node.marks || []).some(m => manager.codeTypes.has(typeof m === 'string' ? m : m.type));
    if (code) return text;
    const content = Array.isArray(parent?.content) ? parent.content : null;
    if (content && !blocks.has(content)) {
      const b = blockText(content);
      blocks.set(content, { starts: b.starts, plan: escapesOf(b.text, b.edges, { heading: parent.type === 'heading', marked: b.marked }) });
    }
    const b = content && blocks.get(content);
    const at = b?.starts.get(node);
    // A text node not found in its parent: as alone in its textblock.
    if (at === undefined) return escapeText(text);
    let out = '';
    for (let i = 0; i < text.length; i++) out += b.plan.get(at + i) ?? text[i];
    return out;
  };
}

// The markdown manager's reader, giving an inline atom the marks around it
// as it gives text (Tiptap's leaves them out: **[[Page]]** read as a plain
// chip lost its bold when the block was written again).
export function readMarksOnAtoms(manager) {
  const apply = manager.applyMarkToContent.bind(manager);
  manager.applyMarkToContent = (type, content, attrs) => apply(type, content, attrs).map(n => (n.type !== 'text' && !n.content
    ? { ...n, marks: [...(n.marks || []), attrs ? { type, attrs } : { type }] } : n));
}

