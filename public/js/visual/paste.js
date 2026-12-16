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
//   one (linkHref), any other link left as its text.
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
import { WIKILINK_PIPE, holdMarkedAtoms, safeLanguage } from './nodes.js';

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

// The steps a foreign HTML goes through, in order. (Office's lists, styles
// and images go before keepAttributes, which takes away what they read.)
const CLEAN = [
  doc => doc.querySelectorAll(`${DROP_TAGS}, o\\:p`).forEach(el => el.remove()),
  dropComments,
  cleanLinks,
  keepAttributes,
];

// html as the editor may parse it, and whether it is ours.
export function cleanPastedHTML(html) {
  const doc = new window.DOMParser().parseFromString(html, 'text/html');   // inert: nothing runs or loads
  const ours = [...doc.body.querySelectorAll('*')].some(isOurs);
  for (const step of CLEAN) step(doc);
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
  addOptions() { return { embeds: undefined }; },
  addProseMirrorPlugins() {
    const { editor } = this;
    const embeds = this.options.embeds;
    const routes = new WeakMap();   // view → { ours, failed } of the HTML just cleaned
    const read = (text, $ctx, keepBlocks) => readPasted(editor, embeds, text, $ctx, keepBlocks) || plainSlice(editor.schema, text);
    const fresh = view => { routes.delete(view); return false; };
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
            const { html: clean, ours } = cleanPastedHTML(html);
            routes.set(view, { ours, failed: false });
            return clean;
          } catch (e) {
            console.error('visual editor: a pasted HTML could not be read', e);
            routes.set(view, { ours: false, failed: true });
            return '';
          }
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
