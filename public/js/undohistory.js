import { offsetMap } from './linediff.js';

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
// (mine: false) is never taken back: it only says how the offsets moved
// between the entries of mine around it; it sits in both stacks, and two of
// theirs next to each other are joined into one.

// How long a pause ends a step of typing (ms).
const PAUSE = 1000;

// The kinds of input that join the open entry while they touch it; any
// other kind (paste, cut, drop, an insert by the editor's code) is an
// entry of its own. compose (an IME's) joins without the pause rule.
const JOINING = new Set(['type', 'delete', 'compose']);

// undoHistory: an empty history; maxSteps entries of mine at most and
// maxChars characters of del and ins in both stacks, the oldest dropped.
export function undoHistory({ maxSteps = 300, maxChars = 2_000_000 } = {}) {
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
  // stacks (where they hold anything): an undo or redo then finds my
  // entries under it again.
  function landed(old, text) {
    if (end !== null && old !== end) reset();
    end = text;
    open = null;
    if (old === text) return;
    const op = oneEdit(old, text);
    putTheirs(undos, op, text);
    putTheirs(redos, op, text);
    bound();
  }

  // undo, redo: the text with my last step (or the last undone) taken back
  // or done again, and the caret after it, or null when there is none.
  const undo = current => takeBack(undos, redos, current);
  const redo = current => takeBack(redos, undos, current);

  // Takes the top entry of mine of from back in current and puts its
  // inverse on to. Over an entry of theirs, T, mine (m) is looked for again
  // in current by the offsets T moved; where T rewrote or deleted what m
  // put in, m has nothing left to take back and is dropped.
  function takeBack(from, to, current) {
    open = null;
    if (end !== null && current !== end) return lost();
    for (;;) {
      const top = from[from.length - 1];
      if (!top) return null;
      if (top.mine) {
        if (!holds(current, top.at, top.ins)) return lost();
        from.pop();
        to.push(inverse(top));
        end = unapply(top, current);
        bound();
        return { text: end, caret: top.at + top.del.length };
      }
      const m = from[from.length - 2];
      const before = unapply(top, current);
      if (!m?.mine || !holds(before, m.at, m.ins)) return lost();
      const older = unapply(m, before);
      const at = under(top, before, current, m);
      from.length -= 2;
      if (at >= 0) {
        const moved = { ...m, at }, text = unapply(moved, current);
        putTheirs(from, oneEdit(older, text), text);
        to.push(inverse(moved));
        end = text;
        bound();
        return { text, caret: at + m.del.length };
      }
      putTheirs(from, oneEdit(older, current), current);
    }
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

  // size: the entries of mine in each stack, all entries and their
  // characters; for tests and for whether Undo has anything to do.
  function size() {
    const all = [...undos, ...redos];
    return {
      undo: undos.filter(e => e.mine).length,
      redo: redos.filter(e => e.mine).length,
      entries: all.length,
      chars: chars(all),
    };
  }

  // Drops the oldest entries past the bounds: the oldest of mine with the
  // entries of theirs under it, from undo first, then from redo.
  function bound() {
    while (undos.filter(e => e.mine).length > maxSteps) dropOldest(undos);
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

// Puts an entry of theirs on a stack that holds an entry of mine, joined
// with one of theirs on its top; after is the text op ended at.
function putTheirs(stack, op, after) {
  const top = stack[stack.length - 1];
  if (!top) return;
  if (!top.mine) {
    stack.pop();
    op = oneEdit(unapply(top, unapply(op, after)), after);
  }
  if (op.del || op.ins) stack.push({ mine: false, ...op });
}

// Their op (from before) out to the whole lines it touches, as
// replaceChangedLines puts a landed change in: text of mine in those lines
// is then placed by the line diff (offsetMap, in under), not by characters
// that happen to be equal on both sides of the op (a line of theirs put in
// above a line I typed the same start of).
function wholeLines(op, before) {
  const end = op.at + op.del.length;
  const from = op.at ? before.lastIndexOf('\n', op.at - 1) + 1 : 0;
  const nl = before.indexOf('\n', end), to = nl < 0 ? before.length : nl;
  const head = before.slice(from, op.at), tail = before.slice(end, to);
  return { at: from, del: head + op.del + tail, ins: head + op.ins + tail };
}

// Where my entry m stands in current, their op t having turned before
// (where m's ins stands at m.at) into current; -1 where its ins no longer
// stands whole there (they rewrote or deleted it). Above or below t (out
// to its whole lines, where m put text in), by t's lengths. Where t's range reaches over it: m's ins in t's
// replacement, the one nearest to where offsetMap puts m (my text whole,
// whatever else they changed in that line); m's place if it put in
// nothing (a deletion to put back), out of a word of theirs.
function under(t, before, current, m) {
  if (m.ins) t = wholeLines(t, before);
  const tEnd = t.at + t.del.length, mEnd = m.at + m.ins.length;
  if (mEnd <= t.at && (m.ins || m.at <= t.at)) return m.at;
  if (m.at >= tEnd) return m.at + t.ins.length - t.del.length;
  const guess = offsetMap(before, current)(m.at);
  if (!m.ins) {
    let at = Math.min(Math.max(guess, t.at), t.at + t.ins.length);
    while (at > 0 && WORD.test(current[at - 1]) && WORD.test(current[at] ?? '')) at--;
    return at;
  }
  // m's ins may reach out of t's range on either side (where equal
  // characters leave t's place open, by all of its length).
  const from = Math.max(0, t.at - m.ins.length), to = t.at + t.ins.length + m.ins.length;
  let best = -1;
  for (let i = current.indexOf(m.ins, from); i >= 0 && i + m.ins.length <= to; i = current.indexOf(m.ins, i + 1)) {
    if (best < 0 || Math.abs(i - guess) < Math.abs(best - guess)) best = i;
  }
  return best;
}

// A character of a word: a letter, a digit or _.
const WORD = /[\p{L}\p{N}_]/u;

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
  for (const e of stack) sum += e.del.length + e.ins.length;
  return sum;
}
