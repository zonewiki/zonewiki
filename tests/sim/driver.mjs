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
// ids (the oracles of rules 1 and 5 come with the next pieces).
//
// A step is data ({op, who, …}) and can run whatever ran before it: one
// that can't apply (typing in a hidden tab, a line that is gone) does
// nothing or falls back as it says. After an order's steps, settle (a
// pause: no typing, every timer run, every answer in) and rule 2: every
// editor without the banner holds exactly the page's file, its dot off.
//
// Run: node tests/sim/driver.mjs '<JSON>', with
//   base: the server's address; wiki: its folder; sync: editsync.js as a
//   file: URL of an .mjs copy; users: {alice: password, …};
//   mode: 'random' (seed, seconds or orders, profiles), 'twice' (seed,
//   order: the order run twice and its traces compared), 'case' (names:
//   from tests/sim/cases.mjs), 'steps' (file: an order's steps as a
//   failure wrote them); plant: a fault put in on purpose ('merged-text':
//   one merged answer's text replaced by the text sent, dropping the
//   other side's lines), so a test sees the oracle fail; out: a folder
//   the steps of a failed order are written to.
// It prints one JSON line per order that failed (and per case), then one
// summary line.

import { readFile, writeFile, mkdir } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { chooser, editPage, fakeSurface, heldResponse, heldTransport, mulberry32, orderSeed, quiet,
         recordingUi, serverUser, simClock } from './fakes.mjs';

// The editors' letters and whose they are.
export const EDITORS = [['a', 'alice'], ['b', 'bob'], ['c', 'carol']];

