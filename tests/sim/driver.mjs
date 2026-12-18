// The simulation of several editors on one page (tests/test_editsim.py;
// docs/spec/editor.md, What holds when a change lands): two or three
// editors, each public/js/editsync.js with the fakes of tests/sim/fakes.mjs,
// against the real server, in an order of typing, saves, polls and
// answers drawn from a seed. The driver holds every request and answer,
// so the server sees one request at a time, in the order the seed chose,
// and moves the one clock itself: an order is a function of its seed.
//
// The page: every line is "<id> <tokens…>". The id (L3, a.L7) is given
// when the line is made and never edited; a token (a17: the editor's
// letter and its count) is what one step of typing adds. No line is blank
// and no two are equal, so which lines a side changed is read from the
// ids (tests/sim/oracles.mjs).
//
// A step is data ({op, who, …}) and can run whatever ran before it: one
// that can't apply (typing in a hidden tab, a line that is gone) does
// nothing or falls back as it says. Besides the editors: faults of the
// network (a request lost, an answer lost, a 500, a page that isn't the
// save API's JSON: the login page) and other writers (the assistant over
// MCP, the hand writing the file). A tab ends with Done or by leaving
// (pagehide; its requests with keepalive go on as its ghost) and comes
// back (visit: a left draft offered with the banner); the banner's
// buttons are steps (choose), and Merge by hand is finished keeping both
// sides (resolve); an input method's composition is held open (compose).
// Section editors (sections: each editor's section number or none) edit
// a page with headings (## S1 …), never typed into by random steps.
// After an order's steps, settle (a
// pause: no typing, every timer run, every answer in), then the rules:
// 2, every editor without the banner holds exactly the page's file, its
// dot off, and nothing is left pending; 1, every token typed is in the
// page, in its typist's field that says it isn't saved, in the version
// Reload theirs set aside or Keep mine overwrote, or a left draft;
// markers, the page's file never holds git's conflict markers; 5, every
// banner stands on a real clash with someone else's change (judged when
// its save reached the server); note, a merged note shown while the field
// lacks the merge's lines; take, a text put into a field under an open
// composition or the banner; bound, an order past its time or requests.
// An editor with the banner, or gone, is left to rules 1 and 5.
//
// Run: node tests/sim/driver.mjs '<JSON>', with
//   base: the server's address; wiki: its folder; sync: editsync.js as a
//   file: URL of an .mjs copy; users: {alice: password, …};
//   assistant: carol's MCP token; known: the faults of the editor not
//   fixed yet, by their case's name (KNOWN in test_editsim.py): exactly
//   their symptom is let pass in random orders (LOST_ANSWER_SELF_CLASH,
//   NOTE_OVER_UNMERGED, …), or the steps that reach it aren't drawn
//   (DONE_TYPING, …), everything else is checked;
//   seconds: the run's time, past which the order running fails (rule
//   bound) and the run ends;
//   mode: 'random' (seed, orders, first, profiles; stop: a rule, the
//   run ends at the first order it fails), 'twice' (seed,
//   order: the order run twice and its traces compared), 'case' (names:
//   from tests/sim/cases.mjs), 'steps' (file: an order's steps as a
//   failure wrote them); plant: a fault put in on purpose, so a test sees
//   an oracle fail ('merged-text': one merged answer's text replaced by
//   the text sent, dropping the other side's lines; 'merged-409': one
//   merged answer replaced by a refusal, a banner on lines apart); out:
//   a folder the steps of a failed order are written to.
// It prints one JSON line per order that failed (and per case), then one
// summary line.

import { execFile } from 'node:child_process';
import { readFile, writeFile, mkdir } from 'node:fs/promises';
import { promisify } from 'node:util';
import { dirname, join } from 'node:path';
import { chooser, editPage, fakeSurface, heldResponse, heldTransport, mulberry32, orderSeed, quiet,
         recordingUi, serverAssistant, serverUser, simClock } from './fakes.mjs';
import { bannerAllowed, contentHash, rule1, verdict, wordsOf } from './oracles.mjs';

// The editors' letters and whose they are.
export const EDITORS = [['a', 'alice'], ['b', 'bob'], ['c', 'carol']];

// How often each step comes, per profile. calm: mostly typing and time,
// the network quick (flush: every request sent and answered); racy:
// requests and answers held and let go one by one, in any editor's order;
// faulty: requests and answers lost, failed or not the API's, and more of
// the other writers. poll is whileUsed's tick: it asks only if the page
// was used since (use: a pointer moved; typing and focus are uses too).
export const PROFILES = {
  calm: { type: 30, newline: 5, delete: 4, advance: 25, poll: 8, use: 3, flush: 20, deliver: 3, release: 3,
          hide: 1, show: 1, focus: 1, blur: 1, reload: 1, assistant: 1, hand: 1, compose: 3 },
  racy: { type: 22, newline: 5, delete: 5, advance: 12, poll: 12, use: 3, flush: 3, deliver: 16, release: 16,
          hide: 2, show: 2, focus: 1, blur: 1, reload: 2, assistant: 2, hand: 1, compose: 4 },
  faulty: { type: 22, newline: 4, delete: 4, advance: 14, poll: 10, use: 3, flush: 6, deliver: 12, release: 12,
            'lose-request': 3, 'lose-answer': 3, fail: 3, garbage: 2, hide: 1, show: 1, focus: 1, blur: 1,
            reload: 1, assistant: 3, hand: 2, compose: 2 },
  // Section editors beside a whole page's (or two sections), and the
  // ways a tab ends: Done, leaving, the banner's choices, coming back.
  sectioned: { type: 24, newline: 4, delete: 3, advance: 14, poll: 10, use: 3, flush: 8, deliver: 12, release: 12,
               hide: 1, show: 1, focus: 1, blur: 1, assistant: 2, hand: 1, compose: 2,
               done: 2, leave: 2, visit: 4, choose: 4, resolve: 4, 'lose-request': 1 },
};
// The ways a tab ends and comes back, in the other profiles too.
const ENDINGS = { done: 1, leave: 1, visit: 3, choose: 4, resolve: 4 };
for (const name of ['calm', 'racy', 'faulty']) Object.assign(PROFILES[name], ENDINGS);

// The faults of the network, each on the oldest request of an editor's
// outbox: lost on the way (the server never saw it), its answer lost (the
// server did), a 500, a 200 that is a page (the login page a lost session
// is sent to).
const FAULTS = ['lose-request', 'lose-answer', 'fail', 'garbage'];

