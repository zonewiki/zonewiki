// ── Line diff ────────────────────────────────────────────────────────────────
// Which lines of a new text differ from an old one, to show where another
// user's change landed (docs/spec/editor.md, Where a change landed), and
// which blocks the visual editor keeps when one is patched in.
// Myers' diff on whole lines (or items), after the common first and last
// ones are cut.

// ── Offsets through a change ─────────────────────────────────────────────────
// The caret kept on its line when a change lands (surface-markdown.js), and
// an undo step found again after another user's change (undohistory.js).

// lineStarts: where each line of text starts, as offsets.
export function lineStarts(text) {
  const starts = [0];
  for (let i = text.indexOf('\n'); i >= 0; i = text.indexOf('\n', i + 1)) starts.push(i + 1);
  return starts;
}

// offsetMap: where an offset of old goes in text, by the line diff
// (changedLineRuns): in a line the change kept, to the same column of that
// line; in lines it changed, by their text against the text of the lines
// that replaced them (inRun).
export function offsetMap(old, text) {
  const runs = changedLineRuns(old, text), so = lineStarts(old), sn = lineStarts(text);
  // Lines from to end (not included) as offsets, the last one's break not
  // in them; for no lines, where they would start.
  const span = (starts, t, from, end) => {
    const at = from < starts.length ? starts[from] : t.length;
    return [at, from === end ? at : end < starts.length ? starts[end] - 1 : t.length];
  };
  return pos => {
    const line = so.findLastIndex(s => s <= pos);
    let shift = 0;
    for (const r of runs) {
      if (line < r.oldFrom) break;
      if (line < r.oldTo) {
        const [of, ot] = span(so, old, r.oldFrom, r.oldTo), [nf, nt] = span(sn, text, r.from, r.to);
        return nf + inRun(old.slice(of, ot), text.slice(nf, nt), pos - of);
      }
      shift = r.to - r.oldTo;
    }
    return sn[line + shift] + pos - so[line];
  };
}

// Where offset k of was goes in now, its replacement, by a diff of their
// words (changedRuns over words and the characters between them, so that
// an offset between two words stays between words): in words both keep,
// before the same character; before words now replaced, before their
// replacement; in them, by the common start and end of the old words and
// the new (inWords), an offset that stood between words at the start of
// the word it falls in. A deletion that equal words leave open ("b a" or
// "a b" taken out of "a b a b c") is placed so that an offset at its end
// stays at its end, before the c, rather than inside what is left.
function inRun(was, now, k) {
  if (was === now) return k;
  const a = words(was), b = words(now), sa = wordStarts(a), sb = wordStarts(b);
  const i = sa.findLastIndex(s => s <= k), inner = k - sa[i];
  let shift = 0;
  for (const r of changedRuns(a, b)) {
    if (i < r.oldFrom) break;
    if (i < r.oldTo) {
      if (r.from !== r.to) {
        if (i === r.oldFrom && !inner) return sb[r.from];
        const gone = a.slice(r.oldFrom, r.oldTo).join(''), put = b.slice(r.from, r.to).join('');
        let at = inWords(gone, put, k - sa[r.oldFrom]);
        // An offset that stood between words stays between words.
        while (!inner && at > 0 && WORD.test(put[at - 1]) && WORD.test(put[at] ?? '')) at--;
        return sb[r.from] + at;
      }
      let slide = 0;
      while (r.oldFrom - slide > 0 && a[r.oldFrom - 1 - slide] === a[r.oldTo - 1 - slide]) slide++;
      return !inner && i >= r.oldTo - slide ? sb[r.from - (r.oldTo - i)] : sb[r.from];
    }
    shift = r.to - r.oldTo;
  }
  return sb[i + shift] + inner;
}

// Where offset k of was goes in now: in their common start the same
// offset, in their common end the same distance from the end, between at
// the end of now's middle.
function inWords(was, now, k) {
  const n = Math.min(was.length, now.length);
  let head = 0, tail = 0;
  while (head < n && was[head] === now[head]) head++;
  while (tail < n - head && was[was.length - 1 - tail] === now[now.length - 1 - tail]) tail++;
  if (k < head) return k;
  if (k >= was.length - tail) return now.length - (was.length - k);
  return now.length - tail;
}

