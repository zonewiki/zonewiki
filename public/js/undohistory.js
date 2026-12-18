import { changedLineRuns, lineStarts } from './linediff.js';

// ── Undo history ─────────────────────────────────────────────────────────────
// The markdown field's own undo and redo, so that undo takes back only my
// typing: another user's change that landed in my editor stays (the
// browser's undo would take it back, its stack can't skip a step). Pure:
// no DOM and no timers, the caller hands in the texts and the time.
//
// An entry is one op, {mine, at, del, ins}: at offset at the text del was
// replaced by ins. Each stack is a chain of ops that ends at the text now:
// an entry's ins stands in the text its upper neighbour started from, the
// top's in the current text. On undo the ops lead from older texts up to
// now; on redo from the texts to redo back down to now. An entry of theirs
// (mine: false) is never taken back: it only says how the lines moved
// between the entries of mine around it. The landings in a row, with no
// entry of mine between, are one entry of theirs in each stack: its ops
// (parts, in order) and the map of their lines (lineMap) composed of each
// landing's, so that a step of mine is moved through each change as it
// came, and an undo diffs no text for them.

// How many ops an entry of theirs keeps apart (ops that touch are joined);
// past it, they are one op over the text before them.
const PARTS = 16;

// How long a pause ends a step of typing (ms).
const PAUSE = 1000;

// The kinds of input that join the open entry while they touch it; any
// other kind (paste, cut, drop, an insert by the editor's code) is an
// entry of its own. compose (an IME's) joins without the pause rule.
const JOINING = new Set(['type', 'delete', 'compose']);