// Known faults of the editor, by their case's name in tests/sim/cases.mjs.
// The merged note over a field without the merge: while known, counted,
// not failed.
const NOTE_OVER_UNMERGED = 'no-merged-note-while-typing-on';
// A save the server took, merged with another's change, whose answer was
// lost: the editor's next save names the older text, the server refuses
// it as a clash with the editor's own lost save, and the page doesn't
// hold that save's text as sent, so the editor shows the banner. While known, a refusal that rule 5 judges
// 'self' after such a loss is counted, not failed.
const LOST_ANSWER_SELF_CLASH = 'a-lost-save-merged-with-another-change-is-no-clash-with-itself';
// A take with nothing typed since the last save (a save went while the
// composition was open) puts the answer's text in under an open
// composition: only the take over typing checks for one. While known, a
// take under a composition of exactly the answer's text (plain) is
// counted, not failed.
const TAKE_UNDER_COMPOSITION = 'nothing-is-taken-while-a-composition-is-open';
// The ways Done and leaving lose text, by their cases: while known, the
// random orders don't draw the steps that reach them (typing after Done
// before it is answered, a fault on Done's request or the form posted
// natively, a fault on a gone tab's save) and
// a save on leaving refused against the tab's own save whose answer the
// page didn't live to get is counted as a lost answer's.
const DONE_TYPING = 'typing-after-done-before-it-answers-is-kept';
const DONE_FAULT = 'done-whose-request-fails-keeps-the-text';
const LEAVING_FAULT = 'a-leaving-save-that-fails-is-kept';
const LEAVING_SELF_CLASH = 'leaving-while-its-save-is-answered-is-no-clash-with-itself';

// Git's conflict markers at the start of a line (editsync.js's
// conflictMarkers; its own copy, so a plant in the module can't hide them).
const CONFLICT_MARKERS = /^(<{7} |={7}$|>{7} )/m;

