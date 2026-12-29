// ── The visual surface ───────────────────────────────────────────────────────
// The editor surface's interface (docs/spec/editor.md, How it works; the
// markdown one is surface-markdown.js) over Tiptap: the page shown as it
// reads, written back as it was written.
//
// The page is cut into its top-level blocks (blocks.js). Each block's
// top-level nodes carry its number (attribute blk); getText writes a run of
// nodes of one block as the block's source when they are the very nodes it
// was opened as (ProseMirror keeps an untouched node the same object), and
// serializes only the runs that changed, keeping their lines where they say
// the same (keepLines). markSaved makes a saved edit a block of its own, so
// it stays as saved and getText stays cheap.
//
// opts: embedKinds (the embeds' names, data-embed-kinds), label (the
// textbox's aria-label), lang (the wiki's locale, the text's language),
// page and folder (the page's slug and its data-folder: which pages
// completion and the link dialog offer; its uploads go to page), actions
// (the editor's own: the toolbar's buttons, toolbar.js, and follow(inner),
// Enter on a selected wikilink chip).
//
// `editor` is a member for the tests (tests/e2e/test_visual_roundtrip.py):
// they edit through it as a user's keys would.
import { Decoration, DecorationSet, Editor, EditorState, Extension, Markdown, NodeSelection, Plugin, PluginKey, TextSelection } from '../../vendor/tiptap/tiptap.js';
import { CantRead, embedPatterns, keepLines, readBlocks, splitSoftBreaks, tidyBreaks } from './blocks.js';
import { escapeThenTab, visualToolbar } from './toolbar.js';
import { WIKILINK_PIPE, holdMarkedAtoms, listStart, openFrontBox, readMarksOnAtoms, typedInBox, writeTextAsWritten, zoneExtensions } from './nodes.js';
import { zvPaste } from './paste.js';
import { zoneCompletion } from './complete.js';
import { zoneLinkDialog } from './linkdialog.js';
import { TickStamp } from './ticks.js';
import { attachFiles, uploading, uploadsDone, visualUploads } from './uploads.js';
import { changedRuns } from '../linediff.js';
import { scrollerOf, shownBox } from '../util.js';
import { visualPlaces } from './places.js';

export { CantRead };

// A transaction of markSaved: it renumbers, it changes no text.
const SAVED = 'zvMarkSaved';
// prosemirror-history's closeHistory key (not exported by the bundle).
const CLOSE_HISTORY = 'closeHistory$';

// The doc's top-level nodes in runs of one block: { blk, nodes, from, to }.
function runsOf(doc) {
  const runs = [];
  doc.forEach((node, pos) => {
    const blk = node.attrs.blk ?? null;
    const last = runs[runs.length - 1];
    if (last && blk !== null && last.blk === blk) {
      last.nodes.push(node);
      last.to = pos + node.nodeSize;
    } else {
      runs.push({ blk, nodes: [node], from: pos, to: pos + node.nodeSize });
    }
  });
  return runs;
}

// A block's nodes in parts serialized each, joined by a newline: tight
// checklists and bullet lists next to each other in one block are one list
// in markdown (as the reader has it, or a checklist cut around task
// references and put back), written without the blank line between them
// that would make it loose.
const tightBullets = n => /^(bulletList|taskList)$/.test(n.type.name) && !n.attrs.loose;
function writeParts(nodes) {
  const parts = [];
  nodes.forEach((n, i) => {
    const prev = nodes[i - 1];
    if (prev && !(tightBullets(n) && tightBullets(prev))) parts[parts.length - 1].push(n);
    else parts.push([n]);
  });
  return parts;
}

// The surface's block map: blocks by number ({ raw, after, kind, nodes,
// next }: next the number of the block after it when read), never dropped
// while the page is open (an undo brings back nodes of old numbers).
function blockMap(editor, embeds) {
  const map = { blocks: new Map(), head: '', nextId: 0 };
  const md = editor.markdown;

  // A text's blocks, numbered, with their nodes as JSON.
  map.read = text => {
    const { head, blocks } = readBlocks(text, { lex: s => md.createLexer().lex(s), parse: t => md.parseTokens([t]), embeds });
    for (const b of blocks) {
      b.id = map.nextId++;
      for (const n of b.content) n.attrs = { ...n.attrs, blk: b.id };
    }
    blocks.forEach((b, i) => { b.next = blocks[i + 1]?.id ?? null; });
    return { head, blocks };
  };
  map.add = blocks => { for (const b of blocks) map.blocks.set(b.id, { id: b.id, raw: b.raw, after: b.after, kind: b.kind, next: b.next, nodes: [] }); };
  // Which nodes each of the blocks numbered ids is now.
  map.snapshot = ids => {
    for (const id of ids) if (map.blocks.has(id)) map.blocks.get(id).nodes = [];
    editor.state.doc.forEach(node => {
      const b = ids.has(node.attrs.blk) ? map.blocks.get(node.attrs.blk) : null;
      if (b) b.nodes.push(node);
    });
  };
  map.kept = run => {
    const b = run.blk === null ? null : map.blocks.get(run.blk);
    return !!b && b.nodes.length === run.nodes.length && b.nodes.every((n, i) => n === run.nodes[i]);
  };
  // A run as markdown: its source if kept, else serialized and line-kept.
  map.write = run => {
    const b = run.blk === null ? null : map.blocks.get(run.blk);
    if (map.kept(run)) return b.raw;
    if (run.nodes.length === 1 && run.nodes[0].type.name === 'blockRaw') return run.nodes[0].attrs.src;   // as written in its box
    if (run.nodes.every(n => n.type.name === 'paragraph' && !n.childCount)) return '';   // as the trailing one
    let text = writeParts(run.nodes).map(nodes => {
      const { json, put } = holdMarkedAtoms({ type: 'doc', content: nodes.map(n => tidyBreaks(n.toJSON())) });
      return put(md.serialize(json)).replace(/^\n+|\n+$/g, '');
    }).join('\n');
    text = text.split(WIKILINK_PIPE).join(run.nodes.some(n => n.type.name === 'table') ? '\\|' : '|');
    return b ? keepLines(b.raw, text) : text;
  };
  // The page's pieces ({ run, text, kept, block, after }) and its text.
  map.pieces = () => {
    const pieces = runsOf(editor.state.doc).map(run => ({ run, text: map.write(run), kept: map.kept(run),
      block: run.blk === null ? null : map.blocks.get(run.blk) ?? null }))
      .filter(p => p.kept || p.text.trim());
    // The frontmatter is read only at the page's start (frontFirst keeps it there).
    if (pieces.findIndex(p => p.run.nodes.some(isFrontmatter)) > 0) throw new Error('the frontmatter is not first');
    let text = map.head;
    pieces.forEach((p, i) => {
      p.after = afterOf(p, pieces[i + 1]);
      text += p.text + p.after;
    });
    return { pieces, text };
  };
  return map;
}