// A character of a word: a letter, a digit or _.
const WORD = /[\p{L}\p{N}_]/u;

// A text's words and each character between them.
function words(text) {
  return text.match(/[\p{L}\p{N}_]+|[^]/gu) || [];
}

// Where each of the words starts in their text, and its length last.
function wordStarts(list) {
  const starts = [0];
  for (const w of list) starts.push(starts[starts.length - 1] + w.length);
  return starts;
}

// ── Myers' diff ──────────────────────────────────────────────────────────────

// The most edits looked at: past it the texts count as rewritten between
// their common start and end, one run (the work and the steps kept grow
// with its square).
const MAX_EDITS = 400;

// changedLineRuns: the runs of lines of text (split at "\n") that aren't in
// old, as {from, to} line numbers from 0, to not included, in order; a run
// with from === to marks lines of old taken out before line from (at the
// end: from is text's line count). Lines taken out next to a changed run
// are in that run. Each run also says the lines of old it replaced
// (oldFrom, oldTo: none where oldFrom === oldTo); the lines between two
// runs are the same in both texts.
export function changedLineRuns(old, text) {
  return old === text ? [] : changedRuns(old.split('\n'), text.split('\n'));
}

// changedRuns: changedLineRuns over two lists of strings (each an item, as
// a line there): the runs of items of b that aren't in a, with the items
// of a each replaced; the visual surface's blocks by their text.
export function changedRuns(a, b) {
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) start++;
  let endA = a.length, endB = b.length;
  while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) { endA--; endB--; }
  const edits = lineEdits(a.slice(start, endA), b.slice(start, endB));
  if (!edits) return [{ from: start, to: endB, oldFrom: start, oldTo: endA }];
  const runs = [];
  for (const { at, was, added } of edits) {
    const from = start + at, to = from + (added ? 1 : 0), oldTo = start + was + (added ? 0 : 1);
    const last = runs[runs.length - 1];
    if (last && from <= last.to) Object.assign(last, { to: Math.max(last.to, to), oldTo });
    else runs.push({ from, to, oldFrom: start + was, oldTo });
  }
  return runs;
}

// The edits from a to b, in order: {at, was, added}, at the index in b of a
// line added, or where a line of a was taken out, was the index in a of
// the line taken out, or the one the line added goes before; null past
// MAX_EDITS.
function lineEdits(a, b) {
  const n = a.length, m = b.length;
  // trace[d][k + d]: how far into a the furthest path of d edits reaches
  // on diagonal k (x - y).
  const trace = [];
  for (let d = 0; d <= Math.min(n + m, MAX_EDITS); d++) {
    const prev = trace[d - 1], v = new Int32Array(2 * d + 1);
    for (let k = -d; k <= d; k += 2) {
      let x = d === 0 ? 0 : down(prev, d, k) ? prev[k + d] : prev[k + d - 2] + 1;
      let y = x - k;
      while (x < n && y < m && a[x] === b[y]) { x++; y++; }
      v[k + d] = x;
      if (x >= n && y >= m) { trace.push(v); return backtrack(trace, n, m); }
    }
    trace.push(v);
  }
  return null;
}

// Whether the path of d edits onto diagonal k comes down from k + 1 (a line
// of b added) rather than across from k - 1 (a line of a taken out); prev
// is d - 1's, indexed by k + d - 1.
function down(prev, d, k) {
  return k === -d || (k !== d && prev[k + d - 2] < prev[k + d]);
}

function backtrack(trace, n, m) {
  const edits = [];
  let x = n, y = m;
  for (let d = trace.length - 1; d > 0; d--) {
    const prev = trace[d - 1], k = x - y;
    const fromDown = down(prev, d, k);
    const px = fromDown ? prev[k + d] : prev[k + d - 2];
    const py = px - (fromDown ? k + 1 : k - 1);
    edits.push({ at: py, was: px, added: fromDown });
    x = px; y = py;
  }
  return edits.reverse();
}
