// The oracles of rules 1 and 5 of the simulation of several editors
// (tests/sim/driver.mjs; docs/spec/editor.md, What holds when a change
// lands), read from the driver's own record of the order: who typed which
// token, who deleted which knowingly, and the texts it saw. Never from the
// module's state or the server's merge.
//
// The page's lines are "<id> <tokens…>" with unique ids and tokens, so
// which base lines a side changed is read from the ids, with no diff: the
// lines a base and a side share are exactly the base lines the side left
// as they were.

import { createHash } from 'node:crypto';

// The server's hash of a text (mdtext.ContentHash).
export const contentHash = text => createHash('sha256').update(text).digest('hex').slice(0, 16);

const linesOf = text => text.split('\n').filter((l, i, all) => !(l === '' && i === all.length - 1));
// A heading's id is after its #s (## S2 a4: S2).
const idOf = line => line.replace(/^#+ /, '').split(' ', 1)[0];
export const wordsOf = text => text.split(/\s+/).filter(Boolean);
// Who made a token or a line id: its letter (a17, b.L3); none for the
// page's first lines (L3).
const maker = word => (/^[a-z]/.test(word) ? word[0] : null);

// One side against the base: its version of each base line (null:
// removed), the lines it put in (at gap g: after base line g-1), and its
// hunks as git's diff finds them: each stretch between two base lines the
// side left as they were, {s, e}: base lines [s, e) changed, lines put in
// at the gaps s … e.
function sideOf(base, side) {
  const index = new Map(base.map((l, i) => [idOf(l), i]));
  const line = new Array(base.length).fill(null);
  const added = [];
  let prev = -1;
  for (const l of side) {
    const i = index.get(idOf(l));
    if (i === undefined) added.push({ gap: prev + 1, line: l });
    else { line[i] = l; prev = i; }
  }
  const changed = line.map((l, i) => l !== base[i]);
  const hunks = [];
  for (let u = -1, v = 0; v <= base.length; v++) {
    if (v < base.length && changed[v]) continue;
    const s = u + 1;
    if (v > s || added.some(a => a.gap >= s && a.gap <= v)) hunks.push({ s, e: v });
    u = v;
  }
  return { line, changed, added, hunks, index: new Map(side.map((l, i) => [idOf(l), i])) };
}

// Which of theirs' changes since base aren't who's (others[i] for base
// line i, othersAt[g] for the lines put in at gap g): a token or line put
// in by someone else, or a token or line removed that someone else
// deleted (or no one knowingly: a merge did). deleted: {tokens, lines},
// each word to the set of who deleted it.
function othersOf(base, theirs, who, deleted) {
  const notMine = by => !by || [...by].some(w => w !== who);
  const others = base.map((was, i) => {
    if (!theirs.changed[i]) return false;
    const old = wordsOf(was);
    if (theirs.line[i] === null) return notMine(deleted.lines.get(old[0]));
    const now = wordsOf(theirs.line[i]);
    return now.slice(1).some(t => !old.includes(t) && maker(t) !== who)
      || old.slice(1).some(t => !now.includes(t) && notMine(deleted.tokens.get(t)));
  });
  const othersAt = new Set(theirs.added
    .filter(({ line }) => maker(idOf(line)) !== who || wordsOf(line).slice(1).some(t => maker(t) !== who))
    .map(a => a.gap));
  return { others, othersAt };
}

// Rule 5's verdict on who's save of mine onto theirs, both made from
// base: where git's merge (the server's textmerge.Merge3) meets a hunk of
// each side touching or overlapping, a region; per region:
// - clash: a base line both changed or removed, differently, theirs'
//   change someone else's: a banner is right;
// - self: theirs' changes there are all who's own (an earlier save of
//   who's that the hash sent doesn't know): a banner is wrong;
// - added: both only put lines in at one place: no clash, merged (theirs'
//   lines, then mine's): a banner is wrong;
// - touching: anything else (neighbouring lines): either answer passes.
// The save's verdict, the first of: clash, touching, near (only added
// regions, two within three of mine's lines, which git joins into one
// with base lines in it: either passes), added, self, apart (no region).
export function verdict(baseText, mineText, theirsText, who, deleted) {
  const base = linesOf(baseText);
  const mine = sideOf(base, linesOf(mineText));
  const theirs = sideOf(base, linesOf(theirsText));
  const { others, othersAt } = othersOf(base, theirs, who, deleted);
  const all = [...mine.hunks.map(h => ({ ...h, side: 1 })), ...theirs.hunks.map(h => ({ ...h, side: 2 }))]
    .sort((x, y) => x.s - y.s || x.e - y.e);
  const regions = [];
  for (const h of all) {
    const r = regions[regions.length - 1];
    if (r && h.s <= r.e) { r.e = Math.max(r.e, h.e); r.sides |= h.side; }
    else regions.push({ s: h.s, e: h.e, sides: h.side });
  }
  const met = regions.filter(r => r.sides === 3).map(({ s, e }) => {
    let foreign = false;
    for (let g = s; g <= e; g++) foreign ||= othersAt.has(g) || (g < e && others[g]);
    let kind = !foreign ? 'self' : e === s ? 'added' : 'touching';
    for (let i = s; i < e; i++) {
      if (mine.changed[i] && theirs.changed[i] && mine.line[i] !== theirs.line[i] && others[i]) kind = 'clash';
    }
    return { s, e, kind };
  });
  const has = k => met.some(r => r.kind === k);
  let kind = ['clash', 'touching'].find(has);
  if (!kind && has('added')) {
    // Mine's lines between two regions: from the base line after the
    // first to the one before the second (both left alone by both sides).
    const at = i => mine.index.get(idOf(base[i]));
    const near = met.slice(1).some((r, k) => at(r.s - 1) - at(met[k].e) + 1 <= 3);
    kind = near ? 'near' : 'added';
  }
  return { kind: kind ?? (has('self') ? 'self' : 'apart'), regions: met };
}

// Whether a banner may stand for this verdict.
export const bannerAllowed = kind => kind === 'clash' || kind === 'touching' || kind === 'near';

// Rule 1: every token typed, by an editor, the assistant (m) or the hand
// (h), and not deleted knowingly, is once in the page's file, or in its
// typist's field while that field says it isn't saved: the banner up (a
// conflict shown) or the dot on (rule 2 then fails for that editor), not
// of a tab gone; or where elsewhere(token, who) finds it (a set-aside
// version, a left draft). typed: token → who; editors: {who, surface,
// state, gone}. The failures, and
// how many knowingly deleted tokens a merge brought back.
export function rule1(file, typed, deleted, editors, elsewhere = () => null) {
  const count = new Map();
  for (const w of wordsOf(file)) count.set(w, (count.get(w) || 0) + 1);
  const failures = [];
  let restored = 0;
  for (const [token, who] of typed) {
    const n = count.get(token) || 0;
    if (n > 1) { failures.push({ rule: 1, who, token, place: 'twice in the page' }); continue; }
    if (deleted.tokens.has(token)) { restored += n; continue; }
    if (n === 1) continue;
    const ed = editors.find(e => e.who === who);
    const kept = ed && !ed.gone && wordsOf(ed.surface.text).includes(token) && (ed.state.banner || ed.state.dot);
    if (kept || elsewhere(token, who)) continue;
    failures.push({ rule: 1, who, token, place: 'nowhere', text: ed?.surface.text, dot: ed?.state.dot, gone: !!ed?.gone });
  }
  return { failures, restored };
}