// undoHistory: an empty history; maxSteps entries of mine at most,
// maxEntries entries in a stack (a step of mine that stays is one too)
// and maxChars characters of del and ins in both stacks, the oldest
// dropped.
export function undoHistory({ maxSteps = 300, maxEntries = 2 * maxSteps + 2, maxChars = 2_000_000 } = {}) {
  let undos = [], redos = [];
  // The text both stacks end at (null: not known yet, nothing in them).
  // Any text handed in that isn't it means a change the history wasn't
  // told of: it starts over rather than place anything in a text it
  // doesn't know.
  let end = null;
  // The entry of mine on top of undos that the next input may still join,
  // and when the last input came.
  let open = null, last = 0;

  // record: my input turned before into after; kind is type, delete,
  // compose or any other word; now the time in ms; caret, where the caret
  // stands after it if known, places the op where a run of equal
  // characters leaves it open. Joins the open entry or starts one, and
  // empties redo. An IME's compositionend calls close(), so that the next
  // composition is a step of its own.
  function record(before, after, kind, now, caret) {
    if (end !== null && before !== end) reset();
    end = after;
    if (before === after) return;
    const op = oneEdit(before, after, caret);
    redos = [];
    const e = open && (now - last < PAUSE || open.kind === 'compose') ? open : null;
    if (e && e.kind === kind && touches(e, op, kind)) Object.assign(e, joined(e, op));
    else undos.push({ mine: true, kind, ...op });
    const top = undos[undos.length - 1];
    // A line break typed ends the step (not while an IME composes).
    open = JOINING.has(kind) && (kind === 'compose' || !op.ins.includes('\n')) ? top : null;
    last = now;
    bound();
  }

  // landed: another user's change turned old into text. It goes on both
  // stacks (where they hold anything), onto the entry of theirs on top
  // where there is one: an undo or redo then finds my entries under it
  // again.
  function landed(old, text) {
    if (end !== null && old !== end) reset();
    end = text;
    open = null;
    if (old === text || !(undos.length || redos.length)) return;
    const op = oneEdit(old, text), map = lineMap(old, text);
    for (const stack of [undos, redos]) {
      const top = stack[stack.length - 1];
      if (!top) continue;
      if (top.mine || !top.map) stack.push({ mine: false, ops: [op], map });
      else follow(top, op, map, text);
    }
    bound();
  }

  // Adds op, a change after top's that turned it into text, to top: map,
  // its lines' map, composed with top's; joined with top's last op where
  // they touch.
  function follow(top, op, map, text) {
    top.map = composeMaps(top.map, map);
    const last = top.ops[top.ops.length - 1];
    if (op.at <= last.at + last.ins.length && op.at + op.del.length >= last.at) top.ops[top.ops.length - 1] = joined(last, op);
    else top.ops.push(op);
    if (top.ops.length > PARTS) top.ops = [oneEdit(back(top, text), text)];
  }

  // undo, redo: the text with my last step (or the last undone) taken back
  // or done again, and the caret after it, or null when there is none.
  const undo = current => takeBack(undos, redos, current);
  const redo = current => takeBack(redos, undos, current);

  // Takes the top entry of mine of from back in current and puts its
  // inverse on to. Under entries of theirs, mine (m) is moved up through
  // each of them (under); where one can't place it for sure, m stays in the
  // text, as a change like theirs, and the next entry of mine down is
  // tried. The entries above the one taken back are then the same changes
  // over texts without it.
  function takeBack(from, to, current) {
    open = null;
    if (end !== null && current !== end) return lost();
    // The changes above, outermost first, each with the texts it turned
    // before into after.
    const above = [];
    let text = current;
    for (let i = from.length - 1; i >= 0; i--) {
      const e = from[i];
      const before = back(e, text);
      if (before === null) return lost();
      if (e.mine) {
        const ats = moveUp(e, above);
        if (ats) return takeOut(from, to, i, text, above, ats);
      }
      // A step of mine that stays is moved over by its own op, exactly.
      above.push({ before, after: text, own: e.mine || e.own ? e : null, map: e.map });
      text = before;
    }
    // No step of mine can be taken back: what stays is all changes.
    from.length = 0;
    return null;
  }

  // m's place in each text above it (outermost first), or null where a
  // change can't place it for sure.
  function moveUp(m, above) {
    const ats = new Array(above.length);
    let at = m.at;
    for (let k = above.length - 1; k >= 0; k--) {
      const { after, own } = above[k];
      at = own ? past(own, { ...m, at }) : under(measured(above[k]), { ...m, at });
      if (at >= 0 && !holds(after, at, m.ins)) at = -1;
      if (at < 0) return null;
      ats[k] = at;
    }
    return ats;
  }

  // Takes m (from[i], standing in text) back: the changes above it become
  // the same changes over the texts without m, entries of theirs (own: a
  // step of mine that stays).
  function takeOut(from, to, i, text, above, ats) {
    const m = from[i];
    const without = (t, at) => t.slice(0, at) + m.del + t.slice(at + m.ins.length);
    let below = unapply(m, text);
    const rest = from.slice(0, i);
    for (let k = above.length - 1; k >= 0; k--) {
      const after = without(above[k].after, ats[k]), own = above[k].own;
      const was = k === above.length - 1 ? m.at : ats[k + 1];
      if (own) {
        // m stood before or after it, never in it (past).
        const shift = was < own.at ? m.del.length - m.ins.length : 0;
        rest.push({ mine: false, own: true, at: own.at + shift, del: own.del, ins: own.ins });
      } else {
        // Its lines' map as it was (moveUp measured it), m's lines as m
        // leaves them: no text diffed again. Kept where it changes no
        // text: lines taken out and put in again are no lines kept.
        rest.push({ mine: false, ops: [oneEdit(below, after)], map: withoutStep(above[k], was, m) });
      }
      below = after;
    }
    from.length = 0;
    from.push(...rest);
    const at = above.length ? ats[0] : m.at;
    to.push(inverse({ ...m, at }));
    end = below;
    bound();
    return { text: below, caret: at + m.del.length };
  }

  // The text isn't the one the history ends at (a change it wasn't told
  // of): nothing in it can be placed, so it starts over rather than take
  // back the wrong characters.
  function lost() {
    reset();
    return null;
  }

  // An entry closes (no more input joins it): at a caret move or a
  // selection, a paste and the like are entries of their own anyway.
  function close() {
    open = null;
  }

  // reset: an empty history, as when a page's text is loaded.
  function reset() {
    undos = [];
    redos = [];
    open = null;
    end = null;
  }

  // size: the entries of mine in each stack, all entries, their
  // characters and the numbers their line maps hold; for tests and for
  // whether Undo has anything to do.
  function size() {
    const all = [...undos, ...redos];
    return {
      undo: undos.filter(e => e.mine).length,
      redo: redos.filter(e => e.mine).length,
      entries: all.length,
      chars: chars(all),
      numbers: all.reduce((n, { map }) => n + (map ? map.segs.length + map.head.length + map.tail.length : 0), 0),
    };
  }

  // Drops the oldest entries past the bounds: the oldest of mine with the
  // entries of theirs under it, from undo first, then from redo.
  function bound() {
    while (undos.filter(e => e.mine).length > maxSteps) dropOldest(undos);
    for (const stack of [undos, redos]) while (stack.length > maxEntries) dropOldest(stack);
    while (chars(undos) + chars(redos) > maxChars && (undos.length || redos.length)) {
      dropOldest(undos.length ? undos : redos);
    }
  }

  function dropOldest(stack) {
    while (stack.length && !stack[0].mine) stack.shift();
    if (stack.shift() === open) open = null;
    while (stack.length && !stack[0].mine) stack.shift();
  }

  return { record, landed, undo, redo, close, reset, size };
}

