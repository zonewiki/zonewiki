// Model fuzz of public/js/undohistory.js, run by tests/test_undohistory.py:
// node undohistory_model.mjs <module url> <cases> <first seed> [unique]
// prints the counts as JSON, and the shortest failures of each kind.
//
// Each character remembers who put it in (base, theirs 'T', or my step k)
// and which of my steps deleted it; undo/redo of step k toggles k. A step
// is "strict" where their changes since k's last toggle neither touch k's
// characters, nor sit inside k's span or against a deleted character of
// k, nor change a line k's range lies in (to the line its end stands in;
// where toggling k puts text back at a line's end, the next line too),
// and no line of k's is in the text twice (a tie: which of equal lines a
// change kept is open). There the history must give exactly the model's
// text; anywhere else the model's text, a drop of k (and the next step's
// toggle), or nothing: never other text.
const { undoHistory } = await import(process.argv[2]);

const N = +(process.argv[3] || 20000), SEED0 = +(process.argv[4] || 1);
const UNIQUE = process.argv[5] === 'unique';

// A replacement of t's p..q by s cut to what it changes: the characters
// equal at its start and end stay the ones they were.
function trimmed(t, p, q, s) {
  let a = 0, b = 0;
  while (p + a < q && a < s.length && t[p + a] === s[a]) a++;
  while (q - b > p + a && s.length - b > a && t[q - 1 - b] === s[s.length - 1 - b]) b++;
  return { p: p + a, q: q - b, s: s.slice(a, s.length - b) };
}

function rng(seed) {
  let s = seed >>> 0 || 1;
  return () => { s ^= s << 13; s >>>= 0; s ^= s >> 17; s ^= s << 5; s >>>= 0; return s / 4294967296; };
}

const stats = { cases: 0, undos: 0, redos: 0, strictChecked: 0, strictFail: 0, illChecked: 0, illMismatch: 0, throws: 0, nullStrict: 0, nullTied: 0, lostChars: 0, lostTheirs: 0, strictDropped: 0 };
const fails = [];

