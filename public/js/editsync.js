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
//   for 'setAside', 'unmerged' or 'sectionGone', remove() takes it away),
//   toMarkdown(why) → bool, reload(), go(url),
//   resubmit() (Done again, through its submit listener), submitChecked()
//   (the form posted natively); saveFailed(res, why) the Not saved notice
//   (res: the answer, or null; why 'signedOut': the session has ended),
//   saveFailedGone() takes it away;
// - page: what the editor opened with (hash, hasHashField, isNew, leftBase
//   and linkFields as pairs, section: null or {start, end, idx, heading},
//   canSave, canPoll, editPath and viewPath: the editor's and the page's
//   paths, which Done's post is sent on to).
//
// Its one import, the line diff, is import-free too, so a test runs it in
// Node (tests/test_editsync.py).

import { changedLineRuns } from './linediff.js';

// Git's conflict markers, at the start of a line.
export const conflictMarkers = /^(<{7} |={7}$|>{7} )/m;

// How long a request may be out (Saves run one at a time): a save, Done's
// post or a link's 30 s, the poll's question 10 s; past it the request is
// aborted and failed, and an answer that comes later is dropped. A save
// doesn't wait for a poll's question out: that is aborted (takeLive).
const SAVE_LIMIT = 30000;
const POLL_LIMIT = 10000;

// A save that failed and may succeed when tried again: after 2 s, then
// twice as long each time, at most 30 s.
const retryDelay = failures => Math.min(2000 * 2 ** failures, 30000);

// A refusal no try again can change (a bad request, not allowed, no such
// page, too large): told, not tried again.
const refusedForGood = status => [400, 403, 404, 413].includes(status);

// An answer sent on to the login page: the session has ended.
const signedOut = res => !!res?.redirected && new URL(res.url).pathname === '/login';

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

// ── Where the others are ─────────────────────────────────────────────────────
// A place is a 0-based line of the text both editors hold, the text of
// the hash (docs/spec/editor.md, Who else is editing).

// lineThrough(old, text): where a line of old is in text, by the line
// diff: a line kept, its line; one in a run of changed lines, the line at
// its place in the run's new lines, the last one if they are fewer; one
// taken out, where it was, kept inside text's lines. A line old hasn't:
// null.
function lineThrough(old, text) {
  const runs = changedLineRuns(old, text), n = old.split('\n').length, m = text.split('\n').length;
  return line => {
    if (!Number.isInteger(line) || line < 0 || line >= n) return null;
    let shift = 0;
    for (const r of runs) {
      if (line < r.oldFrom) break;
      if (line < r.oldTo) return r.to > r.from ? r.from + Math.min(line - r.oldFrom, r.to - r.from - 1) : Math.min(r.from, m - 1);
      shift = r.to - r.oldTo;
    }
    return line + shift;
  };
}

// placeUp: the line of base (the text of the hash held) that line of
// text, the editor's, is at; lines typed in map to their place in base,
// so the typist's place stays while they type. null: none.
export function placeUp(base, text, line) {
  return lineThrough(text, base)(line);
}

// Places in order: by line, then by name.
const byPlace = (a, b) => a.line - b.line || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0);

// placesDown: places ({name, line}, line one of base's) as lines of text,
// sorted by line and name; one with no line, or past base's end, dropped.
export function placesDown(base, text, places) {
  const told = places.filter(p => typeof p?.name === 'string' && Number.isInteger(p.line));
  if (!told.length) return [];
  const down = lineThrough(base, text);
  return told.map(p => ({ name: p.name, line: down(p.line) }))
    .filter(p => p.line !== null)
    .sort(byPlace);
}