// The blank lines after a piece: its block's, unless what follows it now
// isn't what followed it (then at least a blank line, so the two don't
// run together), or nothing does (one newline).
function afterOf(p, next) {
  if (!next) return p.block && p.block.next === null ? p.block.after : '\n';
  if (p.block && p.block.next !== null && next.run.blk === p.block.next) return p.block.after;
  const after = p.block ? p.block.after : '';
  return /\n\n$/.test(after) ? after : '\n\n';
}

const isFrontmatter = n => n.type.name === 'blockRaw' && n.attrs.kind === 'frontmatter';

const boxSelected = state => state.selection instanceof NodeSelection && state.selection.node.type.name === 'blockRaw';

const frontSelected = state => boxSelected(state) && isFrontmatter(state.selection.node);

// tr with its selection, a box, made a caret beside it: at the start of
// the paragraph after the frontmatter's (nothing may go before it), on a
// line of its own before any other box (an empty paragraph there, or a
// new one); never in the box, which text put in would replace.
function caretBesideBox(tr) {
  const { from, to, node } = tr.selection;
  const { paragraph } = tr.doc.type.schema.nodes;
  if (isFrontmatter(node)) {
    if (tr.doc.nodeAt(to)?.type !== paragraph) tr.insert(to, paragraph.create());
    return tr.setSelection(TextSelection.create(tr.doc, to + 1));
  }
  const before = tr.doc.resolve(from).nodeBefore;
  if (before?.type === paragraph && before.content.size === 0) return tr.setSelection(TextSelection.create(tr.doc, from - 1));
  tr.insert(from, paragraph.create());
  return tr.setSelection(TextSelection.create(tr.doc, from + 1));
}

// The frontmatter box stays the page's first block: an edit that would
// put anything before it (text typed at the gap cursor above it) is
// refused, as is one that puts it inside another block (a quote or a list
// around it would make it text). Taking it out is an edit like any other
// (Backspace or Delete on it selected, Edit as markdown emptied).
// Enter or Space on it selected opens it, its first field focused. Before
// the kit's keys (priority).
const frontFirst = Extension.create({
  name: 'zvFrontFirst',
  priority: 1100,
  addKeyboardShortcuts() {
    const open = ({ editor }) => frontSelected(editor.state) && openFrontBox(editor);
    return { Enter: open, Space: open };
  },
  addProseMirrorPlugins() {
    const misplaced = doc => {
      let bad = false;
      doc.descendants((n, pos, parent, i) => {
        if (bad || n.isTextblock) return false;
        if (isFrontmatter(n) && (parent !== doc || i > 0)) bad = true;
        return !bad;
      });
      return bad;
    };
    return [new Plugin({ filterTransaction: tr => !tr.docChanged || !misplaced(tr.doc) })];
  },
});

// While a box is the selected node (a click on it, the arrow into it, a
// page opened with no text before it), text typed, composed by an input
// method or pasted goes beside it (caretBesideBox), never over it: a
// letter typed took a whole task list or table out. Backspace and Delete
// still take the box out. Before the kit's paste (priority).
const boxKeepsText = Extension.create({
  name: 'zvBoxKeepsText',
  priority: 1100,
  addProseMirrorPlugins() {
    // Not in a read-only editor (a task's notes), where the DOM's
    // handlers still run.
    const stepOut = view => {
      if (view.editable && boxSelected(view.state)) view.dispatch(caretBesideBox(view.state.tr));
      return false;
    };
    const INSERTS = /^insert(Text|ReplacementText|CompositionText|FromPaste)$/;
    return [new Plugin({
      props: {
        // An input method's key: Chromium puts the first composed letter
        // where the selection was before compositionstart is told. Not
        // keyCode 229 alone: Android's keyboards send it for Backspace too.
        handleKeyDown: (view, e) => e.key === 'Process' && stepOut(view),
        handleTextInput(view, from, to, text) {
          if (!boxSelected(view.state)) return false;
          view.dispatch(caretBesideBox(view.state.tr).insertText(text).scrollIntoView());
          return true;
        },
        handleDOMEvents: {
          paste: stepOut,
          compositionstart: stepOut,
          beforeinput: (view, e) => INSERTS.test(e.inputType) && stepOut(view),
        },
      },
    })];
  },
});

// Enter on a selected wikilink chip follows it (actions.follow), as Enter
// inside a [[wikilink]] does in the markdown editor.
function followOnEnter(actions) {
  return Extension.create({
    name: 'zvFollowOnEnter',
    addKeyboardShortcuts() {
      return { Enter: ({ editor }) => {
        const { node } = editor.state.selection;
        if (node?.type.name !== 'wikilink' || !actions.follow) return false;
        actions.follow(node.attrs.inner);
        return true;
      } };
    },
  });
}

// The caret scrolled to stops below what sticks at the window's top while
// editing, the site's top bar: the root's scroll-padding-top (style.css,
// Top bar). ProseMirror's own scrolling, which runs after (false), would
// leave a line typed on just above the window under the bar.
function scrollBelowTopBar(view) {
  const pad = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;
  const { top } = view.coordsAtPos(view.state.selection.head);
  if (pad && top < pad) window.scrollBy(0, top - pad - 5);
  return false;
}

// The blocks another's changes brought in (applyText's fresh ones) marked
// for FRESH_MS (zv-fresh, a node decoration: no change to the doc, the
// selection or the history), mapped through the edits after; a meta
// { add: decorations } or { drop: id } on a transaction. A mark that
// fails is only a mark not shown: its state is then empty.
const FRESH = new PluginKey('zvFresh');
const FRESH_MS = 4000;
const freshMarks = Extension.create({
  name: 'zvFresh',
  addProseMirrorPlugins() {
    return [new Plugin({
      key: FRESH,
      state: {
        init: () => DecorationSet.empty,
        apply(tr, set) {
          try {
            const meta = tr.getMeta(FRESH);
            set = set.map(tr.mapping, tr.doc);
            if (meta?.add) return set.add(tr.doc, meta.add);
            if (meta?.drop !== undefined) return set.remove(set.find(undefined, undefined, spec => spec.zvFresh === meta.drop));
            return set;
          } catch (e) {
            console.error('visual editor: the fresh blocks could not be marked', e);
            return DecorationSet.empty;
          }
        },
      },
      props: { decorations: state => FRESH.getState(state) },
    })];
  },
});

let freshId = 0;

// The doc's top-level nodes of the blocks numbered ids (those applyText
// put in) marked fresh, unmarked after FRESH_MS. A step of its
// own after the text is in: a failure here never stops the text.
function markFresh(editor, ids) {
  try {
    const id = freshId++, add = [];
    editor.state.doc.forEach((node, pos) => {
      if (ids.has(node.attrs.blk)) add.push(Decoration.node(pos, pos + node.nodeSize, { class: 'zv-fresh' }, { zvFresh: id }));
    });
    if (!add.length) return;
    editor.view.dispatch(editor.state.tr.setMeta(FRESH, { add }).setMeta('addToHistory', false));
    setTimeout(() => {
      if (!editor.isDestroyed) editor.view.dispatch(editor.state.tr.setMeta(FRESH, { drop: id }).setMeta('addToHistory', false));
    }, FRESH_MS);
  } catch (e) {
    console.error('visual editor: the fresh blocks could not be marked', e);
  }
}