// The page's lines, and a text from them.
export const linesOf = text => text.split('\n').filter((l, i, all) => !(l === '' && i === all.length - 1));
const textOf = lines => lines.map(l => `${l}\n`).join('');
// A heading's id is after its #s (## S2 a4: S2).
const idOf = line => line.replace(/^#+ /, '').split(' ', 1)[0];
const isHeading = line => line.startsWith('#');
// A section of the page's lines: from its heading (by id) to the next.
export function sectionOf(lines, id) {
  const i = lines.findIndex(l => isHeading(l) && idOf(l) === id);
  if (i < 0) return [];
  const j = lines.findIndex((l, k) => k > i && isHeading(l));
  return lines.slice(i, j < 0 ? lines.length : j);
}
// The lines of a conflict's text with git's markers, each clash
// resolved as a person keeping both sides would: per line id, its words
// from both, in order (no line twice).
export function resolveMarkers(text) {
  const out = [];
  let side = null;
  let block = [];
  for (const l of linesOf(text)) {
    if (/^<{7} /.test(l)) { side = 'mine'; block = []; continue; }
    if (side && /^={7}$/.test(l)) { side = 'theirs'; continue; }
    if (side && /^>{7} /.test(l)) {
      const byId = new Map();
      for (const b of block) {
        const words = b.split(' ');
        const id = idOf(b);
        if (!byId.has(id)) byId.set(id, words);
        else for (const w of words) if (!byId.get(id).includes(w)) byId.get(id).push(w);
      }
      out.push(...[...byId.values()].map(w => w.join(' ')));
      side = null;
      continue;
    }
    (side ? block : out).push(l);
  }
  return out;
}

// A request's form data from its pairs.
const formOf = pairs => {
  const body = new FormData();
  for (const [k, v] of pairs) body.append(k, v);
  return body;
};

// A clock for one editor: the shared one, with the timers it set dropped
// when the editor goes (a reload), so a timer of a page gone never fires.
function editorClock(shared) {
  const mine = new Set();
  return {
    setTimeout(fn, ms) {
      const id = shared.setTimeout(() => { mine.delete(id); fn(); }, ms);
      mine.add(id);
      return id;
    },
    clearTimeout(id) { mine.delete(id); shared.clearTimeout(id); },
    drop() { for (const id of mine) shared.clearTimeout(id); mine.clear(); },
  };
}

// One order on one page.
export class Sim {
  constructor({ cfg, editSync, users, assistant, slug, editors, sections = [] }) {
    Object.assign(this, { cfg, editSync, users, assistant, slug });
    this.clock = simClock();
    this.trace = [];
    // sections[i]: the section the i-th editor edits (its number), or none.
    this.editors = EDITORS.slice(0, editors).map(([who, user], i) => ({ who, user, section: sections[i] ?? null }));
    // The tokens a version in the page's history holds by a choice: the
    // text Reload theirs set aside, the page Keep mine overwrote (committed
    // first); each still to be found in git's log.
    this.inHistory = new Set();
    // Tabs gone whose requests with keepalive are still on their way.
    this.ghosts = [];
    this.counts = Object.fromEntries(this.editors.map(e => [e.who, { token: 0, line: 0 }]));
    this.counts.m = { token: 0 };
    this.counts.h = { token: 0 };
    this.stats = { done: 0, left: 0, visits: 0, offered: 0, choices: {}, sectionEditors: sections.filter(Boolean).length,
                   placed: {}, merged: 0, taken: 0, banners: 0, statuses: {}, verdicts: {}, unmergedNotes: 0, restored: 0, stale: 0, selfClashes: 0, composedTakes: 0,
                   writes: { m: 0, h: 0 } };
    this.planted = false;
    this.requests = 0;
    this.known = new Set(cfg.known || []);
    // What the oracles read: each token typed and by whom, what was
    // deleted knowingly and by whom, every save the server answered, and
    // the failures.
    this.typed = new Map();
    this.deleted = { tokens: new Map(), lines: new Map() };
    this.saves = [];
    this.failures = [];
  }

  file() { return join(this.cfg.wiki, `${this.slug}.md`); }

  // The page written to the wiki's folder, then each editor loads it.
  async start(text) {
    await mkdir(dirname(this.file()), { recursive: true });
    await writeFile(this.file(), text);
    for (const ed of this.editors) await this.load(ed);
  }

  // GET /edit/<slug> as the editor's user, and a new editSync from it.
  async load(ed) {
    const res = await this.users[ed.user].request(`/edit/${this.slug}${ed.section ? `?section=${ed.section}` : ''}`,
                                                  { redirect: 'follow' });
    const loaded = res.status === 200 ? editPage(res.body) : null;
    if (!loaded) throw new Error(`${ed.user}'s /edit/${this.slug}: ${res.status}`);
    // A section's editor with changes left here is sent to the whole
    // page's, which offers them.
    if (ed.section && !loaded.page.section) {
      this.trace.push({ who: ed.who, whole: true });
      ed.section = null;
    }
    ed.agreed = loaded.text;
    ed.sectionId = ed.section ? idOf(linesOf(loaded.text)[0]) : null;
    ed.gone = false;
    ed.refused = false;
    ed.unjust = null;
    ed.used = true;
    ed.clock?.drop();
    ed.clock = editorClock(this.clock);
    ed.form = loaded.form;
    ed.net = heldTransport(() => [...ed.form]);
    ed.hidden = false;
    ed.surface = fakeSurface(loaded.text, () => ed.sync.typed());
    const log = { push: e => this.trace.push({ who: ed.who, ...e }) };
    const { ui, state } = recordingUi(() => ed.surface, log, ed.form, (what, url) => { ed.away = { what, url }; });
    ed.state = state;
    ed.away = null;
    ed.sync = this.editSync({ surface: () => ed.surface, clock: ed.clock, transport: ed.net.api, ui, page: loaded.page });
    if (loaded.left) {
      // Changes left here in conflict: offered with the banner, as the
      // editor does on opening (its refusal judged as it was made).
      this.stats.offered++;
      ed.refused = true;
      ed.sync.leftDraft(loaded.left);
    }
  }

  // The tab goes (pagehide, then the page is gone): the save on leaving
  // and the requests with keepalive still go out; every other request
  // not sent is dropped, no answer reaches the page, no timer runs.
  // Those requests go on as the tab's ghost (this.ghosts): delivered,
  // judged, their answers dropped.
  depart(ed) {
    ed.sync.leave();
    ed.gone = true;
    ed.clock.drop();
    const keep = ed.net.outbox.filter(r => r.keepalive);
    this.trace.push({ who: ed.who, gone: true, keepalive: keep.map(r => r.kind) });
    if (keep.length) {
      // A save the server took whose answer the page didn't live to get.
      const lostSaved = ed.net.inbox.some(x => x.req.kind === 'save' && x.res.status === 200);
      this.ghosts.push({ who: ed.who, user: ed.user, agreed: ed.agreed, sectionId: ed.sectionId, gone: true, ghost: true,
                         lostSaved, state: ed.state, net: { outbox: keep, inbox: [] } });
    }
    ed.net = { outbox: [], inbox: [], api: null };
  }

  // Where the page went (the ui's reload, go, resubmit, submitChecked),
  // acted on once the step's jobs ran.
  async goAway() {
    for (let more = true; more;) {
      more = false;
      for (const ed of this.editors) {
        if (!ed.away || ed.gone) continue;
        const { what } = ed.away;
        ed.away = null;
        more = true;
        if (what === 'reload') {
          // After Reload theirs: the page again, as it is now.
          this.depart(ed);
          await this.load(ed);
        } else if (what === 'go') {
          this.stats.done++;
          this.depart(ed);
        } else if (what === 'resubmit') {
          this.doDone(ed);
        } else {
          // The form posted natively: the tab goes once it is answered.
          ed.net.outbox.push({ kind: 'native', pairs: [...ed.form, ['content', ed.surface.text]] });
        }
        await quiet();
      }
    }
  }

  // Done through the submit listener: posted by the module, or natively
  // without a hash.
  doDone(ed) {
    if (ed.sync.done() === null) ed.away = { what: 'submitChecked' };
  }

  // An editor by its letter; ghost: its gone tab's requests still on
  // their way.
  editor(who, ghost) {
    return ghost ? this.ghosts.find(g => g.who === who && g.net.outbox.length) : this.editors.find(e => e.who === who);
  }

  // Sends the oldest request of ed's outbox to the server and waits for
  // its answer, which goes to ed's inbox; with a fault (FAULTS), what it
  // says instead.
  async deliver(ed, fault = null) {
    if (++this.requests > ORDER_REQUESTS) throw new OrderBound(`more than ${ORDER_REQUESTS} requests`);
    const req = ed.net.outbox.shift();
    const user = this.users[ed.user];
    if (req.kind === 'native') {
      // The form posted natively: whatever comes back (the page, the
      // editor at its conflict, an error page), the tab is on it.
      let status = 0;
      if (fault !== 'lose-request') {
        const res = await user.request(`/edit/${this.slug}`, { method: 'POST', body: formOf(req.pairs), redirect: 'follow' });
        status = res.status;
        this.trace.push({ who: ed.who, deliver: 'native', status, at: new URL(res.url).pathname + new URL(res.url).search });
        await this.noMarkers(ed, req);
      }
      this.count(`native ${status}${fault ? ` ${fault}` : ''}`);
      this.depart(ed);
      return;
    }
    if (fault === 'lose-request') {
      this.count(`${req.kind} lost`);
      this.trace.push({ who: ed.who, deliver: req.kind, fault });
      req.settle.reject(new TypeError('Failed to fetch'));
      await quiet();
      return;
    }
    if (fault === 'fail' || fault === 'garbage') {
      // The login page: a save follows the redirect to it; a poll asks
      // with redirect 'manual', which a browser answers with status 0.
      const res = fault === 'fail'
        ? { status: 500, type: 'text/plain; charset=utf-8', body: 'Internal Server Error' }
        : req.kind === 'save'
          ? { status: 200, type: 'text/html; charset=utf-8', body: '<!doctype html><title>Sign in</title>', redirected: true,
              url: `${this.cfg.base}/login` }
          : { status: 0, type: '', body: '' };
      this.count(`${req.kind} ${res.status} ${fault}`);
      this.trace.push({ who: ed.who, deliver: req.kind, fault, status: res.status });
      ed.net.inbox.push({ req, res });
      return;
    }
    let res;
    let theirs = null;
    if (req.kind === 'save') {
      // What the save meets: the file as it is now (rule 5's theirs).
      theirs = await readFile(this.file(), 'utf8');
      res = await user.request(`/api/save/${this.slug}`, { method: 'POST', body: formOf(req.pairs), redirect: 'follow' });
    } else if (req.kind === 'post') {
      // Done's post (the form, the text read at its turn).
      res = await user.request(`/edit/${this.slug}`, { method: 'POST', body: formOf(req.pairs), redirect: 'follow' });
    } else {
      res = await user.request(`/api/page-hash/${this.slug}?${new URLSearchParams(req.query)}`, { method: 'POST' });
    }
    let json = res.type.includes('json') ? JSON.parse(res.body) : null;
    if (json?.merged) this.stats.merged++;
    if (this.cfg.plant === 'merged-text' && json?.merged && !this.planted) {
      // The planted fault: the merged text replaced by the text sent.
      this.planted = true;
      json.content = new Map(req.pairs).get('content');
      res = { ...res, body: JSON.stringify(json) };
    }
    if (this.cfg.plant === 'merged-409' && json?.merged && !this.planted) {
      // The planted fault: a clean merge answered as a clash.
      this.planted = true;
      json = { error: 'file_changed', by: json.by };
      res = { ...res, status: 409, body: JSON.stringify(json) };
    }
    if (req.kind === 'save') this.judge(ed, req, theirs, res.status, json);
    if (req.kind !== 'hash') await this.noMarkers(ed, req);
    // Rule 1's place in the page's history: what Keep mine overwrote (the
    // page as it met the save, committed first), and the text Reload
    // theirs set aside.
    if (res.status === 200 && req.kind === 'save') {
      const pairs = new Map(req.pairs);
      if (pairs.get('overwrite') === '1') for (const w of wordsOf(theirs)) this.inHistory.add(w);
      if (pairs.get('set_aside') === '1' && json?.set_aside === true) for (const w of wordsOf(pairs.get('content'))) this.inHistory.add(w);
    }
    this.count(`${req.kind} ${res.status}${fault ? ' answer lost' : ''}`);
    if (fault && req.kind === 'save' && res.status === 200) ed.lostSaved = true;
    const answer = json ? { ...json, editing: undefined }
      : req.kind === 'post' ? new URL(res.url).pathname + new URL(res.url).search : `${res.type} (${res.body.length} bytes)`;
    this.trace.push({ who: ed.who, deliver: req.kind, sent: req.pairs || req.query, status: res.status, answer,
                      ...(fault ? { fault } : {}) });
    ed.net.inbox.push({ req, res, lost: fault === 'lose-answer' });
  }

  count(key) { this.stats.statuses[key] = (this.stats.statuses[key] || 0) + 1; }

  // Rule markers: the page's file never holds git's conflict markers, the
  // lines Merge by hand puts into the field: its auto-save waits while
  // one is left, and Done with one left asks first (answered Cancel
  // here: the done step waits until none is left). Read after each
  // request of an editor's that may write (once an order).
  async noMarkers(ed, req) {
    if (this.markered) return;
    const file = await readFile(this.file(), 'utf8');
    if (!CONFLICT_MARKERS.test(file)) return;
    this.markered = true;
    this.failures.push({ rule: 'markers', who: ed.who, kind: req.kind, file });
  }

  // Rule 5, as the save reaches the server: base, mine (the text sent),
  // theirs (the file now). The base is the text the editor and the page
  // last agreed on, by the answers the driver handed it (ed.agreed), not
  // the one behind the hash it sent: a save that names an older text
  // (stale, counted) would make a clash of the editor's own earlier save.
  // A refusal (409) the editor shows as the banner must stand on a real clash: a base line
  // both changed, theirs' change someone else's (or a place git's merge
  // can't tell from one: oracles.mjs's verdict).
  judge(ed, req, theirs, status, json) {
    const pairs = new Map(req.pairs);
    // A section's save meets the section as the page has it now.
    if (ed.sectionId) theirs = textOf(sectionOf(linesOf(theirs), ed.sectionId));
    const asLines = t => (ed.sectionId ? textOf(linesOf(t)) : t);
    const base = asLines(ed.agreed);
    const mine = asLines(pairs.get('content'));
    const rec = { who: ed.who, status, merged: !!json?.merged, verdict: null };
    this.saves.push(rec);
    if (!ed.sectionId && pairs.get('file_hash') !== contentHash(base)) this.stats.stale++;
    if (theirs === base) rec.verdict = 'unchanged';
    else {
      const v = verdict(base, mine, theirs, ed.who, this.deleted);
      rec.verdict = v.kind;
      Object.assign(rec, { regions: v.regions, base, mine, theirs });
    }
    this.stats.verdicts[rec.verdict] = (this.stats.verdicts[rec.verdict] || 0) + 1;
    if (status !== 409) return;
    if (bannerAllowed(rec.verdict)) return;
    if (rec.verdict === 'self' && ed.lostSaved
        && this.known.has(ed.ghost ? LEAVING_SELF_CLASH : LOST_ANSWER_SELF_CLASH)) {
      this.stats.selfClashes++;
      return;
    }
    const failure = { rule: 5, who: ed.who, verdict: rec.verdict,
                      error: json?.error ?? null, regions: rec.regions, base, mine, theirs };
    // A gone tab's save refused: its text is offered as a left draft with
    // the banner when it comes back. An open editor's refusal is a banner
    // only if the editor shows one for it (a refusal of its own save whose
    // answer was lost it sends again instead): judged when the banner
    // comes (release).
    if (ed.ghost) this.failures.push(failure);
    else ed.unjust = failure;
  }

  // Hands the oldest answer of ed's inbox to the module (one whose answer
  // was lost: the request fails, as fetch's does).
  async release(ed) {
    const { req, res, lost } = ed.net.inbox.shift();
    // A tab gone: no page to hand the answer to.
    if (ed.gone) return;
    const notes = ed.state.notes;
    const applied = ed.state.applied;
    const bad = ed.state.badTakes.length;
    const banners = ed.state.shown;
    // An answer lost (or the request aborted after the server took it):
    // a save the server wrote that the editor saw fail.
    if (lost && req.kind === 'save' && res.status === 200) ed.lostSaved = true;
    if (lost) req.settle.reject(new TypeError('Failed to fetch'));
    else req.settle.resolve(heldResponse(res));
    await quiet();
    if (!lost && ed.state.notes > notes) this.noteShown(ed, req, res);
    if (!lost) this.agree(ed, req, res, ed.state.applied > applied);
    const content = !lost && res.type.includes('json') ? JSON.parse(res.body).content : undefined;
    for (const t of ed.state.badTakes.slice(bad)) t.plain = t.text === content;
    if (!lost && req.kind === 'save' && res.status === 409) ed.refused = true;
    // A banner put up now stands on the last refusal: one rule 5 judged no
    // real clash fails here.
    if (ed.state.shown > banners && ed.unjust) this.failures.push(ed.unjust);
    if (ed.state.shown > banners || (!lost && req.kind === 'save' && res.status === 200)) ed.unjust = null;
    await this.goAway();
  }

  // The text ed and the page agree on after an answer handed over: a
  // save's (200): the text sent, or the merged one if the field took it
  // (all of it, or its lines over the typing); a poll's with the page's
  // text, if the field took it, or its lines over the typing (put: the
  // answer put text into the field).
  agree(ed, req, res, put) {
    if (res.status !== 200 || !res.type.includes('json')) return;
    const json = JSON.parse(res.body);
    const taken = typeof json.content === 'string' && (put || ed.surface.text === json.content);
    if (req.kind === 'save') ed.lostSaved = null;
    if (req.kind === 'save') ed.agreed = json.merged && taken ? json.content : new Map(req.pairs).get('content');
    else if (taken) ed.agreed = json.content;
  }

  // The note: a merged answer's note ("merged with bob's changes") while the
  // field lacks what the merge put in: words of the merged text that
  // weren't in the text sent.
  noteShown(ed, req, res) {
    if (req.kind !== 'save' || !res.type.includes('json')) return;
    const json = JSON.parse(res.body);
    if (!json.merged || typeof json.content !== 'string') return;
    const sent = new Set(wordsOf(new Map(req.pairs).get('content')));
    const held = new Set(wordsOf(ed.surface.text));
    const missing = wordsOf(json.content).filter(w => !sent.has(w) && !held.has(w));
    if (!missing.length) return;
    this.stats.unmergedNotes++;
    if (!this.known.has(NOTE_OVER_UNMERGED)) this.failures.push({ rule: 'note', who: ed.who, by: json.by, missing, text: ed.surface.text });
  }

  // The assistant appends a token to a line (MCP edit_page as carol); not
  // the first line, the one not found by "\n<line>\n".
  async assist(step) {
    const lines = linesOf(await readFile(this.file(), 'utf8'));
    const i = lines.findIndex(l => idOf(l) === step.line);
    if (i < 1) return;
    const wrote = await this.assistant.editPage(this.slug, `\n${lines[i]}\n`, `\n${lines[i]} ${step.token}\n`);
    if (wrote) this.typed.set(step.token, 'm');
    if (wrote) this.stats.writes.m++;
    this.trace.push({ assistant: step.token, wrote });
  }

  // The hand: a token appended to a line of the file, written to disk.
  async byHand(step) {
    const lines = linesOf(await readFile(this.file(), 'utf8'));
    const i = lines.findIndex(l => idOf(l) === step.line);
    if (i < 0) return;
    lines[i] += ` ${step.token}`;
    await writeFile(this.file(), textOf(lines));
    this.typed.set(step.token, 'h');
    this.stats.writes.h++;
  }

  // Every request sent and answered, editor after editor, until none is
  // left (a release can make the next request of the module's queue).
  async flush() {
    for (let n = 0, again = true; again; n++) {
      if (n > 50) throw new Error('requests kept coming: no rest');
      again = false;
      for (const ed of [...this.editors, ...this.ghosts]) {
        while (ed.net.inbox.length || ed.net.outbox.length) {
          again = true;
          if (ed.net.inbox.length && ed.gone) ed.net.inbox.length = 0;
          else if (ed.net.inbox.length) await this.release(ed);
          else await this.deliver(ed);
        }
      }
    }
  }

  // A text change by ed's user: the surface takes it as a key. Whether
  // it did.
  typeInto(ed, change) {
    const lines = linesOf(ed.surface.text);
    const next = change(lines);
    if (!next) return false;
    ed.surface.type(textOf(next));
    ed.used = true;
    return true;
  }

  // Deleted knowingly: who, of each token (and line id) its surface held.
  deletedBy(who, words, line) {
    for (const t of words) {
      if (!this.deleted.tokens.has(t)) this.deleted.tokens.set(t, new Set());
      this.deleted.tokens.get(t).add(who);
    }
    if (!line) return;
    if (!this.deleted.lines.has(line)) this.deleted.lines.set(line, new Set());
    this.deleted.lines.get(line).add(who);
  }

  // Runs one step (see the head comment).
  async run(step) {
    this.trace.push({ step });
    const ed = step.who ? this.editor(step.who, step.ghost) : null;
    if (step.ghost && !ed) return;
    const canType = ed && !ed.gone && !ed.ghost && !ed.hidden && ed.surface.focus && !ed.state.banner;
    const at = (lines, id) => {
      const i = lines.findIndex(l => idOf(l) === id);
      return i >= 0 ? i : lines.length - 1;
    };
    switch (step.op) {
      case 'type':
        if (canType && this.typeInto(ed, lines => {
          const i = at(lines, step.line);
          lines[i] += ` ${step.token}`;
          return lines;
        })) this.typed.set(step.token, ed.who);
        break;
      case 'newline':
        if (canType && this.typeInto(ed, lines => {
          lines.splice(at(lines, step.after) + 1, 0, `${step.id} ${step.token}`);
          return lines;
        })) this.typed.set(step.token, ed.who);
        break;
      case 'delete':
        if (canType) this.typeInto(ed, lines => {
          const i = lines.findIndex(l => idOf(l) === step.line);
          if (i < 0) return null;
          const words = lines[i].split(' ');
          if (step.what === 'line') {
            if (lines.length < 2) return null;
            this.deletedBy(ed.who, words.slice(1), words[0]);
            lines.splice(i, 1);
            return lines;
          }
          if (words.length < 2) return null;
          this.deletedBy(ed.who, words.slice(-1));
          lines[i] = words.slice(0, -1).join(' ');
          return lines;
        });
        break;
      case 'advance':
        await this.clock.advance(step.ms);
        break;
      case 'poll':
        // whileUsed: the tick asks only if the page was used since.
        if (!ed.gone && !ed.hidden && ed.used) {
          ed.used = false;
          ed.sync.poll();
        }
        break;
      case 'use':
        ed.used = true;
        break;
      case 'done':
        // Done (or Ctrl+S): past the submit listener's checks, with no
        // markers left (else its confirm, answered Cancel here).
        if (canType && !ed.sync.unresolved()) this.doDone(ed);
        break;
      case 'leave':
        // The tab closed or another page opened: pagehide, then gone.
        if (!ed.gone) {
          this.stats.left++;
          this.depart(ed);
        }
        break;
      case 'visit':
        // A tab gone opens the editor again (a left draft offered).
        if (ed.gone) {
          this.stats.visits++;
          await this.load(ed);
        }
        break;
      case 'choose':
        // One of the banner's three buttons.
        if (!ed.gone && ed.state.banner) {
          this.stats.choices[step.which] = (this.stats.choices[step.which] || 0) + 1;
          this.trace.push({ who: ed.who, choose: step.which });
          if (step.which === 'theirs') ed.sync.reloadTheirs();
          else if (step.which === 'hand') ed.sync.mergeByHand();
          else {
            // Keep mine of changes left puts them back first: no take.
            ed.state.choosing = true;
            ed.sync.keepMine();
            ed.state.choosing = false;
          }
        }
        break;
      case 'resolve':
        // Merge by hand finished: every clash kept from both sides.
        if (!ed.gone && ed.sync.unresolved()) this.typeInto(ed, () => resolveMarkers(ed.surface.text));
        break;
      case 'compose':
        // An input method's composition, open for ms (typing goes on in
        // it): the module takes nothing into the field meanwhile.
        if (canType && !ed.surface.comp) {
          const s = ed.surface;
          s.comp = true;
          this.clock.setTimeout(() => { s.comp = false; }, step.ms);
        }
        break;
      case 'lose-request':
      case 'lose-answer':
      case 'fail':
      case 'garbage':
        if (ed.net.outbox.length) await this.deliver(ed, step.op);
        break;
      case 'assistant':
        await this.assist(step);
        break;
      case 'hand':
        await this.byHand(step);
        break;
      case 'logout':
        // Signed out elsewhere (another tab's Sign out): the session gone.
        await this.users[ed.user].request('/logout', { method: 'POST' });
        break;
      case 'login':
        await this.users[ed.user].login(this.cfg.users[ed.user]);
        break;
      case 'expect-save':
        // A scripted check: typed, the dot on, so a save is on its way.
        if (ed.state.dot && ![...ed.net.outbox, ...ed.net.inbox.map(x => x.req)].some(r => r.kind === 'save')) {
          this.failures.push({ rule: 'saves', who: ed.who, why: 'typed, the dot on, and no save on its way',
                               time: this.clock.now() });
        }
        break;
      case 'expect-text':
        // A scripted check: ed's field lacks a token (nothing taken yet).
        if (ed.surface.text.split(/\s+/).includes(step.lacks)) {
          this.failures.push({ rule: 'take', who: ed.who, why: `${step.lacks} taken too early`, text: ed.surface.text });
        }
        break;
      case 'flush':
        await this.flush();
        break;
      case 'deliver':
        if (ed.net.outbox.length) await this.deliver(ed);
        break;
      case 'release':
        if (ed.net.inbox.length) await this.release(ed);
        break;
      case 'hide':
        ed.hidden = true;
        break;
      case 'show':
        if (!ed.hidden) break;
        ed.hidden = false;
        if (step.bfcache) ed.sync.shown(true);
        else ed.sync.poll();
        break;
      case 'focus':
        ed.surface.focus = true;
        ed.used = true;
        break;
      case 'blur':
        ed.surface.focus = false;
        break;
      case 'reload':
        // Only a tab with nothing to lose: leaving (its save on the way
        // out) is a step of the next piece.
        if (!ed.gone && !ed.net.outbox.length && !ed.net.inbox.length && ed.sync.saved() && !ed.state.banner) await this.load(ed);
        break;
      default:
        throw new Error(`no such step: ${JSON.stringify(step)}`);
    }
    await quiet();
    await this.goAway();
  }

  // The next step, drawn from c in profile, from what the editors hold now.
  nextStep(c, profile) {
    let op = c.weighted(PROFILES[profile]);
    const ed = c.pick(this.editors);
    const who = ed.who;
    // A gone tab's requests (ghost) too.
    const at = e => (e.ghost ? { who: e.who, ghost: true } : { who: e.who });
    if (op === 'deliver' || op === 'release') {
      const box = op === 'deliver' ? 'outbox' : 'inbox';
      const ready = [...this.editors, ...this.ghosts].filter(e => e.net[box].length);
      if (ready.length) return { op, ...at(c.pick(ready)) };
      op = 'poll';
    }
    if (FAULTS.includes(op)) {
      // Half of them on a save where one waits: polls outnumber saves.
      // While known, not on a gone tab's save nor on Done's posts.
      const posts = ['post', 'native'];
      const ready = [...this.editors, ...this.ghosts].filter(e => e.net.outbox.length
        && !(e.ghost && this.known.has(LEAVING_FAULT)) && !(posts.includes(e.net.outbox[0].kind) && this.known.has(DONE_FAULT)));
      const saves = ready.filter(e => e.net.outbox[0].kind === 'save');
      if (ready.length) return { op, ...at(c.pick(saves.length && c.chance(0.5) ? saves : ready)) };
      op = 'poll';
    }
    // The ways a tab ends where they apply, else a poll.
    if (op === 'visit' || op === 'choose' || op === 'resolve') {
      const ready = this.editors.filter(e => (op === 'visit' ? e.gone
        : op === 'choose' ? !e.gone && e.state.banner : !e.gone && e.sync.unresolved()));
      if (!ready.length) return { op: 'poll', who };
      const at = c.pick(ready).who;
      return op === 'choose' ? { op, who: at, which: c.pick(['theirs', 'hand', 'mine']) } : { op, who: at };
    }
    // No typing after Done until it is answered (typing then: a named
    // case).
    const doneWaits = !ed.gone && ed.sync.isLeaving();
    if (doneWaits && this.known.has(DONE_TYPING) && ['type', 'newline', 'delete'].includes(op)) return { op: 'poll', who };
    // Never on a heading: a section's place stays where it was.
    const lines = linesOf(ed.surface.text).filter(l => !isHeading(l));
    if (!lines.length) return { op: 'poll', who };
    // Mostly in the editor's own part of the page, as people mostly work
    // in different places; now and then anywhere.
    const i = this.editors.indexOf(ed);
    const own = lines.filter((_, k) => Math.floor(k * this.editors.length / lines.length) === i);
    const line = idOf(c.chance(0.75) && own.length ? c.pick(own) : c.pick(lines));
    const n = this.counts[who];
    switch (op) {
      case 'type': return { op, who, line, token: `${who}${++n.token}` };
      case 'newline': return { op, who, after: line, id: `${who}.L${++n.line}`, token: `${who}${++n.token}` };
      case 'delete': return { op, who, line, what: c.chance(0.7) ? 'token' : 'line' };
      case 'advance': return { op, ms: c.pick([300, 2000, 5000]) };
      case 'flush': return { op };
      case 'show': return { op, who, bfcache: c.chance(0.3) };
      case 'compose': return { op, who, ms: c.pick([300, 2000, 7000]) };
      case 'assistant': return { op, line, token: `m${++this.counts.m.token}` };
      case 'hand': return { op, line, token: `h${++this.counts.h.token}` };
      default: return { op, who };
    }
  }

  // A pause, then rule 2. Every tab shown; then rounds of: the save
  // timers run, every request answered, the polls' time, one poll each
  // (each person back at the page, so it was used: whileUsed's tick asks),
  // every request answered, the save timers again; until every editor
  // without the banner holds the page's file with its dot off, at most
  // 2 × editors + 2 rounds.
  // Then nothing may be pending: no timer, no request, no answer.
  async settle() {
    for (const ed of this.editors) await this.run({ op: 'show', who: ed.who });
    const most = 2 * this.editors.length + 2;
    let rounds = 0;
    let failed = null;
    while (rounds < most) {
      rounds++;
      await this.clock.advance(2000);
      await this.flush();
      // A merge by hand under way is finished.
      for (const ed of this.editors) await this.run({ op: 'resolve', who: ed.who });
      await this.clock.advance(5000);
      for (const ed of this.editors) if (!ed.gone) ed.sync.poll();
      await quiet();
      await this.flush();
      // A take puts text in, an input: its save timer runs (and finds
      // nothing to save).
      await this.clock.advance(2000);
      await this.flush();
      failed = await this.rule2();
      if (!failed) break;
    }
    const left = [...this.editors, ...this.ghosts].filter(e => e.net.outbox.length || e.net.inbox.length).map(e => e.who);
    if (!failed && (this.clock.pending() || left.length)) {
      failed = { rule: 2, why: 'not at rest', timers: this.clock.pending(), requests: left };
    }
    return { rounds, failed };
  }

  // Rules 1 and 5 after the pause: every token somewhere (rule1), and
  // every editor with the banner up got it from a refusal rule 5 judged.
  async rules() {
    const file = await readFile(this.file(), 'utf8');
    const { failures, restored } = rule1(file, this.typed, this.deleted, this.editors, await this.elsewhere());
    this.stats.restored = restored;
    for (const ed of this.editors) {
      for (const t of ed.state.badTakes) {
        if (t.why === 'composing' && t.plain && this.known.has(TAKE_UNDER_COMPOSITION)) this.stats.composedTakes++;
        else failures.push({ rule: 'take', who: ed.who, ...t });
      }
      if (ed.state.banner && !ed.refused) {
        failures.push({ rule: 5, who: ed.who, verdict: 'a banner with no refused save' });
      }
    }
    return failures;
  }

  // Rule 1's places beyond the page and the fields: a version in the
  // page's history (git log -p) that a choice put there (inHistory), the
  // left draft its typist's editor offers (GET /edit as that user).
  async elsewhere() {
    const drafts = new Map();
    for (const ed of this.editors) {
      const res = await this.users[ed.user].request(`/edit/${this.slug}`);
      const left = res.status === 200 ? editPage(res.body)?.left : null;
      if (left) drafts.set(ed.who, new Set(wordsOf(left.left.content)));
    }
    const history = new Set();
    if (this.inHistory.size) {
      const { stdout } = await promisify(execFile)('git', ['-C', this.cfg.wiki, 'log', '-p', '--format=', '--', `${this.slug}.md`],
                                                     { maxBuffer: 1 << 26 });
      for (const w of wordsOf(stdout)) history.add(w);
    }
    return (token, who) => {
      let place = null;
      if (drafts.get(who)?.has(token)) place = 'left draft';
      else if (this.inHistory.has(token) && history.has(token)) place = 'history';
      if (place) this.stats.placed[place] = (this.stats.placed[place] || 0) + 1;
      return place;
    };
  }

  // Rule 2: all editors show the same text once everyone pauses. An editor
  // with the banner up is left out (its order ended at the banner).
  async rule2() {
    const file = await readFile(this.file(), 'utf8');
    for (const ed of this.editors) {
      if (ed.gone || ed.state.banner) continue;
      // A section's editor: its section as the page has it.
      const want = ed.sectionId ? textOf(sectionOf(linesOf(file), ed.sectionId)) : file;
      const held = ed.sectionId ? textOf(linesOf(ed.surface.text)) : ed.surface.text;
      if (held !== want || ed.state.dot) {
        return { rule: 2, who: ed.who, text: ed.surface.text, file, dot: ed.state.dot, ...(ed.sectionId ? { section: ed.sectionId } : {}) };
      }
    }
    return null;
  }
}

// The text a new order's page starts with: n lines, L1 … Ln; with
// sections, a heading (## S1 …) before every third line from the first.
const startText = (n, sectioned) => textOf(Array.from({ length: n }, (_, i) => `L${i + 1}`)
  .flatMap((l, i) => (sectioned && i % 3 === 0 ? [`## S${i / 3 + 1}`, l] : [l])));

// An order's bounds: the wall clock (an order takes a few hundredths of a
// second; the run's own end, env.until, too) and the requests it sends.
// A fault that blows the orders up fails the order past them, with its
// seed and steps, instead of running into the test's time limit.
const ORDER_SECONDS = 20;
const ORDER_REQUESTS = 3000;
class OrderBound extends Error {}
function bounded(promise, until) {
  let timer;
  const late = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new OrderBound('past its time')), Math.max(0, until - Date.now()));
  });
  return Promise.race([promise, late]).finally(() => clearTimeout(timer));
}