// How often each step comes, per profile. calm: mostly typing and time,
// the network quick (flush: every request sent and answered); racy:
// requests and answers held and let go one by one, in any editor's order.
export const PROFILES = {
  calm: { type: 30, newline: 5, delete: 4, advance: 25, poll: 8, flush: 20, deliver: 3, release: 3,
          hide: 1, show: 1, focus: 1, blur: 1, reload: 1 },
  racy: { type: 22, newline: 5, delete: 5, advance: 12, poll: 12, flush: 3, deliver: 16, release: 16,
          hide: 2, show: 2, focus: 1, blur: 1, reload: 2 },
};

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
  constructor({ cfg, editSync, users, slug, editors }) {
    Object.assign(this, { cfg, editSync, users, slug });
    this.clock = simClock();
    this.trace = [];
    this.editors = EDITORS.slice(0, editors).map(([who, user]) => ({ who, user }));
    this.counts = Object.fromEntries(this.editors.map(e => [e.who, { token: 0, line: 0 }]));
    this.stats = { merged: 0, taken: 0, banners: 0, statuses: {} };
    this.planted = false;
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
    ed.clock?.drop();
    ed.clock = editorClock(this.clock);
    ed.net = heldTransport();
    ed.hidden = false;
    ed.surface = fakeSurface(loaded.text, () => ed.sync.typed());
    const log = { push: e => this.trace.push({ who: ed.who, ...e }) };
    const { ui, state } = recordingUi(() => ed.surface, log);
    ed.state = state;
    ed.sync = this.editSync({ surface: () => ed.surface, clock: ed.clock, transport: ed.net.api, ui, page: loaded.page });
  }

  editor(who) { return this.editors.find(e => e.who === who); }

  // Sends the oldest request of ed's outbox to the server and waits for
  // its answer, which goes to ed's inbox.
  async deliver(ed) {
    const req = ed.net.outbox.shift();
    const user = this.users[ed.user];
    let res;
    if (req.kind === 'save') {
      const body = new FormData();
      for (const [k, v] of req.pairs) body.append(k, v);
      res = await user.request(`/api/save/${this.slug}`, { method: 'POST', body, redirect: 'follow' });
    } else {
      res = await user.request(`/api/page-hash/${this.slug}?${new URLSearchParams(req.query)}`, { method: 'POST' });
    }
    const json = res.type.includes('json') ? JSON.parse(res.body) : null;
    if (json?.merged) this.stats.merged++;
    if (this.cfg.plant === 'merged-text' && json?.merged && !this.planted) {
      // The planted fault: the merged text replaced by the text sent.
      this.planted = true;
      json.content = new Map(req.pairs).get('content');
      res = { ...res, body: JSON.stringify(json) };
    }
    const key = `${req.kind} ${res.status}`;
    this.stats.statuses[key] = (this.stats.statuses[key] || 0) + 1;
    const answer = json ? { ...json, editing: undefined } : `${res.type} (${res.body.length} bytes)`;
    this.trace.push({ who: ed.who, deliver: req.kind, sent: req.pairs || req.query, status: res.status, answer });
    ed.net.inbox.push({ req, res });
  }

  // Hands the oldest answer of ed's inbox to the module.
  async release(ed) {
    const { req, res } = ed.net.inbox.shift();
    req.settle.resolve(heldResponse(res));
    await quiet();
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

  // A text change by ed's user: the surface takes it as a key.
  typeInto(ed, change) {
    const lines = linesOf(ed.surface.text);
    const next = change(lines);
    if (next) ed.surface.type(textOf(next));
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
        if (canType) this.typeInto(ed, lines => {
          const i = at(lines, step.line);
          lines[i] += ` ${step.token}`;
          return lines;
        });
        break;
      case 'newline':
        if (canType) this.typeInto(ed, lines => {
          lines.splice(at(lines, step.after) + 1, 0, `${step.id} ${step.token}`);
          return lines;
        });
        break;
      case 'delete':
        if (canType) this.typeInto(ed, lines => {
          const i = lines.findIndex(l => idOf(l) === step.line);
          if (i < 0) return null;
          if (step.what === 'line') {
            if (lines.length < 2) return null;
            lines.splice(i, 1);
            return lines;
          }
          const words = lines[i].split(' ');
          if (words.length < 2) return null;
          lines[i] = words.slice(0, -1).join(' ');
          return lines;
        });
        break;
      case 'advance':
        await this.clock.advance(step.ms);
        break;
      case 'poll':
        if (!ed.hidden) ed.sync.poll();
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
      default: return { op, who };
    }
  }

  // A pause, then rule 2. Every tab shown; then rounds of: the save
  // timers run, every request answered, the polls' time, one poll each,
  // every request answered; until every editor without the banner holds
  // the page's file with its dot off, at most 2 × editors + 2 rounds.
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
      failed = await this.rule2();
      if (!failed) break;
    }
    return { rounds, failed };
  }

  // Rule 2: all editors show the same text once everyone pauses. An editor
  // with the banner up is left out (its order ended at the banner).
  async rule2() {
    const file = await readFile(this.file(), 'utf8');
    for (const ed of this.editors) {
      if (ed.state.banner) continue;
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
  const checked = sim.editors.filter(e => !e.state.banner).length;
  sim.stats.banners = editors - checked;
  sim.stats.taken = sim.editors.reduce((n, e) => n + e.state.applied, 0);
  return { seed, order, profile, editors, lines, steps: done, rounds, failure: failed, checked,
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
                rounds: run.rounds, ...run.failure, case: kase,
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
  for (const [k, v] of Object.entries(run.stats.statuses)) sum.statuses[k] = (sum.statuses[k] || 0) + v;
  if (run.failure) sum.failed++;
}

const print = line => process.stdout.write(`${JSON.stringify(line)}\n`);

async function main() {
  const cfg = JSON.parse(process.argv[2]);
  const { editSync } = await import(cfg.sync);
  const env = { cfg, editSync, users: await signIn(cfg) };
  const began = Date.now();
  const sum = { orders: 0, failed: 0, steps: 0, byProfile: {}, maxRounds: 0, checked: 0, underTwo: 0, banners: 0,
                merged: 0, taken: 0, statuses: {}, tag: cfg.tag ?? 'r' };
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
    const { cases } = await import('./cases.mjs');
    for (const name of cfg.names) {
      const k = cases.find(x => x.name === name);
      if (!k) throw new Error(`no case ${name}`);
      const run = await runOrder(env, { ...k, seed: 0, order: 0, tag: `${tag}-${name}` });
      tally(sum, run);
      print({ case: name, failure: run.failure, rounds: run.rounds, stats: run.stats });
    }
  } else if (cfg.mode === 'steps') {
    const saved = JSON.parse(await readFile(cfg.file, 'utf8'));
    const run = await runOrder(env, { ...saved, tag: `${tag}-steps` });
    tally(sum, run);
    if (run.failure) print(await failureLine(cfg, run));
  } else {
    // Orders seed's first, second …, until the time or the count is up.
    const stop = cfg.seconds ? began + cfg.seconds * 1000 : Infinity;
    for (let order = cfg.first ?? 0; order < (cfg.orders ?? Infinity) + (cfg.first ?? 0) && Date.now() < stop; order++) {
      const run = await runOrder(env, { seed: cfg.seed, order, profile: cfg.profile, tag });
      tally(sum, run);
      if (run.failure) print(await failureLine(cfg, run));
    }
  }
  sum.seconds = (Date.now() - began) / 1000;
  print({ summary: sum });
}

if (import.meta.url === `file://${process.argv[1]}`) {
  main().catch(e => { process.stderr.write(`${e.stack || e}\n`); process.exit(1); });
}