// The editor: Tiptap with Zonewiki's nodes, its textbox labelled, in the
// text's language, spell-checked and its sentences capitalized.
function makeEditor(host, { embedKinds, label, lang, page, folder, actions }) {
  const editor = new Editor({
    element: host,
    extensions: [...zoneExtensions({ embedKinds, page }), Markdown, frontFirst, boxKeepsText,
      zoneCompletion.configure({ page, folder }), zoneLinkDialog.configure({ page, folder }),
      ...visualUploads(() => page || ''), TickStamp, freshMarks, followOnEnter(actions), zvPaste.configure({ embeds: embedPatterns(embedKinds), page: () => page || '' })],
    content: '',
    editorProps: { attributes: { role: 'textbox', 'aria-multiline': 'true', 'aria-label': label, spellcheck: 'true',
      autocorrect: 'on', autocapitalize: 'sentences', ...(lang ? { lang } : {}) },
      handleScrollToSelection: scrollBelowTopBar },
  });
  writeTextAsWritten(editor.markdown);
  readMarksOnAtoms(editor.markdown);
  return editor;
}

// The doc for a map's blocks; CantRead if they make no valid one.
function docOf(editor, blocks) {
  const content = blocks.flatMap(b => b.content);
  try {
    const doc = editor.schema.nodeFromJSON({ type: 'doc', content: content.length ? content : [{ type: 'paragraph' }] });
    doc.check();
    return doc;
  } catch (e) {
    throw new CantRead(`a block makes no valid node (${e.message})`);
  }
}

// visualSurface: the surface on host (a div.zv-host.page-content), empty
// until setText.
export function visualSurface(host, { embedKinds = [], label = 'Page text', lang = '', page = null, folder, actions = {} } = {}) {
  const editor = makeEditor(host, { embedKinds, label, lang, page, folder, actions });
  host.before(visualToolbar(editor, { actions }).element);
  escapeThenTab(host);
  const map = blockMap(editor, embedPatterns(embedKinds));
  const inputs = [];
  const placedRanges = new Set();
  let rev = 0, disabled = false, places = null;
  // setReadOnly: whether the editor had the focus when it was made read-only.
  let refocus = false;
  const placesOf = () => (places ||= visualPlaces(editor, host, map));

  editor.on('transaction', ({ transaction: tr }) => {
    if (!tr.docChanged) return;
    for (const r of placedRanges) { r.from = tr.mapping.map(r.from, 1); r.to = Math.max(r.from, tr.mapping.map(r.to, -1)); }
    if (tr.getMeta(SAVED)) return;
    rev++;
    for (const cb of inputs) cb();
  });

  // A new state: not undoable, no onInput. Its selection is at the text's
  // start, past the frontmatter's box where text follows it (the box
  // selected otherwise: a letter typed goes after it, boxKeepsText).
  function setText(text) {
    const { head, blocks } = map.read(text);
    const doc = docOf(editor, blocks);
    const first = doc.firstChild;
    const selection = first.type.name === 'blockRaw' && first.attrs.kind === 'frontmatter'
      ? TextSelection.findFrom(doc.resolve(first.nodeSize), 1, true) || undefined : undefined;
    editor.view.updateState(EditorState.create({ doc, selection, plugins: editor.state.plugins }));
    map.blocks = new Map();
    map.head = head;
    map.add(blocks);
    map.snapshot(new Set(blocks.map(b => b.id)));
    rev++;
  }

  // Never throws: null when the doc can't be written (the caller then
  // saves nothing, so the visual edits aren't lost to a stale text).
  function getText() {
    try {
      return map.pieces().text;
    } catch (e) {
      console.error('visual editor: the page could not be written', e);
      return null;
    }
  }

  // Each edited run a block of its own, its saved text its source, when
  // nothing changed since the save of revision r.
  function markSaved(r) {
    if (r !== rev) return;
    const { pieces } = map.pieces();
    const tr = editor.state.tr, ids = new Set();
    for (const p of pieces) {
      if (p.kept) continue;
      const id = map.nextId++;
      map.blocks.set(id, { id, raw: p.text, after: p.after, kind: p.block?.kind || 'new', next: null, nodes: [] });
      p.block = map.blocks.get(id);
      ids.add(id);
      for (let pos = p.run.from, i = 0; i < p.run.nodes.length; pos += p.run.nodes[i++].nodeSize) {
        tr.setNodeMarkup(pos, undefined, { ...p.run.nodes[i].attrs, blk: id });
      }
    }
    pieces.forEach((p, i) => { p.block.next = pieces[i + 1]?.block.id ?? null; p.block.after = p.after; });
    if (!ids.size) return;
    editor.view.dispatch(tr.setMeta(SAVED, true).setMeta('addToHistory', false));
    map.snapshot(ids);
  }

  return {
    element: host,
    editor,
    getText,
    setText,
    // The text it shows already: nothing changes (no undo step, no node).
    applyText: (text, opts) => { if (text !== getText()) keepingReadLine(editor.view, () => applyText(editor, map, text, opts)); },
    onInput: cb => { inputs.push(cb); },
    revision: () => rev,
    // An input method's composition open, or something typed in a box, not
    // applied (read-only, nothing is being typed): nothing put in meanwhile.
    composing: () => editor.view.composing || (editor.isEditable && typedInBox(editor)),
    markSaved,
    focus({ atEnd = false, preventScroll = false } = {}) {
      editor.commands.focus(atEnd ? 'end' : null, { scrollIntoView: !preventScroll });
    },
    hasFocus: () => editor.view.hasFocus(),
    // Not editable drops ProseMirror's focus (the markdown textarea keeps
    // it): writable again, the focus it had comes back, at its selection,
    // so keys typed after a refused Done go where they went.
    setReadOnly: b => {
      if (b && editor.isEditable) refocus = editor.view.hasFocus();
      editor.setEditable(!b);
      if (!b && refocus) editor.view.focus();
      if (!b) refocus = false;
    },
    get disabled() { return disabled; },
    set disabled(b) {
      disabled = !!b;
      editor.setEditable(!disabled);
      host.classList.toggle('zv-disabled', disabled);
    },
    selectedBlock: () => selectedBlock(editor, placedRanges),
    wikilinkAtCaret: () => wikilinkAtCaret(editor.state.selection),
    attach: () => attachFiles(editor, () => page || ''),
    uploading: () => uploading(editor),
    uploadsDone: () => uploadsDone(editor),
    taskListTarget: () => taskListTarget(editor, placedRanges),
    // Where the others are (places.js), made at the first question.
    caretLine: () => placesOf().caretLine(),
    showPlaces: list => placesOf().show(list),
  };
}

// ── Merge on save ────────────────────────────────────────────────────────────