// The map of a change x (measured) once my step m, at at in x.before, kept
// by it in a row (under), is taken back on both sides: m's lines become
// the lines of what m deleted, kept as the change kept m's, in m's run,
// the runs after it moved by as many lines; the head of the first and the
// tail of the last as they were (m stood outside them).
function withoutStep(x, at, m) {
  const { so, map } = x, lineOf = pos => so.findLastIndex(s => s <= pos);
  const first = lineOf(at), last = lineOf(at + m.ins.length);
  const shift = m.del.split('\n').length - 1 - (last - first);
  const segs = Int32Array.from(map.segs);
  for (let i = 0; i < segs.length; i += 3) {
    if (segs[i] > last) { segs[i] += shift; segs[i + 1] += shift; } else if (segs[i] + segs[i + 2] > first) segs[i + 2] += shift;
  }
  // A head or tail on m's lines stays only at m's first line (head) or
  // its last (tail).
  const moved = (pairs, edge, to) => {
    const out = [];
    for (let i = 0; i < pairs.length; i += 2) {
      const l = pairs[i];
      if (l < first || l > last) out.push(l > last ? l + shift : l, pairs[i + 1]);
      else if (l === edge) out.push(to, pairs[i + 1]);
    }
    return Int32Array.from(out);
  };
  return { segs, head: moved(map.head, first, first), tail: moved(map.tail, last, last + shift), ends: map.ends };
}

// A change above a step being taken back (takeBack's above), its texts
// before and after, with what under() reads of them: the map of its lines
// (the entry's, else made now) and where each text's lines start.
function measured(x) {
  if (!x.so) {
    x.map ??= lineMap(x.before, x.after);
    x.so = lineStarts(x.before);
    x.sn = lineStarts(x.after);
  }
  return x;
}

