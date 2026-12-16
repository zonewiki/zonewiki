// ── Paste and drop in the visual editor ──────────────────────────────────────
// What a paste or a drop puts in the page. Pages
// render raw HTML, so nothing that keeps its source as written (a raw
// chip or box, a wikilink, an autolink) is ever made from clipboard HTML:
// the schema's parse rules have none (nodes.js), and every attribute the
// editor doesn't show takes its default there. The rest is here:
//
// - The editor's own copies (and a drop from another tab) carry the
//   selection as markdown in text/plain (clipboardTextSerializer); a
//   paste of HTML that is ours (a Zonewiki attribute or class on it) is
//   read from that text, as the page is read on opening, so chips, boxes
//   and how the text was written come back across pages and tabs.
// - Any other HTML is cleaned in an inert document first
//   (transformPastedHTML): no script, style or comment; no
//   data-pm-slice (whose JSON would give wrapper nodes the sender's
//   attributes), no Zonewiki attribute (their shown text stays text), an
//   allow-list of attributes; a link's href made as the link dialog makes
//   one (linkHref), any other link left as its text. Office's lists,
//   styles, merged cells and wrappers become plain HTML first. An image
//   on this wiki becomes its markdown, one given as data a chip whose
//   file is uploaded (uploads.js's uploadChips), one from another site a
//   link (a toast says so); each through a paste mark (nodes.js), the one
//   way from clipboard HTML to an atom, valid for that paste only.
// - Text with no HTML is read as markdown (clipboardTextParser), but
//   Ctrl+Shift+V (plain: paragraphs of text) and in a code block (as it is).
// - This handlePaste runs before the kit's (VS Code, ordered list, Link,
//   tables) and dispatches the paste itself, so none of them reads foreign
//   data; it hands on only cells pasted into a table (tables fill the
//   cells), a web address pasted over a selection (Link makes it a link)
//   and files whose HTML has no text (uploads.js uploads them). A failure
//   anywhere pastes the text as text.
// Nothing is stored: a paste's route lives from its HTML's cleanup to its
// handlePaste or handleDrop, in the same event.
import { DOMSerializer, Extension, Fragment, Plugin, PluginKey, Slice, TextSelection } from '../../vendor/tiptap/tiptap.js';
import { readBlocks, splitFrontmatter, tidyBreaks } from './blocks.js';
import { linkHref } from './linkdialog.js';
import { WIKILINK_PIPE, addPasteMark, clearPasteMarks, holdMarkedAtoms, safeLanguage } from './nodes.js';
import { escapeText, labelText } from '../textescape.js';
import { uploadChips } from './uploads.js';
import { showToast } from '../util.js';

const KEY = new PluginKey('zvPaste');

// ── HTML ─────────────────────────────────────────────────────────────────────

// Marks a Zonewiki element: on the editor's own chips and boxes, and
// data-zv-copy on every top-level element it copies (clipboardSerializer).
const isOurs = el => el.matches('.zv-chip, .zv-soft, .zv-block')
  || [...el.attributes].some(a => a.name.startsWith('data-zv-') || a.name === 'data-wikilink');

const DROP_TAGS = 'script, style, meta, link, title, noscript, template, iframe, frame, frameset, object, embed, base, svg, math';

// Attributes kept, by tag (any other goes; class only as language-x).
const KEEP = { a: ['href'], img: ['src', 'alt'], td: ['colspan', 'rowspan', 'align'], th: ['colspan', 'rowspan', 'align'],
  ol: ['start'], ul: ['data-type'], li: ['data-type', 'data-checked'], code: ['class'], pre: ['class'] };

const unwrap = el => el.replaceWith(...el.childNodes);

function dropComments(doc) {
  const walk = doc.createTreeWalker(doc, NodeFilter.SHOW_COMMENT);
  const comments = [];
  while (walk.nextNode()) comments.push(walk.currentNode);
  for (const c of comments) c.remove();
}

function cleanLinks(doc) {
  for (const a of doc.querySelectorAll('a')) {
    const href = linkHref(a.getAttribute('href') || '');
    if (href) a.setAttribute('href', href);
    else unwrap(a);
  }
}