// The doc made the text's: a block a shortest diff of the blocks' texts
// keeps (changedRuns) keeps the run's nodes (an unedited one renumbered
// if what follows it changed, an edited one, the block typed in, taking
// the block's number: its nodes are that text now); the rest are
// replaced where they differ (replaceChanged: a caret in the paragraph
// or list they changed stays on its character), in one transaction that
// maps the selection (each end by itself: keepEnds) and is no undo step
// (their change isn't the user's to undo). A pending
// upload's chip in a replaced run goes where its place maps to. The blocks
// put in (no run kept for them: another's changes) are then marked fresh
// for a while (markFresh) when marked (another user's change; not the
// user's own text put back). Throws CantRead.
function applyText(editor, map, text, { marked = false } = {}) {
  const { head, blocks } = map.read(text);
  const runs = runsOf(editor.state.doc);
  const raws = runs.map(run => {
    run.edited = !map.kept(run);
    return run.edited ? map.write(run) : map.blocks.get(run.blk).raw;
  });
  // Each new block: the old run it keeps, by a shortest diff of their
  // texts (the line diff's, a block an item), or none. The runs of the
  // selection's ends (the caret's, the head's, first) kept where they can be.
  const { selection } = editor.state, runAt = pos => runs.find(r => r.from <= pos && pos < r.to);
  const caretRun = runAt(selection.head), anchorRun = selection.empty ? null : runAt(selection.anchor);
  const ends = [caretRun, anchorRun].filter((r, i, rs) => r && rs.indexOf(r) === i);
  const at = keptAt(raws, blocks.map(b => b.raw), ends.map(r => runs.indexOf(r)));
  const items = blocks.map((b, j) => (at[j] === undefined ? { b } : { b, run: runs[at[j]] }));
  docOf(editor, blocks.filter((b, i) => !items[i].run));   // CantRead before anything changes
  const tr = editor.state.tr, put = new Set(), renumbered = new Set();
  // The editor's empty last paragraph (Tiptap's trailingNode) stays: it
  // writes nothing, and the user's step that put it in, still in their
  // history, would take out what replaced it on an undo. With the caret
  // in it, it is the user's own (replaceBetween).
  const { doc } = editor.state, last = doc.lastChild;
  const trailing = isBlank(last) && caretRun?.nodes[0] !== last ? last.nodeSize : 0;
  const anchors = [{ run: { to: 0 }, index: -1 }, ...items.map((it, index) => ({ ...it, index })).filter(it => it.run),
    { run: { from: doc.content.size - trailing }, index: items.length }];
  for (let k = anchors.length - 1; k > 0; k--) {
    const a = anchors[k - 1], z = anchors[k];
    const between = items.slice(a.index + 1, z.index).map(it => ({ id: it.b.id, nodes: it.b.content.map(n => editor.schema.nodeFromJSON(n)) }));
    const was = map.blocks.get(z.run.blk), spaced = !!z.b && !!was && was.after !== z.b.after;
    if (z.b && (z.run.edited || spaced)) {
      // Only a new number where the blank lines after it stay (renumbered):
      // an undo that puts the old one back changes nothing of theirs.
      const n = tr.steps.length;
      retag(tr, z.run, z.b.id);
      if (!spaced) for (let i = n; i < tr.steps.length; i++) renumbered.add(i);
    }
    else if (z.b) z.b.id = z.run.blk;
    if (!between.length && a.run.to === z.run.from) continue;
    replaceBetween(tr, a.run.to, z.run.from, between, ends.filter(r => a.run.to <= r.from && r.to <= z.run.from));
    for (const b of between) put.add(b.id);
  }
  if (!tr.doc.childCount) tr.insert(0, editor.schema.nodes.paragraph.create());
  keepUploadChips(editor.state.doc, tr);
  if (!selection.empty && selection instanceof TextSelection) keepEnds(tr, selection);
  blocks.forEach((b, i) => { b.next = blocks[i + 1]?.id ?? null; });
  map.head = head;
  map.add(blocks.filter(b => !map.blocks.has(b.id) || map.blocks.get(b.id).raw !== b.raw));
  for (const b of blocks) Object.assign(map.blocks.get(b.id), { next: b.next });
  // Not the user's to undo: kept out of the history (addToHistory false),
  // which maps the user's steps before it through it, so an undo takes
  // back their own typing and leaves these lines in; the typing after
  // starts a step of its own (prosemirror-history's closeHistory meta).
  // A step of the user's it touched is dropped (dropTouchedSteps).
  if (tr.docChanged) {
    editor.view.dispatch(tr.setMeta('addToHistory', false).setMeta(CLOSE_HISTORY, true));
    dropTouchedSteps(editor, tr, renumbered);
  }
  map.snapshot(new Set(blocks.map(b => b.id)));
  if (marked && put.size) markFresh(editor, put);
  return tr;
}

// The line the person reads kept where it is on screen while change()
// puts another's text in: the caret's line where the window (or the box
// the editor scrolls in) shows it, else the top line it shows, the
// scroller moved by what that line moved. The browser's scroll anchoring
// doesn't do it with the window at its top, nor when the element it holds
// on to is one the change replaced. A top line their change replaced is
// gone: the window then stays where it was (mapped to the change's end or
// start, or left to the browser's anchoring, it would move by what came
// in). Only a correction: a failure to measure never keeps their text
// out. change() gives its transaction.
function keepingReadLine(view, change) {
  let read = null;
  try { read = readLine(view); } catch (e) { console.error('visual editor: the line read', e); }
  const tr = change();
  if (!read || !tr.docChanged) return;
  try {
    const mapped = read.caret ? null : tr.mapping.mapResult(read.pos);
    const dy = mapped?.deleted ? read.scrolled - scrolledOf(read.scroller)
      : view.coordsAtPos(mapped ? mapped.pos : view.state.selection.head).top - read.top;
    if (Math.abs(dy) >= 1) read.scroller.scrollBy(0, dy);
  } catch (e) { console.error('visual editor: the line read', e); }
}

// The caret's line where it is shown, else the first line shown below
// the window's top bar (style.css, Top bar); null when none of the text is.
function readLine(view) {
  const scroller = scrollerOf(view.dom), box = shownBox(scroller), host = view.dom.getBoundingClientRect();
  const top = scroller === window ? parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0 : box.top;
  const caret = view.coordsAtPos(view.state.selection.head);
  if (caret.top >= top && caret.bottom <= box.bottom) return { scroller, caret: true, top: caret.top };
  const y = Math.max(top, host.top) + 1;
  const found = y < Math.min(box.bottom, host.bottom) && view.posAtCoords({ left: host.left + 1, top: y });
  return found ? { scroller, pos: found.pos, top: view.coordsAtPos(found.pos).top, scrolled: scrolledOf(scroller) } : null;
}

const scrolledOf = scroller => (scroller === window ? window.scrollY : scroller.scrollTop);

// For each item of b, the index of the item of a it keeps (undefined:
// none): alignment's; of equally short ones, one that keeps the items ss
// of a (the blocks of the selection's ends, the first before the other)
// where one does, never losing one alignment's keeps. A few of b's items
// equal to each are tried, each a diff of the items before and after the
// pair (keeping the other there).
const KEEP_TRIES = 4;
function keptAt(a, b, ss) {
  const at = alignment(a, b);
  const count = xs => xs.filter(i => i !== undefined).length, kept = count(at);
  for (const s of ss.filter(x => x >= 0 && !at.includes(x))) {
    const pairs = b.map((x, j) => j).filter(j => b[j] === a[s]).slice(0, KEEP_TRIES);
    for (const j of pairs) {
      const tail = keptAt(a.slice(s + 1), b.slice(j + 1), ss.map(x => x - s - 1)).map(i => (i === undefined ? i : i + s + 1));
      const around = [...keptAt(a.slice(0, s), b.slice(0, j), ss.filter(x => x < s)), s, ...tail];
      if (count(around) >= kept && ss.every(x => !at.includes(x) || around.includes(x))) return around;
    }
  }
  return at;
}