// Where my entry m stands in after, their change (measured) having turned
// before (where m's ins stands at m.at) into after; -1 where that can't be
// said for sure. Only by position, never by searching for text: the change
// is the line runs of before -> after (changedLineRuns, lineMap), and m
// moves by the exact offset of the lines its range lies in, where the
// change kept all of them, in a row, and kept each surely (keptLines).
// m's range: the lines from the one it starts in to the one it ends in;
// for an m that put in nothing, the line its point stands in. Anything
// else (a line of m rewritten or deleted, lines of theirs put in between
// m's lines, a pairing of equal lines that could have gone another way) is
// no place for sure: m is dropped. Their lines put in where my point stands
// at a line's start go before it (their text stays whole either way).
function under({ before, so, sn, map }, m) {
  const { segs, head, tail, ends } = map;
  const lineOf = pos => {
    let lo = 0, hi = so.length - 1;
    while (lo < hi) { const mid = (lo + hi + 1) >> 1; if (so[mid] <= pos) lo = mid; else hi = mid - 1; }
    return lo;
  };
  // Up to the line its range ends in (a line break taken out joins it),
  // and where m puts text back (del), the next one if it ends at a line's
  // end: lines of theirs put in right after it could stand before or after
  // the text put back.
  const q = m.at + m.ins.length;
  const first = lineOf(m.at), last = lineOf(q) + (m.del && before[q] === '\n' ? 1 : 0);
  // All of them in one run of lines kept.
  const s = runOf(segs, first);
  if (s < 0 || last >= segs[s] + segs[s + 2]) return -1;
  const to = segs[s + 1] + first - segs[s];
  // Not in a kept line's characters that could be a run's (keptLines); a
  // point at the line's very start or end stays there, its text whole.
  const lineEnd = l => (l + 1 < so.length ? so[l + 1] - 1 : before.length);
  const sure = (l, h, t) => {
    const from = Math.max(m.at, so[l]) - so[l], end = Math.min(q, lineEnd(l)) - so[l], len = lineEnd(l) - so[l];
    const edge = !m.ins && (from === 0 || from === len);
    return edge || !((h && from < h) || (t && end > len - t));
  };
  for (let i = 0; i < head.length; i += 2) if (head[i] >= first && head[i] <= last && !sure(head[i], head[i + 1], 0)) return -1;
  for (let i = 0; i < tail.length; i += 2) if (tail[i] >= first && tail[i] <= last && !sure(tail[i], 0, tail[i + 1])) return -1;
  // Text to put back at the end of the text, where their lines were added
  // after it: before or after them is open.
  if (m.del && m.at + m.ins.length === before.length && !ends) return -1;
  const at = sn[to] + m.at - so[first];
  return at;
}

// The run of lines kept (segs: oldFrom, from, length) that line l of the
// text before is in (of the text after: side 1), as its index in segs, or
// -1 where l isn't kept.
function runOf(segs, l, side = 0) {
  let lo = 0, hi = segs.length / 3 - 1;
  while (lo < hi) { const mid = (lo + hi + 1) >> 1; if (segs[3 * mid + side] <= l) lo = mid; else hi = mid - 1; }
  const s = 3 * lo;
  return s < segs.length && segs[s + side] <= l && l < segs[s + side] + segs[s + 2] ? s : -1;
}

// Where my entry m stands after own, a step of mine that stays, its op
// known exactly: before or after it, by its lengths; -1 where m's range
// overlaps it, or touches it where m puts text back (that text could stand
// before or after own's).
function past(own, m) {
  const a = m.at, b = m.at + m.ins.length, c = own.at, d = own.at + own.del.length;
  if (b < c || (b === c && !m.del && a < b)) return a;
  if (a > d || (a === d && !m.del && a < b)) return a + own.ins.length - own.del.length;
  return -1;
}

// lineMap: what under() reads of the change old -> text, its size that of
// the change, not of the text: segs, the runs of lines kept in a row, as
// oldFrom, from (the run's first line in old and in text) and length, in
// order (keptLines: every line between two runs is changed, or unsure);
// head and tail, as line and count, the kept lines that have them; ends,
// whether the last line is kept as the last. Composed over changes in a
// row (composeMaps), it says what each of them says in turn: a line is
// kept where each kept it, in a run where each kept the run's lines in a
// row, unsure as far as any said.
function lineMap(old, text) {
  const { kept, head, tail } = keptLines(old, text);
  const segs = [];
  for (let l = 0; l < kept.length; l++) {
    if (kept[l] < 0) continue;
    const s = segs.length - 3;
    if (s >= 0 && segs[s] + segs[s + 2] === l && segs[s + 1] + segs[s + 2] === kept[l]) segs[s + 2]++;
    else segs.push(l, kept[l], 1);
  }
  const pairs = counts => Int32Array.from(counts.flatMap((n, l) => (n && kept[l] >= 0 ? [l, n] : [])));
  return { segs: Int32Array.from(segs), head: pairs(head), tail: pairs(tail), ends: kept.at(-1) === text.split('\n').length - 1 };
}

