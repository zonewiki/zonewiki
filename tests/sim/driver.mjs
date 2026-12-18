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
// MCP, the hand writing the file). After an order's steps, settle (a
// pause: no typing, every timer run, every answer in), then the rules:
// 2, every editor without the banner holds exactly the page's file, its
// dot off, and nothing is left pending; 1, every token typed is in the
// page or in its typist's field that says it isn't saved; 5, every banner
// stands on a real clash with someone else's change (judged when its
// save reached the server); note, a merged note shown while the field
// lacks the merge's lines. An editor with the banner is left to rules 1
// and 5.
//
// Run: node tests/sim/driver.mjs '<JSON>', with
//   base: the server's address; wiki: its folder; sync: editsync.js as a
//   file: URL of an .mjs copy; users: {alice: password, …};
//   assistant: carol's MCP token; known: the faults of the editor not
//   fixed yet, by their case's name (KNOWN in test_editsim.py): exactly
//   their symptom is let pass in random orders (FAILED_SAVE_NOT_TRIED,
//   NOTE_OVER_UNMERGED), everything else is checked;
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

import { readFile, writeFile, mkdir } from 'node:fs/promises';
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
};

// The faults of the network, each on the oldest request of an editor's
// outbox: lost on the way (the server never saw it), its answer lost (the
// server did), a 500, a 200 that is a page (the login page a lost session
// is sent to).
const FAULTS = ['lose-request', 'lose-answer', 'fail', 'garbage'];

// Known faults of the editor, by their case's name in tests/sim/cases.mjs.
// A save that met a fault isn't tried again: while known, an editor whose
// last save met one (the login page: the second) may end with its dot on
// and its text not on the page, nothing pending; rule 1 still holds its
// tokens in its field. The merged note over a field without the merge:
// while known, counted, not failed.
const FAILED_SAVE_NOT_TRIED = { 'a-failed-save-is-tried-again': ['lose-request', 'lose-answer', 'fail'],
                                'a-save-after-the-session-ended-is-tried-again': ['garbage'] };
const NOTE_OVER_UNMERGED = 'no-merged-note-while-typing-on';
// A save the server took whose answer was lost: the editor's next save
// names the older text, and the server refuses it as a clash with the
// editor's own lost save. While known, a refusal that rule 5 judges
// 'self' after such a loss is counted, not failed.
const LOST_ANSWER_SELF_CLASH = 'a-save-whose-answer-was-lost-is-no-clash-with-itself';
// A take with nothing typed since the last save (a save went while the
// composition was open) puts the answer's text in under an open
// composition: only the take over typing checks for one. While known, a
// take under a composition of exactly the answer's text (plain) is
// counted, not failed.
const TAKE_UNDER_COMPOSITION = 'nothing-is-taken-while-a-composition-is-open';

