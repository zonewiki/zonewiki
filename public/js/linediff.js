// ── Line diff ────────────────────────────────────────────────────────────────
// Which lines of a new text differ from an old one, to show where another
// user's change landed (docs/spec/editor.md, Where a change landed), and
// which blocks the visual editor keeps when one is patched in.
// Myers' diff on whole lines (or items), after the common first and last
// ones are cut.

// ── Offsets through a change ─────────────────────────────────────────────────
// The caret kept on its line when a change lands (surface-markdown.js), and
// where an undo step goes back after another user's change (undohistory.js).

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

// Where offset k of was goes in now, its replacement: in their common start
// the same offset, in their common end the same distance from the end
// (so a caret stays before the character it stood before), between at the
// end of now's middle.
function inRun(was, now, k) {
  const n = Math.min(was.length, now.length);
  let head = 0, tail = 0;
  while (head < n && was[head] === now[head]) head++;
  while (tail < n - head && was[was.length - 1 - tail] === now[now.length - 1 - tail]) tail++;
  if (k < head) return k;
  if (k >= was.length - tail) return now.length - (was.length - k);
  return now.length - tail;
}

// ── Lines through a change ───────────────────────────────────────────────────
// Where another editor is (docs/spec/editor.md, Where the others are): a
// line of the text both hold, the caret's taken up to it (js/editsync.js),
// the others' brought down into the field's text (editsync, and the
// markdown surface's pills while the user types).

// lineThrough(old, text, exact): where a line of old is in text, by the
// line diff (changedLineRuns): a line kept, its line; past old's end, or
// not an index, null. A line in a run of changed lines: with exact, null
// (it isn't in text); else the line at its place among the run's new
// lines, the last one if they are fewer, and for lines taken out, where
// they were, kept inside text's lines (the caret's line, so it stays
// while its user types).
export function lineThrough(old, text, exact = false) {
  const runs = changedLineRuns(old, text), n = old.split('\n').length, m = text.split('\n').length;
  return line => {
    if (!Number.isInteger(line) || line < 0 || line >= n) return null;
    let shift = 0;
    for (const r of runs) {
      if (line < r.oldFrom) break;
      if (line < r.oldTo) {
        if (exact) return null;
        return r.to > r.from ? r.from + Math.min(line - r.oldFrom, r.to - r.from - 1) : Math.min(r.from, m - 1);
      }
      shift = r.to - r.oldTo;
    }
    return line + shift;
  };
}

// placesDown: places ({name, line}, line one of base's) as lines of text,
// sorted by line, then name; one with no line, past base's end, or in
// lines changed or taken out between the two, dropped.
export function placesDown(base, text, places) {
  const told = places.filter(p => typeof p?.name === 'string' && Number.isInteger(p.line));
  if (!told.length) return [];
  const down = lineThrough(base, text, true);
  return told.map(p => ({ name: p.name, line: down(p.line) }))
    .filter(p => p.line !== null)
    .sort((a, b) => a.line - b.line || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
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