// The map of p's change, then q's: each run of p cut where q's runs cut
// the lines it kept; a head or tail the most either says.
function composeMaps(p, q) {
  const segs = [], ps = p.segs, qs = q.segs;
  let j = 0;
  for (let i = 0; i < ps.length; i += 3) {
    const from = ps[i + 1], to = from + ps[i + 2];
    while (j < qs.length && qs[j] + qs[j + 2] <= from) j += 3;
    for (let k = j; k < qs.length && qs[k] < to; k += 3) {
      const lo = Math.max(from, qs[k]), hi = Math.min(to, qs[k] + qs[k + 2]);
      if (lo < hi) segs.push(ps[i] + lo - from, qs[k + 1] + lo - qs[k], hi - lo);
    }
  }
  const out = { segs: Int32Array.from(segs), ends: p.ends && q.ends };
  // q's line back in p's text: the line of p's run kept as it.
  const back = l => { const s = runOf(ps, l, 1); return s < 0 ? -1 : ps[s] + l - ps[s + 1]; };
  for (const side of ['head', 'tail']) {
    const most = new Map();
    const put = (l, n) => { if (l >= 0 && runOf(out.segs, l) >= 0) most.set(l, Math.max(most.get(l) ?? 0, n)); };
    for (let i = 0; i < p[side].length; i += 2) put(p[side][i], p[side][i + 1]);
    for (let i = 0; i < q[side].length; i += 2) put(back(q[side][i]), q[side][i + 1]);
    out[side] = Int32Array.from([...most].sort((a, b) => a[0] - b[0]).flat());
  }
  return out;
}

// keptLines: for each line of old, the line of text it is kept as, or -1
// where the change rewrote or deleted it, or where it is kept but an equal
// line next to a run of the change could pair with it instead (a run that
// can slide over it: which of the equal lines is the old one is open).
function keptLines(old, text) {
  const a = old.split('\n'), b = text.split('\n');
  const kept = new Array(a.length).fill(-1), back = new Array(b.length).fill(-1);
  const runs = changedLineRuns(old, text);
  let i = 0, j = 0;
  const keep = end => { for (; i < end; i++, j++) { kept[i] = j; back[j] = i; } };
  for (const r of runs) { keep(r.oldFrom); i = r.oldTo; j = r.to; }
  keep(a.length);
  // A last line without a line break is the same line only as the last,
  // and not where lines put in right before it start as it does: text
  // added after it (a line break, more lines) could have made those.
  const l = a.length - 1;
  const adds = runs.some(r => r.oldTo === l && r.to - r.from > r.oldTo - r.oldFrom && b[r.from].startsWith(a[l]));
  if (!old.endsWith('\n') && (kept[l] !== b.length - 1 || adds)) kept[l] = -1;
  const unsure = new Set(), head = new Array(a.length).fill(0), tail = new Array(a.length).fill(0);
  for (const r of runs) {
    // A kept line right before or after a run that holds a line equal to
    // it: the change could have kept that one instead.
    for (const k of [r.oldFrom - 1, r.oldTo]) {
      if (kept[k] >= 0 && (a.slice(r.oldFrom, r.oldTo).includes(a[k]) || b.slice(r.from, r.to).includes(a[k]))) unsure.add(k);
    }
    slide(b, r.from, r.to, k => back[k], unsure);
    slide(a, r.oldFrom, r.oldTo, k => (kept[k] >= 0 ? k : -1), unsure);
    // The kept line right after a run, as far as it starts as the run's
    // first line does, and the one right before, as far as it ends as the
    // run's last line does: the run could be a line break taken out or put
    // in inside it, those characters the run's (head, tail: how many). Only
    // for a run only taken out or only put in (a rewritten one would need a
    // second change besides).
    const ends = (x, y, back) => { let n = 0; while (n < x.length && n < y.length && x.at(back ? -1 - n : n) === y.at(back ? -1 - n : n)) n++; return n; };
    const sides = r.to === r.from ? [[a[r.oldFrom], a[r.oldTo - 1]]] : r.oldTo === r.oldFrom ? [[b[r.from], b[r.to - 1]]] : [];
    for (const [first, last] of sides) {
      if (kept[r.oldTo] >= 0) head[r.oldTo] = Math.max(head[r.oldTo], ends(a[r.oldTo], first, false));
      if (kept[r.oldFrom - 1] >= 0) tail[r.oldFrom - 1] = Math.max(tail[r.oldFrom - 1], ends(a[r.oldFrom - 1], last, true));
    }
  }
  for (const k of unsure) kept[k] = -1;
  return { kept, head, tail };
}