// The page's lines, and a text from them.
export const linesOf = text => text.split('\n').filter((l, i, all) => !(l === '' && i === all.length - 1));
const textOf = lines => lines.map(l => `${l}\n`).join('');
const idOf = line => line.split(' ', 1)[0];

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
  constructor({ cfg, editSync, users, assistant, slug, editors }) {
    Object.assign(this, { cfg, editSync, users, assistant, slug });
    this.clock = simClock();
    this.trace = [];
    this.editors = EDITORS.slice(0, editors).map(([who, user]) => ({ who, user }));
    this.counts = Object.fromEntries(this.editors.map(e => [e.who, { token: 0, line: 0 }]));
    this.counts.m = { token: 0 };
    this.counts.h = { token: 0 };
    this.stats = { merged: 0, taken: 0, banners: 0, statuses: {}, verdicts: {}, unmergedNotes: 0, restored: 0, stale: 0, selfClashes: 0, composedTakes: 0,
                   writes: { m: 0, h: 0 } };
    this.planted = false;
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
    const res = await this.users[ed.user].request(`/edit/${this.slug}`);
    const loaded = res.status === 200 ? editPage(res.body) : null;
    if (!loaded) throw new Error(`${ed.user}'s /edit/${this.slug}: ${res.status}`);
    ed.agreed = loaded.text;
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
  }

  editor(who) { return this.editors.find(e => e.who === who); }

  // Sends the oldest request of ed's outbox to the server and waits for
  // its answer, which goes to ed's inbox; with a fault (FAULTS), what it
  // says instead.
  async deliver(ed, fault = null) {
    const req = ed.net.outbox.shift();
    const user = this.users[ed.user];
    if (req.kind === 'save') ed.saveFault = fault;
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
      const body = new FormData();
      for (const [k, v] of req.pairs) body.append(k, v);
      res = await user.request(`/api/save/${this.slug}`, { method: 'POST', body, redirect: 'follow' });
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
    this.count(`${req.kind} ${res.status}${fault ? ' answer lost' : ''}`);
    if (fault && req.kind === 'save' && res.status === 200) ed.lostSaved = true;
    const answer = json ? { ...json, editing: undefined } : `${res.type} (${res.body.length} bytes)`;
    this.trace.push({ who: ed.who, deliver: req.kind, sent: req.pairs || req.query, status: res.status, answer,
                      ...(fault ? { fault } : {}) });
    ed.net.inbox.push({ req, res, lost: fault === 'lose-answer' });
  }

  count(key) { this.stats.statuses[key] = (this.stats.statuses[key] || 0) + 1; }

  // Rule 5, as the save reaches the server: base, mine (the text sent),
  // theirs (the file now). The base is the text the editor and the page
  // last agreed on, by the answers the driver handed it (ed.agreed), not
  // the one behind the hash it sent: a save that names an older text
  // (stale, counted) would make a clash of the editor's own earlier save.
  // A refusal (409, the banner) must stand on a real clash: a base line
  // both changed, theirs' change someone else's (or a place git's merge
  // can't tell from one: oracles.mjs's verdict).
  judge(ed, req, theirs, status, json) {
    const pairs = new Map(req.pairs);
    const base = ed.agreed;
    const mine = pairs.get('content');
    const rec = { who: ed.who, status, merged: !!json?.merged, verdict: null };
    this.saves.push(rec);
    if (pairs.get('file_hash') !== contentHash(base)) this.stats.stale++;
    if (theirs === base) rec.verdict = 'unchanged';
    else {
      const v = verdict(base, mine, theirs, ed.who, this.deleted);
      rec.verdict = v.kind;
      Object.assign(rec, { regions: v.regions, base, mine, theirs });
    }
    this.stats.verdicts[rec.verdict] = (this.stats.verdicts[rec.verdict] || 0) + 1;
    if (status !== 409) return;
    if (bannerAllowed(rec.verdict)) return;
    if (rec.verdict === 'self' && ed.lostSaved && this.known.has(LOST_ANSWER_SELF_CLASH)) {
      this.stats.selfClashes++;
      return;
    }
    this.failures.push({ rule: 5, who: ed.who, verdict: rec.verdict,
                         error: json?.error ?? null, regions: rec.regions, base, mine, theirs });
  }

  // Hands the oldest answer of ed's inbox to the module (one whose answer
  // was lost: the request fails, as fetch's does).
  async release(ed) {
    const { req, res, lost } = ed.net.inbox.shift();
    const notes = ed.state.notes;
    const applied = ed.state.applied;
    const bad = ed.state.badTakes.length;
    if (lost) req.settle.reject(new TypeError('Failed to fetch'));
    else req.settle.resolve(heldResponse(res));
    await quiet();
    if (!lost && ed.state.notes > notes) this.noteShown(ed, req, res);
    if (!lost) this.agree(ed, req, res, ed.state.applied > applied);
    const content = !lost && res.type.includes('json') ? JSON.parse(res.body).content : undefined;
    for (const t of ed.state.badTakes.slice(bad)) t.plain = t.text === content;
    if (!lost && req.kind === 'save' && res.status === 409) ed.refused = true;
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
    if (req.kind === 'save') ed.saveFault = ed.lostSaved = null;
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
      for (const ed of this.editors) {
        while (ed.net.inbox.length || ed.net.outbox.length) {
          again = true;
          if (ed.net.inbox.length) await this.release(ed);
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
    const ed = step.who ? this.editor(step.who) : null;
    const canType = ed && !ed.hidden && ed.surface.focus && !ed.state.banner;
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
        if (!ed.hidden && ed.used) {
          ed.used = false;
          ed.sync.poll();
        }
        break;
      case 'use':
        ed.used = true;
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
        if (!ed.net.outbox.length && !ed.net.inbox.length && ed.sync.saved() && !ed.state.banner) await this.load(ed);
        break;
      default:
        throw new Error(`no such step: ${JSON.stringify(step)}`);
    }
    await quiet();
  }

  // The next step, drawn from c in profile, from what the editors hold now.
  nextStep(c, profile) {
    let op = c.weighted(PROFILES[profile]);
    const ed = c.pick(this.editors);
    const who = ed.who;
    if (op === 'deliver' || op === 'release') {
      const box = op === 'deliver' ? 'outbox' : 'inbox';
      const ready = this.editors.filter(e => e.net[box].length);
      if (ready.length) return { op, who: c.pick(ready).who };
      op = 'poll';
    }
    if (FAULTS.includes(op)) {
      // Half of them on a save where one waits: polls outnumber saves.
      const ready = this.editors.filter(e => e.net.outbox.length);
      const saves = ready.filter(e => e.net.outbox[0].kind === 'save');
      if (ready.length) return { op, who: c.pick(saves.length && c.chance(0.5) ? saves : ready).who };
      op = 'poll';
    }
    const lines = linesOf(ed.surface.text);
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
      await this.clock.advance(5000);
      for (const ed of this.editors) ed.sync.poll();
      await quiet();
      await this.flush();
      // A take puts text in, an input: its save timer runs (and finds
      // nothing to save).
      await this.clock.advance(2000);
      await this.flush();
      failed = await this.rule2();
      if (!failed) break;
    }
    const left = this.editors.filter(e => e.net.outbox.length || e.net.inbox.length).map(e => e.who);
    if (!failed && (this.clock.pending() || left.length)) {
      failed = { rule: 2, why: 'not at rest', timers: this.clock.pending(), requests: left };
    }
    return { rounds, failed };
  }

  // An editor whose last save met a fault of a known case, its dot on,
  // nothing of it pending: that fault's symptom.
  failedSaveKnown(ed) {
    const known = Object.entries(FAILED_SAVE_NOT_TRIED).some(([k, faults]) => this.known.has(k) && faults.includes(ed.saveFault));
    return known && ed.state.dot && !ed.net.outbox.length && !ed.net.inbox.length;
  }

  // Rules 1 and 5 after the pause: every token somewhere (rule1), and
  // every editor with the banner up got it from a refusal rule 5 judged.
  async rules() {
    const file = await readFile(this.file(), 'utf8');
    const { failures, restored } = rule1(file, this.typed, this.deleted, this.editors);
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

  // Rule 2: all editors show the same text once everyone pauses. An editor
  // with the banner up is left out (its order ended at the banner), and
  // one that shows exactly a known fault's symptom (FAILED_SAVE_NOT_TRIED).
  async rule2() {
    const file = await readFile(this.file(), 'utf8');
    for (const ed of this.editors) {
      if (ed.state.banner) continue;
      if (this.failedSaveKnown(ed)) continue;
      if (ed.surface.text !== file || ed.state.dot) {
        return { rule: 2, who: ed.who, text: ed.surface.text, file, dot: ed.state.dot };
      }
    }
    return null;
  }
}