// For each item of b, the index of the item of a that changedRuns keeps
// for it; past its edit limit (one run over the middle), equal items in
// that run kept by the first match (each of b's the first equal one of
// a's after the last kept), as no better is known. In the runs of a
// shortest diff that keeps none: it would have kept them.
function alignment(a, b) {
  const at = new Array(b.length);
  let i = 0, j = 0;
  for (const r of [...changedRuns(a, b), { from: b.length, to: b.length, oldFrom: a.length, oldTo: a.length }]) {
    while (j < r.from) at[j++] = i++;
    firstMatches(a, b, r, at);
    i = r.oldTo;
    j = r.to;
  }
  return at;
}

function firstMatches(a, b, run, at) {
  const where = new Map();
  for (let i = run.oldTo - 1; i >= run.oldFrom; i--) {
    if (!where.has(a[i])) where.set(a[i], []);
    where.get(a[i]).push(i);   // the first last
  }
  let last = run.oldFrom - 1;
  for (let j = run.from; j < run.to; j++) {
    const ats = where.get(b[j]) || [];
    while (ats.length && ats[ats.length - 1] <= last) ats.pop();
    if (ats.length) at[j] = last = ats.pop();
  }
}

// The runs from..to of tr.doc made the blocks between ({ id, nodes }):
// where the run of an end of the selection (cs: the caret's, the head's,
// first; then the anchor's) is among them, it is made the block most like
// it (the most text in common at their start and end) and the runs
// before and after it the blocks before and after that one, each so in
// turn, so a change in another block next to an end's is a change of its
// own; else all at once (replaceChanged).
function replaceBetween(tr, from, to, between, cs) {
  const flat = bs => bs.flatMap(b => b.nodes);
  if (!cs.length) {
    replaceChanged(tr, from, to, flat(between));
    return;
  }
  const [c, ...rest] = cs, after = rest.filter(r => r.from >= c.to), before = rest.filter(r => r.to <= c.from);
  if (isBlank(c.nodes[0]) && c.nodes.length === 1) {
    // An end in an empty paragraph of the user's (an Enter): it stays,
    // the blocks like the one before it before it, the rest after it.
    const prev = tr.doc.resolve(c.from).nodeBefore;
    const j = prev && c.from > from ? likest(tr.doc.slice(c.from - prev.nodeSize, c.from).content, between) : -1;
    replaceBetween(tr, c.to, to, between.slice(j + 1), after);
    replaceBetween(tr, from, c.from, between.slice(0, j + 1), before);
    return;
  }
  const j = likest(tr.doc.slice(c.from, c.to).content, between);
  if (j < 0) {
    replaceBetween(tr, from, to, between, rest);
    return;
  }
  replaceBetween(tr, c.to, to, between.slice(j + 1), after);
  const keep = emptyAtCaret(tr, c, between[j].nodes);
  if (keep) replaceKeeping(tr, c.from, c.to, between[j].nodes, keep);
  else replaceChanged(tr, c.from, c.to, between[j].nodes);
  replaceBetween(tr, from, c.from, between.slice(0, j), before);
}

// The caret in an empty item, or an empty paragraph in a quote or an
// item, of the run c (an Enter's) that nodes (the other's) have no
// counterpart of (fewer empty textblocks than c): the range of that item
// or paragraph, which stays the user's (replaceKeeping); else null.
function emptyAtCaret(tr, c, nodes) {
  const { empty, $head } = tr.selection;
  if (!empty || $head.depth < 2 || !$head.parent.isTextblock || $head.parent.content.size || $head.pos < c.from || $head.pos > c.to) return null;
  const blanks = f => { let k = 0; f.descendants(n => { if (n.isTextblock && !n.content.size) k++; }); return k; };
  if (blanks(tr.doc.content.constructor.from(nodes)) >= blanks(tr.doc.slice(c.from, c.to).content)) return null;
  const item = $head.depth > 2 && /^(listItem|taskItem)$/.test($head.node(-1).type.name) && $head.node(-1).childCount === 1;
  const d = item ? $head.depth - 1 : $head.depth;
  return { from: $head.before(d), to: $head.after(d) };
}

// replaceChanged of from..to with the range keep (the caret's empty item
// or paragraph) taken out first and put back where it maps to, before
// what came in there, the caret in it: the other's item or paragraph
// lands next to the user's, never into it.
function replaceKeeping(tr, from, to, nodes, keep) {
  const node = tr.doc.nodeAt(keep.from), off = tr.selection.head - keep.from, m = tr.mapping.maps.length;
  tr.delete(keep.from, keep.to);
  replaceChanged(tr, from, tr.mapping.slice(m).map(to), nodes);
  const at = tr.mapping.slice(m).map(keep.from, -1), $at = tr.doc.resolve(at);
  if (!$at.parent.canReplace($at.index(), $at.index(), tr.doc.content.constructor.from(node))) return;   // no place for it: it goes
  tr.insert(at, node);
  tr.setSelection(TextSelection.create(tr.doc, at + off));
}

// The index of the block of bs whose nodes have the most text in common
// with the fragment at their start and end, -1 where none has any.
function likest(fragment, bs) {
  const was = unnumbered(fragment);
  let best = -1, most = 0;
  bs.forEach((b, i) => {
    const now = unnumbered(fragment.constructor.from(b.nodes));
    const start = was.findDiffStart(now, 0);
    if (start === null) { best = i; most = Infinity; return; }
    const { a } = was.findDiffEnd(now);
    const same = Math.min(start + was.size - a, was.size, now.size);
    if (same > most) { best = i; most = same; }
  });
  return best;
}