function runCase(seed) {
  const R = rng(seed);
  const ri = n => Math.floor(R() * n);
  const pick = a => a[ri(a.length)];
  const TOK = ['a', 'b', 'ab', ' ', 'a b', ''];
  const crlf = R() < 0.15;
  const nl = crlf ? '\r\n' : '\n';
  const line = () => { let s = ''; const n = ri(3); for (let i = 0; i < n; i++) s += pick(TOK); return s; };
  let base = ''; const nb = 1 + ri(4);
  for (let i = 0; i < nb; i++) base += line() + (i < nb - 1 || R() < 0.5 ? nl : '');

  const chars = [...base].map(ch => ({ ch, by: 'base', dels: new Set(), tdel: false }));
  const applied = new Map(), dropped = new Set(), lineTouched = new Set(), tied = new Set();
  let undoS = [], redoS = [];
  const since = new Map(); // step -> their ops since its last toggle
  const log = [`base:${JSON.stringify(base)}`];
  const vis = c => (c.by === 'base' || c.by === 'T' || applied.get(c.by)) && !c.tdel && ![...c.dels].some(s => applied.get(s));
  const text = () => chars.filter(vis).map(c => c.ch).join('');
  const visIdx = () => chars.map((c, i) => vis(c) ? i : -1).filter(i => i >= 0);
  // array index of the gap before visible position p (right after the previous visible char)
  const gapAt = p => { const v = visIdx(); return p === 0 ? 0 : v[p - 1] + 1; };

  const h = undoHistory();
  let now = 0, cur = text(), stepNo = 0;

  function myInsert(p, s, kind, k) {
    // insert s at visible p, one record per char if kind type
    for (const ch of (kind === 'type' ? [...s] : [s])) {
      const before = text();
      const g = gapAt(p);
      chars.splice(g, 0, ...[...ch].map(c => ({ ch: c, by: k, dels: new Set(), tdel: false })));
      const after = text();
      now += 10;
      h.record(before, after, kind, now, p + ch.length);
      p += ch.length; cur = after;
    }
  }
  function myStep() {
    const k = ++stepNo; applied.set(k, true); since.set(k, []);
    for (const r of redoS) dropped.add(r); // never to be redone
    redoS = [];
    now += 2000;
    const t = text(), L = t.length;
    const what = R();
    if (what < 0.45 || L === 0) {
      const p = ri(L + 1);
      let s = ''; const n = 1 + ri(4);
      for (let i = 0; i < n; i++) s += pick(['a', 'b', ' ', 'c']);
      if (R() < 0.2) s += '\n';
      log.push(`type(${JSON.stringify(s)}@${p})`);
      myInsert(p, s, 'type', k);
    } else if (what < 0.7) {
      // backspace n times from p
      let p = 1 + ri(L); const n = 1 + ri(Math.min(3, p));
      log.push(`bksp(${n}@${p})`);
      for (let i = 0; i < n; i++) {
        const before = text(); const v = visIdx();
        chars[v[p - 1]].dels.add(k);
        p--; now += 10;
        const after = text(); h.record(before, after, 'delete', now, p); cur = after;
      }
    } else {
      // paste over a selection
      let p = ri(L + 1), q = p + ri(Math.min(4, L - p) + 1);
      const s = pick(['x', 'a\n', '\nb', 'ab', '', 'a\nb\n']);
      let s2 = s === t.slice(p, q) ? s + 'x' : s;
      // Only what the paste changed is mine, as the text shows it.
      ({ p, q, s: s2 } = trimmed(t, p, q, s2));
      log.push(`paste(${JSON.stringify(s2)}@${p}-${q})`);
      const before = text(); const v = visIdx();
      for (let i = p; i < q; i++) chars[v[i]].dels.add(k);
      const g = q > p ? v[p] : gapAt(p);
      chars.splice(g, 0, ...[...s2].map(c => ({ ch: c, by: k, dels: new Set(), tdel: false })));
      const after = text(); now += 10;
      h.record(before, after, 'paste', now, p + s2.length); cur = after;
    }
    undoS.push(k);
  }

  function theirs() {
    const t = text(); const v = visIdx();
    const starts = [0]; for (let i = 0; i < t.length; i++) if (t[i] === '\n') starts.push(i + 1);
    const lineEnd = l => (l + 1 < starts.length ? starts[l + 1] - 1 : t.length); // index of its \n or end
    const what = R();
    let delFrom, delTo, ins, at, desc;
    const tline = () => UNIQUE ? pick(['Q', 'QR', 'R Q', '']) : line();
    const content = () => { const n = 1 + ri(2); let s = ''; for (let i = 0; i < n; i++) s += tline() + nl; return s; };
    if (what < 0.35) {
      // insert whole lines before line l (or at end)
      const l = ri(starts.length + 1);
      if (l < starts.length) { at = starts[l]; ins = content(); }
      else { at = t.length; ins = (t.length && !t.endsWith('\n') ? nl : '') + tline(); }
      delFrom = delTo = at; desc = `insLines(${JSON.stringify(ins)}@${at})`;
    } else if (what < 0.6) {
      // rewrite lines a..b-1 (content, not the last line's break)
      const a = ri(starts.length), b = a + 1 + ri(Math.min(2, starts.length - a));
      delFrom = starts[a]; delTo = lineEnd(b - 1);
      const old = t.slice(delFrom, delTo);
      ins = R() < 0.5 ? old + pick(UNIQUE ? ['Q', ' R'] : ['x', ' a', 'b']) : pick(UNIQUE ? ['Q', 'R', '', old.toUpperCase() + 'Z'] : ['x', 'a', '', 'ab', old.toUpperCase() + 'Z']);
      if (crlf && old.endsWith('\r') && !ins.endsWith('\r')) ins += '\r';
      at = delFrom; desc = `rewrite(${JSON.stringify(old)}->${JSON.stringify(ins)}@${at})`;
    } else if (what < 0.8) {
      // delete lines a..b-1 with their breaks
      const a = ri(starts.length), b = a + 1 + ri(Math.min(2, starts.length - a));
      delFrom = starts[a]; delTo = b < starts.length ? starts[b] : t.length;
      ins = ''; at = delFrom; desc = `delLines(${delFrom}-${delTo})`;
    } else {
      // in-line edit
      const p = ri(t.length + 1); let q = p;
      while (q < t.length && q < p + ri(3) && t[q] !== '\n' && t[q] !== '\r') q++;
      delFrom = p; delTo = q; ins = pick(UNIQUE ? ['Q', 'RR', ''] : ['Q', 'a', 'zz', '']); at = p;
      desc = `inline(${JSON.stringify(t.slice(p, q))}->${JSON.stringify(ins)}@${p})`;
    }
    ({ p: delFrom, q: delTo, s: ins } = trimmed(t, delFrom, delTo, ins)); at = delFrom;
    if (delFrom === delTo && !ins) return;
    const postText = t.slice(0, delFrom) + ins + t.slice(delTo);
    // Lines: their change touches a step of mine that has a character (put
    // in, or deleted and so a point) in a line their change touched.
    const lineOf = pos => { let l = 0; while (l + 1 < starts.length && starts[l + 1] <= pos) l++; return l; };
    const tl = delTo > delFrom ? [Math.min(lineOf(delFrom), lineOf(at)), Math.max(lineOf(delTo - 1), lineOf(at))] : [lineOf(at), lineOf(at)];
    for (const k of [...undoS, ...redoS]) {
      const rel = []; chars.forEach((c, i) => { if (c.by === k || c.dels.has(k)) rel.push(i); });
      if (!rel.length) continue;
      const lo = rel[0], hi = rel[rel.length - 1];
      let P = 0, Q = 0; chars.forEach((c, i) => { if (vis(c)) { if (i < lo) P++; if (i <= hi) Q++; } });
      // Up to the line its range ends in where toggling it puts text back
      // (lines of theirs put in there could go before or after that text),
      // else the line of its last character.
      const putsBack = !rel.every(i => vis(chars[i]));
      const kl = [lineOf(P), lineOf(Q) + (putsBack && t[Q] === '\n' ? 1 : 0)];
      if (kl[0] <= tl[1] && tl[0] <= kl[1]) lineTouched.add(k);
      // A line of k's that is in the text twice: which of the equal lines
      // a change kept is open (a tie), so dropping k is all right there.
      const tLines = t.split('\n');
      const pre = new Map(), post = new Map();
      for (const x of tLines) pre.set(x, (pre.get(x) || 0) + 1);
      for (const x of postText.split('\n')) post.set(x, (post.get(x) || 0) + 1);
      for (let l = kl[0]; l <= kl[1]; l++) if (pre.get(tLines[l]) > 1 || post.get(tLines[l]) > 1) tied.add(k);
    }
    const deleted = [];
    for (let i = delFrom; i < delTo; i++) { chars[v[i]].tdel = true; deleted.push(chars[v[i]]); }
    const g = delTo > delFrom ? v[delFrom] : gapAt(at);
    const insRefs = [...ins].map(c => ({ ch: c, by: 'T', dels: new Set(), tdel: false }));
    chars.splice(g, 0, ...insRefs);
    const after = text();
    log.push(`their:${desc}`);
    h.landed(cur, after); cur = after;
    for (const k of [...undoS, ...redoS]) since.get(k)?.push({ deleted, insRefs });
  }

  // Whether toggling k is well defined now.
  function wellDefined(k, undoing) {
    if (lineTouched.has(k)) return false;
    const rel = []; chars.forEach((c, i) => { if (c.by === k || c.dels.has(k)) rel.push(i); });
    for (let i of rel) {
      const c = chars[i];
      const otherDel = c.tdel || [...c.dels].some(s => s !== k && applied.get(s));
      if (otherDel) return false;
      if (c.by !== k && c.by !== 'base' && c.by !== 'T' && !applied.get(c.by)) return false;
    }
    if (!rel.length) return true;
    const lo = rel[0], hi = rel[rel.length - 1];
    for (const op of since.get(k) || []) {
      for (const c of op.deleted) if (c.by === k || c.dels.has(k)) return false;
      if (!op.insRefs.length) continue;
      const a = chars.indexOf(op.insRefs[0]), b = chars.indexOf(op.insRefs[op.insRefs.length - 1]);
      if (a > lo && a < hi) return false;
      if (b < lo) {
        let allInv = true; for (let i = b + 1; i < lo; i++) if (vis(chars[i])) allInv = false;
        if (allInv && !vis(chars[lo])) return false;
      }
      if (a > hi) {
        let allInv = true; for (let i = hi + 1; i < a; i++) if (vis(chars[i])) allInv = false;
        if (allInv && !vis(chars[hi])) return false;
      }
    }
    return true;
  }

  // Characters of want that got lacks (as many of each): the least over
  // the candidates; theirs: only their letters (Q, R, Z and capitals).
  function lost(got, cands) {
    let best = Infinity, bestT = Infinity;
    for (const c of cands) {
      const n = new Map();
      for (const ch of c.text) n.set(ch, (n.get(ch) || 0) + 1);
      for (const ch of got) n.set(ch, (n.get(ch) || 0) - 1);
      let all = 0, th = 0;
      for (const [ch, k] of n) if (k > 0) { all += k; if (/[A-Z]/.test(ch)) th += k; }
      best = Math.min(best, all); bestT = Math.min(bestT, th);
    }
    stats.lostChars += best; stats.lostTheirs += bestT;
  }

  function step(isRedo) {
    const from = isRedo ? redoS : undoS, to = isRedo ? undoS : redoS;
    const pre = text();
    let r;
        try { r = isRedo ? h.redo(cur) : h.undo(cur); }
    catch (e) { stats.throws++; fails.push({ seed, kind: 'throw', log: [...log], err: String(e) }); return false; }
    log.push(isRedo ? 'redo' : 'undo');
    isRedo ? stats.redos++ : stats.undos++;
    if (!from.length) {
      if (r) { fails.push({ seed, kind: 'result-from-nothing', log: [...log] }); return false; }
      return true;
    }
    const k = from[from.length - 1];
    const wdLines = wellDefined(k, !isRedo), wd = wdLines && !tied.has(k);
    // candidates: k toggled, or k (and more) dropped and the next one toggled
    const cands = [];
    for (let j = from.length - 1; j >= 0; j--) {
      const kk = from[j];
      applied.set(kk, !applied.get(kk));
      cands.push({ j, text: text() });
      applied.set(kk, !applied.get(kk));
    }
    if (r === null) {
      if (wdLines && tied.has(k)) stats.nullTied++;
      if (wd) { stats.nullStrict++; fails.push({ seed, kind: 'null-on-well-defined', log: [...log], pre }); }
      const sz = h.size();
      // sync model to what the history kept
      const keepFrom = isRedo ? sz.redo : sz.undo, keepTo = isRedo ? sz.undo : sz.redo;
      for (const kk of from.splice(keepFrom)) dropped.add(kk);
      for (const kk of to.splice(0, to.length - keepTo)) dropped.add(kk);
      return !wd;
    }
    if (wd) {
      stats.strictChecked++;
      if (r.text !== cands[0].text && cands.some(c => c.text === r.text)) stats.strictDropped++;
      else if (r.text !== cands[0].text) {
        stats.strictFail++;
        lost(r.text, cands);
        const same = [...r.text].sort().join('') === [...cands[0].text].sort().join('');
        const insK = chars.some(c => c.by === k), delK = chars.some(c => c.dels.has(k));
        const mIns = isRedo ? delK : insK; // what the entry being taken back put in
        (stats.byShape ||= {})[(same ? 'misplaced' : 'wrong') + (mIns ? '/m.ins' : '/m.ins-empty') + (isRedo ? '/redo' : '/undo')] = 1 + ((stats.byShape || {})[(same ? 'misplaced' : 'wrong') + (mIns ? '/m.ins' : '/m.ins-empty') + (isRedo ? '/redo' : '/undo')] || 0);
        fails.push({ seed, kind: (same ? 'strict-misplaced' : 'strict-wrong-content') + (mIns ? '-ins' : '-noins'), log: [...log], pre, got: r.text, want: cands[0].text });
        return false;
      }
    } else {
      stats.illChecked++;
    }
    const m = cands.find(c => c.text === r.text);
    if (!m) {
      if (!wd) { stats.illMismatch++; lost(r.text, cands); fails.push({ seed, kind: 'ill-mismatch', log: [...log], pre, got: r.text, want: cands[0].text }); }
      return false;
    }
    const kk = from[m.j];
    for (const d of from.splice(m.j + 1)) dropped.add(d);
    from.pop();
    applied.set(kk, !applied.get(kk));
    to.push(kk); since.set(kk, []); lineTouched.delete(kk); tied.delete(kk);
    cur = r.text;
    if (r.caret < 0 || r.caret > cur.length) fails.push({ seed, kind: 'caret-out', log: [...log] });
    return true;
  }

  const nActs = 4 + ri(10);
  for (let i = 0; i < nActs; i++) {
    const a = R();
    let ok = true;
    if (a < 0.35) myStep();
    else if (a < 0.6) theirs();
    else if (a < 0.85) ok = step(false);
    else ok = step(true);
    if (!ok) return;
   
    if (cur !== text()) { fails.push({ seed, kind: 'desync', log: [...log] }); return; }
  }
  // drain: undo everything then redo everything
  for (let i = 0; i < 20 && undoS.length; i++) if (!step(false)) return;
  for (let i = 0; i < 20 && redoS.length; i++) if (!step(true)) return;
}

for (let s = SEED0; s < SEED0 + N; s++) { stats.cases++; runCase(s); }
// The counts, each kind of failure's count and its shortest case.
const kinds = {};
for (const f of fails) {
  const k = kinds[f.kind] ||= { n: 0, shortest: f };
  k.n++;
  if (f.log.length < k.shortest.log.length) k.shortest = f;
}
console.log(JSON.stringify({ ...stats, kinds }));