// The text a new order's page starts with: n lines, L1 … Ln.
const startText = n => textOf(Array.from({ length: n }, (_, i) => `L${i + 1}`));

// One order: its steps given (a case, a replay) or drawn from the seed.
export async function runOrder(env, { seed = 0, order = 0, profile, editors, lines, steps, tag = 'r' }) {
  const c = chooser(mulberry32(orderSeed(seed, order)));
  profile ??= env.cfg.profiles?.[order % env.cfg.profiles.length] ?? 'calm';
  editors ??= 2 + c.int(2);
  lines ??= 3 * editors + 3 + c.int(4);
  const count = steps ? steps.length : 20 + c.int(41);
  const sim = new Sim({ ...env, slug: `sim/${tag}-${seed}-${order}`, editors });
  await sim.start(startText(lines));
  const done = [];
  for (let i = 0; i < count; i++) {
    const step = steps ? steps[i] : sim.nextStep(c, profile);
    done.push(step);
    await sim.run(step);
  }
  const { rounds, failed } = await sim.settle();
  const failures = [...(failed ? [failed] : []), ...sim.failures, ...await sim.rules()];
  const checked = sim.editors.filter(e => !e.state.banner && !sim.failedSaveKnown(e)).length;
  sim.stats.banners = sim.editors.filter(e => e.state.banner).length;
  sim.stats.excused = sim.editors.filter(e => !e.state.banner && sim.failedSaveKnown(e)).length;
  sim.stats.taken = sim.editors.reduce((n, e) => n + e.state.applied, 0);
  return { seed, order, profile, editors, lines, steps: done, rounds, failure: failures[0] ?? null, failures, checked,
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
                 steps: run.steps };
  const out = { failed: true, seed: run.seed, order: run.order, profile: run.profile, editors: run.editors,
                rounds: run.rounds, ...run.failure, failures: run.failures, case: kase,
                replay: `SIM_SEED=${run.seed} SIM_ORDER=${run.order} SIM_PROFILE=${run.profile} ./run.sh quick tests/test_editsim.py -k replay` };
  if (cfg.out) {
    out.stepsFile = join(cfg.out, `editsim-${run.seed}-${run.order}.json`);
    await mkdir(cfg.out, { recursive: true });
    await writeFile(out.stepsFile, JSON.stringify(kase));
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
  sum.excused += run.stats.excused;
  sum.selfClashes += run.stats.selfClashes;
  sum.composedTakes += run.stats.composedTakes;
  sum.writes += run.stats.writes.m + run.stats.writes.h;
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
  const env = { cfg, editSync, users: await signIn(cfg), assistant: serverAssistant(cfg.base, cfg.assistant) };
  const began = Date.now();
  const sum = { orders: 0, failed: 0, steps: 0, byProfile: {}, maxRounds: 0, checked: 0, underTwo: 0, banners: 0,
                merged: 0, taken: 0, statuses: {}, tag: cfg.tag ?? 'r', editorsAll: 0, unmergedNotes: 0, restored: 0, writes: 0, stale: 0, excused: 0, selfClashes: 0, composedTakes: 0,
                verdicts: {}, rules: {} };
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
    }
  }
  sum.seconds = (Date.now() - began) / 1000;
  print({ summary: sum });
}

if (import.meta.url === `file://${process.argv[1]}`) {
  main().catch(e => { process.stderr.write(`${e.stack || e}\n`); process.exit(1); });
}