// The top-level nodes from..to of tr.doc made nodes by replacing only
// what differs, their common start and end kept to the character (the
// blocks' numbers aside, set after), so the selection maps through as
// through typing: before the change it stays, after it it keeps its
// characters, inside it it goes to the end of what came in. Inside one
// text block, each run of change (changedRuns over inlineItems) is a
// replace of its own, so the text kept between two runs maps as typing
// would map it: text put in at a selection's end stays outside it.
// Where the fitted replace wouldn't give the nodes, the whole range is
// replaced.
function replaceChanged(tr, from, to, nodes) {
  const Fragment = tr.doc.content.constructor;
  const fresh = Fragment.from(nodes), probe = EditorState.create({ doc: tr.doc }).tr;
  const was = unnumbered(tr.doc.slice(from, to).content), now = unnumbered(fresh);
  const start = was.findDiffStart(now, 0);
  if (start !== null) {
    let { a: endA, b: endB } = was.findDiffEnd(now);
    const over = start - Math.min(endA, endB);   // a run repeated: the change after the common start
    if (over > 0) { endA += over; endB += over; }
    const doc = tr.doc.type.create(null, fresh);
    const old = inlineItems(tr.doc, from + start, from + endA), put = inlineItems(doc, start, endB);
    // A single character kept between two runs is chance (a word
    // rewritten): those runs are one, so a caret there goes to the end of
    // what came in; not where a held selection's end is at that character.
    const { empty, from: selFrom, to: selTo } = tr.selection, base = from + start;
    const held = (a, b) => !empty && [selFrom, selTo].some(e => e >= base + a && e <= base + b);
    const runs = (old && put ? changedRuns(old, put) : []).reduce((rs, r) => {
      const last = rs[rs.length - 1];
      if (last && r.oldFrom - last.oldTo < 2 && !held(last.oldTo, r.oldFrom)) Object.assign(last, { to: r.to, oldTo: r.oldTo });
      else rs.push({ ...r });
      return rs;
    }, []);
    try {
      if (runs.length > 1) {
        for (const r of runs.reverse()) probe.replace(base + r.oldFrom, base + r.oldTo, doc.slice(start + r.from, start + r.to));
      } else probe.replace(from + start, from + endA, doc.slice(start, endB));
    } catch {
      tr.replaceWith(from, to, nodes);   // a slice that doesn't fit there
      return;
    }
  }
  let pos = from;
  for (const n of nodes) {
    const at = probe.doc.nodeAt(pos);
    if (at && at.type === n.type && at.attrs.blk !== n.attrs.blk) probe.setNodeMarkup(pos, undefined, { ...at.attrs, blk: n.attrs.blk });
    pos += n.nodeSize;
  }
  if (!probe.doc.slice(from, from + fresh.size).content.eq(fresh)) {
    tr.replaceWith(from, to, nodes);
    return;
  }
  for (const step of probe.steps) tr.step(step);
}

// The positions from..to of doc as one string each (a character with its
// marks, a leaf node with its attributes), for changedRuns; null where
// they aren't all inline content of one text block.
function inlineItems(doc, from, to) {
  const $from = doc.resolve(from);
  if (!$from.parent.inlineContent || !$from.sameParent(doc.resolve(to))) return null;
  const items = [], marks = n => '\0' + JSON.stringify(n.marks);
  let ok = true;
  doc.nodesBetween(from, to, (n, pos) => {
    if (!n.isInline) return true;
    if (n.isText) for (let i = Math.max(from, pos); i < Math.min(to, pos + n.nodeSize); i++) items.push(n.text[i - pos] + marks(n));
    else if (n.isLeaf) items.push('\ufffc' + n.type.name + JSON.stringify(n.attrs) + marks(n));
    else ok = false;
    return false;
  });
  return ok ? items : null;
}

// The selection anchor..head (a TextSelection, not empty) through tr,
// each end mapped by itself, so it never covers what it didn't: text put
// in right at an end stays outside it; an end that lands between blocks
// (its block taken out, or replaced whole) goes back inside, to the
// nearest text of the selection, never outward (the join to a block
// beside it isn't selected). Where nothing of it is left (an end finds
// no text, or the ends meet), a caret where TextSelection's own mapping
// puts its head, or at the nearest text from there: that mapping itself
// could select a block (a rule) or text she never selected (an end
// inside a change that starts at the other end).
function keepEnds(tr, { anchor, head }) {
  const end = (pos, out) => {
    const $pos = tr.doc.resolve(tr.mapping.map(pos, -out));
    return $pos.parent.inlineContent ? $pos : TextSelection.findFrom($pos, -out, true)?.$head;
  };
  const $from = end(Math.min(anchor, head), -1), $to = end(Math.max(anchor, head), 1);
  if ($from && $to && $from.pos < $to.pos) {
    tr.setSelection(head < anchor ? new TextSelection($to, $from) : new TextSelection($from, $to));
    return;
  }
  const $head = tr.doc.resolve(tr.mapping.map(head));
  const $caret = $head.parent.inlineContent ? $head : (TextSelection.findFrom($head, 1, true) || TextSelection.findFrom($head, -1, true))?.$head;
  if ($caret) tr.setSelection(new TextSelection($caret));
}

// An empty paragraph of no block: it writes nothing.
const isBlank = n => n.type.name === 'paragraph' && !n.childCount && n.attrs.blk === null;

// The user's undo and redo steps that the change tr (just dispatched,
// kept out of the history) touched (renumbered: the steps that give a
// block whose text and spacing stay a new number; a block's other new
// attributes only where the step covers its start),
// dropped: prosemirror-history would map such a step over the other's
// text (an Enter's undo
// joining or deleting the paragraph or item put in where it split, the
// undo of a typed run deleting what was put in inside or at the end of
// it), so an undo of it does nothing rather than take that text. The
// history's state is replaced whole, as its own undo does (its plugin's
// meta). Fails closed: where that can't be done (the history's internals
// not as expected), the history is started afresh (its plugin taken out
// of the state and put back), so no undo takes the other's text.
function dropTouchedSteps(editor, tr, renumbered) {
  const plugins = editor.state.plugins, history = plugins.filter(p => p.key.startsWith('history$'));
  if (!history.length) return;   // no history: no undo
  try {
    if (history.length === 1) {
      dropTouchedStepsOf(editor, history[0], tr, renumbered);
      return;
    }
  } catch (e) {
    console.error('visual editor: the steps the change touched could not be dropped; undo starts afresh', e);
  }
  const { view } = editor;
  view.updateState(view.state.reconfigure({ plugins: plugins.filter(p => !history.includes(p)) }));
  view.updateState(view.state.reconfigure({ plugins }));
}

function dropTouchedStepsOf(editor, plugin, { mapping, steps }, renumbered) {
  const h = plugin.getState(editor.state);
  const changed = [];   // [from, to, strict]
  mapping.maps.forEach((m, i) => {
    if (renumbered.has(i)) return;
    const rest = mapping.slice(i + 1), s = steps[i];
    // New attributes: only a step over its node's start, which an undo
    // would put back with the old ones, touches it.
    if (isMarkup(s)) changed.push([rest.map(s.from, 1), rest.map(s.from + 1, -1), true]);
    else m.forEach((_, __, a, b) => changed.push([rest.map(a, -1), rest.map(b, 1)]));
  });
  const done = dropTouched(h.done, changed, mapping.constructor), undone = dropTouched(h.undone, changed, mapping.constructor);
  if (done === h.done && undone === h.undone) return;
  const state = new h.constructor(done, undone, null, 0, h.prevComposition, h.selectionMoved);
  editor.view.dispatch(editor.state.tr.setMeta(plugin, { historyState: state }).setMeta('addToHistory', false));
}

// A step that only sets a node's attributes (setNodeMarkup's).
const isMarkup = s => s.gapFrom === s.from + 1 && s.gapTo === s.to - 1 && s.insert === 1 && s.structure;