function keepAttributes(doc) {
  for (const el of doc.body.querySelectorAll('*')) {
    const keep = KEEP[el.localName] || [];
    for (const { name } of [...el.attributes]) if (!keep.includes(name)) el.removeAttribute(name);
    if (el.hasAttribute('class')) {
      const lang = el.getAttribute('class').split(/\s+/).find(c => /^language-[\w+#.-]{1,40}$/.test(c));
      if (lang) el.setAttribute('class', lang);
      else el.removeAttribute('class');
    }
  }
}

// ── Office ───────────────────────────────────────────────────────────────────
// Word, Google Docs and LibreOffice put their formatting in styles, classes
// and wrappers; what of it markdown can hold is made the plain HTML the
// parse rules read, before keepAttributes takes the styles away.

const styleOf = el => (el?.getAttribute?.('style') || '').toLowerCase();
const WORD_LIST = /mso-list:\s*l(\d+)\s+level(\d+)/;
const isWordItem = el => el?.localName === 'p' && WORD_LIST.test(styleOf(el));

// Word's list paragraphs (p style="mso-list:l0 level2 lfo1", the marker
// in a span style="mso-list:Ignore") as nested lists; a marker of a digit
// or letter and . or ) makes the list ordered.
function wordLists(doc) {
  for (const first of [...doc.querySelectorAll('p')]) {
    if (!first.isConnected || !isWordItem(first) || isWordItem(first.previousElementSibling)) continue;
    const run = [];
    for (let p = first; isWordItem(p); p = p.nextElementSibling) run.push(p);
    const stack = [];   // [{ level, list }]
    const roots = [];   // a run that starts at a sub-item has more than one
    for (const p of run) {
      const level = +WORD_LIST.exec(styleOf(p))[2];
      const marker = [...p.querySelectorAll('span')].find(sp => /mso-list:\s*ignore/.test(styleOf(sp)));
      const ordered = /^\s*\w+[.)]/.test(marker?.textContent || '');
      marker?.remove();
      while (stack.length && stack[stack.length - 1].level > level) stack.pop();
      if (!stack.length || stack[stack.length - 1].level < level) {
        const list = doc.createElement(ordered ? 'ol' : 'ul');
        const parent = stack[stack.length - 1]?.list.lastElementChild;
        if (parent) parent.append(list);
        else if (stack.length) stack[stack.length - 1].list.append(list);
        else roots.push(list);
        stack.push({ level, list });
      }
      const li = doc.createElement('li');
      li.append(...p.childNodes);
      stack[stack.length - 1].list.append(li);
    }
    first.before(...roots);
    run.forEach(p => p.remove());
  }
}

// Formatting kept in styles (Google Docs' spans, Word's runs) as the marks'
// elements; a b or i whose style says normal (Docs' wrapper b) unwrapped.
function styleMarks(doc) {
  for (const b of doc.querySelectorAll('b[id^="docs-internal-guid"]')) unwrap(b);
  for (const el of [...doc.body.querySelectorAll('b, strong, i, em, span')]) {
    const { fontWeight, fontStyle, textDecorationLine, textDecoration } = el.style;
    if (/^(b|strong)$/.test(el.localName) && /^(normal|[1-5]00)$/.test(fontWeight)) { unwrap(el); continue; }
    if (/^(i|em)$/.test(el.localName) && fontStyle === 'normal') { unwrap(el); continue; }
    if (el.localName !== 'span') continue;
    const wrap = [fontWeight === 'bold' || fontWeight === 'bolder' || +fontWeight >= 600 ? 'strong' : '',
      fontStyle === 'italic' ? 'em' : '', /line-through/.test(`${textDecorationLine} ${textDecoration}`) ? 's' : ''].filter(Boolean);
    for (const tag of wrap) {
      const m = doc.createElement(tag);
      m.append(...el.childNodes);
      el.append(m);
    }
  }
}

// A list nested as a sibling of its parent's items (Google Docs) put into
// the item before it.
function nestLists(doc) {
  for (const list of doc.querySelectorAll('ul > ul, ul > ol, ol > ul, ol > ol')) {
    const li = list.previousElementSibling;
    if (li?.localName === 'li') li.append(list);
  }
}

// A table as the grid markdown has: a merged cell keeps its text, the
// cells it spanned are empty; a cell's lists and headings are paragraphs
// (an item's marker as text), since a cell is one line of the table.
function tableGrids(doc) {
  for (const table of doc.querySelectorAll('table')) {
    const rows = [...table.rows];
    const taken = rows.map(() => []);   // per row, the columns a rowspan above holds (their tag)
    rows.forEach((tr, r) => {
      let col = 0;
      for (const cell of [...tr.cells]) {
        for (; taken[r][col]; col++) cell.before(doc.createElement(taken[r][col]));
        const span = Math.max(1, Math.min(+cell.getAttribute('colspan') || 1, 100));
        const down = Math.max(1, Math.min(+cell.getAttribute('rowspan') || 1, rows.length - r));
        cell.removeAttribute('colspan');
        cell.removeAttribute('rowspan');
        for (let k = 1; k < span; k++) cell.after(doc.createElement(cell.localName));
        for (let d = 1; d < down; d++) for (let k = 0; k < span; k++) taken[r + d][col + k] = cell.localName;
        col += span;
      }
      for (; taken[r][col]; col++) tr.append(doc.createElement(taken[r][col]));
    });
    const width = Math.max(0, ...rows.map(tr => tr.cells.length));
    for (const tr of rows) while (tr.cells.length < width) tr.append(doc.createElement(tr.cells[tr.cells.length - 1]?.localName || 'td'));
    // No header row (Word, Docs, LibreOffice have none): the first row is it, as markdown's table has one.
    if (rows.length && !table.querySelector('th')) for (const td of [...rows[0].cells]) td.replaceWith(asHeader(doc, td));
    for (const cell of table.querySelectorAll('td, th')) cellParagraphs(doc, cell);
  }
}

const asParagraph = (doc, el) => { const p = doc.createElement('p'); p.append(...el.childNodes); return p; };
const asHeader = (doc, el) => { const th = doc.createElement('th'); th.append(...el.childNodes); return th; };

function cellParagraphs(doc, cell) {
  for (const h of cell.querySelectorAll('h1, h2, h3, h4, h5, h6')) h.replaceWith(asParagraph(doc, h));
  for (const list of [...cell.querySelectorAll('ul, ol')].filter(l => !l.parentElement.closest('ul, ol'))) {
    const paras = [];
    const items = l => [...l.children].filter(c => c.localName === 'li').forEach((li, i) => {
      const nested = [...li.children].filter(c => /^(ul|ol)$/.test(c.localName));
      nested.forEach(n => n.remove());
      li.querySelectorAll('p').forEach(x => { x.after(doc.createElement('br')); unwrap(x); });
      if (li.lastChild?.localName === 'br') li.lastChild.remove();
      const p = asParagraph(doc, li);
      p.prepend(l.localName === 'ol' ? `${(parseInt(l.getAttribute('start'), 10) || 1) + i}. ` : '- ');
      paras.push(p);
      nested.forEach(items);
    });
    items(list);
    list.replaceWith(...paras);
  }
}

// What markdown can't hold or the parse rules would take wrongly: an h1
// (the page's title) is an h2; font, u and span are their text; a
// paragraph of white space (Word's spacing) and a br beside a block go
// (one between two runs of text is a line break).
function plainBlocks(doc) {
  for (const h of doc.querySelectorAll('h1')) {
    const h2 = doc.createElement('h2');
    h2.append(...h.childNodes);
    h.replaceWith(h2);
  }
  for (const el of [...doc.body.querySelectorAll('font, u, span')]) unwrap(el);
  for (const p of doc.body.querySelectorAll('p')) if (!p.textContent.replace(/[\s ]/g, '') && !p.querySelector('img, br')) p.remove();
  for (const br of doc.body.querySelectorAll(':scope > br, div > br')) if (besideBlock(br)) br.remove();
}

// Whether a br has a block (or nothing) next to it: it breaks no line of text.
const BLOCK = /^(p|div|h[1-6]|ul|ol|li|table|blockquote|pre|hr)$/;
function besideBlock(br) {
  const next = n => { while (n && n.nodeType === 3 && !n.textContent.trim()) n = n.nextSibling; return n; };
  const prev = n => { while (n && n.nodeType === 3 && !n.textContent.trim()) n = n.previousSibling; return n; };
  return [prev(br.previousSibling), next(br.nextSibling)].some(n => !n || BLOCK.test(n.localName || ''));
}

// ── Images ───────────────────────────────────────────────────────────────────

const DATA_IMAGE = /^data:image\/(png|jpeg|gif|webp);base64,([a-z0-9+/=\s]+)$/i;
let pastedFiles = 0;

function fileOfData(m) {
  const type = m[1].toLowerCase();
  const bytes = Uint8Array.from(window.atob(m[2].replace(/\s+/g, '')), c => c.charCodeAt(0));
  return new window.File([bytes], `pasted-${++pastedFiles}.${type === 'jpeg' ? 'jpg' : type}`, { type: `image/${type}` });
}

// One img as what the page can hold, or null: one on this wiki an image
// chip (its markdown), one given as data a chip whose file is uploaded
// (uploads.js; files: id → file), one from another site a link to it.
// No request is made.
function pastedImage(doc, img, files) {
  const src = (img.getAttribute('src') || '').trim();
  const said = labelText(img.getAttribute('alt') || '');
  const alt = escapeText(said);   // as text is written: no tag, comment or entity of its own
  const mark = entry => { const s = doc.createElement('span'); s.setAttribute('data-zv-paste', addPasteMark(entry)); return s; };
  const data = DATA_IMAGE.exec(src);
  if (data) {
    let file;
    try { file = fileOfData(data); } catch { return null; }   // not base64
    files.set(`p${pastedFiles}`, file);
    return mark({ file, id: `p${pastedFiles}`, alt: said });   // uploadMarkdown escapes it
  }
  let url;
  try { url = new URL(src, location.href); } catch { return null; }
  if (!/^https?:$/.test(url.protocol)) return null;
  if (url.origin === location.origin) {
    // The path as written must lead here too (/.//host/x has this origin and the path //host/x).
    const path = url.pathname + url.search + url.hash;
    if (new URL(path, location.origin).origin !== location.origin) return null;
    // & as &amp;: goldmark decodes entities in a destination (/&sol;host is //host).
    const dest = linkHref(path)?.replace(/&/g, '&amp;');
    return dest ? mark({ md: `![${alt}](${dest})` }) : null;
  }
  const a = doc.createElement('a');
  a.setAttribute('href', linkHref(url.href));
  let name = '';
  try { name = decodeURIComponent(url.pathname.split('/').pop()); } catch { /* as it is */ }
  a.textContent = said || name || url.hostname;
  return a;
}

// Each img (StarterKit has none) as pastedImage makes it; the others (an
// svg, a file on the sender's disk) go. Counted in out: remote, dropped;
// the files to upload in out.files.
function pastedImages(doc, out) {
  for (const img of [...doc.querySelectorAll('img')]) {
    const made = pastedImage(doc, img, out.files);
    if (made?.localName === 'a') out.remote++;
    else if (!made) out.dropped++;
    if (made) img.replaceWith(made);
    else img.remove();
  }
}

// The steps a foreign HTML goes through, in order (office's before
// keepAttributes, which takes away the styles they read).
const CLEAN = [
  doc => doc.querySelectorAll(`${DROP_TAGS}, o\\:p`).forEach(el => el.remove()),
  dropComments,
  wordLists,
  styleMarks,
  nestLists,
  tableGrids,
  cleanLinks,
  keepAttributes,
  plainBlocks,
];

// html as the editor may parse it, and whether it is ours. images: the
// counts ({ remote, dropped, files }) of a paste whose images are kept (each img
// a paste mark, nodes.js's addPasteMark, or a link); without, every img goes.
export function cleanPastedHTML(html, images = null) {
  const doc = new window.DOMParser().parseFromString(html, 'text/html');   // inert: nothing runs or loads
  const ours = [...doc.body.querySelectorAll('*')].some(isOurs);
  for (const step of CLEAN) step(doc);
  if (images && !ours) pastedImages(doc, images);
  else doc.querySelectorAll('img').forEach(el => el.remove());
  return { html: doc.body.innerHTML, ours };
}

// Whether a clipboard's HTML has text (not only a picture: Chrome's Copy
// image gives an img and the file; Excel gives the cells and a picture of
// them).
export function htmlHasText(html) {
  if (!html) return false;
  const doc = new window.DOMParser().parseFromString(html, 'text/html');
  doc.querySelectorAll(`img, ${DROP_TAGS}`).forEach(el => el.remove());
  return !!doc.body.textContent.trim();
}

// ── Markdown ─────────────────────────────────────────────────────────────────

// A text read as the surface reads a page (chips, boxes, soft breaks), as
// a slice to paste at $ctx; null if it can't be read so. A leading ---
// block is text here (only a page's start is frontmatter). In a table's
// cell the blocks become one paragraph, their lines joined by hard breaks
// (a cell is one line of the table), unless keepBlocks. A text ending in a
// line break ends the paragraph it is pasted in.
export function readPasted(editor, embeds, text, $ctx, keepBlocks = false) {
  const md = editor.markdown;
  let src = text.replace(/\r\n?/g, '\n');
  if (splitFrontmatter(src)[0]) src = `\n${src}`;
  let nodes;
  try {
    const { blocks } = readBlocks(src, { lex: s => md.createLexer().lex(s), parse: t => md.parseTokens([t]), embeds });
    nodes = blocks.flatMap(b => b.content).map(n => editor.schema.nodeFromJSON(n));
  } catch {
    return null;
  }
  if (!nodes.length) return Slice.empty;
  if (!keepBlocks && inCell($ctx)) nodes = [oneParagraph(editor.schema, nodes)];
  // A text ending in a line break ends its paragraph: the text after the caret starts the next.
  else if (/\n$/.test(src) && nodes[nodes.length - 1].isTextblock) nodes.push(editor.schema.nodes.paragraph.create());
  return Slice.maxOpen(Fragment.from(nodes));
}

function inCell($pos) {
  for (let d = $pos.depth; d > 0; d--) if (/^table(Cell|Header)$/.test($pos.node(d).type.name)) return true;
  return false;
}

function oneParagraph(schema, nodes) {
  const lines = [];
  for (const node of nodes) {
    node.descendants(n => {
      if (!n.isTextblock) return true;
      lines.push(n.type.spec.code ? (n.textContent ? [schema.text(n.textContent)] : []) : n.content.content);
      return false;
    });
    if (node.isTextblock) lines.push(node.content.content);
    else if (node.isAtom && node.attrs.src) lines.push([schema.text(node.attrs.src)]);
  }
  const content = lines.flatMap((l, i) => (i ? [schema.nodes.hardBreak.create(), ...l] : l));
  return schema.nodes.paragraph.create(null, content);
}

// A copied slice as markdown, as getText writes it (a copy inside one code
// block: its text).
export function sliceMarkdown(editor, slice) {
  let node = slice.content.childCount === 1 ? slice.content.firstChild : null;
  for (let d = slice.openStart; node && d > 0 && !node.type.spec.code; d--) node = node.childCount === 1 ? node.firstChild : null;
  if (node?.type.spec.code && slice.openStart > 0) return node.textContent;
  let content = slice.content.toJSON() || [];
  if (slice.content.firstChild?.type.spec.tableRole === 'row') content = [{ type: 'table', content }];
  if (!content.length) return '';
  const { json, put } = holdMarkedAtoms({ type: 'doc', content: content.map(tidyBreaks) });
  const text = put(editor.markdown.serialize(json)).replace(/^\n+|\n+$/g, '');
  return text.split(WIKILINK_PIPE).join(content.some(n => n.type === 'table') ? '\\|' : '|');
}

// ── Routing ──────────────────────────────────────────────────────────────────

const filesOf = data => Array.from(data?.files || []);
const textOf = data => data?.getData('text/plain') || data?.getData('text/uri-list')?.replace(/\r?\n/g, ' ') || '';

// VS Code's language of the copied text ('' for none).
function vscodeMode(data) {
  try {
    const mode = JSON.parse(data?.getData('vscode-editor-data') || 'null')?.mode;
    return typeof mode === 'string' ? mode : '';
  } catch {
    return '';
  }
}

// The text as paragraphs of text, as Ctrl+Shift+V pastes it.
function plainSlice(schema, text) {
  const paras = text.replace(/\r\n?/g, '\n').split(/\n+/)
    .map(line => schema.nodes.paragraph.create(null, line ? schema.text(line) : null));
  return paras.length ? Slice.maxOpen(Fragment.from(paras)) : Slice.empty;
}

function put(view, slice, at = null) {
  if (!slice || !slice.size) return true;
  const tr = view.state.tr;
  if (at !== null) tr.setSelection(TextSelection.near(tr.doc.resolve(at)));
  // No uiEvent: Tiptap's paste rules would make **x** in a text bold (the text is read already).
  tr.replaceSelection(slice).scrollIntoView().setMeta('paste', true);
  view.dispatch(tr);
  return true;
}

const inTable = state => !!state.selection.$anchorCell || inCell(state.selection.$from);
const cellsIn = slice => {
  const first = slice.content.firstChild;
  return slice.content.childCount >= 1 && /^(table|row|cell|header_cell)$/.test(first?.type.spec.tableRole || '');
};

// The other plugins' handlePaste, in order, each failure taken as no.
function passOn(view, event, slice) {
  for (const plugin of view.state.plugins) {
    if (plugin.spec.key === KEY || !plugin.props.handlePaste) continue;
    try {
      if (plugin.props.handlePaste.call(plugin, view, event, slice)) return true;
    } catch (e) {
      console.error('visual editor: a paste handler failed', e);
    }
  }
  return false;
}

export const zvPaste = Extension.create({
  name: 'zvPaste',
  priority: 1000,
  addOptions() { return { embeds: undefined, page: () => '' }; },
  addProseMirrorPlugins() {
    const { editor } = this;
    const { embeds, page } = this.options;
    const routes = new WeakMap();   // view → { ours, failed } of the HTML just cleaned
    const read = (text, $ctx, keepBlocks) => readPasted(editor, embeds, text, $ctx, keepBlocks) || plainSlice(editor.schema, text);
    const images = new WeakMap();   // view → the counts of the paste's images, when its HTML's are kept
    // A new paste or drop. Its HTML's images are kept unless its files go up instead (uploads.js).
    const fresh = (view, event) => {
      routes.delete(view);
      clearPasteMarks();
      images.delete(view);
      const data = event.clipboardData || event.dataTransfer;
      try {
        if (data && !(filesOf(data).length && !htmlHasText(data.getData('text/html')))) images.set(view, { remote: 0, dropped: 0, files: new Map() });
      } catch (e) {
        console.error('visual editor: a paste could not be read', e);   // its images go
      }
      return false;
    };
    // After the paste's transaction (dispatched in the event): its chips
    // that are in the page go up, what became of its images is said, and
    // its marks go.
    const landed = (view, chips, counts) => {
      clearPasteMarks();
      const doc = view.state.doc, inDoc = new Set();
      doc.descendants(n => { if (n.type.name === 'zvUpload') inDoc.add(n.attrs.id); });
      const up = chips.filter(c => inDoc.has(c.id));
      if (up.length) uploadChips(editor, up, { page, unique: true });
      if (doc === counts.before) return;   // nothing pasted (the text route, another handler's files)
      const said = [counts.remote && (counts.remote > 1 ? `${counts.remote} images from other sites became links` : '1 image from another site became a link'),
        counts.dropped && `${counts.dropped} image${counts.dropped > 1 ? 's' : ''} could not be pasted`].filter(Boolean);
      if (said.length) showToast(`${said.join('; ')}.`);
    };
    let serializer = null;

    function route(view, event, slice) {
      const data = event.clipboardData;
      const html = data?.getData('text/html') || '', text = textOf(data);
      const seen = routes.get(view);
      routes.delete(view);
      if (filesOf(data).length && !htmlHasText(html)) return false;   // uploads.js
      const { selection } = view.state;
      if (selection.$from.parent.type.spec.code) return put(view, slice);   // as it is
      const mode = vscodeMode(data);
      if (mode === 'markdown') return put(view, read(text, selection.$from));
      if (mode) {
        const { schema } = view.state;
        const code = schema.nodes.codeBlock.create({ language: safeLanguage(mode) }, text ? schema.text(text.replace(/\r\n?/g, '\n')) : null);
        return put(view, new Slice(Fragment.from(code), 0, 0));
      }
      if (!seen) {
        // A web address over a selection: Link makes the selection a link.
        if (!selection.empty && /^\S+$/.test(text.trim()) && linkHref(text) && passOn(view, event, slice)) return true;
        return put(view, slice);
      }
      if (seen.failed) return put(view, read(text, selection.$from));
      // Cells into a table: the tables' handler fills its cells (ours: from the markdown's table).
      if (inTable(view.state)) {
        const cells = seen.ours ? read(text, selection.$from, true) : slice;
        const one = cells.content.childCount === 1 && cells.content.firstChild.type.name === 'table';
        if (cellsIn(cells) && passOn(view, event, one ? new Slice(cells.content, 0, 0) : cells)) return true;
      }
      return put(view, seen.ours ? read(text, selection.$from) : slice);
    }

    return [new Plugin({
      key: KEY,
      props: {
        handleDOMEvents: { paste: fresh, drop: fresh },
        transformPastedHTML(html, view) {
          try {
            const { html: clean, ours } = cleanPastedHTML(html, images.get(view));
            routes.set(view, { ours, failed: false });
            return clean;
          } catch (e) {
            console.error('visual editor: a pasted HTML could not be read', e);
            routes.set(view, { ours: false, failed: true });
            return '';
          }
        },
        transformPasted(slice, view) {
          const counts = images.get(view);
          images.delete(view);
          if (!counts) { clearPasteMarks(); return slice; }
          const chips = [];
          slice.content.descendants(n => { if (n.type.name === 'zvUpload') chips.push({ id: n.attrs.id, file: counts.files.get(n.attrs.id) }); });
          counts.before = view.state.doc;
          queueMicrotask(() => landed(view, chips.filter(c => c.file), counts));
          return slice;
        },
        clipboardTextParser(text, $ctx, plain) {
          try {
            return plain ? null : readPasted(editor, embeds, text, $ctx);
          } catch (e) {
            console.error('visual editor: a pasted text could not be read', e);
            return null;
          }
        },
        clipboardTextSerializer(slice) {
          try {
            return sliceMarkdown(editor, slice);
          } catch (e) {
            console.error('visual editor: a copy could not be written as markdown', e);
            return null;
          }
        },
        // The editor's own HTML, each top-level element marked ours.
        clipboardSerializer: {
          serializeFragment(fragment, options, target) {
            serializer ||= DOMSerializer.fromSchema(editor.schema);
            const out = serializer.serializeFragment(fragment, options, target);
            for (const el of out.children || []) el.setAttribute('data-zv-copy', '');
            return out;
          },
        },
        handlePaste(view, event, slice) {
          try {
            return route(view, event, slice);
          } catch (e) {
            console.error('visual editor: the paste failed, pasted as text', e);
            try { return put(view, plainSlice(view.state.schema, textOf(event.clipboardData))); } catch { return true; }
          }
        },
        handleDrop(view, event, slice, moved) {
          const seen = routes.get(view);
          routes.delete(view);
          const data = event.dataTransfer;
          if (moved || view.dragging || !seen || (!seen.ours && !seen.failed)) return false;
          if (filesOf(data).length && !htmlHasText(data.getData('text/html'))) return false;
          const at = view.posAtCoords({ left: event.clientX, top: event.clientY });
          if (!at) return true;
          event.preventDefault();
          try {
            return put(view, read(textOf(data), view.state.doc.resolve(at.pos)), at.pos);
          } catch (e) {
            console.error('visual editor: the drop failed', e);
            return true;
          }
        },
      },
    })];
  },
});