// One order: its steps given (a case, a replay) or drawn from the seed.
export async function runOrder(env, { seed = 0, order = 0, profile, editors, lines, steps, sections, tag = 'r' }) {
  const c = chooser(mulberry32(orderSeed(seed, order)));
  profile ??= env.cfg.profiles?.[order % env.cfg.profiles.length] ?? 'calm';
  editors ??= 2 + c.int(2);
  lines ??= 3 * editors + 3 + c.int(4);
  const count = steps ? steps.length : 20 + c.int(41);
  // Section editors: one at least, the others whole or a section each
  // (of 1 … lines / 3, rounded up).
  if (!steps && profile === 'sectioned') {
    const n = Math.ceil(lines / 3);
    sections = Array.from({ length: editors }, (_, i) => (i === 0 || c.chance(0.5) ? 1 + c.int(n) : null));
  }
  const sim = new Sim({ ...env, slug: `sim/${tag}-${seed}-${order}`, editors, sections });
  await sim.start(startText(lines, !!sections?.some(Boolean)));
  const done = [];
  const until = Math.min(Date.now() + ORDER_SECONDS * 1000, env.until ?? Infinity);
  let rounds = 0;
  let failed = null;
  try {
    for (let i = 0; i < count; i++) {
      const step = steps ? steps[i] : sim.nextStep(c, profile);
      done.push(step);
      await bounded(sim.run(step), until);
    }
    ({ rounds, failed } = await bounded(sim.settle(), until));
  } catch (e) {
    if (!(e instanceof OrderBound)) throw e;
    failed = { rule: 'bound', why: e.message, steps: done.length };
  }
  const failures = [...(failed ? [failed] : []), ...sim.failures, ...(failed?.rule === 'bound' ? [] : await sim.rules())];
  const checked = sim.editors.filter(e => !e.state.banner).length;
  sim.stats.banners = sim.editors.filter(e => e.state.banner).length;
  sim.stats.taken = sim.editors.reduce((n, e) => n + e.state.applied, 0);
  return { seed, order, profile, editors, lines, sections, steps: done, rounds, failure: failures[0] ?? null, failures, checked,
           stats: sim.stats, trace: sim.trace };
}

