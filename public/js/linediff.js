// ── Line diff ────────────────────────────────────────────────────────────────
// Which lines of a new text differ from an old one, to show where another
// user's change landed (docs/spec/editor.md, Where a change landed).
// Myers' diff on whole lines, after the common first and last lines are cut.

// The most edits looked at: past it the texts count as rewritten between
// their common start and end, one run (the work and the steps kept grow
// with its square).
const MAX_EDITS = 400;

// changedLineRuns: the runs of lines of text (split at "\n") that aren't in
// old, as {from, to} line numbers from 0, to not included, in order; a run
// with from === to marks lines of old taken out before line from (at the
// end: from is text's line count). Lines taken out next to a changed run
// are in that run.
export function changedLineRuns(old, text) {
  if (old === text) return [];
  const a = old.split('\n'), b = text.split('\n');
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) start++;
  let endA = a.length, endB = b.length;
  while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) { endA--; endB--; }
  const edits = lineEdits(a.slice(start, endA), b.slice(start, endB));
  if (!edits) return [{ from: start, to: endB }];
  const runs = [];
  for (const { at, added } of edits) {
    const from = start + at, to = from + (added ? 1 : 0);
    const last = runs[runs.length - 1];
    if (last && from <= last.to) last.to = Math.max(last.to, to);
    else runs.push({ from, to });
  }
  return runs;
}

// The edits from a to b, in order: {at, added}, at the index in b of a line
// added, or where a line of a was taken out; null past MAX_EDITS.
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
    edits.push(fromDown ? { at: py, added: true } : { at: py, added: false });
    x = px; y = py;
  }
  return edits.reverse();
}