export function editSync({ surface, clock, transport, ui, page }) {
  const fields = {
    hash: page.hash || '',
    leftBase: page.leftBase || null,
    section: page.section ? { ...page.section } : null,
  };
  let timer = null;
  // What was saved last: its text, and the surface and revision it was
  // taken at (mark), so that whether the editor still holds it is a
  // comparison of two numbers (holds), not a serialisation of the page.
  const mark = content => ({ content, rev: surface().revision(), surface: surface() });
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
    // A page from a missing link, made in its space: the save that makes it
    // points that link here (the server's pointMadeLink).
    out.push(...(page.linkFields || []));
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
  // API's): told once for each reason in a row; tried again with a backoff while the editor holds
  // unsaved text (autoSave sends nothing once it holds what was saved),
  // unless refused for good. A refusal wrote nothing; anything else may
  // have.
  function failed(sent, res) {
    if (told !== toldOf(res, !res)) tell(res, !res);
    if (res && refusedForGood(res.status)) return;
    noteLost(sent, res);
    clock.clearTimeout(timer);
    timer = clock.setTimeout(autoSave, retryDelay(failures++));
  }

  // A save of sent (a mark) that failed with res, noted unless nothing
  // was written for sure (nothing sent, refused, the login page's).
  function noteLost(sent, res) {
    if (!sent || signedOut(res) || (res && refusedForGood(res.status))) return;
    lost = [...lost.filter(l => l.content !== sent.content), sent].slice(-10);
  }

  // A lost answer (the server wrote a save, the editor saw it fail): the
  // page's text now, from the poll's answer (json), is one this editor
  // sent in a failed save. Taken as that save's answer, its hash held, so
  // the next save is no clash with the editor's own text. True: taken.
  function tookLost(json) {
    const was = typeof json?.content === 'string' && lost.find(l => l.content === json.content);
    if (!was || typeof json.file_hash !== 'string') return false;
    saved({ file_hash: json.file_hash, start_char: json.start_char, end_char: json.end_char }, was);
    return true;
  }
  // Before a clash is shown after a failed save: the poll's question asked
  // (not queued: called in the queue), its answer to tookLost.
  async function askLost() {
    if (!lost.length || !page.canPoll || !fields.hash) return false;
    const q = { hash: fields.hash };
    if (fields.section) q.h = fields.section.heading;
    try {
      const json = await timed(POLL_LIMIT, async signal => {
        const res = await transport.hash(q, { signal });
        return res.ok ? res.json() : null;
      });
      return tookLost(json);
    } catch {
      return false;
    }
  }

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
    timer = clock.setTimeout(autoSave, 2000);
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
    clash.banner = ui.conflict(info);
  }
  function conflictGone() {
    clash.banner.remove();
    sectionConflict = false;
    surface().setReadOnly(false);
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
  function takeMerged(json, sent) {
    if (holds(sent) && ui.applyMerged(json.content, { marked: true })) {
      if (surface() === sent.surface) surface().markSaved?.(sent.rev);
      lastSaved = mark(json.content);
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
    setHash(json.file_hash, json.start_char, json.end_char);
    return true;
  }

  function autoSave() {
    return queueSave(async () => {
      // Done (or a link) under way: its post carries the text, a retry set
      // meanwhile sends nothing.
      if (!page.canSave || sectionConflict || formSubmitting || unresolved()) return;
      handMerge = false;
      if (holds(lastSaved)) return;
      // Fail-closed: a text that can't be written is not saved, the dot stays.
      const content = surface().getText();
      if (content === null) return;
      const sent = mark(content);
      if (content === lastSaved.content) {
        lastSaved = sent;
        ui.dot(false);
        confirmed();
        return;
      }
      // A clash after a failed save may be with that save's own text,
      // written: then sent again from its hash (askLost), unless that was
      // all there was to save.
      const post = () => postSave([['content', content], ...saveFields()], { keepalive: false });
      let got;
      try {
        got = await post();
        if (got.status === 409 && await askLost()) {
          if (holds(lastSaved)) return;
          got = await post();
        }
      } catch (e) {
        failed(sent, e.res);
        return;
      }
      if (got.ok) saved(got.body, sent);
      else if (got.status === 409) conflict(false, await clashOf(got.res));
      else failed(sent, got.res);
    });
  }

  // Live changes: asked every 5 s while the tab is in front and used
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
      if (!ui.applyMerged(json.content, { marked: true })) { liveRefused = json.file_hash; return; }
      ui.mergeNote(json.by);
    }
    lastSaved = mark(json.content);
    setHash(json.file_hash, json.start_char, json.end_char);
    ui.dot(false);
  }

  // The caret's place sent up (at): its line in the text of the hash
  // sent, the last saved; null: none (a surface without a caret line, a
  // text that can't be read).
  function caretAt() {
    const line = surface().caretLine?.();
    const text = surface().getText();
    if (!Number.isInteger(line) || typeof text !== 'string') return null;
    return placeUp(lastSaved.content, text, line);
  }

  // The places shown, as lines of the text they were shown in, so the next
  // answer can keep them: a person keeps their last place, followed
  // through the typing and the changes taken since, until an answer gives
  // a new one or names them no longer. An answer's lines are shown only
  // where the editor holds its file_hash after taking it (else they are of
  // another text); null (no answer, the banner, leaving): none.
  let places = { text: '', list: [] };
  function showPlaces(json) {
    const text = json ? surface().getText() : null;
    let list = [];
    if (typeof text === 'string') {
      const editing = Array.isArray(json.editing) ? json.editing : [];
      const told = fields.hash === json.file_hash ? placesDown(lastSaved.content, text, editing) : [];
      const names = new Set(editing.map(o => o?.name));
      const keep = places.list.filter(p => names.has(p.name) && !told.some(t => t.name === p.name));
      list = [...told, ...placesDown(places.text, text, keep)]
        .sort(byPlace);
    }
    places = { text: text ?? '', list };
    surface().showPlaces?.(list);
  }

  // After Done's conflict: what an auto-save is told (who, and the lines
  // with markers), for the banner; null if it saved after all (the file
  // changed back meanwhile): then Done goes again.
  // false: the text can't be written (the Not saved banner says so).
  // { unread: true }: the question failed (the banner says the page
  // couldn't be read, so what clashed isn't known: try again).
  // merge '1' (Merge by hand): a clean merge is saved too (null).
  async function conflictInfo(merge = '') {
    const content = surface().getText();
    if (content === null) { tell(null); return false; }
    const sent = mark(content);
    // Done couldn't merge: no merge now either. A clash with the editor's
    // own failed save (askLost): asked again from its hash.
    const post = () => postSave([['content', content], ...saveFields()].map(([k, v]) => (k === 'merge' ? [k, merge] : [k, v])),
      { keepalive: false });
    try {
      const got = await queueSave(async () => {
        const first = await post();
        if (first.status !== 409 || !await askLost()) return first;
        return holds(lastSaved) ? { ok: true, body: null } : post();
      });
      if (got.status === 409) return await clashOf(got.res);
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
    // The banner up, or markers left: nothing is written, but the text is
    // kept for the next visit (keep_left), as for a save refused on leaving.
    const inConflict = sectionConflict || unresolved();
    const left = () => { if (page.canPoll) transport.leaving().catch(() => {}); };
    if (!inConflict && holds(lastSaved)) { left(); return; }
    const content = surface().getText();
    if (content === null || (!inConflict && content === lastSaved.content)) { left(); return; }
    clock.clearTimeout(timer);
    const sent = mark(content);
    const data = [['content', content], ...saveFields(), ...leavingFields()];
    if (inConflict) {
      data.push(['keep_left', '1']);
      transport.save(data, { keepalive: true }).catch(() => {});
      return;
    }
    // Not a beacon: if the page comes back from the back/forward cache, this
    // answer still arrives and updates the hash, so the next save isn't
    // refused for the change this one made. keepalive outlives the page.
    postSave(data, { keepalive: true })
      .then(async got => {
        if (got.ok) return saved(got.body, sent);
        if (got.status === 409) conflict(false, await clashOf(got.res));
      })
      .catch(() => {});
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
    handMerge = false;
    clock.clearTimeout(timer);
    formSubmitting = true;
    if (!(page.hasHashField && fields.hash)) return null;
    return postForm().then(({ res, got, unreachable }) => {
      if (got === 'saved') { ui.go(res.url); return; }
      formSubmitting = false;
      if (got === 'conflict') {
        conflictInfo().then(info => {
          if (info) conflict(true, info);
          else if (info === null) ui.resubmit();
        });
      } else {
        // Not written or not committed (a git that fails keeps the text
        // as the user's draft), not the save's answer, or none (in
        // time): said here, the text left as it is.
        tell(res, unreachable);
      }
    });
  }

  // Done's post or a link's, in the queue, with the text read at its turn
  // (none if it can't be written) and the time limit. Answers { res, got }:
  // got postAnswer's word, res null when nothing was sent or no answer
  // came (in time). A failure that may have written (all but a refusal
  // and the login page) notes its text as a save whose answer was lost.
  async function postForm() {
    posting = true;
    let sent = null;
    let res = null;
    try {
      res = await queueSave(() => {
        const text = surface().getText();
        if (text === null) return null;
        sent = mark(text);
        return timed(SAVE_LIMIT, async signal => {
          const got = await transport.post(text, { signal });
          return got.redirected ? got : readRefusal(got);
        });
      });
    } catch { /* no answer: failed */ }
    posting = false;
    const got = res ? postAnswer(res) : 'failed';
    if (got === 'failed') noteLost(sent, res);
    return { res, got, unreachable: !!sent && !res };
  }

  // A wikilink followed (Enter on it), after saving as Done does; left
  // only once saved: a save refused or failed stays (the banner, or the
  // conflict's).
  async function follow(href) {
    formSubmitting = true;
    clock.clearTimeout(timer);
    const { res, got, unreachable } = await postForm();
    if (got === 'saved') { ui.go(href); return; }
    formSubmitting = false;
    if (got === 'conflict') conflictInfo().then(info => { if (info) conflict(true, info); else if (info === null) ui.go(href); });
    else tell(res, unreachable);
  }

  return {
    mark,
    holds,
    // Whether the editor holds what was saved last.
    saved: () => holds(lastSaved),
    unresolved,
    // A key typed (any change of the text): the dot on, the save 2 s
    // after the last change.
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
      surface().setReadOnly(sectionConflict);
      // The places shown go along, into the text the surface shown holds.
      const text = surface().getText();
      if (typeof text !== 'string') return;
      places = { text, list: placesDown(places.text, text, places.list) };
      surface().showPlaces?.(places.list);
    },
    cancelTimer: () => clock.clearTimeout(timer),
    leaving(on) { formSubmitting = on; },
    isLeaving: () => formSubmitting,
  };
}
