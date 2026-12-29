// The page editor's saves, its live changes and its merges (docs/spec/editor.md,
// Several editors): what was saved, the hash and section it saves against,
// and every decision on them, without the DOM. js/editor.js hands in
//
// - surface: () => the live surface (getText, revision, markSaved?, applyText,
//   composing: an input method's composition open, resetUndo?: its own undo
//   history forgets every step, as after a load; caretLine?: the caret's
//   0-based line in getText(), or null; showPlaces?(list): show each other
//   editor's place, [{name, line}] with line one of getText()'s, sorted by
//   line and name; [] shows none);
// - clock: { setTimeout, clearTimeout };
// - transport: save(fields, { keepalive, signal }) posts the [name, value]
//   pairs to /api/save/<slug>; hash(query, { signal }) asks
//   /api/page-hash/<slug>; leaving() tells it the editor goes;
//   post(text, { signal }) posts the form (Done, a link followed) with the
//   text. Each answers a promise of a fetch Response (ok, status, redirected,
//   url, headers.get, json, text) or rejects as fetch does; signal: an
//   AbortSignal, aborted when the request is out past its time limit;
// - ui: dot(unsaved), mergeNote(by), editing(others), applyMerged(text,
//   opts) → bool, fields(changed) (the form's hidden inputs: hash, start,
//   end, heading; leftBase: null drops the draft's base), conflict(info)
//   (builds the banner, whose buttons call reloadTheirs, mergeByHand and
//   keepMine; answers its handle: say(what, res) puts the banner's words
//   for 'setAside', 'unmerged' or 'sectionGone', show() scrolls it into
//   view, remove() takes it away),
//   toMarkdown(why) → bool, reload(), go(url),
//   resubmit() (Done again, through its submit listener), submitChecked()
//   (the form posted natively); saveFailed(res, why) the Not saved notice
//   (res: the answer, or null; why 'signedOut': the session has ended),
//   saveFailedGone() takes it away;
// - page: what the editor opened with (hash, hasHashField, isNew, leftBase
//   as a pair, section: null or {start, end, idx, heading},
//   canSave, canPoll, editPath and viewPath: the editor's and the page's
//   paths, which Done's post is sent on to).
//
// Its one import, the line diff, is import-free too, so a test runs it in
// Node (tests/test_editsync.py).

import { changedLineRuns, lineThrough, placesDown } from './linediff.js';

// Git's conflict markers, at the start of a line.
export const conflictMarkers = /^(<{7} |={7}$|>{7} )/m;

// How long a request may be out (Saves run one at a time): a save, Done's
// post or a link's 30 s, the poll's question 10 s; past it the request is
// aborted and failed, and an answer that comes later is dropped. A save
// doesn't wait for a poll's question out: that is aborted (takeLive).
const SAVE_LIMIT = 30000;
const POLL_LIMIT = 10000;

// How soon the other editors see a change: a key's auto-save runs 2 s
// after the last key (a pause in the typing, not every key), and the
// editor asks the page every 2 s while someone uses it (js/editor.js's
// whileUsed; Several editors in docs/spec/editor.md). A save sooner after
// the key would bring more clashes between two typing in one paragraph
// and more versions as the writer changes; a question sooner costs
// neither.
export const SAVE_AFTER = 2000;
export const POLL_EVERY = 2000;

// A save that failed and may succeed when tried again: after 2 s, then
// twice as long each time, at most 30 s. Its own first step, not
// SAVE_AFTER's, though both are 2 s: it waits for a server or network in
// trouble to come back, which the typing's pace has nothing to do with.
const RETRY_FIRST = 2000;
const retryDelay = failures => Math.min(RETRY_FIRST * 2 ** failures, 30000);

// A refusal no try again can change (a bad request, not allowed, no such
// page, too large): told, not tried again.
const refusedForGood = status => [400, 403, 404, 413].includes(status);

// A 401 (the server's to a write that names its page's user, or sendWrite's
// for the login page: js/pagewrite.js), or the login page itself: the session
// has ended.
const signedOut = res => res?.status === 401 || (!!res?.redirected && new URL(res.url).pathname === '/login');

// A hidden input's value as the DOM would hold it.
const asValue = v => (v === null || v === undefined ? '' : String(v));

// The other's changes taken while typing (docs/spec/editor.md, Taken
// while you type): mine, the field's text, with theirs' runs of lines put
// in, both line diffs (changedLineRuns) from base, the text both were made
// from; null where a run of theirs touches a run of mine or is next to
// one, counted in base's lines: the next save's merge decides there, never
// a guess inside a line.
function theirsOnMine(base, theirs, mine) {
  const b = base.split('\n');
  const runsOf = text => {
    const lines = text.split('\n');
    return changedLineRuns(base, text).map(r => ({ ...r, lines }));
  };
  const their = runsOf(theirs), my = runsOf(mine);
  if (their.some(t => my.some(m => t.oldFrom <= m.oldTo && m.oldFrom <= t.oldTo))) return null;
  let out = [], at = 0;
  for (const r of [...their, ...my].sort((x, y) => x.oldFrom - y.oldFrom)) {
    out = out.concat(b.slice(at, r.oldFrom), r.lines.slice(r.from, r.to));
    at = r.oldTo;
  }
  return out.concat(b.slice(at)).join('\n');
}