// Signs every user in, and asks the server once as an editor's poll does:
// a refusal here (a cross-site check that took these requests for
// another site's) would make every order fail for the wrong reason.
async function signIn(cfg) {
  const users = {};
  for (const [name, password] of Object.entries(cfg.users)) {
    users[name] = serverUser(cfg.base, name);
    await users[name].login(password);
  }
  const probe = await Object.values(users)[0].request('/api/page-hash/index', { method: 'POST' });
  if (probe.status !== 200) throw new Error(`the probe's poll was answered ${probe.status}`);
  return users;
}

// What a failed order prints: enough to see it, and to run it again,
// by its seed or by its steps (case: an entry for tests/sim/cases.mjs once
// it has a name, and what SIM_STEPS reads from a file).
async function failureLine(cfg, run) {
  const kase = { seed: run.seed, order: run.order, profile: run.profile, editors: run.editors, lines: run.lines,
                 sections: run.sections, steps: run.steps };
  const out = { failed: true, seed: run.seed, order: run.order, profile: run.profile, editors: run.editors,
                rounds: run.rounds, ...run.failure, failures: run.failures, case: kase,
                replay: `SIM_SEED=${run.seed} SIM_ORDER=${run.order} SIM_PROFILE=${run.profile} ./run.sh quick tests/test_editsim.py -k replay` };
  if (cfg.out) {
    out.stepsFile = join(cfg.out, `editsim-${run.seed}-${run.order}.json`);
    await mkdir(cfg.out, { recursive: true });
    await writeFile(out.stepsFile, JSON.stringify(kase));
    // Its trace beside it, one entry a line: what each step did.
    await writeFile(out.stepsFile.replace(/\.json$/, '.trace'), run.trace.map(e => JSON.stringify(e)).join('\n'));
  }
  return out;
}