// The lines of the run [from, to) of lines could also have been the ones
// above or below it, as far as equal lines let it slide; the old lines
// (oldOf: the old line a line of lines is kept from, or -1) it slides over
// go into unsure.
function slide(lines, from, to, oldOf, unsure) {
  if (from === to) return;
  for (let f = from, t = to; f > 0 && oldOf(f - 1) >= 0 && lines[f - 1] === lines[t - 1]; f--, t--) unsure.add(oldOf(f - 1));
  for (let f = from, t = to; t < lines.length && oldOf(t) >= 0 && lines[f] === lines[t]; f++, t++) unsure.add(oldOf(t));
}

// Whether input op (from the text e ended at) joins entry e: typing goes
// on at e's end, deleting at its start (Backspace) or end (Delete); an
// IME's text overlaps or touches e.
function touches(e, op, kind) {
  const end = e.at + e.ins.length;
  if (kind === 'type') return !op.del && op.at === end;
  if (kind === 'delete') return !op.ins && (op.at + op.del.length === e.at || op.at === end);
  return op.at <= end && op.at + op.del.length >= e.at;
}

// e then op as one op, where op touches what e put in.
function joined(e, op) {
  const eEnd = e.at + e.ins.length, opEnd = op.at + op.del.length;
  return {
    at: Math.min(e.at, op.at),
    del: op.del.slice(0, Math.max(0, e.at - op.at)) + e.del + op.del.slice(Math.max(0, eEnd - op.at)),
    ins: e.ins.slice(0, Math.max(0, op.at - e.at)) + op.ins + e.ins.slice(Math.max(0, opEnd - e.at)),
  };
}

// The one op that turns before into after, by their common start and end.
// Where that leaves it open (an equal character on both sides of it), a
// caret known to stand after the op's ins places it.
function oneEdit(before, after, caret) {
  const n = Math.min(before.length, after.length);
  let head = 0, tail = 0;
  while (head < n && before[head] === after[head]) head++;
  while (tail < n && before[before.length - 1 - tail] === after[after.length - 1 - tail]) tail++;
  // Each of head and tail alone may run into the op's place; together
  // they cover at most the shorter text.
  const back = Math.min(tail, n - head);
  const delLen = before.length - head - back, insLen = after.length - head - back;
  let at = head;
  // The op may slide left as far as the common end reaches.
  if (caret !== undefined && caret - insLen < head && caret - insLen >= before.length - delLen - tail) {
    at = caret - insLen;
  }
  return { at, del: before.slice(at, at + delLen), ins: after.slice(at, at + insLen) };
}

// The text before entry e, from text (where its ops end), or null where
// text doesn't hold what they put in.
function back(e, text) {
  const ops = e.ops ?? [e];
  for (let i = ops.length - 1; i >= 0; i--) {
    if (!holds(text, ops[i].at, ops[i].ins)) return null;
    text = unapply(ops[i], text);
  }
  return text;
}

// Whether text holds s at at.
function holds(text, at, s) {
  return text.startsWith(s, at);
}

// The text op ended at, op taken back: its ins becomes its del again.
function unapply(op, text) {
  return text.slice(0, op.at) + op.del + text.slice(op.at + op.ins.length);
}

// The op that takes op back, as the other stack holds it.
function inverse({ at, del, ins }) {
  return { mine: true, kind: 'done', at, del: ins, ins: del };
}

function chars(stack) {
  let sum = 0;
  for (const e of stack) for (const op of e.ops ?? [e]) sum += op.del.length + op.ins.length;
  return sum;
}
