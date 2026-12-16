// ── A tick's stamp in the visual editor ──────────────────────────────────────
// Ticking a task item records when, as every other tick does (the page
// view, the markdown editor and its preview: mdtext's toggleCheckboxText):
// in the same transaction its first line gets the `<!--d:…-->` chip (or
// the d: of its `<!--t:…-->`), and unticking takes it out. The stamp is
// the node's from then on, so the text written later keeps the time of the
// tick (blocks.js's keepLines takes it from there).
import { Extension, Plugin } from '../../vendor/tiptap/tiptap.js';
import { toggleCheckboxText } from '../mdtext.js';
import { isExactStamp } from './nodes.js';

// A chip that is a tick's record: exactly as toggleCheckboxText writes
// one (the form whose chip hides its text, nodes.js).
const isStamp = n => n.type.name === 'inlineRaw' && n.attrs.kind === 'comment' && isExactStamp(n.attrs.src);
const isBreak = n => n.type.name === 'softBreak' || n.type.name === 'hardBreak';

// The task items whose box alone changed in tr: [pos, item] in tr.doc
// (an item whose text changed too came in so, as an undo or a merge brings it).
function ticked(tr, before) {
  const out = [];
  tr.mapping.maps.forEach((map, i) => map.forEach((_, __, from, to) => {
    const rest = tr.mapping.slice(i + 1);
    tr.doc.nodesBetween(rest.map(from, -1), Math.min(rest.map(to, 1), tr.doc.content.size), (node, pos) => {
      if (node.type.name !== 'taskItem') return true;
      const was = before.nodeAt(tr.mapping.invert().map(pos));
      if (was?.type === node.type && was.attrs.checked !== node.attrs.checked && was.content.eq(node.content)
        && !out.some(([p]) => p === pos)) out.push([pos, node]);
      return true;
    });
  }));
  return out;
}

// The item's first line's stamp chip made what toggleCheckboxText makes
// of it (now the time of the tick), on tr.
function restamp(tr, pos, item) {
  const para = item.firstChild;
  if (!para?.isTextblock) return;
  const start = pos + 2;
  // The first line: up to the first break.
  let chip = null, end = null, last = null;
  para.forEach((n, off) => {
    if (end !== null) return;
    if (isBreak(n)) { end = start + off; return; }
    if (isStamp(n)) chip = { node: n, at: start + off };
    last = n;
  });
  end ??= start + para.content.size;
  const line = `- [${item.attrs.checked ? ' ' : 'x'}] x${chip ? ` ${chip.node.attrs.src}` : ''}`;
  const now = toggleCheckboxText(line, 3).slice('- [ ] x'.length).trim();
  if (chip && now) {
    tr.setNodeMarkup(chip.at, undefined, { ...chip.node.attrs, src: now });
  } else if (chip) {
    // The chip and the spaces before it.
    const $at = tr.doc.resolve(chip.at), before = $at.nodeBefore;
    const spaces = before?.isText ? /[ \t]*$/.exec(before.text)[0].length : 0;
    tr.delete(chip.at - spaces, chip.at + 1);
  } else if (now) {
    const node = tr.doc.type.schema.nodes.inlineRaw.create({ src: now, kind: 'comment' });
    const space = last && !(last.isText && /\s$/.test(last.text)) ? [tr.doc.type.schema.text(' ')] : [];
    tr.insert(end, [...space, node]);
  }
}

// The extension: each transaction that ticks or unticks stamps.
export const TickStamp = Extension.create({
  name: 'zvTickStamp',
  addProseMirrorPlugins() {
    return [new Plugin({
      appendTransaction(trs, oldState, state) {
        // Each one's items, at their place in state.doc.
        const items = [];
        trs.forEach((t, i) => {
          if (!t.docChanged) return;
          const later = trs.slice(i + 1);
          for (const [pos] of ticked(t, i ? trs[i - 1].doc : oldState.doc)) items.push(later.reduce((p, l) => l.mapping.map(p), pos));
        });
        const tr = state.tr;
        for (const pos of items) {
          const at = tr.mapping.map(pos), item = tr.doc.nodeAt(at);
          if (item?.type.name === 'taskItem') restamp(tr, at, item);
        }
        return tr.docChanged ? tr : null;
      },
    })];
  },
});