// Adds an order's numbers to the run's summary.
function tally(sum, run) {
  sum.orders++;
  sum.steps += run.steps.length;
  sum.byProfile[run.profile] = (sum.byProfile[run.profile] || 0) + 1;
  sum.maxRounds = Math.max(sum.maxRounds, run.rounds);
  sum.checked += run.checked;
  sum.banners += run.stats.banners;
  sum.merged += run.stats.merged;
  sum.taken += run.stats.taken;
  if (run.checked < 2) sum.underTwo++;
  sum.editorsAll += run.editors;
  sum.unmergedNotes += run.stats.unmergedNotes;
  sum.stale += run.stats.stale;
  sum.selfClashes += run.stats.selfClashes;
  sum.composedTakes += run.stats.composedTakes;
  sum.writes += run.stats.writes.m + run.stats.writes.h;
  for (const k of ['done', 'left', 'visits', 'offered', 'sectionEditors']) sum[k] = (sum[k] || 0) + run.stats[k];
  for (const [k, v] of Object.entries(run.stats.choices)) sum.choices[k] = (sum.choices[k] || 0) + v;
  for (const [k, v] of Object.entries(run.stats.placed)) sum.placed[k] = (sum.placed[k] || 0) + v;
  sum.restored += run.stats.restored;
  for (const [k, v] of Object.entries(run.stats.verdicts)) sum.verdicts[k] = (sum.verdicts[k] || 0) + v;
  for (const f of run.failures) sum.rules[f.rule] = (sum.rules[f.rule] || 0) + 1;
  for (const [k, v] of Object.entries(run.stats.statuses)) sum.statuses[k] = (sum.statuses[k] || 0) + v;
  if (run.failure) sum.failed++;
}