// A history branch without the events of a step whose range, mapped to
// now, meets a changed range: their items keep only their maps.
// Quadratic in the branch's items (each step mapped through the items
// after it); fine for an editing session's history.
function dropTouched(branch, changed, Mapping) {
  const items = [];
  branch.items.forEach(item => { items.push(item); });
  // Ends too (the other's text there); a strict range only overlapping.
  const meets = (f, t) => changed.some(([a, b, strict]) => (strict ? a < t && b > f : a <= t && b >= f));
  const touched = new Set();
  let event = -1;
  items.forEach((item, k) => {
    if (item.selection) event = k;
    if (!item.step || event < 0 || touched.has(event)) return;
    const step = item.step.map(new Mapping(items.slice(k + 1).map(i => i.map)));
    if (step && meets(step.from ?? step.pos, step.to ?? step.pos + 1)) touched.add(event);
  });
  if (!touched.size) return branch;
  event = -1;
  const kept = items.map((item, k) => {
    if (item.selection) event = k;
    return touched.has(event) ? new item.constructor(item.map, undefined, undefined, item.mirrorOffset) : item;
  });
  return new branch.constructor(branch.items.constructor.from(kept), branch.eventCount - touched.size);
}

// Top-level nodes without their blocks' numbers.
function unnumbered(fragment) {
  const nodes = [];
  fragment.forEach(n => nodes.push(n.attrs.blk === null || n.attrs.blk === undefined ? n
    : n.type.create({ ...n.attrs, blk: null }, n.content, n.marks)));
  return fragment.constructor.from(nodes);
}

// The upload chips of doc that tr took out, put back where their place
// maps to (at the nearest place for text).
function keepUploadChips(doc, tr) {
  const chips = [];
  doc.descendants((n, pos) => { if (n.type.name === 'zvUpload') chips.push([n, pos]); });
  for (const [chip, pos] of chips) {
    let there = false;
    tr.doc.descendants(n => { there ||= n.type.name === 'zvUpload' && n.attrs.id === chip.attrs.id; return !there; });
    if (!there) tr.insert(TextSelection.near(tr.doc.resolve(tr.mapping.map(pos))).head, chip);
  }
}

// A kept run's nodes, numbered id (the blank lines after it changed).
function retag(tr, run, id) {
  for (let pos = run.from, i = 0; i < run.nodes.length; pos += run.nodes[i++].nodeSize) {
    tr.setNodeMarkup(pos, undefined, { ...run.nodes[i].attrs, blk: id });
  }
}

// ── Make task's selection and the wikilink at the caret ─────────────────────

// A textblock's lines: its markdown, a line for each of its line breaks
// (as the page has them), the first after its item's marker (- [ ] for a
// task, - or 1. for an item), its heading's #s or its quote's >.
function linesOf(editor, node, $pos) {
  const [first, ...rest] = inlineLines(editor, node.content.toJSON() || []);
  const parent = $pos.parent, grand = $pos.depth > 0 ? $pos.node($pos.depth - 1) : null;
  const lead = node.type.name === 'heading' ? `${'#'.repeat(node.attrs.level)} `
    : parent.type.name === 'taskItem' ? `- [${parent.attrs.checked ? 'x' : ' '}] `
      : parent.type.name === 'listItem' ? `${grand?.type.name === 'orderedList' ? `${listStart(grand.attrs.start) + $pos.index($pos.depth - 1)}.` : '-'} `
        : parent.type.name === 'blockquote' ? '> ' : '';
  return [lead + first, ...rest];
}

// The lines of the textblocks between from and to: { lines, blocks }
// (each { node, pos, $pos }).
function linesBetween(editor, from, to) {
  const doc = editor.state.doc, blocks = [];
  doc.nodesBetween(from, Math.max(from, to), (node, pos) => {
    if (!node.isTextblock) return true;
    blocks.push({ node, pos, $pos: doc.resolve(pos) });
    return false;
  });
  return { blocks, lines: blocks.flatMap(b => linesOf(editor, b.node, b.$pos)) };
}

// Make task's selection (as the markdown surface's): one textblock's
// selected text, inline and trimmed, or a line for each textblock it
// touches. replace(md) puts md there (parsed: task references become
// chips), undoable, and says where it went (placed: its text now, and
// replace for the undo), its range mapped through later edits.
function selectedBlock(editor, placedRanges) {
  const { selection } = editor.state;
  const { $from, $to } = selection;
  const inlineText = $from.parent === $to.parent && $from.parent.isTextblock && !selection.empty
    ? editor.state.doc.textBetween(selection.from, selection.to, '\n', ' ') : '';
  if (inlineText.trim() && !inlineText.includes('\n')) {
    const from = selection.from + (inlineText.length - inlineText.trimStart().length);
    const to = selection.to - (inlineText.length - inlineText.trimEnd().length);
    const md = sliceMarkdown(editor, from, to);
    return { inline: true, lines: [md], replace: next => place(editor, placedRanges, { from, to }, next, true) };
  }
  const { blocks, lines } = linesBetween(editor, selection.from, selection.to);
  if (!blocks.length) return { inline: false, lines: [], replace: next => place(editor, placedRanges, { from: selection.from, to: selection.from }, next, false) };
  const all = next => place(editor, placedRanges, blockRange(blocks), next, false);
  // A caret in a paragraph of lines: its line, as markdown's (the
  // textblock's lines put back with that one replaced).
  if (selection.empty && lines.length > 1) return caretLine(lines, breaksBefore($from), all);
  return { inline: false, lines, replace: all };
}

// The line breaks before $pos in its textblock: the number of its line.
function breaksBefore($pos) {
  let n = 0;
  $pos.parent.forEach((child, offset) => { if (offset < $pos.parentOffset && /^(softBreak|hardBreak)$/.test(child.type.name)) n++; });
  return n;
}

// Line i of lines, as selectedBlock gives it; replace(md) puts all the
// lines back with that one md, its placed text and replace that line's.
function caretLine(lines, i, all) {
  const one = placed => ({
    text: () => placed.text().split('\n')[i],
    replace: next => { const now = placed.text().split('\n'); now[i] = next; return one(placed.replace(now.join('\n'))); },
  });
  return { inline: false, lines: [lines[i]], replace: next => one(all(lines.map((l, k) => (k === i ? next : l)).join('\n'))) };
}

// An inline range as markdown.
function sliceMarkdown(editor, from, to) {
  return inlineMarkdown(editor, editor.state.doc.slice(from, to).content.toJSON() || []);
}

// Inline content (JSON) as markdown on one line, as getText writes it
// (a marked chip keeps its marks, a wikilink's | is |).
function inlineMarkdown(editor, content) {
  return inlineLines(editor, content).join(' ');
}

// Inline content (JSON) as markdown, a line for each line break.
function inlineLines(editor, content) {
  const { json, put } = holdMarkedAtoms({ type: 'doc', content: [{ type: 'paragraph', content }] });
  return put(editor.markdown.serialize(json)).split(WIKILINK_PIPE).join('|').trim().split(/\s*\n\s*/);
}