export function editSync({ surface, clock, transport, ui, page, copies = null }) {
  const fields = {
    hash: page.hash || '',
    leftBase: page.leftBase || null,
    section: page.section ? { ...page.section } : null,
  };
  let timer = null;
  // The hash lastSaved's text is of (the frame of the places, caretAt):
  // fields.hash but after Merge by hand, whose markers are no hash's text
  // until a save or a take gives the editor one again (null).
  let frameHash = fields.hash;
  // What was saved last: its text, and the surface and revision it was
  // taken at (mark), so that whether the editor still holds it is a
  // comparison of two numbers (holds), not a serialisation of the page.
  // seq: the marks' order, so an answer to a save taken before the copy
  // kept in the browser leaves that copy (settle).
  let marks = 0;
  const mark = content => ({ content, rev: surface().revision(), surface: surface(), seq: ++marks });
  let lastSaved = mark(surface().getText());
  // Whether the editor holds what `sent` is: the same revision of the
  // surface it was taken from; after a swap, the same text.
  const holds = sent => (sent.surface === surface() ? sent.rev === surface().revision() : surface().getText() === sent.content);
  // Done, a link followed, a dialog's or Reload theirs' post under way:
  // nothing more is saved or asked on the way out.
  let formSubmitting = false;
  // Done's post (or a link's) out, not answered yet: leaving meanwhile
  // still saves a text not confirmed saved (leave).
  let posting = false;
  // The conflict banner is up.
  let sectionConflict = false;

  // The draft left offered here: a save from this editor drops it, and
  // not one left since (the server's DropDraft); the first save that
  // succeeds has.
  const leftBaseFields = () => (fields.leftBase ? [fields.leftBase] : []);

  function saveFields() {
    const out = leftBaseFields();
    if (fields.hash) out.push(['file_hash', fields.hash]);
    // A new page's editor: until a save gives it a hash, a page made by
    // someone else meanwhile is a conflict, not written over.
    else if (page.isNew) out.push(['new', '1']);
    if (fields.section) out.push(['start_char', fields.section.start], ['end_char', fields.section.end]);
    // A save onto a page someone changed meanwhile may be merged: this
    // editor takes the merged text (takeMerged).
    out.push(['merge', '1']);
    return out;
  }

  // The save on leaving the page: refused, its text is kept for this user
  // and offered on the next visit (the server's leftDraft).
  const leavingFields = () => [['leaving', '1'], ...sectionFields('section_idx')];

  // Which section a save outside the hash guard is for: its number, under the
  // field's name, and its heading, by which the server finds it (a whole
  // page's save has neither).
  function sectionFields(numberField) {
    if (!fields.section) return [];
    return [[numberField, fields.section.idx], ['section_heading', fields.section.heading]];
  }

  // The section's heading line as the page has it after a save: by it the
  // server finds the section if the page has changed around it.
  function noteSavedHeading(content) {
    if (!fields.section) return;
    fields.section.heading = content.split('\n', 1)[0].trimEnd();
    ui.fields({ heading: fields.section.heading });
  }

  function setHash(hash, start, end) {
    const changed = {};
    if (page.hasHashField && hash) fields.hash = changed.hash = asValue(hash);
    frameHash = fields.hash;
    if (fields.section && start !== undefined) {
      fields.section.start = changed.start = asValue(start);
      fields.section.end = changed.end = asValue(end);
    }
    if (Object.keys(changed).length) ui.fields(changed);
  }

  // Merge by hand: the text holds git’s conflict markers; auto-save
  // waits until none is left, then saves from the file the merge was made with.
  let handMerge = false;
  const unresolved = () => handMerge && conflictMarkers.test(surface().getText());

  // A request given ms to answer (send(signal)'s promise, everything read
  // of it included): past them the signal aborts it and it fails, so a
  // request that hangs holds no save back; its answer, if it comes later,
  // is dropped. Aborted sooner by ctl (a poll's), it fails as well.
  function timed(ms, send, ctl = new AbortController()) {
    let limit;
    const late = new Promise((_, reject) => {
      ctl.signal.addEventListener('abort', () => reject(new Error('no answer in time')));
      limit = clock.setTimeout(() => ctl.abort(), ms);
    });
    return Promise.race([send(ctl.signal), late]).finally(() => clock.clearTimeout(limit));
  }

  // Saves run one at a time. Each sends the file hash the previous one
  // returned; two in flight at once would both send the older hash, and the
  // second would be refused as if someone else had changed the file.
  // A poll's question out is aborted (polling, its AbortController) as a
  // save is queued: a save never waits for it, and its answer, which might
  // come after the save, is never taken.
  let saveQueue = Promise.resolve();
  let polling = null;
  function queue(fn) {
    const run = saveQueue.then(fn);
    saveQueue = run.catch(() => {});
    return run;
  }
  function queueSave(fn) {
    polling?.abort();
    return queue(fn);
  }

  // A save sent: only the save API's JSON answers it, in its shape: a
  // file_hash, which every save it makes answers (a whole page, a
  // section, a new page, a merged one; the server's answer), or for Reload
  // theirs set_aside; and not from somewhere it was sent on to. Any other
  // 200 (the login page a lost session is sent to, a proxy's page, a JSON
  // null or error) is a failed save, as a request that fails is: nothing
  // counts as saved, so the dot stays and the save on leaving sends the
  // text again. Answers { ok, status, res, body }: body the answer of a
  // save made; or rejects (no answer, none in time, not the save API's:
  // the error's res then). A refusal's body is read in the time limit
  // (readRefusal), so reading its clash or its words later can't hang.
  const isSaved = body => typeof body?.file_hash === 'string';
  function postSave(data, opts, isAnswer = isSaved) {
    return timed(SAVE_LIMIT, async signal => {
      const res = await transport.save(data, { ...opts, signal });
      if (!res.ok) return { ok: false, status: res.status, res: await readRefusal(res) };
      const body = res.headers.get('content-type')?.includes('json') ? await res.json() : undefined;
      if (res.redirected || !isAnswer(body)) throw Object.assign(new Error('not the save API\'s answer'), { res });
      return { ok: true, status: res.status, res, body };
    });
  }

  // A refused answer (or Done's not sent on), its body read: the same
  // answer, whose text() and json() give that body.
  async function readRefusal(res) {
    const body = await res.text();
    return { ok: res.ok, status: res.status, redirected: res.redirected, url: res.url, headers: res.headers,
             text: async () => body, json: async () => JSON.parse(body) };
  }

  // The Not saved notice for an answer (none: nothing sent), in the words
  // for a session that has ended when it was sent on to the login page;
  // unreachable: sent, and no answer came (in time). told: the reason
  // shown (why, else the answer's status), so the notice is put up again
  // when the reason changes.
  const reasonOf = (res, unreachable) => (signedOut(res) ? 'signedOut' : (unreachable ? 'unreachable' : undefined));
  const toldOf = (res, unreachable) => reasonOf(res, unreachable) || String(res?.status ?? 'unsent');
  function tell(res, unreachable = false) {
    told = toldOf(res, unreachable);
    ui.saveFailed(res || null, reasonOf(res, unreachable));
  }

  // Saves that failed since the last one that succeeded: how many (the
  // retry's delay), the reason the notice shows for them (null: none), and the
  // texts they sent that may have been written all the same, their answer
  // lost on the way (a dropped connection, a time limit, a 5xx after the
  // write): the last ten, as mark's.
  let failures = 0;
  let told = null;
  let lost = [];
  // A save succeeded: the notice goes, the failures are forgotten.
  function confirmed() {
    failures = 0;
    lost = [];
    if (told) ui.saveFailedGone();
    told = null;
  }
  // A save of sent failed with res (none: no answer, or not the save
  // API's; unreachable: sent, and none came): told once for each reason
  // in a row; tried again with a backoff while the editor holds
  // unsaved text (autoSave sends nothing once it holds what was saved),
  // unless refused for good. A refusal wrote nothing; anything else may
  // have. Done's post (or a link's) that failed too: the editor stays.
  function failed(sent, res, unreachable = !res) {
    if (told !== toldOf(res, unreachable)) tell(res, unreachable);
    noteLost(sent, res);
    keep(sent);
    if (res && refusedForGood(res.status)) return;
    clock.clearTimeout(timer);
    timer = clock.setTimeout(autoSave, retryDelay(failures++));
  }

  // A save of sent (sending's) that failed with res, noted unless nothing
  // was written for sure (nothing sent, refused, the login page's).
  function noteLost(sent, res) {
    if (!sent || signedOut(res) || (res && refusedForGood(res.status))) return;
    lost = [...lost.filter(l => l.content !== sent.content), sent].slice(-10);
  }

  // The copy kept in the browser (js/editcopy.js; none for a visitor):
  // sent's text, with the fields the save on leaving would post now
  // (leave's, in the copy's mode: keep_left under the banner or with
  // markers left; after a failed save that may have been written,
  // leaving=1 without merge, so nothing is merged from the old hash;
  // else leaving=1 and merge), and for a whole page's editor the text its
  // hash is of (base). Written at a failed save and before the save on
  // leaving, never of a mark older than the copy's (a save out at
  // pagehide failing after the page is shown again from the back/forward
  // cache); copySeq and copyText: the mark it was written from and its
  // text, set only when the write took (a refused one leaves the copy
  // before it, and what clears that).
  let copySeq = 0, copyText = null;
  function keep(sent) {
    if (!copies || !sent || sent.seq < copySeq) return;
    let out = [...saveFields(), ...leavingFields()];
    if (sectionConflict || unresolved()) out.push(['keep_left', '1']);
    else if (lost.length) out = out.filter(([name]) => name !== 'merge');
    const copy = { text: sent.content, fields: out };
    if (!fields.section && fields.hash && frameHash === fields.hash) copy.base = lastSaved.content;
    if (!copies.keep(copy)) return;
    copySeq = sent.seq;
    copyText = sent.content;
  }
  // The page has the copy's text: a save confirmed that was taken at or
  // after it or sent the same text (sent; none: the editor took the page's
  // text as its own). An earlier save's answer of another text leaves it.
  function settle(sent) {
    if (!copies || (sent && !(sent.seq >= copySeq) && sent.content !== copyText)) return;
    copies.clear();
  }

  // Copies of this page's text kept in this browser by editors of the
  // user's closed before their save was confirmed (js/editcopy.js; none
  // for a visitor): each posted again as the save on leaving it was, with
  // replay=1, first in the save queue, oldest first, before any save of
  // this editor's (Replay in docs/spec/editor.md). The server decides as
  // for any save on leaving; its answer alone brings the text into the
  // editor: a reload. A new page's editor takes only a new page's copies.
  // toReplay: those listed at opening not answered yet; loaded, the text
  // the editor opened with; reloadDue, a copy gone on an answer that
  // changed the page or kept a draft.
  const loaded = lastSaved;
  const loadedHeading = page.section ? page.section.heading : null;
  const fieldOf = (copy, name) => copy.fields.find(([n]) => n === name)?.[1];
  let toReplay = copies?.waiting && page.canSave
    ? copies.waiting().filter(c => !page.isNew || fieldOf(c, 'new') === '1')
    : [];
  let reloadDue = false;
  // True: no copy left to post again, this editor's own save may go;
  // false: one failed (told, and posted again by the backoff's auto-save),
  // or the editor is reloading.
  async function replay() {
    while (toReplay.length && !formSubmitting) {
      // As storage has it now: removed since (Sign out, another tab's
      // replay) or its user signed out from here, it isn't posted, so no
      // text of theirs goes out under whoever is signed in by then.
      const copy = copies.current(toReplay[0].key);
      if (!copy) { toReplay.shift(); continue; }
      // Of the editor's kind with the text loaded: the save it was kept
      // for had arrived. No request.
      if ((fieldOf(copy, 'section_heading') ?? null) === loadedHeading && copy.text === loaded.content) {
        copies.drop(copy.key);
        toReplay.shift();
        continue;
      }
      let got;
      try {
        got = await timed(SAVE_LIMIT, async signal => {
          const res = await transport.save(copies.data(copy), { keepalive: false, signal });
          const read = res.ok || res.redirected ? res : await readRefusal(res);
          return { res: read, ...(await copies.answer(copy, read)) };
        });
      } catch {
        got = { res: null, verdict: 'again' };
      }
      if (got.verdict === 'again') { failed(null, got.res); return false; }
      toReplay.shift();
      if (got.verdict !== 'gone') continue;
      copies.drop(copy.key);
      // Not removed (the storage refusing): no reload, which would post
      // it again and reload again.
      if (got.hash !== (page.hash || '') && !copies.current(copy.key)) reloadDue = true;
    }
    if (formSubmitting) return false;
    // Typed meanwhile: no reload; merge on save and Live changes bring the
    // text, a left draft is offered at the next opening. The save on
    // leaving stays on through the reload, so a key typed before the page
    // goes is saved.
    if (reloadDue && holds(loaded)) {
      reloadDue = false;
      ui.reload();
      return false;
    }
    reloadDue = false;
    return true;
  }

  // The field's text as a save sends it: marked, with the text it is sent
  // from (base: the one the hash is of; mergedInto reads it if the save's
  // answer is lost). Null: the field can't give its text (fail-closed:
  // nothing is sent, the dot stays).
  function sending() {
    const content = surface().getText();
    return content === null ? null : { ...mark(content), base: lastSaved.content };
  }

  // Whether page is the lost save l merged on the server with someone
  // else's change apart from it: l's changes from its base all in page as
  // sent, the others' touching none of them (theirsOnMine: taken out of
  // page, they leave the other's change alone, which put on l makes page).
  // Else not decided here: the banner.
  function mergedInto(l, page) {
    const theirs = theirsOnMine(l.content, l.base, page);
    return theirs !== null && theirs !== l.base && theirsOnMine(l.base, theirs, l.content) === page;
  }

  // A lost answer (the server wrote a save, the editor saw it fail): the
  // page's text now, from the poll's answer (json), is one this editor
  // sent in a failed save. Taken as that save's answer, its hash held, so
  // the next save is no clash with the editor's own text. Merged there
  // with another's change: taken as a merged answer is (the page put in,
  // or its other lines over the typing: takeWhileTyping, from the lost
  // text), else left to the banner; under an open composition, 'later'
  // (nothing put in: the next try takes it). True: taken.
  function tookLost(json) {
    if (typeof json?.content !== 'string' || typeof json.file_hash !== 'string') return false;
    const was = lost.find(l => l.content === json.content);
    if (was) {
      saved({ file_hash: json.file_hash, start_char: json.start_char, end_char: json.end_char }, was);
      return true;
    }
    const into = lost.findLast(l => mergedInto(l, json.content));
    if (!into) return false;
    if (surface().composing()) return 'later';
    if (holds(into)) {
      if (!ui.applyMerged(json.content, { marked: true })) return false;
      lastSaved = mark(json.content);
      settle();
      setHash(json.file_hash, json.start_char, json.end_char);
      ui.dot(false);
    } else if (!takeWhileTyping(into.content, json)) return false;
    confirmed();
    fields.leftBase = null;
    ui.fields({ leftBase: null });
    ui.mergeNote(json.by);
    return true;
  }
  // Before anything is sent while a save that failed may have been
  // written (lost): its answer may be lost, and a save from the old hash
  // would be merged with it (lines it added added again). The poll's
  // question asked (not queued: called in the queue), its answer to
  // tookLost: 'taken'; 'absent', none of them in the page (or nothing to
  // ask), so the old hash holds; 'later', a composition holds the take
  // back; 'failed', the question unanswered: nothing is sent from the old
  // hash. Not allowed (403: another user signed in since) is 'absent': the
  // save goes, refused by the same rule, and its refusal is told.
  async function askLost() {
    if (!lost.length || !page.canPoll || !fields.hash) return 'absent';
    const q = { hash: fields.hash };
    if (fields.section) q.h = fields.section.heading;
    let json;
    try {
      json = await timed(POLL_LIMIT, async signal => {
        const res = await transport.hash(q, { signal });
        if (res.status === 403) return {};
        return res.ok ? res.json() : null;
      });
    } catch {
      return 'failed';
    }
    if (!json) return 'failed';
    const took = tookLost(json);
    return took === true ? 'taken' : took || 'absent';
  }
  const settled = asked => asked === 'taken' || asked === 'absent';

  // Done's post (or a link's) answered: saved when it is sent on to the
  // page (savePage), a conflict when to the editor's ?conflict=1; anything
  // else failed, such as the login page a lost session is sent to or a
  // proxy's page, which isn't the page and is no save. A redirect to the
  // page is only answered once saved, whatever the page answers after it.
  function postAnswer(res) {
    if (!res.redirected) return 'failed';
    const at = new URL(res.url);
    if (at.pathname === page.viewPath) return 'saved';
    if (at.pathname === page.editPath && at.searchParams.get('conflict') === '1') return 'conflict';
    return 'failed';
  }

  // A 409's answer: what clashed (who, the lines with markers), or {}
  // when it says nothing readable (null, not JSON): a refused save all
  // the same, never one made.
  async function clashOf(res) {
    const body = await res.json().catch(() => null);
    return body && typeof body === 'object' ? body : {};
  }

  const restartTimer = () => {
    clock.clearTimeout(timer);
    timer = clock.setTimeout(autoSave, SAVE_AFTER);
  };

  // A change that clashes with yours: the banner, once; no auto-save
  // while it is up. info.left: changes the user left here in conflict
  // (the save on leaving the page was refused), offered with the same
  // choices. clash: the banner's info, whether Done raised it, its handle.
  // While it is up the field is read-only (the surface's setReadOnly, the
  // one shown after a swap too), so nothing is typed that a choice would
  // replace; writable again when it goes.
  // Up already: only the banner that couldn't read what clashed is put up
  // again, with what Done asked again could read.
  let clash = null;
  function conflict(fromDone, info = {}) {
    if (sectionConflict && !(fromDone && clash.info.unread && !info.unread)) return;
    if (sectionConflict) clash.banner.remove();
    sectionConflict = true;
    clock.clearTimeout(timer);
    clash = { info, fromDone, banner: null };
    surface().setReadOnly(true);
    showPlaces(null);
    clash.banner = ui.conflict(info);
  }
  function conflictGone() {
    clash.banner.remove();
    sectionConflict = false;
    surface().setReadOnly(false);
  }

  // Done, or a link followed, with the banner up: nothing is sent, as a
  // save would drop the changes left that the banner offers; it is
  // scrolled into view (true). But the one that couldn't read what
  // clashed asks for Done again.
  function bannerFirst() {
    if (!sectionConflict || clash.info.unread) return false;
    clash.banner.show();
    return true;
  }

  // The banner's choices one at a time (a second press while one's
  // request is out is that one), and Done waits for the one out (done).
  let choosing = null;
  const oneChoice = fn => () => {
    choosing ||= fn().finally(() => { choosing = null; });
    return choosing;
  };

  // Take a successful save's answer (json, postSave's body): the new hash
  // and section range, and what it wrote (sent: mark's, not what the field
  // holds by now).
  function saved(json, sent) {
    confirmed();
    settle(sent);
    fields.leftBase = null;
    ui.fields({ leftBase: null });
    if (json.merged) return takeMerged(json, sent);
    noteSavedHeading(sent.content);
    lastSaved = sent;
    if (holds(sent)) ui.dot(false);
    sent.surface.markSaved?.(sent.rev);
    setHash(json.file_hash, json.start_char, json.end_char);
  }

  // A save merged with someone else's change: the merged text goes into
  // the field if it still holds what was sent (the surface's applyText;
  // how it is undone is the surface's matter). Typed on meanwhile: theirs' lines go in
  // over the typing where they are other lines (takeWhileTyping); else the
  // field is left alone, and the next save goes from the text this one
  // sent, which the server merges again (or brings up the banner). A merge
  // that met nothing new (the text it shows already) is marked saved as
  // any save; one that put text in changed the revision, so isn't.
  // A composition open: nothing put in (takeWhileTyping); the poll after
  // it ends takes the page.
  function takeMerged(json, sent) {
    if (holds(sent) && !surface().composing() && ui.applyMerged(json.content, { marked: true })) {
      if (surface() === sent.surface) surface().markSaved?.(sent.rev);
      lastSaved = mark(json.content);
      settle();
      setHash(json.file_hash, json.start_char, json.end_char);
      ui.dot(false);
    } else if (holds(sent) || !takeWhileTyping(sent.content, json)) {
      lastSaved = sent;
      setHash(json.sent_hash, json.sent_start, json.sent_end);
      restartTimer();
    }
    ui.mergeNote(json.by);
  }

  // Typed since base, the text the page's hash is of as this editor knew
  // it (a save's sent text, the poll's last known): json's text, the page
  // (or section) now, made from base, goes into the field over the typing
  // where no run of it touches one of the typing (theirsOnMine), as a
  // merged text is put in (applyMerged: caret, selection and scroll kept,
  // the lines marked as the other's). The page's text and hash are noted
  // as saved, so the dot stays on while the field differs and the next
  // auto-save sends the field's text from that hash, an ordinary save;
  // that auto-save stays where the typing put it (applying: the take's
  // input restarts no timer). False: the field is left alone (the runs
  // touch, a composition is open, the text can't be read, or can't be
  // shown: not tried again by the poll for that hash).
  // A composition open (an IME, a dead key): a text put in under it would
  // commit, cancel or double what is composed; the next save, or the poll
  // after it ends, takes the change.
  let applying = false;
  function takeWhileTyping(base, json) {
    if (surface().composing()) return false;
    const mine = surface().getText();
    if (mine === null || typeof json.content !== 'string') return false;
    const text = theirsOnMine(base, json.content, mine);
    if (text === null) return false;
    applying = true;
    let put;
    try {
      put = ui.applyMerged(text, { marked: true });
    } finally {
      applying = false;
    }
    if (!put) { liveRefused = json.file_hash; return false; }
    lastSaved = { content: json.content, rev: null, surface: surface() };
    // The copy stays while typing of the user's is in the field beside
    // theirs: no save has that yet.
    if (text === json.content) settle();
    setHash(json.file_hash, json.start_char, json.end_char);
    return true;
  }

  function autoSave() {
    return queueSave(async () => {
      // Done (or a link) under way: its post carries the text, a retry set
      // meanwhile sends nothing. Copies left by earlier editors first.
      if (!page.canSave || formSubmitting || !(await replay())) return;
      if (sectionConflict || formSubmitting || unresolved()) return;
      handMerge = false;
      if (holds(lastSaved)) return;
      // A failed save that may have been written: the page asked first
      // (askLost); unanswered, tried again by the backoff; under a
      // composition, by the timer. Taken, it may be all there was to save.
      const asked = await askLost();
      // Unanswered (offline): the copy follows the text the retries are
      // for, the field's now, so it stays at most one try behind.
      if (asked === 'failed') { keep(sending()); failed(null, null); return; }
      if (asked === 'later') { restartTimer(); return; }
      if (holds(lastSaved)) return;
      const sent = sending();
      if (sent === null) return;
      if (sent.content === lastSaved.content) {
        lastSaved = sent;
        settle(sent);
        ui.dot(false);
        confirmed();
        return;
      }
      let got;
      try {
        got = await postSave([['content', sent.content], ...saveFields()], { keepalive: false });
      } catch (e) {
        failed(sent, e.res);
        return;
      }
      if (got.ok) saved(got.body, sent);
      else if (got.status === 409) conflict(false, await clashOf(got.res));
      else failed(sent, got.res);
    });
  }

  // Live changes: asked every POLL_EVERY while the tab is in front and used
  // (js/editor.js's whileUsed), whether the page changed since the text
  // this editor holds. Nothing typed since the last save: take the page
  // as it is now, as a merged save's text is taken (applyMerged, the
  // surface's applyText; the note); a section whose text is the same takes the
  // hash and range alone, no note; a text the editor can't show isn't
  // tried again for the same hash. Typed: the page's changes taken over
  // the typing where they are in other lines (takeWhileTyping, from the
  // text last saved), else nothing: the auto-save that comes merges.
  // The page's text one this editor sent in a failed save: that save's
  // answer, lost (tookLost). In the save queue, so it never crosses a
  // save, with a time limit (POLL_LIMIT), so a question that hangs holds
  // the polls after it back that long at most, and a save queued aborts
  // it (queueSave): its answer is dropped, whenever it comes, so none is
  // taken after a save it didn't see. One waiting in the queue is the next
  // one too, so questions don't pile up. Nothing is written. The
  // same question notes this editor as open, on its section (h), and its
  // answer names who else is editing: asked also while there is a
  // conflict, without the hash then, so nothing comes to take. With the
  // hash it says the caret's line (at, caretAt), and the answer's lines
  // are shown (showPlaces).
  let liveRefused = '';
  // The page going (pagehide): no question after it, which would note
  // this editor again; back from the back/forward cache, asked again.
  let leftEditor = false;
  let pollWaits = null;
  function takeLive() {
    if (pollWaits) return pollWaits;
    const run = queue(async () => {
      pollWaits = null;
      const held = page.hasHashField ? fields.hash : undefined;
      if (!held || formSubmitting || leftEditor) return;
      const taking = !sectionConflict && !handMerge;
      const q = taking ? { hash: held } : {};
      if (fields.section) q.h = fields.section.heading;
      const at = taking ? caretAt() : null;
      if (at !== null) q.at = at;
      let json;
      const ctl = new AbortController();
      polling = ctl;
      try {
        json = await timed(POLL_LIMIT, async signal => {
          const res = await transport.hash(q, { signal });
          // A server in trouble (5xx) is a failed question, as one that
          // threw: who is editing and where stays as last told. Only an
          // answer that refuses (4xx) says no one is to be shown.
          if (!res.ok && res.status >= 500) throw new Error('server');
          return res.ok ? res.json() : null;
        }, ctl);
      } catch { return; } finally { if (polling === ctl) polling = null; }
      if (!json) { ui.editing([]); showPlaces(null); return; }
      ui.editing(json.editing);
      if (taking) takeAnswer(json, held);
      // The banner may have come up while the question was out (Done's
      // conflict, outside the queue): nothing taken or shown under it.
      showPlaces(taking && !sectionConflict && !handMerge ? json : null);
    });
    pollWaits = run;
    return run;
  }

  // The poll's answer (json) to a question with the hash held: the page's
  // text taken, as takeLive says.
  function takeAnswer(json, held) {
    if (sectionConflict || handMerge || typeof json.content !== 'string' || json.file_hash === liveRefused) return;
    if (fields.hash !== held || tookLost(json)) return;
    if (!holds(lastSaved)) {
      if (json.content === lastSaved.content) setHash(json.file_hash, json.start_char, json.end_char);
      else if (takeWhileTyping(lastSaved.content, json)) ui.mergeNote(json.by);
      return;
    }
    if (json.content !== lastSaved.content) {
      // A composition open: taken by the poll after it ends.
      if (surface().composing()) return;
      if (!ui.applyMerged(json.content, { marked: true })) { liveRefused = json.file_hash; return; }
      ui.mergeNote(json.by);
      settle();
    }
    lastSaved = mark(json.content);
    setHash(json.file_hash, json.start_char, json.end_char);
    ui.dot(false);
  }

  // Whether lastSaved's text is the text of the hash held, the places'
  // frame: not under the banner, in Merge by hand, or after it until a
  // save (frameHash).
  const inFrame = () => frameHash === fields.hash && !sectionConflict && !handMerge;

  // The caret's place sent up (at): the line of the text of the hash
  // sent, the last saved, that the caret's line is at (lineThrough, not
  // exact: a line typed in at its place there); null: none (out of the
  // frame, a surface without a caret line or whose caretLine fails, a text
  // that can't be read).
  function caretAt() {
    if (!inFrame()) return null;
    let line;
    try {
      line = surface().caretLine?.();
    } catch {
      return null;
    }
    const text = surface().getText();
    if (!Number.isInteger(line) || typeof text !== 'string') return null;
    return lineThrough(text, lastSaved.content)(line);
  }

  // The places shown (placesDown), with the text they are lines of. An
  // answer's lines are shown where the editor holds its file_hash once it
  // has taken it; at another hash (its text not taken) they are of another
  // text, so who is given a line there keeps the place last shown,
  // followed through the typing and the changes taken since. Named without
  // a line, or no longer named: gone. null (a refused answer, the banner,
  // Merge by hand, leaving): none. A poll without an answer (it failed,
  // or a save aborted it) changes nothing.
  let places = { text: '', list: [] };
  function showPlaces(json) {
    const text = json && !leftEditor && inFrame() ? surface().getText() : null;
    let list = [];
    if (typeof text === 'string') {
      const editing = Array.isArray(json.editing) ? json.editing : [];
      if (fields.hash === json.file_hash) list = placesDown(lastSaved.content, text, editing);
      else {
        const lined = new Set(editing.filter(o => Number.isInteger(o?.line)).map(o => o.name));
        list = placesDown(places.text, text, places.list.filter(p => lined.has(p.name)));
      }
    }
    places = { text: text ?? '', list };
    putPlaces(list);
  }
  // A surface that fails to show them stops nothing else.
  function putPlaces(list) {
    try {
      surface().showPlaces?.(list);
    } catch (e) {
      console.error('the others\' places could not be shown', e);
    }
  }

  // After Done's conflict: what an auto-save is told (who, and the lines
  // with markers), for the banner; null if it saved after all (the file
  // changed back meanwhile): then Done goes again.
  // false: the text can't be written, or was refused (403): the Not
  // saved banner says so.
  // { unread: true }: the question failed (the banner says the page
  // couldn't be read, so what clashed isn't known: try again).
  // merge '1' (Merge by hand): a clean merge is saved too (null).
  async function conflictInfo(merge = '') {
    // Done couldn't merge: no merge now either. A failed save that may
    // have been written: the page asked first (askLost); taken, it may be
    // all there was to save; unanswered, nothing is sent.
    let sent;
    try {
      const got = await queueSave(async () => {
        const asked = await askLost();
        if (!settled(asked)) return null;
        if (asked === 'taken' && holds(lastSaved)) return { ok: true, body: null };
        sent = sending();
        if (sent === null) return null;
        return postSave([['content', sent.content], ...saveFields()].map(([k, v]) => (k === 'merge' ? [k, merge] : [k, v])),
          { keepalive: false });
      });
      if (sent === null) { tell(null); return false; }
      if (!got) return { unread: true };
      if (got.status === 409) return await clashOf(got.res);
      if (got.status === 403) { failed(sent, got.res); return false; }
      if (got.ok && !got.body) return null;
      if (got.ok) {
        saved(got.body, sent);
        return null;
      }
    } catch { /* ignore */ }
    return { unread: true };
  }

  // The page going (pagehide): its text saved if it changed (no git
  // commit), else only the poll's leaving=1, so others' editors stop
  // saying this one is open (a save on leaving says it too). Nothing once
  // Done (or a dialog, Reload theirs) is under way, but while Done's post
  // is out, not answered: it may never be.
  function leave() {
    leftEditor = true;
    showPlaces(null);
    if ((formSubmitting && !posting) || !page.canSave) return;
    const left = () => { if (page.canPoll) transport.leaving().catch(() => {}); };
    // Changes left here still offered: the server has them, and nothing
    // was typed; the page's text sent as left would be merged into them.
    if (sectionConflict && clash.info.left) { left(); return; }
    // The banner up, or markers left: nothing is written, but the text is
    // kept for the next visit (keep_left), as for a save refused on leaving.
    // So too after a failed save that may have been written: the page can't
    // be asked first (askLost), and a save from the old hash could add its
    // lines again.
    const inConflict = sectionConflict || unresolved() || lost.length > 0;
    if (!inConflict && holds(lastSaved)) { left(); return; }
    const sent = sending();
    if (sent === null || (!inConflict && sent.content === lastSaved.content)) { left(); return; }
    clock.clearTimeout(timer);
    keep(sent);
    const data = [['content', sent.content], ...saveFields(), ...leavingFields()];
    if (inConflict) {
      data.push(['keep_left', '1']);
      transport.save(data, { keepalive: true }).catch(() => {});
      return;
    }
    // Not a beacon: if the page comes back from the back/forward cache, this
    // answer still arrives and updates the hash, so the next save isn't
    // refused for the change this one made. keepalive outlives the page.
    // Failed: tried again as any failed save, which a page back from the
    // cache does (its timers run on); a closed tab's text is lost then.
    postSave(data, { keepalive: true })
      .then(async got => {
        if (got.ok) return saved(got.body, sent);
        if (got.status === 409) conflict(false, await clashOf(got.res));
        else failed(sent, got.res);
      })
      .catch(e => failed(sent, e.res));
  }

  // Whether leaving now leaves text not confirmed saved, so the browser
  // asks first (beforeunload; docs/spec/editor.md, Auto-save on navigate
  // away): anything typed since the last save that succeeded, a save
  // pending, in flight or failed, and a clash's or Merge by hand's text
  // (the left draft offered on opening, nothing typed, is the server's
  // already). Not once Done (a link, a dialog, Reload theirs) has settled
  // it and goes, but while its post is out, not answered.
  function unconfirmed() {
    if ((formSubmitting && !posting) || !page.canSave) return false;
    return !holds(lastSaved);
  }

  // The banner's three choices. Reload theirs: yours first into the
  // page's history (set_aside), then the page as it is now. A refusal
  // keeps the banner, with the refusal's words.
  async function reloadTheirs() {
    const { info, banner } = clash;
    const mine = info.left ? info.left.content : surface().getText();
    const data = [['content', mine], ['set_aside', '1'], ...leftBaseFields(), ...sectionFields('force_section')];
    try {
      const got = mine === null
        ? null
        : await queueSave(() => postSave(data, { keepalive: false }, body => typeof body?.set_aside === 'boolean'));
      if (!got?.ok) {
        await banner.say('setAside', got?.res);
        return;
      }
    } catch {
      // Not the save API's answer, or no answer: not set aside either.
      await banner.say('setAside', null);
      return;
    }
    formSubmitting = true;   // nothing more to save on the way out
    settle();
    ui.reload();
  }

  // Merge by hand (in markdown: the markers are lines of text). The
  // conflict of the text held now, not of the refused save's (typed on
  // since): asked again, and again if typed on meanwhile. Changes left
  // here: theirs is of the left text, given already. No clash now: saved
  // (merged), and a banner from Done goes on with it, as Keep mine does.
  // Not asked (a failure), or no merge to show: the banner stays and says so.
  async function mergeByHand() {
    const { info, fromDone, banner } = clash;
    if (!ui.toMarkdown('Merging by hand is done in the markdown editor.')) return;
    let made = info;
    while (!info.left) {
      const asked = mark(surface().getText());
      made = await conflictInfo('1');
      if (made === null) {
        conflictGone();
        if (fromDone) leaveWithDone();
        return;
      }
      if (!made?.conflict) {
        banner.say('unmerged');
        return;
      }
      if (holds(asked)) break;
    }
    conflictGone();
    handMerge = true;
    setHash(made.file_hash);
    frameHash = null;
    showPlaces(null);
    const s = surface();
    s.applyText(made.conflict);
    // Their side is in the text now: one undo must not take it out.
    s.resetUndo?.();
    s.placeCaret(0);
    const first = s.getText().search(conflictMarkers);
    if (first >= 0) s.placeCaret(first);
  }

  // Keep mine: overwrite, so what the page holds and was never in git is
  // committed first; a whole page has no section fields: a plain
  // overwrite. Changes left here: hers put back first, not marked as
  // another's.
  async function keepMine() {
    const { info, fromDone, banner } = clash;
    if (info.left) {
      surface().setReadOnly(false);
      const put = ui.applyMerged(info.left.content);
      surface().setReadOnly(true);
      if (!put) return;
      // Hers put back is no step of mine to undo, nor what I had before.
      surface().resetUndo?.();
    }
    const content = surface().getText();
    if (content === null) { tell(null); return; }
    const sent = mark(content);
    const data = [['content', content], ['overwrite', '1'], ...leftBaseFields(), ...sectionFields('force_section')];
    try {
      const got = await queueSave(() => postSave(data, { keepalive: false }));
      if (got.ok) {
        conflictGone();
        saved(got.body, sent);
        if (fromDone) leaveWithDone();
      } else if (got.status === 409) {
        banner.say('sectionGone');
      } else {
        tell(got.res);
      }
    } catch (e) {
      // Not the save API's answer, or no answer: not saved, the banner stays.
      tell(e.res, !e.res);
    }
  }

  // A banner from Done gone by a choice that saved: Done goes on, the form
  // posted natively (nothing more saved on the way out).
  function leaveWithDone() {
    formSubmitting = true;
    ui.submitChecked();
  }

  // Done (and Ctrl+S), past the submit listener's checks: a hand merge
  // ends, no auto-save comes. With a hash held, the form is posted here,
  // after any save in flight, so it carries the new hash, with the text
  // read then (none if it can't be written); a conflict asks what clashed
  // for the banner; a refusal says so and stays. Answers that promise, or
  // null: no hash (a new page), the form posts itself. A banner's choice
  // out: Done waits for it, and goes on only if the choice didn't (Keep
  // mine or Merge by hand from Done's banner, Reload theirs), so a page is
  // never posted twice.
  function done() {
    if (choosing) {
      return choosing.then(() => {
        if (!formSubmitting && done() === null) ui.submitChecked();
      });
    }
    if (bannerFirst()) return Promise.resolve();
    handMerge = false;
    clock.clearTimeout(timer);
    if (page.isNew && page.hasHashField && !fields.hash && page.canSave) return saveNewFirst();
    formSubmitting = true;
    if (!(page.hasHashField && fields.hash)) return null;
    return postForm().then(({ res, got, sent, unreachable }) => {
      if (got === 'saved') { settle(sent); ui.go(res.url); return; }
      formSubmitting = false;
      if (got === 'conflict') {
        conflictInfo().then(info => {
          if (info) conflict(true, info);
          else if (info === null) ui.resubmit();
        });
      } else {
        // Not written or not committed (a git that fails keeps the text
        // as the user's draft), not the save's answer, or none (in
        // time): said here, the text left as it is and tried again.
        failed(sent, res, unreachable);
      }
    });
  }

  // A new page's Done before any save gave it a hash: its text saved
  // first by the auto-save, so a refusal (another user signed in, 403) is
  // a failed save like any (told, the copy kept, the editor staying), not
  // a native post landing on the refusal's page. Saved (a hash), Done
  // goes on as with one; the text as loaded, nothing to save, the form
  // posts itself; failed or a conflict, the editor stays.
  async function saveNewFirst() {
    await autoSave();
    if (fields.hash) return done();
    if (holds(lastSaved) && !told && !sectionConflict) {
      formSubmitting = true;
      ui.submitChecked();
    }
  }

  // Done's post or a link's, in the queue, with the text read at its turn
  // (none if it can't be written) and the time limit. Answers { res, got,
  // sent }: got postAnswer's word, res null when nothing was sent or no
  // answer came (in time), sent the text's mark. While it is out the
  // field is read-only, so nothing is typed that the post doesn't carry;
  // writable again unless it saved (the page goes).
  async function postForm() {
    posting = true;
    surface().setReadOnly(true);
    let sent = null;
    let res = null;
    let unasked = false;
    try {
      res = await queueSave(async () => {
        // A failed save that may have been written: the page asked first.
        if (!settled(await askLost())) { unasked = true; return null; }
        sent = sending();
        if (sent === null) return null;
        return timed(SAVE_LIMIT, async signal => {
          const got = await transport.post(sent.content, { signal });
          return got.redirected ? got : readRefusal(got);
        });
      });
    } catch { /* no answer: failed */ }
    posting = false;
    const got = res ? postAnswer(res) : 'failed';
    if (got !== 'saved') surface().setReadOnly(sectionConflict);
    return { res, got, sent, unreachable: (!!sent || unasked) && !res };
  }

  // A wikilink followed (Enter on it), after saving as Done does; left
  // only once saved: a save refused or failed stays (the banner, or the
  // conflict's).
  async function follow(href) {
    if (bannerFirst()) return;
    formSubmitting = true;
    clock.clearTimeout(timer);
    const { res, got, sent, unreachable } = await postForm();
    if (got === 'saved') { settle(sent); ui.go(href); return; }
    formSubmitting = false;
    if (got === 'conflict') conflictInfo().then(info => { if (info) conflict(true, info); else if (info === null) ui.go(href); });
    else failed(sent, res, unreachable);
  }

  if (toReplay.length) queueSave(replay);

  return {
    mark,
    holds,
    // Whether the editor holds what was saved last.
    saved: () => holds(lastSaved),
    unconfirmed,
    unresolved,
    // A key typed (any change of the text): the dot on, the save
    // SAVE_AFTER after the last change.
    typed() {
      ui.dot(true);
      if (!applying) restartTimer();
    },
    autoSave,
    poll: takeLive,
    // Back from the back/forward cache: asked again.
    shown(persisted) {
      if (persisted && page.canPoll) { leftEditor = false; takeLive(); }
    },
    leave,
    done,
    follow,
    reloadTheirs: oneChoice(reloadTheirs),
    mergeByHand: oneChoice(mergeByHand),
    keepMine: oneChoice(keepMine),
    // Changes the user left here in conflict, offered on opening: the
    // banner, as for a conflict.
    leftDraft: info => conflict(false, info),
    // The other surface shown (kept: whether the editor held the save
    // before): what was saved is marked on it.
    swapped(kept) {
      if (kept) lastSaved = mark(lastSaved.content);
      surface().setReadOnly(sectionConflict || posting);
      // The places shown go along, into the text the surface shown holds.
      const text = surface().getText();
      if (typeof text !== 'string') return;
      places = { text, list: placesDown(places.text, text, places.list) };
      putPlaces(places.list);
    },
    cancelTimer: () => clock.clearTimeout(timer),
    leaving(on) { formSubmitting = on; },
    isLeaving: () => formSubmitting,
  };
}