const print = line => process.stdout.write(`${JSON.stringify(line)}\n`);

async function main() {
  const cfg = JSON.parse(process.argv[2]);
  const { editSync } = await import(cfg.sync);
  const began = Date.now();
  // seconds: the run's time, past which the order running fails (bounded).
  const env = { cfg, editSync, users: await signIn(cfg), assistant: serverAssistant(cfg.base, cfg.assistant),
                until: cfg.seconds ? began + cfg.seconds * 1000 : Infinity };
  const sum = { orders: 0, failed: 0, steps: 0, byProfile: {}, maxRounds: 0, checked: 0, underTwo: 0, banners: 0,
                merged: 0, taken: 0, statuses: {}, tag: cfg.tag ?? 'r', editorsAll: 0, unmergedNotes: 0, restored: 0, writes: 0, stale: 0, selfClashes: 0, composedTakes: 0,
                verdicts: {}, rules: {}, choices: {}, placed: {} };
  const tag = cfg.tag ?? 'r';
  if (cfg.mode === 'twice') {
    const one = await runOrder(env, { seed: cfg.seed, order: cfg.order ?? 0, tag: `${tag}1` });
    const two = await runOrder(env, { seed: cfg.seed, order: cfg.order ?? 0, tag: `${tag}2` });
    const a = one.trace.map(e => JSON.stringify(e));
    const b = two.trace.map(e => JSON.stringify(e));
    const at = a.findIndex((e, i) => e !== b[i]);
    tally(sum, one);
    print({ same: at < 0 && a.length === b.length, entries: a.length, firstDiff: at < 0 ? null : [a[at], b[at]],
            requests: one.trace.filter(e => e.deliver).length });
  } else if (cfg.mode === 'case') {
    // A case checks everything, a known suspect's check too.
    env.cfg = { ...cfg, known: [] };
    const { cases } = await import('./cases.mjs');
    for (const name of cfg.names) {
      const k = cases.find(x => x.name === name);
      if (!k) throw new Error(`no case ${name}`);
      const run = await runOrder(env, { ...k, seed: 0, order: 0, tag: `${tag}-${name}` });
      tally(sum, run);
      print({ case: name, failure: run.failure, failures: run.failures, rounds: run.rounds, stats: run.stats });
    }
  } else if (cfg.mode === 'steps') {
    const saved = JSON.parse(await readFile(cfg.file, 'utf8'));
    const run = await runOrder(env, { ...saved, tag: `${tag}-steps` });
    tally(sum, run);
    if (run.failure) print(await failureLine(cfg, run));
  } else {
    // The seed's orders first … first + orders - 1 (stop: until one fails
    // that rule).
    const first = cfg.first ?? 0;
    for (let order = first; order < first + cfg.orders; order++) {
      const run = await runOrder(env, { seed: cfg.seed, order, profile: cfg.profile, tag });
      tally(sum, run);
      if (run.failure) print(await failureLine(cfg, run));
      if (cfg.stop !== undefined && run.failures.some(f => String(f.rule) === String(cfg.stop))) break;
      if (Date.now() >= env.until) break;
    }
  }
  sum.seconds = (Date.now() - began) / 1000;
  print({ summary: sum });
}

if (import.meta.url === `file://${process.argv[1]}`) {
  // Ended once printed: an order given up past its bound may still run.
  main().then(() => process.stdout.write('', () => process.exit(0)),
              e => { process.stderr.write(`${e.stack || e}\n`); process.exit(1); });
}