// The range the textblocks' lines stand for: their items, when all are an
// item's first text in one list (the list kind kept), else the textblocks.
function blockRange(blocks) {
  const items = blocks.map(b => b.$pos).filter($p => /^(listItem|taskItem)$/.test($p.parent.type.name) && $p.index() === 0);
  if (items.length === blocks.length) {
    const lists = new Set(items.map($p => $p.before($p.depth - 1)));
    if (lists.size === 1) {
      const $a = items[0], $z = items[items.length - 1];
      return { from: $a.before(), to: $z.after(), item: $a.parent.type.name };
    }
  }
  const lastB = blocks[blocks.length - 1];
  return { from: blocks[0].pos, to: lastB.pos + lastB.node.nodeSize };
}

// md as a doc, its line breaks softBreaks as the surface reads them.
const parsed = (editor, md) => editor.schema.nodeFromJSON(splitSoftBreaks(editor.markdown.parse(md)));

// md parsed as the surface reads it, as nodes for the range: inline
// content, a list's items (as the range's kind of item), or blocks.
function nodesFor(editor, md, range, inline) {
  const doc = parsed(editor, md);
  if (inline) return doc.childCount === 1 && doc.firstChild.isTextblock ? doc.firstChild.content : doc.content;
  if (range.item && doc.childCount === 1 && /List$/.test(doc.firstChild.type.name)) {
    const type = editor.schema.nodes[range.item];
    const items = [];
    doc.firstChild.forEach(item => items.push(item.type === type ? item : type.create(null, item.content)));
    return items;
  }
  return doc.content;
}

// md's list of another kind than the range's items' list (a checklist's
// items made task references: plain items, as markdown writes them): the
// list cut around them, { from, to, nodes } to replace, start where md's
// list goes; null for a list of the same kind, or no list.
function cutList(editor, md, range) {
  const doc = parsed(editor, md);
  const $a = editor.state.doc.resolve(range.from), list = $a.parent;
  if (!range.item || doc.childCount !== 1 || !/List$/.test(doc.firstChild.type.name) || doc.firstChild.type === list.type) return null;
  const at = $a.before(), before = [], after = [];
  list.forEach((item, off) => {
    if (at + 1 + off < range.from) before.push(item);
    else if (at + 1 + off >= range.to) after.push(item);
  });
  const made = doc.firstChild.type.create({ ...doc.firstChild.attrs, blk: list.attrs.blk, loose: list.attrs.loose }, doc.firstChild.content);
  const head = before.length ? [list.type.create(list.attrs, before)] : [];
  const tail = after.length ? [list.type.create(list.attrs, after)] : [];
  return { from: at, to: at + list.nodeSize, nodes: [...head, made, ...tail], start: at + (head[0]?.nodeSize || 0), size: made.nodeSize };
}

// The top-level nodes tr put in place of as many, numbered as those were
// (their blocks' sources then keep their lines and the blank lines
// between them, as the markdown surface's lines do).
function keepNumbers(doc, range, tr, placed) {
  const touched = (d, from, to) => {
    const out = [];
    d.forEach((node, pos) => {
      if (pos < to && pos + node.nodeSize > from && (node.type.name !== 'paragraph' || node.childCount)) out.push({ node, pos });
    });
    return out;
  };
  const was = touched(doc, range.from, range.to), now = touched(tr.doc, placed.from, placed.to);
  if (was.length !== now.length) return;
  now.forEach(({ node, pos }, i) => {
    const old = was[i].node.attrs;
    if (node.attrs.blk !== null || old.blk === null) return;
    tr.setNodeMarkup(pos, undefined, { ...node.attrs, blk: old.blk, ...('loose' in node.attrs && 'loose' in old ? { loose: old.loose } : {}) });
  });
}

function place(editor, placedRanges, range, md, inline) {
  const cut = inline ? null : cutList(editor, md, range);
  const tr = cut ? editor.state.tr.replaceWith(cut.from, cut.to, cut.nodes)
    : editor.state.tr.replaceWith(range.from, range.to, nodesFor(editor, md, range, inline));
  const end = cut ? cut.start + cut.size : tr.mapping.map(range.to, 1);
  const placed = { from: cut ? cut.start : range.from, to: end };
  if (!inline && !cut) keepNumbers(editor.state.doc, range, tr, placed);
  if (cut) range = { from: placed.from, to: placed.to };
  editor.view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(end), -1)));
  placedRanges.add(placed);
  const now = () => (inline ? sliceMarkdown(editor, placed.from, placed.to) : linesBetween(editor, placed.from, placed.to).lines.join('\n'));
  const atPlace = now();
  return {
    text: () => { const t = now(); return t === atPlace ? md : t; },
    replace: next => { placedRanges.delete(placed); return place(editor, placedRanges, { ...range, from: placed.from, to: placed.to }, next, inline); },
  };
}

// The inside of the selected wikilink chip, or of the one just before the
// caret; null if none.
function wikilinkAtCaret(selection) {
  if (selection.node?.type.name === 'wikilink') return selection.node.attrs.inner;
  const before = selection.empty ? selection.$from.nodeBefore : null;
  return before?.type.name === 'wikilink' ? before.attrs.inner : null;
}

// ── The task-list dialog's target ───────────────────────────────────────────

// What js/tasklist.js's dialog needs of the markdown editor, over the
// caret's top-level block: field (its line, the caret at its start: a
// [[tasks: …]] box's source, else empty), replaceRange (that line
// changed in the box) and insertBlockAfterLine (a new box after the block, or in place
// of an empty paragraph), the box selected after.
function taskListTarget(editor, placedRanges) {
  const { selection } = editor.state;
  const start = selection.$from.depth ? selection.$from.before(1) : selection.from;
  const first = editor.state.doc.nodeAt(start);
  const box = first?.type.name === 'blockRaw' ? first : null;
  // The block's range, mapped while the dialog is open (an upload done, a
  // merge); the block there then, null if it went.
  const range = { from: start, to: start + (first?.nodeSize || 0) };
  placedRanges.add(range);
  const now = () => {
    placedRanges.delete(range);
    const n = editor.state.doc.nodeAt(range.from);
    return n && range.from + n.nodeSize === range.to ? n : null;
  };
  const select = (tr, at) => editor.view.dispatch(tr.setSelection(NodeSelection.create(tr.doc, at)).scrollIntoView());
  return {
    field: {
      value: box ? box.attrs.src : '',
      selectionStart: 0,
      selectionEnd: 0,
      focus: () => editor.commands.focus(null, { scrollIntoView: false }),
      setSelectionRange: () => {},
    },
    // Only the line's range (the first): a box's other lines stay.
    replaceRange: (from, to, text) => {
      const node = now();
      if (node?.type.name !== 'blockRaw') return;
      const src = node.attrs.src.slice(0, from) + text + node.attrs.src.slice(to);
      select(editor.state.tr.setNodeMarkup(range.from, undefined, { ...node.attrs, src }), range.from);
    },
    insertBlockAfterLine: block => {
      const node = now(), top = range.from;
      const made = editor.schema.nodes.blockRaw.create({ src: block, kind: 'embed' });
      const empty = node?.type.name === 'paragraph' && !node.childCount;
      const at = empty ? top : Math.min(range.to, editor.state.doc.content.size);
      const tr = empty ? editor.state.tr.replaceWith(top, range.to, made) : editor.state.tr.insert(at, made);
      select(tr, at);
    },
  };
}
