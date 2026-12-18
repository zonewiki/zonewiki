// ── Where the others are, in the visual editor ──────────────────────────────
// The visual surface's caretLine and showPlaces (docs/spec/editor.md, Where
// the others are; js/editsync.js asks them). A line of the markdown text
// is shown on the block the editor shows it in: the page's text is its
// pieces (the surface's block map, map.pieces: each a run of top-level
// nodes and the markdown it writes), and within a piece a list's item, a
// table's row or a fenced code block's line where its lines say which
// (spotsOf). The pills (js/placepills.js) lie outside the editor's DOM,
// after its host: never in the doc, its history or its selection, and
// nothing is dispatched for them.

import { layPills } from '../placepills.js';

const LISTS = /^(bulletList|orderedList|taskList)$/;
const ITEMS = /^(listItem|taskItem)$/;
// A line that starts a list item, at any depth.
const ITEM_LINE = /^\s*(?:[-*+]|\d{1,9}[.)])(?:\s|$)/;
const FENCE = /^ {0,3}(?:`{3,}|~{3,})/;

// The spots of a piece ({run, text}), in the doc's order: {line, pos,
// inText}, line the first of the text's lines (0-based) shown at pos, the
// start of a node (inText: a place in a code block's text). The run's
// start; for lists, each item's, when the lines that start an item are as
// many as the items (with its node's end, nodeEnd, its marker's indent,
// and the item it is in, outer); for a table, each row's (the delimiter line the
// header's), when the lines are one more than the rows; for a fenced code
// block, each of its code's lines. Where the lines don't match the nodes,
// the run's start alone: never a guess at a node inside it.
function spotsOf({ run, text }) {
  const lines = text.split('\n'), [node] = run.nodes, one = run.nodes.length === 1;
  if (run.nodes.every(n => LISTS.test(n.type.name))) {
    const items = [], open = [];
    let at = run.from;
    for (const n of run.nodes) {
      const from = at;
      n.descendants((d, off) => {
        if (!ITEMS.test(d.type.name)) return;
        const pos = from + 1 + off;
        while (open.length && open.at(-1).nodeEnd <= pos) open.pop();
        items.push({ pos, nodeEnd: pos + d.nodeSize, outer: open.at(-1) ?? null });
        open.push(items.at(-1));
      });
      at += n.nodeSize;
    }
    const starts = lines.flatMap((l, i) => (ITEM_LINE.test(l) ? [i] : []));
    if (starts.length === items.length && starts[0] === 0) {
      return items.map((item, k) => Object.assign(item, { line: starts[k], indent: indentOf(lines[starts[k]]) }));
    }
  } else if (one && node.type.name === 'table') {
    const rows = [];
    node.forEach((row, off) => rows.push(run.from + 1 + off));
    if (lines.length === rows.length + 1) return rows.map((pos, k) => ({ line: k ? k + 1 : 0, pos }));
  } else if (one && node.type.name === 'codeBlock' && FENCE.test(lines[0])) {
    let at = run.from + 1;
    const code = node.textContent.split('\n').map((l, k) => {
      const spot = { line: k + 1, pos: at, inText: true };
      at += l.length + 1;
      return spot;
    });
    return [{ line: 0, pos: run.from }, ...code];
  }
  return [{ line: 0, pos: run.from }];
}

const indentOf = line => line.length - line.trimStart().length;

// The page's spots (spotsOf each piece), their lines the page's, each with
// end (the line after its piece's text) and to (its run's end); lines: the
// page's text's.
function pageSpots(map) {
  const { pieces, text } = map.pieces();
  let line = map.head.split('\n').length - 1;
  const spots = [];
  for (const p of pieces) {
    const end = line + p.text.split('\n').length;
    for (const s of spotsOf(p)) spots.push(Object.assign(s, { line: line + s.line, end, to: p.run.to }));
    line += (p.text + p.after).split('\n').length - 1;
  }
  return { spots, lines: text.split('\n') };
}

// The spot a page's line is shown at: the last one at or before it, in
// its piece's text (a blank line between blocks, the head's or one past
// the end: null); a line of an item's text after the list in it (indented
// no deeper than the inner item's marker) the outer item's.
function spotAt({ spots, lines }, line) {
  let spot = null;
  for (const s of spots) {
    if (s.line > line) break;
    spot = s;
  }
  if (!spot || line >= spot.end) return null;
  const indent = indentOf(lines[line]);
  if (spot.line < line && lines[line].trim()) while (spot.outer && spot.indent >= indent) spot = spot.outer;
  return spot;
}

// The first place in a textblock at or inside the node at pos (null: none,
// an atom's box).
function firstText(doc, pos) {
  const node = doc.nodeAt(pos);
  if (!node || node.isTextblock) return node ? pos + 1 : null;
  let at = null;
  node.descendants((n, off) => {
    if (at === null && n.isTextblock) at = pos + 2 + off;
    return at === null;
  });
  return at;
}

// Where a spot's first line is, from the host's top edge: {top, height,
// span}, span the height of its block for the tint (a code line's: the
// line's; an item's: its own text's, not its inner lists'); null where it
// isn't drawn.
function boxOf(view, { pos, inText }, hostTop) {
  const at = inText ? pos : firstText(view.state.doc, pos);
  if (at !== null) {
    const c = view.coordsAtPos(at);
    const item = !inText && ITEMS.test(view.state.doc.nodeAt(pos).type.name);
    const block = inText ? null : view.nodeDOM(item ? at - 1 : pos);
    const r = block?.getBoundingClientRect?.();
    return { top: c.top - hostTop, height: c.bottom - c.top, span: r ? r.bottom - c.top : c.bottom - c.top };
  }
  const dom = view.nodeDOM(pos);
  if (!dom?.getBoundingClientRect) return null;
  const r = dom.getBoundingClientRect();
  return { top: r.top - hostTop, height: Math.min(r.height, parseFloat(getComputedStyle(dom).lineHeight) || 24), span: r.height };
}

// visualPlaces(editor, host, map): { caretLine, show(list) } for the
// surface on host with its block map. caretLine: the page's line the
// selection starts in (its spot's), kept while the editor has no
// focus; undefined where it can't tell (in no piece: the empty last
// paragraph, which writes nothing; the page can't be written). show: a
// pill for each spot with someone on it, the names joined by commas in the
// list's order (by line, then name), its block tinted; a line not shown
// at a spot, or not a line, none. Each place follows the edits after
// (the doc's mapping), and goes when its node or character is taken out or a new text is set (no
// transaction: setText); laid again in the next frame after an edit or a
// change of the host's or the window's size, none while it is hidden.
export function visualPlaces(editor, host, map) {
  let shown = [], doc = null, frame = 0;
  const pills = [];
  const later = () => { frame ||= requestAnimationFrame(() => { frame = 0; lay(); }); };
  // Through the transaction and those appended to it (a task's tick stamp).
  editor.on('transaction', ({ transaction, appendedTransactions = [] }) => {
    for (const tr of [transaction, ...appendedTransactions]) {
      if (!shown.length || !tr.docChanged) continue;
      shown = doc === tr.before ? follow(shown, tr) : [];
      doc = tr.doc;
      later();
    }
  });
  window.addEventListener('resize', later);
  const sized = new ResizeObserver(later);
  sized.observe(host);
  sized.observe(document.body);

  function lay() {
    if (editor.isDestroyed) return;
    if (doc !== editor.state.doc) shown = [];
    const hostTop = host.getBoundingClientRect().top;
    const rows = !host.offsetParent ? [] : shown.flatMap(p => {
      const box = boxOf(editor.view, p, hostTop);
      return box ? [{ names: p.names, line: p.line, ...box }] : [];
    });
    // The host has no padding at its sides: the bar in the card's, left of it.
    layPills(host, pills, rows, -7);
  }

  function show(list) {
    shown = [];
    doc = editor.state.doc;
    let spots = { spots: [], lines: [] };
    try {
      if (list.length) spots = pageSpots(map);
    } catch (e) {
      console.error('visual editor: the others\' places could not be found', e);
    }
    const at = new Map();
    for (const p of list) {
      if (typeof p?.name !== 'string' || !Number.isInteger(p.line) || p.line < 0) continue;
      const s = spotAt(spots, p.line);
      if (!s) continue;
      if (!at.has(s.pos)) at.set(s.pos, { pos: s.pos, inText: s.inText, line: p.line, names: [] });
      at.get(s.pos).names.push(p.name);
    }
    shown = [...at.values()].map(g => ({ ...g, names: g.names.join(', ') }));
    lay();
  }

  function caretLine() {
    // Where the selection starts, as the markdown editor's selectionStart.
    const head = editor.state.selection.from;
    let spot;
    try {
      spot = pageSpots(map).spots.findLast(s => s.pos <= head);
    } catch {
      return undefined;
    }
    // Past an inner item's end: the outer item's text after it.
    while (spot?.outer && head >= spot.nodeEnd) spot = spot.outer;
    return spot && head < spot.to ? spot.line : undefined;
  }

  return { caretLine, show };
}

// The places mapped through tr: one whose node (or character) it took out
// goes. A node's place is followed by the start of its content (pos + 1):
// its opening token replaced (markSaved's new number, setNodeMarkup) keeps
// it, its whole range taken out (the start of content inside it) does not;
// a leaf's by its own token.
function follow(shown, tr) {
  return shown.flatMap(p => {
    const leaf = p.inText || !tr.before.nodeAt(p.pos)?.content.size;
    const r = leaf ? tr.mapping.mapResult(p.pos, 1) : tr.mapping.mapResult(p.pos + 1, -1);
    if (leaf ? r.deleted : r.deletedAcross) return [];
    const pos = leaf ? r.pos : r.pos - 1;
    if (!p.inText && (pos < 0 || tr.doc.nodeAt(pos)?.isBlock !== true)) return [];
    return [{ ...p, pos }];
  });
}
