"""The page editor's save, poll and merge decisions (public/js/editsync.js).

The module is import-free and DOM-free, so these tests run it in Node
with a fake surface, clock, transport and UI, and check the ordering rules
of Several editors in docs/spec/editor.md: what a key does, when an
auto-save sends nothing, how a plain and a merged answer are taken, when a
poll takes the page, what a failed request leaves, the save on leaving and
Done's conflict question. They skip without Node.
"""

import json
import shutil
import subprocess
import tempfile
from pathlib import Path

import pytest

SYNC = Path(__file__).resolve().parent.parent / "public" / "js" / "editsync.js"

pytestmark = pytest.mark.skipif(shutil.which("node") is None,
                                reason="node not installed")

# editsync.js as an .mjs file: an older Node only loads a file as an ES
# module by that extension (there is no package.json to say so); its one
# import, linediff.js, beside it as one too.
SYNC_MJS = Path(tempfile.mkdtemp(prefix="editsync_")) / "editsync.mjs"
SYNC_MJS.write_text(SYNC.read_text(encoding="utf-8").replace("'./linediff.js'", "'./linediff.mjs'"),
                    encoding="utf-8")
(SYNC_MJS.parent / "linediff.mjs").write_text((SYNC.parent / "linediff.js").read_text(encoding="utf-8"),
                                              encoding="utf-8")
# The copies of unsaved text (editcopy.js, its imports pagewrite.js, which is
# import-free, and unsaved.js, which takes pagewrite.js too), and the fake storage they are kept in here
# (tests/sim/fakes.mjs).
COPY_MJS = SYNC_MJS.parent / "editcopy.mjs"
for name in ("editcopy", "unsaved"):
    (SYNC_MJS.parent / f"{name}.mjs").write_text((SYNC.parent / f"{name}.js").read_text(encoding="utf-8")
        .replace("'./pagewrite.js'", "'./pagewrite.mjs'").replace("'./unsaved.js'", "'./unsaved.mjs'"), encoding="utf-8")
(SYNC_MJS.parent / "pagewrite.mjs").write_text((SYNC.parent / "pagewrite.js").read_text(encoding="utf-8"),
                                               encoding="utf-8")
FAKES_MJS = Path(__file__).resolve().parent / "sim" / "fakes.mjs"

# The fakes. editsyncEditor(opts) makes one editor: `s` the sync, `surf`
# the surface (comp: a composition open; ro: read-only, setReadOnly's, and
# whether it was at each applyText in roAtApply; type() as a key does: a new revision, then typed();
# applyText as the visual surface's, and the focused markdown one's, does:
# a new revision and the input, so typed() too (focused false: the markdown
# one's out of focus, which sets the text alone); markSaved as the visual
# one's, its revisions in `marked`; the places shown on it in `shown`), `clock`
# its timers (fire() runs the ones due, fire(ms) those set for ms), `sent` the requests made, `answer`
# what the next requests get (an answer, 'throw', or a promise the test
# resolves), `ui` what
# was shown (hash: the hash the next save sends; the
# banner's words in `said`, scrolled to in `shown`, its removal in `removed`; where the page went in
# `went`; the Not saved notice in `failed`, its removals in `gone`).
# settle() lets the queue's promises run.
# editsyncHandMerge(e, text) puts the editor into Merge by hand with text
# (changes left here offered, so nothing is asked), as a user would.
EDITSYNC_FAKES = r"""
const settle = () => new Promise(r => setImmediate(r));
const answer = (status, body, type = 'application/json', { redirected = false, url = '' } = {}) => ({
  ok: status >= 200 && status < 300, status, redirected, url,
  headers: { get: k => (k.toLowerCase() === 'content-type' ? type : null) },
  json: async () => body, text: async () => (typeof body === 'string' ? body : JSON.stringify(body)),
});
function later() {
  let resolve;
  const promise = new Promise(r => { resolve = r; });
  return { promise, resolve };
}
function editsyncEditor({ text = '# A\n\nalice\n', hash = 'h1', section = null, isNew = false,
                         leftBase = null, canSave = true, canPoll = true, copies = null } = {}) {
  const fields = { hash, leftBase, section: section && { ...section } };
  const ui = { dot: null, notes: [], editing: null, conflicts: [], failed: [], refuse: false, get hash() { return fields.hash; },
               said: [], shown: 0, removed: 0, went: [], markdown: true, tries: 0, gone: 0 };
  const makeSurface = text => ({
    text, rev: 0, marked: [], comp: false, ro: false, roAtApply: [],
    setReadOnly(b) { this.ro = b; },
    getText() { return this.text; },
    composing() { return this.comp; },
    revision() { return this.rev; },
    focused: true,
    applyText(t) { this.roAtApply.push(this.ro); this.text = t; if (this.focused) { this.rev++; s.typed(); } },
    markSaved(rev) { this.marked.push(rev); },
    type(t) { this.text = t; this.rev++; s.typed(); },
    placeCaret(at) { this.caret = at; },
    showPlaces(list) { (this.shown ||= []).push(list); },
  });
  const surf = makeSurface(text);
  let live = surf;
  // The other editor shown, as swapTo does: its text the live one's.
  const swap = () => {
    const kept = s.saved();
    live = makeSurface(live.text);
    s.swapped(kept);
    return live;
  };
  const timers = new Map();
  let ids = 0;
  const clock = {
    setTimeout(fn, ms) { timers.set(++ids, { fn, ms }); return ids; },
    clearTimeout(id) { timers.delete(id); },
    pending: () => [...timers.values()].map(t => t.ms),
    fire(ms) {
      const due = [...timers].filter(([, t]) => ms === undefined || t.ms === ms);
      due.forEach(([id]) => timers.delete(id));
      due.forEach(([, t]) => t.fn());
    },
  };
  const sent = [];
  const answers = [];
  const next = () => {
    const a = answers.shift();
    if (a === 'throw') return Promise.reject(new TypeError('Failed to fetch'));
    if (a === undefined) return new Promise(() => {});
    return Promise.resolve(a);
  };
  const transport = {
    save(fields, { keepalive }) { sent.push({ save: fields, keepalive }); return next(); },
    hash(query) { sent.push({ hash: query }); return next(); },
    leaving() { sent.push({ leaving: true }); return Promise.resolve(answer(204, null)); },
  };
  const s = editSync({
    surface: () => live, clock, transport, copies,
    ui: {
      dot: v => { ui.dot = v; },
      mergeNote: by => ui.notes.push(by),
      editing: others => { ui.editing = others; },
      applyMerged: t => { ui.tries++; if (ui.refuse) return false; live.applyText(t); return true; },
      conflict: info => {
        ui.conflicts.push(info);
        return { say: async (what, res) => { ui.said.push(res ? [what, res.status] : what); }, show: () => { ui.shown++; },
                 remove: () => { ui.removed++; } };
      },
      saveFailed: (res, why) => ui.failed.push(why ? [res && res.status, why] : res && res.status),
      saveFailedGone: () => { ui.gone++; },
      toMarkdown: () => ui.markdown,
      reload: () => ui.went.push('reload'),
      go: url => ui.went.push(url),
    },
    page: { hasHashField: true, isNew, canSave, canPoll, viewPath: '/page/main/p', fields },
  });
  return { s, fields, surf, swap, clock, sent, answers, ui };
}
// The page as it was opened, the answer to the question a save asks
// first after a failed one (none of the failed saves' texts in it).
const editsyncUnchanged = (content = '# A\n\nalice\n') => answer(200, { file_hash: 'h1', content, by: '' });
// Done's save (or a link's) taken and committed.
const editsyncDone = () => answer(200, { file_hash: 'h2', done: true });
// The hash e's last save (Done's) was sent with.
const editsyncHashSent = e => Object.fromEntries(e.sent.at(-1).save).file_hash;
// An editor whose unsaved text is kept (editcopy.js) in a fake storage
// (throws: the calls that throw), as user, at the clock's ms (now): e.storage
// the storage, e.store the store, e.copies() what is kept, each as
// {text, base, fields} with the fields as an object.
// left: copies kept by editors before this one ({id, at, text, base?,
// fields as pairs}, at 900 by default), put in before it opens; e.left()
// the ids of those still kept.
function copyEditor(opts = {}, { user = 'alice', throws = null, now = () => 1000, left = [] } = {}) {
  const storage = fakeStorage({ throws });
  for (const c of left) storage.items.set(`zone-copy|${user}|p|${c.id}`, JSON.stringify({ v: 1, at: 900, ...c }));
  const store = copyStore({ storage: () => storage, user, now });
  const e = editsyncEditor({ ...opts, copies: store.editor('p') });
  e.storage = storage;
  e.store = store;
  e.copies = () => [...storage.items.values()].map(v => {
    const c = JSON.parse(v);
    return { text: c.text, base: c.base ?? null, fields: Object.fromEntries(c.fields) };
  });
  e.left = () => [...storage.items.keys()].map(k => k.split('|')[3]).filter(id => left.some(c => c.id === id));
  return e;
}
async function editsyncHandMerge(e, text) {
  e.s.leftDraft({ left: { content: 'left', at: 'then' }, conflict: text });
  await e.s.mergeByHand();
}
"""


def editsync_run(body: str, module: Path = SYNC_MJS) -> object:
    """Run `body` (async statements ending in `return …`) with the fakes in
    scope, and return its result as JSON; `module` another copy of
    editsync.mjs beside SYNC_MJS to run it with."""
    script = (
        f"import {{ editSync, SAVE_AFTER, POLL_EVERY }} from {json.dumps(module.as_uri())};"
        f"import {{ copyStore, signOut, COPY_CHARS, COPY_DAYS }} from {json.dumps(COPY_MJS.as_uri())};"
        f"const COPY_URI = {json.dumps(COPY_MJS.as_uri())};"
        f"import {{ fakeStorage }} from {json.dumps(FAKES_MJS.as_uri())};"
        + EDITSYNC_FAKES
        + "const out = await (async () => {" + body + "})();"
        "process.stdout.write(JSON.stringify(out === undefined ? null : out));"
    )
    out = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True)
    assert out.returncode == 0, out.stderr
    return json.loads(out.stdout)


def test_a_key_turns_the_dot_on_and_restarts_the_timer():
    """R2: a key sets the dot and one 2 s timer; nothing is sent."""
    got = editsync_run("""
      const e = editsyncEditor();
      e.surf.type('# A\\n\\nalice b\\n');
      e.surf.type('# A\\n\\nalice bo\\n');
      await settle();
      return { dot: e.ui.dot, timers: e.clock.pending(), sent: e.sent };
    """)
    assert got == {"dot": True, "timers": [2000], "sent": []}


def test_the_save_follows_the_last_key_and_a_retry_keeps_its_own_steps():
    """Several editors: the auto-save goes 2 s after the last key
    (SAVE_AFTER), the poll every 2 s (POLL_EVERY, which js/editor.js's
    whileUsed is given). A failed save is tried again after its own steps
    (RETRY_FIRST: 2 s, then 4 s), and a key during them sends the text
    SAVE_AFTER after itself. Both start at 2 s, so the same run on a copy
    with SAVE_AFTER at 0.5 s tells them apart: the retry's steps stay."""
    run = """
      const e = editsyncEditor();
      e.surf.type('# A\\n\\nalice b\\n');
      const keyed = e.clock.pending();
      e.answers.push('throw', 'throw');
      e.clock.fire(SAVE_AFTER);
      await settle(); await settle();
      const retry = e.clock.pending();
      e.clock.fire(retry[0]);
      await settle(); await settle();
      const second = e.clock.pending();
      e.surf.type('# A\\n\\nalice bo\\n');
      return { constants: [SAVE_AFTER, POLL_EVERY], keyed, sent: e.sent.length, retry, second,
               typed: e.clock.pending() };
    """
    assert editsync_run(run) == {"constants": [2000, 2000], "keyed": [2000], "sent": 2, "retry": [2000],
                                 "second": [4000], "typed": [2000]}
    text = SYNC_MJS.read_text(encoding="utf-8")
    assert text.count("export const SAVE_AFTER = 2000;") == 1
    quicker = SYNC_MJS.parent / "editsync-save500.mjs"
    quicker.write_text(text.replace("export const SAVE_AFTER = 2000;", "export const SAVE_AFTER = 500;"),
                       encoding="utf-8")
    assert editsync_run(run, quicker) == {"constants": [500, 2000], "keyed": [500], "sent": 2, "retry": [2000],
                                          "second": [4000], "typed": [500]}
    editor = (SYNC.parent / "editor.js").read_text(encoding="utf-8")
    assert "whileUsed(sync.poll, POLL_EVERY)" in editor


def test_an_auto_save_sends_nothing_when_there_is_nothing_to_send():
    """R3: no save URL, the banner up, markers left, nothing typed since
    the last save, a text that can't be written: nothing sent; the same
    text typed back: marked saved, the dot off. A hand merge with no
    markers left ends even when there is nothing to send."""
    got = editsync_run("""
      const out = {};
      const run = async (name, setup) => {
        const e = editsyncEditor(name === 'noUrl' ? { canSave: false } : {});
        e.surf.type('# A\\n\\nbob\\n');
        await setup(e);
        await e.s.autoSave();
        out[name] = { sent: e.sent.length, dot: e.ui.dot, saved: e.s.saved() };
      };
      await run('noUrl', () => {});
      await run('banner', e => e.s.leftDraft({ left: { content: 'x', at: 'then' } }));
      await run('markers', e => editsyncHandMerge(e, '<<<<<<< mine\\n=======\\n>>>>>>> theirs\\n'));
      await run('unwritable', e => { e.surf.text = null; });
      await run('sameText', e => { e.surf.type('# A\\n\\nalice\\n'); });
      const n = editsyncEditor();
      n.surf.type('bob\\n');
      n.answers.push(answer(200, { file_hash: 'h2' }));
      await n.s.autoSave();
      await n.s.autoSave();
      out.nothingTyped = { sent: n.sent.length, dot: n.ui.dot, saved: n.s.saved() };
      const h = editsyncEditor();
      await editsyncHandMerge(h, '# A\\n\\nalice\\n');
      await h.s.autoSave();
      h.answers.push(answer(200, { file_hash: 'h1' }));
      await h.s.poll();
      out.handMergeEnded = { sent: h.sent.length, query: h.sent[0].hash };
      return out;
    """)
    assert got == {
        "noUrl": {"sent": 0, "dot": True, "saved": False},
        "banner": {"sent": 0, "dot": True, "saved": False},
        "markers": {"sent": 0, "dot": True, "saved": False},
        "unwritable": {"sent": 0, "dot": True, "saved": False},
        "sameText": {"sent": 0, "dot": False, "saved": True},
        "nothingTyped": {"sent": 1, "dot": False, "saved": True},
        "handMergeEnded": {"sent": 1, "query": {"hash": "h1"}},
    }


def test_a_plain_answer_takes_the_new_hash_and_the_dot_follows_the_text():
    """R4: the fields in their order; the new hash and range taken; the dot
    off only if the editor still holds what was sent: typed meanwhile, it
    stays on and the next save goes with the new hash."""
    got = editsync_run("""
      const section = { start: '10', end: '20', idx: '2', heading: '## Old' };
      const e = editsyncEditor({ section, leftBase: ['left_base', 'b0'],
                                 text: '## Old\\nalice\\n' });
      e.surf.type('## New\\nalice\\n');
      const d = later();
      e.answers.push(d.promise);
      const first = e.s.autoSave();
      await settle();
      e.surf.type('## New\\nalice bob\\n');
      d.resolve(answer(200, { file_hash: 'h2', start_char: 10, end_char: 21 }));
      await first;
      const afterTyping = { dot: e.ui.dot, timers: e.clock.pending(), fields: { ...e.fields, section: { ...e.fields.section } } };
      e.answers.push(answer(200, { file_hash: 'h3' }));
      e.clock.fire();
      await settle();
      return { first: e.sent[0].save, second: e.sent[1].save, afterTyping, dot: e.ui.dot, marked: e.surf.marked };
    """)
    assert got["first"] == [["content", "## New\nalice\n"], ["left_base", "b0"], ["file_hash", "h1"],
                            ["start_char", "10"], ["end_char", "20"], ["merge", "1"]]
    assert got["afterTyping"] == {
        "dot": True, "timers": [2000],
        "fields": {"hash": "h2", "leftBase": None, "section": {"start": "10", "end": "21", "idx": "2", "heading": "## New"}}}
    assert got["second"] == [["content", "## New\nalice bob\n"], ["file_hash", "h2"],
                             ["start_char", "10"], ["end_char", "21"], ["merge", "1"]]
    assert got["dot"] is False
    assert got["marked"] == [1, 2]   # each save's revision, marked saved on the surface it was taken from


def test_a_merged_answer_goes_in_only_where_the_editor_holds_what_was_sent():
    """R5: held: the merged text in, the merged hash, the dot off. Typed
    meanwhile: the text left alone, the hash the save was made at, the
    timer restarted. The note in both. Putting the text in is an input
    (S8): its timer comes to nothing, and a merge that was held is marked
    saved at the revision sent."""
    got = editsync_run("""
      const merged = { file_hash: 'hm', merged: true, by: 'bob', sent_hash: 'hs', content: 'merged\\n' };
      const held = editsyncEditor();
      held.surf.type('alice\\n');
      held.answers.push(answer(200, merged));
      await held.s.autoSave();
      const heldTimers = held.clock.pending();
      held.clock.fire();
      await settle();
      const typed = editsyncEditor();
      typed.surf.type('alice\\n');
      const d = later();
      typed.answers.push(d.promise);
      const p = typed.s.autoSave();
      await settle();
      typed.surf.type('alice more\\n');
      typed.s.cancelTimer();   // the key's own timer, so only takeMerged's is left
      d.resolve(answer(200, merged));
      await p;
      return {
        held: { text: held.surf.text, dot: held.ui.dot, notes: held.ui.notes, hash: held.ui.hash, saved: held.s.saved(),
                marked: held.surf.marked, timers: heldTimers, sent: held.sent.length },
        typed: { text: typed.surf.text, dot: typed.ui.dot, notes: typed.ui.notes, hash: typed.ui.hash,
                 timers: typed.clock.pending(), marked: typed.surf.marked },
      };
    """)
    assert got == {
        "held": {"text": "merged\n", "dot": False, "notes": ["bob"], "hash": "hm", "saved": True,
                 "marked": [1], "timers": [2000], "sent": 1},
        "typed": {"text": "alice more\n", "dot": True, "notes": ["bob"], "hash": "hs", "timers": [2000],
                  "marked": []},
    }


def test_a_merged_answer_while_typing_takes_theirs_in_other_lines():
    """Taken while typing (save): typed on during the save, bob's line far
    from it: his line goes in over her typing, the merged text and hash
    noted, the dot stays on, the note; the auto-save her key set is
    neither restarted nor dropped, and sends the field's text from the
    merged hash; typed back to the merged text, nothing is sent."""
    got = editsync_run("""
      const e = editsyncEditor({ text: 'one\\n\\ntwo\\n\\nthree\\n' });
      e.surf.type('one A\\n\\ntwo\\n\\nthree\\n');
      const d = later();
      e.answers.push(d.promise);
      const p = e.s.autoSave();
      await settle();
      e.surf.type('one AB\\n\\ntwo\\n\\nthree\\n');
      const set = e.clock.setTimeout;
      let timersSet = 0;
      e.clock.setTimeout = (...a) => { timersSet++; return set(...a); };
      d.resolve(answer(200, { merged: true, by: 'bob', file_hash: 'hm', sent_hash: 'hs',
                             content: 'one A\\n\\ntwo\\n\\nthree\\nbob\\n' }));
      await p;
      const out = { text: e.surf.text, dot: e.ui.dot, notes: e.ui.notes, hash: e.ui.hash, saved: e.s.saved(),
                    timersSet, timers: e.clock.pending() };
      e.answers.push(answer(200, { file_hash: 'h9' }));
      e.clock.fire();
      await settle(); await settle();
      out.next = Object.fromEntries(e.sent.at(-1).save);
      out.nextDot = e.ui.dot;
      const b = editsyncEditor({ text: 'one\\n\\ntwo\\n' });
      b.surf.type('one A\\n\\ntwo\\n');
      const d2 = later();
      b.answers.push(d2.promise);
      const p2 = b.s.autoSave();
      await settle();
      b.surf.type('one AB\\n\\ntwo\\n');
      d2.resolve(answer(200, { merged: true, by: 'bob', file_hash: 'hm', sent_hash: 'hs',
                              content: 'one A\\n\\ntwo bob\\n' }));
      await p2;
      b.surf.type('one A\\n\\ntwo bob\\n');
      await b.s.autoSave();
      out.typedBack = { sent: b.sent.length, dot: b.ui.dot };
      return out;
    """)
    assert got["next"]["content"] == "one AB\n\ntwo\n\nthree\nbob\n"
    del got["next"]["content"]
    assert got == {"text": "one AB\n\ntwo\n\nthree\nbob\n", "dot": True, "notes": ["bob"], "hash": "hm",
                   "saved": False, "timersSet": 0, "timers": [2000],
                   "next": {"file_hash": "hm", "merge": "1"}, "nextDot": False,
                   "typedBack": {"sent": 1, "dot": False}}


@pytest.mark.parametrize("theirs", [
    "one A\n\ntwo bob\n\nthree\n",       # the line she types in
    "one A\n\ntwo\nbob\n\nthree\n",     # a line added right below hers
    "one A\n\nbob\ntwo\n\nthree\n",     # a line added right above hers
    "one A\n\ntwo\nbob\nthree\n",       # the line below hers changed
    "one A\n\ntwo\nthree\n",            # the line below hers taken out
])
def test_a_merged_answer_while_typing_next_to_theirs_is_left(theirs):
    """Not taken while typing: a run of bob's touches or is next to her
    typing (line two), counted in the sent text's lines: the field is
    left, the hash the save was made at, the timer restarted, the note."""
    got = editsync_run(f"""
      const e = editsyncEditor({{ text: 'one\\n\\ntwo\\n\\nthree\\n' }});
      e.surf.type('one A\\n\\ntwo\\n\\nthree\\n');
      const d = later();
      e.answers.push(d.promise);
      const p = e.s.autoSave();
      await settle();
      e.surf.type('one A\\n\\ntwo B\\n\\nthree\\n');
      e.s.cancelTimer();
      d.resolve(answer(200, {{ merged: true, by: 'bob', file_hash: 'hm', sent_hash: 'hs', content: {json.dumps(theirs)} }}));
      await p;
      return {{ text: e.surf.text, hash: e.ui.hash, notes: e.ui.notes, timers: e.clock.pending(), dot: e.ui.dot }};
    """)
    assert got == {"text": "one A\n\ntwo B\n\nthree\n", "hash": "hs", "notes": ["bob"], "timers": [2000],
                   "dot": True}


@pytest.mark.parametrize("base, mine, theirs, want", [
    # her line at the text's start, bob's at its end
    ("a\nb\nc\nd\n", "new\na\nb\nc\nd\n", "a\nb\nc\nd!\n", "new\na\nb\nc\nd!\n"),
    # her line at the text's end, bob's at its start
    ("a\nb\nc\nd\n", "a\nb\nc\nd\nmore", "a!\nb\nc\nd\n", "a!\nb\nc\nd\nmore"),
    # bob takes out lines above hers
    ("a\nb\nc\nd\ne\nf\n", "a\nb\nc\nd\ne!\nf\n", "a\nd\ne\nf\n", "a\nd\ne!\nf\n"),
    # bob adds lines below hers, she takes one out
    ("a\nb\nc\nd\ne\n", "b\nc\nd\ne\n", "a\nb\nc\nx\ny\nd\ne\n", "b\nc\nx\ny\nd\ne\n"),
])
def test_a_poll_while_typing_takes_theirs_in_other_lines(base, mine, theirs, want):
    """Taken while typing (poll): asked with the hash though typed, bob's
    runs put in over hers, none of hers lost or doubled; the hash noted,
    the dot on, the note; the next save sends the field's text from it."""
    got = editsync_run(f"""
      const e = editsyncEditor({{ text: {json.dumps(base)} }});
      e.surf.type({json.dumps(mine)});
      e.answers.push(answer(200, {{ file_hash: 'h2', content: {json.dumps(theirs)}, by: 'bob' }}));
      await e.s.poll();
      const out = {{ query: e.sent[0].hash, text: e.surf.text, hash: e.ui.hash, dot: e.ui.dot, notes: e.ui.notes,
                    saved: e.s.saved() }};
      e.answers.push(answer(200, {{ file_hash: 'h3' }}));
      await e.s.autoSave();
      out.next = Object.fromEntries(e.sent.at(-1).save);
      return out;
    """)
    assert got == {"query": {"hash": "h1"}, "text": want, "hash": "h2", "dot": True, "notes": ["bob"],
                   "saved": False, "next": {"content": want, "file_hash": "h2", "merge": "1"}}


def test_nothing_is_taken_while_typing_under_a_composition():
    """A composition open (an IME, a dead key): a poll's answer and a
    merged save's are not taken over the typing; the poll after it ends
    takes it; the save's answer leaves the hash it was sent at."""
    got = editsync_run("""
      const live = { file_hash: 'h2', content: 'one\\n\\ntwo\\n\\nthree bob\\n', by: 'bob' };
      const e = editsyncEditor({ text: 'one\\n\\ntwo\\n\\nthree\\n' });
      e.surf.type('one A\\n\\ntwo\\n\\nthree\\n');
      e.surf.comp = true;
      e.answers.push(answer(200, live), answer(200, live));
      await e.s.poll();
      const out = { composing: { text: e.surf.text, hash: e.ui.hash, notes: e.ui.notes.length } };
      e.surf.comp = false;
      await e.s.poll();
      out.after = { text: e.surf.text, hash: e.ui.hash };
      const m = editsyncEditor({ text: 'one\\n\\ntwo\\n\\nthree\\n' });
      m.surf.type('one A\\n\\ntwo\\n\\nthree\\n');
      const d = later();
      m.answers.push(d.promise);
      const p = m.s.autoSave();
      await settle();
      m.surf.type('one AB\\n\\ntwo\\n\\nthree\\n');
      m.surf.comp = true;
      d.resolve(answer(200, { merged: true, by: 'bob', file_hash: 'hm', sent_hash: 'hs',
                             content: 'one A\\n\\ntwo\\n\\nthree bob\\n' }));
      await p;
      out.saved = { text: m.surf.text, hash: m.ui.hash };
      return out;
    """)
    assert got == {"composing": {"text": "one A\n\ntwo\n\nthree\n", "hash": "h1", "notes": 0},
                   "after": {"text": "one A\n\ntwo\n\nthree bob\n", "hash": "h2"},
                   "saved": {"text": "one AB\n\ntwo\n\nthree\n", "hash": "hs"}}


def test_nothing_is_taken_with_nothing_typed_under_a_composition():
    """Nothing typed since the last save (it went while the composition
    was open), a composition open: neither the poll's text nor a merged
    save's goes into the field; the poll after it ends takes the page."""
    got = editsync_run("""
      const live = { file_hash: 'h2', content: 'one\\n\\ntwo bob\\n', by: 'bob' };
      const e = editsyncEditor({ text: 'one\\n\\ntwo\\n' });
      e.surf.comp = true;
      e.answers.push(answer(200, live), answer(200, live));
      await e.s.poll();
      const out = { poll: { text: e.surf.text, hash: e.ui.hash, notes: e.ui.notes.length } };
      e.surf.comp = false;
      await e.s.poll();
      out.after = { text: e.surf.text, hash: e.ui.hash, dot: e.ui.dot };
      const m = editsyncEditor({ text: 'one\\n\\ntwo\\n' });
      m.surf.type('one A\\n\\ntwo\\n');
      m.s.cancelTimer();
      m.answers.push(answer(200, { merged: true, by: 'bob', file_hash: 'hm', sent_hash: 'hs',
                                   content: 'one A\\n\\ntwo bob\\n' }),
                     answer(200, { file_hash: 'hm', content: 'one A\\n\\ntwo bob\\n', by: 'bob' }));
      m.surf.comp = true;
      await m.s.autoSave();
      out.merged = { text: m.surf.text, hash: m.ui.hash };
      m.surf.comp = false;
      m.clock.fire(2000);
      await m.s.poll();
      out.mergedAfter = { text: m.surf.text, hash: m.ui.hash, sent: m.sent.length };
      return out;
    """)
    assert got == {"poll": {"text": "one\n\ntwo\n", "hash": "h1", "notes": 0},
                   "after": {"text": "one\n\ntwo bob\n", "hash": "h2", "dot": False},
                   "merged": {"text": "one A\n\ntwo\n", "hash": "hs"},
                   "mergedAfter": {"text": "one A\n\ntwo bob\n", "hash": "hm", "sent": 2}}


def test_nothing_is_taken_under_a_banner_that_came_up_while_asking():
    """The banner comes up (Done's conflict, outside the queue) while a
    poll's question is out: its answer is not taken, typed or not."""
    got = editsync_run("""
      const out = {};
      for (const typed of [false, true]) {
        const e = editsyncEditor({ text: 'one\\n\\ntwo\\n\\nthree\\n' });
        if (typed) e.surf.type('one A\\n\\ntwo\\n\\nthree\\n');
        const d = later();
        e.answers.push(d.promise);
        const p = e.s.poll();
        await settle();
        e.s.leftDraft({});
        d.resolve(answer(200, { file_hash: 'h2', content: 'one\\n\\ntwo\\n\\nthree bob\\n', by: 'bob' }));
        await p;
        out[typed ? 'typed' : 'idle'] = { tries: e.ui.tries, hash: e.ui.hash, notes: e.ui.notes.length };
      }
      return out;
    """)
    assert got == {"idle": {"tries": 0, "hash": "h1", "notes": 0}, "typed": {"tries": 0, "hash": "h1", "notes": 0}}


def test_a_take_in_a_section_editor_saves_at_the_new_range():
    """A section editor typed on: a take (poll, merged save) changes the
    section's length and place; the next save sends the range the answer
    gave, not the one before. The same section text from a poll (another
    section changed): the range alone, no note. A take the surface
    refuses isn't tried again for that hash."""
    got = editsync_run("""
      const sec = () => ({ start: '10', end: '33', idx: '2', heading: '## S' });
      const text = '## S\\n\\none\\n\\ntwo\\n\\nthree';
      const nextSave = async e => {
        e.answers.push(answer(200, { file_hash: 'h9', start_char: 0, end_char: 1 }));
        await e.s.autoSave();
        const f = Object.fromEntries(e.sent.at(-1).save);
        return { content: f.content, hash: f.file_hash, start: f.start_char, end: f.end_char };
      };
      const out = {};
      const p = editsyncEditor({ text, section: sec() });
      p.surf.type(text.replace('one', 'one A'));
      p.answers.push(answer(200, { file_hash: 'h2', content: text + '\\nbob', start_char: 14, end_char: 41, by: 'bob' }));
      await p.s.poll();
      out.poll = await nextSave(p);
      const m = editsyncEditor({ text, section: sec() });
      m.surf.type(text.replace('one', 'one A'));
      const d = later();
      m.answers.push(d.promise);
      const sent = m.s.autoSave();
      await settle();
      m.surf.type(text.replace('one', 'one AB'));
      d.resolve(answer(200, { merged: true, by: 'bob', file_hash: 'hm', sent_hash: 'hs', sent_start: 10, sent_end: 35,
                             content: text.replace('one', 'one A') + '\\nbob', start_char: 14, end_char: 43 }));
      await sent;
      out.merged = await nextSave(m);
      const st = editsyncEditor({ text, section: sec() });
      st.surf.type(text.replace('one', 'one A'));
      st.answers.push(answer(200, { file_hash: 'h2', content: text, start_char: 20, end_char: 43, by: 'bob' }));
      await st.s.poll();
      out.same = { notes: st.ui.notes.length, ...(await nextSave(st)) };
      const r = editsyncEditor({ text, section: sec() });
      r.surf.type(text.replace('one', 'one A'));
      r.ui.refuse = true;
      const odd = answer(200, { file_hash: 'h2', content: text + '\\nbob', start_char: 14, end_char: 41, by: 'bob' });
      r.answers.push(odd, odd);
      await r.s.poll();
      await r.s.poll();
      out.refused = { tries: r.ui.tries, hash: r.ui.hash };
      return out;
    """)
    assert got["poll"] == {"content": "## S\n\none A\n\ntwo\n\nthree\nbob", "hash": "h2", "start": "14", "end": "41"}
    assert got["merged"] == {"content": "## S\n\none AB\n\ntwo\n\nthree\nbob", "hash": "hm", "start": "14",
                             "end": "43"}
    assert got["same"] == {"notes": 0, "content": "## S\n\none A\n\ntwo\n\nthree", "hash": "h2", "start": "20",
                           "end": "43"}
    assert got["refused"] == {"tries": 1, "hash": "h1"}


def test_a_poll_takes_the_page_only_while_nothing_was_typed():
    """R7: asked with the hash (and the heading of a section), typed or
    not; without it in a conflict. Taken: the
    text, the hash, the note; the same text: the hash alone; typed while
    asking, or the hash changed meanwhile: nothing; a hand merge: asked
    without it; a text that can't be put in isn't tried again for its
    hash; no question after leaving."""
    got = editsync_run("""
      const out = {};
      const live = (h, content, by = 'bob') => answer(200, { file_hash: h, content, by, editing: [{ name: 'bob' }] });
      const e = editsyncEditor();
      e.answers.push(live('h2', 'bob was here\\n'));
      await e.s.poll();
      out.taken = { query: e.sent[0].hash, text: e.surf.text, hash: e.ui.hash, notes: e.ui.notes, editing: e.ui.editing };
      e.answers.push(live('h3', 'bob was here\\n'));
      await e.s.poll();
      out.same = { hash: e.ui.hash, notes: e.ui.notes.length };
      const d = later();
      e.answers.push(d.promise);
      const p = e.s.poll();
      await settle();
      e.surf.type('alice typed\\n');
      d.resolve(live('h4', 'bob again\\n'));
      await p;
      out.typedWhileAsking = { text: e.surf.text, hash: e.ui.hash };
      e.answers.push(live('h5', 'x\\n'));
      await e.s.poll();
      out.typedQuery = e.sent.at(-1).hash;
      const r = editsyncEditor({ section: { start: '0', end: '5', idx: '1', heading: '## S' } });
      r.ui.refuse = true;
      r.answers.push(live('h2', 'odd\\n'), live('h2', 'odd\\n'));
      await r.s.poll();
      r.ui.refuse = false;
      await r.s.poll();
      out.refused = { query: r.sent[0].hash, text: r.surf.text, hash: r.ui.hash };
      const c = editsyncEditor();
      c.s.leftDraft({ left: { content: 'x', at: 'then' } });
      c.answers.push(live('h2', 'z\\n'));
      await c.s.poll();
      out.conflict = { query: c.sent[0].hash, text: c.surf.text };
      const l = editsyncEditor();
      l.s.leaving(true);
      await l.s.poll();
      l.s.leaving(false);
      l.s.leave();
      await l.s.poll();
      out.leftAsked = l.sent.filter(x => x.hash).length;
      const hm = editsyncEditor();
      hm.surf.focused = false;
      await editsyncHandMerge(hm, '<<<<<<< a\\nx\\n=======\\ny\\n>>>>>>> b\\n');
      hm.answers.push(live('h2', 'z\\n'));
      await hm.s.poll();
      out.handMerge = { query: hm.sent[0].hash, held: hm.s.saved() };
      const st = editsyncEditor({ section: { start: '0', end: '5', idx: '1', heading: '## S' } });
      st.surf.type('## S\\ntyped\\n');
      st.answers.push(live('h2', 'z\\n'));
      await st.s.poll();
      out.sectionTyped = st.sent[0].hash;
      const hc = editsyncEditor();
      const d2 = later();
      hc.answers.push(d2.promise);
      const p2 = hc.s.poll();
      await settle();
      // The save on leaving (not queued) answered while the poll asks.
      hc.surf.type('mine\\n');
      hc.answers.push(answer(200, { file_hash: 'hX' }));
      hc.s.leave();
      await settle();
      d2.resolve(live('h2', 'z\\n'));
      await p2;
      out.hashChanged = { text: hc.surf.text, hash: hc.ui.hash };
      return out;
    """)
    assert got["taken"] == {"query": {"hash": "h1"}, "text": "bob was here\n", "hash": "h2", "notes": ["bob"],
                            "editing": [{"name": "bob"}]}
    assert got["same"] == {"hash": "h3", "notes": 1}
    assert got["typedWhileAsking"] == {"text": "alice typed\n", "hash": "h3"}
    assert got["typedQuery"] == {"hash": "h3"}
    assert got["refused"] == {"query": {"hash": "h1", "h": "## S"}, "text": "# A\n\nalice\n", "hash": "h1"}
    assert got["conflict"] == {"query": {}, "text": "# A\n\nalice\n"}
    assert got["leftAsked"] == 0
    assert got["handMerge"] == {"query": {}, "held": True}
    assert got["sectionTyped"] == {"hash": "h1", "h": "## S"}
    assert got["hashChanged"] == {"text": "mine\n", "hash": "hX"}


def test_back_from_the_cache_a_swap_and_merge_by_hands_hash():
    """shown: asked again only when the page comes back from the cache;
    swapped: what was saved is marked on the surface shown, so its own
    revisions count; Merge by hand holds the hash its markers are of.
    After a saved Done the cached editor is usable again: it takes the page
    as it is by then, and its next save goes from the hash that has; merged
    by Done's save, it holds the merged text. Not from the cache, it stays
    closed."""
    got = editsync_run("""
      const out = {};
      const e = editsyncEditor();
      e.s.leave();
      e.answers.push(answer(200, { file_hash: 'h1' }), answer(200, { file_hash: 'h1' }));
      e.s.shown(false);
      await settle();
      out.notFromCache = e.sent.filter(x => x.hash).length;
      e.s.shown(true);
      await settle();
      out.fromCache = e.sent.filter(x => x.hash).length;
      const w = editsyncEditor();
      const b = w.swap();
      out.afterSwap = w.s.saved();
      b.type('other\\n');
      b.type('# A\\n\\nalice\\n');
      out.typedBack = w.s.saved();
      const m = editsyncEditor();
      m.s.leftDraft({ conflict: '<<<' });
      m.answers.push(answer(409, { error: 'file_changed', file_hash: 'hX', conflict: '<<<<<<< a\\n' }));
      await m.s.mergeByHand();
      out.hash = m.ui.hash;
      const d = editsyncEditor();
      d.surf.type('# A\\n\\nalice more\\n');
      d.answers.push(editsyncDone(), answer(200, { file_hash: 'h3', content: '# A\\n\\ncarol\\n', by: 'carol' }),
                     answer(200, { file_hash: 'h4' }));
      await d.s.finish();
      d.s.leave();
      d.s.shown(false);
      out.closed = [d.surf.ro, d.s.isLeaving()];
      d.s.shown(true);
      await settle();
      out.back = { ro: d.surf.ro, leaving: d.s.isLeaving(), asked: d.sent.at(-1).hash.hash, text: d.surf.text };
      d.surf.type('# A\\n\\ncarol, alice\\n');
      await d.s.autoSave();
      out.next = Object.fromEntries(d.sent.at(-1).save || []);
      const g = editsyncEditor();
      g.surf.type('# A\\n\\nalice\\nmore\\n');
      g.answers.push(answer(200, { file_hash: 'hm', done: true, merged: true, by: 'bob', sent_hash: 'hs',
                                   content: '# B\\n\\nalice\\nmore\\n' }));
      await g.s.finish();
      g.s.shown(true);
      await settle();
      out.merged = { text: g.surf.text, asked: g.sent.at(-1).hash.hash, went: g.ui.went };
      return out;
    """)
    assert got == {"notFromCache": 0, "fromCache": 1, "afterSwap": True, "typedBack": False,
                   "hash": "hX", "closed": [True, True],
                   "back": {"ro": False, "leaving": False, "asked": "h2", "text": "# A\n\ncarol\n"},
                   "next": {"content": "# A\n\ncarol, alice\n", "file_hash": "h3", "merge": "1"},
                   "merged": {"text": "# B\n\nalice\nmore\n", "asked": "hm", "went": ["/page/main/p"]}}


def test_after_a_dialogs_post_nothing_is_saved_and_back_reloads():
    """Rename or Delete from the page's dialog, sent: the field is read-only
    (after a swap too) and nothing is saved, on leaving neither; back from the
    cache the page is loaded again, as its old name may be gone or another's.
    Not while Done's save is still out: its answer goes on to the page."""
    got = editsync_run("""
      const e = editsyncEditor({ text: 'a\\n' });
      e.s.leaving(true);
      const w = editsyncEditor();
      w.s.leaving(true);
      const out = { ro: [e.surf.ro, w.swap().ro] };
      e.answers.push(...Array(4).fill(answer(200, { file_hash: 'h1' })));
      e.s.leave();
      e.s.shown(false);
      out.gone = [...e.ui.went];
      e.s.shown(true);
      e.surf.type('a b\\n');
      e.clock.fire(SAVE_AFTER);
      await e.s.autoSave();
      e.s.leave();
      await settle(); await settle();
      out.back = { ro: e.surf.ro, went: e.ui.went, sent: e.sent.length };
      const d = editsyncEditor();
      const slow = later();
      d.surf.type('done\\n');
      d.answers.push(slow.promise);
      const done = d.s.finish();
      await settle();
      d.s.shown(true);
      out.doneOut = [d.surf.ro, d.s.isLeaving()];
      slow.resolve(editsyncDone());
      await done;
      out.went = d.ui.went;
      return out;
    """)
    assert got == {"ro": [True, True], "gone": [], "back": {"ro": True, "went": ["reload"], "sent": 0},
                   "doneOut": [True, True], "went": ["/page/main/p"]}


def test_a_failed_request_changes_nothing():
    """R8: a save that throws or is refused (not 409) leaves the hash, the
    dot and what was saved; its retry is set (Saving fails). A poll
    refused clears the editing note; one that throws leaves it."""
    got = editsync_run("""
      const out = {};
      for (const [name, a] of [['threw', 'throw'], ['refused', answer(500, 'boom', 'text/plain')]]) {
        const e = editsyncEditor();
        e.surf.type('alice\\n');
        e.s.cancelTimer();
        e.answers.push(a);
        await e.s.autoSave();
        out[name] = { hash: e.ui.hash, dot: e.ui.dot, saved: e.s.saved(), timers: e.clock.pending(),
                      conflicts: e.ui.conflicts.length };
      }
      const p = editsyncEditor();
      p.answers.push(answer(200, { file_hash: 'h1', editing: [{ name: 'bob' }] }), answer(403, 'no', 'text/plain'));
      await p.s.poll();
      await p.s.poll();
      out.pollRefused = p.ui.editing;
      const q = editsyncEditor();
      q.answers.push(answer(200, { file_hash: 'h1', editing: [{ name: 'bob' }] }), 'throw');
      await q.s.poll();
      await q.s.poll();
      out.pollThrew = q.ui.editing;
      return out;
    """)
    unchanged = {"hash": "h1", "dot": True, "saved": False, "timers": [2000], "conflicts": 0}
    assert got == {"threw": unchanged, "refused": unchanged, "pollRefused": [], "pollThrew": [{"name": "bob"}]}


def test_a_failed_save_on_leaving_is_tried_again_back_from_the_cache():
    """The save on leaving fails (no answer, a 5xx): set to be tried again
    as any failed save, so a page back from the back/forward cache, whose
    timers run on, sends it; a closed tab can't."""
    got = editsync_run("""
      const out = {};
      for (const [name, a] of [['threw', 'throw'], ['failed', answer(502, 'bad gateway', 'text/plain')]]) {
        const e = editsyncEditor();
        e.surf.type('alice\\n');
        e.answers.push(a, answer(200, { file_hash: 'h1' }), editsyncUnchanged(), answer(200, { file_hash: 'h2' }));
        e.s.leave();
        await settle(); await settle();
        const timers = e.clock.pending();
        e.s.shown(true);
        e.clock.fire(2000);
        await settle(); await settle();
        out[name] = { timers, sent: e.sent.map(x => x.save ? [Object.fromEntries(x.save).leaving ?? '', x.keepalive]
                                                        : Object.keys(x)[0]),
                      hash: e.ui.hash, dot: e.ui.dot };
      }
      return out;
    """)
    want = {"timers": [2000], "sent": [["1", True], "hash", "hash", ["", False]], "hash": "h2", "dot": False}
    assert got == {"threw": want, "failed": want}


def test_leaving_the_page_sends_what_its_branch_says():
    """R9 (F5's branches): after Done or without a save URL nothing; saved,
    the same text, or no text outside a conflict: leaving=1 alone; changed:
    one keepalive save with the leaving fields, its answer taken; in a
    conflict keep_left=1, its answer not taken; in a conflict without a
    text, or with changes left here still offered: leaving=1 alone."""
    got = editsync_run("""
      const out = {};
      const run = async (name, setup, opts = {}) => {
        const e = editsyncEditor({ section: { start: '0', end: '9', idx: '3', heading: '## S' }, ...opts });
        setup(e);
        e.answers.push(answer(200, { file_hash: 'h9' }));
        e.s.leave();
        await settle();
        out[name] = { sent: e.sent, hash: e.ui.hash, timers: e.clock.pending() };
      };
      await run('submitting', e => { e.surf.type('x\\n'); e.s.leaving(true); });
      await run('noUrl', e => { e.surf.type('x\\n'); }, { canSave: false });
      await run('saved', () => {});
      await run('sameText', e => { e.surf.type('# A\\n\\nalice\\n'); });
      await run('noText', e => { e.surf.type('x\\n'); e.surf.text = null; });
      await run('changed', e => { e.surf.type('## S\\nx\\n'); });
      await run('conflict', e => { e.s.leftDraft({}); });
      await run('conflictNoText', e => { e.s.leftDraft({}); e.surf.text = null; });
      await run('leftOffered', e => { e.s.leftDraft({ left: { content: 'x', at: 'then' } }); });
      return out;
    """)
    nothing = {"sent": [], "hash": "h1", "timers": []}
    left = {"sent": [{"leaving": True}], "hash": "h1", "timers": []}
    assert got["submitting"] == {**nothing, "timers": [2000]}
    assert got["noUrl"] == {**nothing, "timers": [2000]}
    assert got["saved"] == left
    assert got["sameText"] == {**left, "timers": [2000]}
    assert got["noText"] == {**left, "timers": [2000]}
    section = [["file_hash", "h1"], ["start_char", "0"], ["end_char", "9"], ["merge", "1"],
               ["leaving", "1"], ["section_idx", "3"], ["section_heading", "## S"]]
    assert got["changed"] == {"sent": [{"save": [["content", "## S\nx\n"], *section], "keepalive": True}],
                              "hash": "h9", "timers": []}
    assert got["conflict"] == {"sent": [{"save": [["content", "# A\n\nalice\n"], *section, ["keep_left", "1"]],
                                         "keepalive": True}], "hash": "h1", "timers": []}
    assert got["conflictNoText"] == left
    assert got["leftOffered"] == left


def test_done_refused_or_unwritable_and_merge_by_hands_refusal():
    """Done's save clashes: the banner from its own answer, nothing asked
    again; a text that can't be written when its turn comes: Not saved,
    nothing sent; refused (403, another user signed in): Not saved with
    why, for Merge by hand's question too."""
    got = editsync_run("""
      const out = {};
      const unwritable = editsyncEditor();
      const d = later();
      unwritable.surf.type('alice\\n');
      unwritable.answers.push(d.promise);
      unwritable.s.autoSave();
      await settle();
      const p = unwritable.s.finish();
      unwritable.surf.text = null;
      d.resolve(answer(200, { file_hash: 'h2' }));
      await p;
      out.unwritable = { failed: unwritable.ui.failed, sent: unwritable.sent.length, conflicts: unwritable.ui.conflicts,
                         went: unwritable.ui.went };
      const clash = editsyncEditor();
      clash.surf.type('alice\\n');
      const roAt = [];
      const setReadOnly = clash.surf.setReadOnly;
      clash.surf.setReadOnly = function (b) { roAt.push(b); setReadOnly.call(this, b); };
      clash.answers.push(answer(409, { error: 'file_changed', by: 'bob', file_hash: 'h2', conflict: '<<<' }));
      await clash.s.finish();
      out.clash = { conflicts: clash.ui.conflicts, went: clash.ui.went, sent: clash.sent.map(x => x.save),
                    leaving: clash.s.isLeaving(), ro: roAt };
      const otherUser = () => answer(403, 'no longer signed in as alice', 'text/plain');
      const o = editsyncEditor();
      o.surf.type('alice\\n');
      o.answers.push(otherUser());
      await o.s.finish();
      out.otherUser = { failed: o.ui.failed, conflicts: o.ui.conflicts, went: o.ui.went, timers: o.clock.pending() };
      const h = editsyncEditor();
      h.surf.type('alice\\n');
      h.answers.push(answer(409, { error: 'file_changed', file_hash: 'h2', conflict: '<<<' }));
      await h.s.autoSave();
      h.answers.push(otherUser());
      await h.s.mergeByHand();
      out.byHand = { failed: h.ui.failed, said: h.ui.said, removed: h.ui.removed, text: h.surf.text };
      return out;
    """)
    assert got["unwritable"] == {"failed": [None], "sent": 1, "conflicts": [], "went": []}
    assert got["clash"] == {
        "conflicts": [{"error": "file_changed", "by": "bob", "file_hash": "h2", "conflict": "<<<"}], "went": [],
        "sent": [[["content", "alice\n"], ["file_hash", "h1"], ["merge", "1"], ["done", "1"]]],
        "leaving": False, "ro": [True, True, True]}   # never writable between the press and the banner
    assert got["otherUser"] == {"failed": [403], "conflicts": [], "went": [], "timers": []}
    assert got["byHand"] == {"failed": [403], "said": ["unmerged"], "removed": 0, "text": "alice\n"}


def test_an_answer_that_isnt_the_save_apis_json_is_a_failed_save():
    """A 200 that isn't JSON (the login page a lost session is sent to, a
    proxy's page) is a failed save: the dot stays, nothing counts as
    saved, Merge by hand's question answers as for a failed request (its
    banner stays), and the save on leaving sends the text again."""
    got = editsync_run("""
      const out = {};
      const html = () => answer(200, '<html>Sign in</html>', 'text/html; charset=utf-8');
      const e = editsyncEditor({ leftBase: ['left_base', 'b0'] });
      e.surf.type('alice\\n');
      e.s.cancelTimer();
      e.answers.push(html());
      await e.s.autoSave();
      out.autoSave = { dot: e.ui.dot, saved: e.s.saved(), hash: e.ui.hash, leftBase: e.fields.leftBase, timers: e.clock.pending() };
      e.answers.push(html());
      e.s.leave();
      await settle();
      out.leave = { hash: e.ui.hash, leftBase: e.fields.leftBase };
      out.leftSaves = e.sent.filter(x => x.save).map(x => x.save[0][1]);
      const c = editsyncEditor({ leftBase: ['left_base', 'b0'] });
      c.surf.type('alice\\n');
      c.answers.push(answer(409, { error: 'file_changed', file_hash: 'h2', conflict: '<<<' }), html());
      await c.s.autoSave();
      await c.s.mergeByHand();
      out.conflictInfo = { said: c.ui.said, removed: c.ui.removed, leftBase: c.fields.leftBase };
      return out;
    """)
    assert got == {
        "autoSave": {"dot": True, "saved": False, "hash": "h1", "leftBase": ["left_base", "b0"], "timers": [2000]},
        "leave": {"hash": "h1", "leftBase": ["left_base", "b0"]},
        "leftSaves": ["alice\n", "alice\n"],
        "conflictInfo": {"said": ["unmerged"], "removed": 0, "leftBase": ["left_base", "b0"]},
    }


def test_done_a_link_and_the_banners_choices_take_only_the_saves_answer():
    """Done and a followed link are saved only by the save API's JSON that
    says done: a 200 for a draft (a server that doesn't know done=1) is no
    Done; Reload theirs and Keep mine only by its JSON. The login page a lost session is sent
    to, or a proxy's page, is a failed save: the editor stays, the banner
    stays, and the user is told (Not saved, or the banner's words)."""
    got = editsync_run("""
      const out = {};
      const login = () => answer(200, '<html>Sign in</html>', 'text/html',
                                 { redirected: true, url: 'http://wiki/login?next=%2Fedit%2Fp' });
      const proxy = () => answer(200, '<html>Proxy</html>', 'text/html');
      for (const [name, a] of [['doneLogin', login()], ['doneOver', answer(401, 'Not saved: …', 'text/plain')], ['doneProxy', proxy()], ['doneDraft', answer(200, { file_hash: 'h2' })], ['doneAsText', answer(200, { file_hash: 'h2', done: 'true' })], ['doneSaved', editsyncDone()]]) {
        const e = editsyncEditor();
        e.surf.type('alice\\n');
        e.answers.push(a);
        await e.s.finish();
        await settle();
        out[name] = { went: e.ui.went, failed: e.ui.failed, leaving: e.s.isLeaving(), conflicts: e.ui.conflicts.length };
      }
      for (const [name, a] of [['followLogin', login()], ['followProxy', proxy()], ['followDraft', answer(200, { file_hash: 'h2' })], ['followSaved', editsyncDone()]]) {
        const e = editsyncEditor();
        e.surf.type('alice\\n');
        e.answers.push(a);
        await e.s.finish('/page/main/other');
        out[name] = { went: e.ui.went, failed: e.ui.failed, leaving: e.s.isLeaving() };
      }
      const html = () => answer(200, '<html>Sign in</html>', 'text/html');
      const r = editsyncEditor();
      r.s.leftDraft({ left: { content: 'left', at: 'then' } });
      r.answers.push(html());
      await r.s.reloadTheirs();
      out.reload = { went: r.ui.went, said: r.ui.said, removed: r.ui.removed, leaving: r.s.isLeaving() };
      const k = editsyncEditor();
      k.surf.type('alice\\n');
      k.s.leftDraft({ left: { content: 'alice\\n', at: 'then' } });
      k.answers.push(html());
      await k.s.keepMine();
      await k.s.autoSave();
      out.keep = { went: k.ui.went, failed: k.ui.failed, removed: k.ui.removed, saved: k.s.saved(),
                   saves: k.sent.length };
      return out;
    """)
    stayed = {"went": [], "failed": [200], "leaving": False}
    assert got["doneLogin"] == {**stayed, "failed": [[200, "signedOut"]], "conflicts": 0}
    # The form names its page's user, so with the session over it is refused itself (js/forms.js).
    assert got["doneOver"] == {**stayed, "failed": [[401, "signedOut"]], "conflicts": 0}
    assert got["doneProxy"] == got["doneDraft"] == got["doneAsText"] == {**stayed, "conflicts": 0}
    assert got["doneSaved"] == {"went": ["/page/main/p"], "failed": [], "leaving": True, "conflicts": 0}
    assert got["followLogin"] == {**stayed, "failed": [[200, "signedOut"]]} and got["followProxy"] == got["followDraft"] == stayed
    assert got["followSaved"] == {"went": ["/page/main/other"], "failed": [], "leaving": True}
    assert got["reload"] == {"went": [], "said": ["setAside"], "removed": 0, "leaving": False}
    # The banner still up: the auto-save after sends nothing.
    assert got["keep"] == {"went": [], "failed": [200], "removed": 0, "saved": False, "saves": 1}


def test_a_json_answer_not_shaped_as_the_saves_is_a_failed_save():
    """A 200 JSON answer counts as a save only in the save API's shape: a
    file_hash (every save it answers: whole page, section, new page,
    merged), or set_aside for Reload theirs; and not sent on from
    elsewhere. null, {}, an error, or a redirected answer is a failed
    save: the dot stays, Done's question answers as for a failure, the
    banner stays."""
    got = editsync_run("""
      const out = {};
      const bodies = { null: null, empty: {}, error: { error: 'nope' }, number: { file_hash: 7 } };
      for (const [name, body] of Object.entries(bodies)) {
        const e = editsyncEditor();
        e.surf.type('alice\\n');
        e.s.cancelTimer();
        e.answers.push(answer(200, body));
        await e.s.autoSave();
        out[name] = { dot: e.ui.dot, saved: e.s.saved(), hash: e.ui.hash };
      }
      const r = editsyncEditor();
      r.surf.type('alice\\n');
      r.s.cancelTimer();
      r.answers.push(answer(200, { file_hash: 'h2' }, 'application/json', { redirected: true, url: 'http://elsewhere/x' }));
      await r.s.autoSave();
      out.redirected = { dot: r.ui.dot, saved: r.s.saved(), hash: r.ui.hash };
      const c = editsyncEditor();
      c.surf.type('alice\\n');
      c.answers.push(answer(200, { done: true }));
      await c.s.finish();
      out.done = { failed: c.ui.failed, went: c.ui.went };
      const k = editsyncEditor();
      k.s.leftDraft({ left: { content: 'mine\\n', at: 'then' } });
      k.answers.push(answer(200, null));
      await k.s.keepMine();
      out.keep = { removed: k.ui.removed, failed: k.ui.failed, saved: k.s.saved() };
      const t = editsyncEditor();
      t.s.leftDraft({ left: { content: 'mine\\n', at: 'then' } });
      t.answers.push(answer(200, { error: 'nope' }));
      await t.s.reloadTheirs();
      out.reload = { went: t.ui.went, said: t.ui.said };
      const ok = editsyncEditor();
      ok.s.leftDraft({ left: { content: 'mine\\n', at: 'then' } });
      ok.answers.push(answer(200, { set_aside: false }));
      await ok.s.reloadTheirs();
      out.reloadOk = ok.ui.went;
      return out;
    """)
    failed = {"dot": True, "saved": False, "hash": "h1"}
    assert {k: got[k] for k in ("null", "empty", "error", "number", "redirected")} == dict.fromkeys(
        ("null", "empty", "error", "number", "redirected"), failed)
    assert got["done"] == {"failed": [200], "went": []}
    assert got["keep"] == {"removed": 0, "failed": [200], "saved": False}
    assert got["reload"] == {"went": [], "said": ["setAside"]}
    assert got["reloadOk"] == ["reload"]


def test_a_409_without_its_body_is_a_failed_save():
    """A 409 whose JSON is null (or no object) is a refused save with
    nothing to tell: the banner with its general words, never "saved
    after all", so Done doesn't go again (and again)."""
    got = editsync_run("""
      const out = {};
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      e.s.cancelTimer();
      e.answers.push(answer(409, null));
      await e.s.autoSave();
      out.autoSave = { conflicts: e.ui.conflicts, saved: e.s.saved() };
      const c = editsyncEditor();
      c.surf.type('alice\\n');
      c.answers.push(answer(409, null));
      await c.s.finish();
      await settle();
      out.done = { conflicts: c.ui.conflicts, went: c.ui.went };
      const l = editsyncEditor();
      l.surf.type('alice\\n');
      l.answers.push(answer(409, 'x'));
      l.s.leave();
      await settle();
      out.leave = l.ui.conflicts;
      return out;
    """)
    assert got == {"autoSave": {"conflicts": [{}], "saved": False},
                   "done": {"conflicts": [{}], "went": []}, "leave": [{}]}


def test_reload_theirs_sets_the_text_aside_then_reloads():
    """Reload theirs: the text (or the left one) with set_aside, the draft's
    base and the section by heading (force_section); set aside: nothing
    more saved on the way out, the page reloaded; refused: the banner's
    words with the answer, the banner stays; no text: nothing sent."""
    got = editsync_run("""
      const out = {};
      const section = { start: '0', end: '9', idx: '3', heading: '## S' };
      const e = editsyncEditor({ section, leftBase: ['left_base', 'b0'], text: '## S\\nx\\n' });
      e.s.leftDraft({});
      e.answers.push(answer(200, { set_aside: true }));
      await e.s.reloadTheirs();
      out.done = { sent: e.sent[0].save, went: e.ui.went, leaving: e.s.isLeaving(), removed: e.ui.removed };
      const l = editsyncEditor();
      l.s.leftDraft({ left: { content: 'left\\n', at: 'then' } });
      l.answers.push(answer(409, 'Changed meanwhile.', 'text/plain'));
      await l.s.reloadTheirs();
      out.refused = { content: l.sent[0].save[0], said: l.ui.said, went: l.ui.went, leaving: l.s.isLeaving() };
      const n = editsyncEditor();
      n.s.leftDraft({});
      n.surf.text = null;
      await n.s.reloadTheirs();
      out.noText = { sent: n.sent.length, said: n.ui.said };
      return out;
    """)
    assert got["done"] == {"sent": [["content", "## S\nx\n"], ["set_aside", "1"], ["left_base", "b0"],
                                    ["force_section", "3"], ["section_heading", "## S"]],
                           "went": ["reload"], "leaving": True, "removed": 0}
    assert got["refused"] == {"content": ["content", "left\n"], "said": [["setAside", 409]], "went": [],
                              "leaving": False}
    assert got["noText"] == {"sent": 0, "said": ["setAside"]}


def test_keep_mine_overwrites_and_goes_on_with_done():
    """Keep mine: the text with overwrite and the section by heading;
    saved: the banner gone, the answer taken, and the Done or link that
    raised the banner goes on where it was going, its save committing; a 409 (the section gone, or the page changed by
    hand as it was written): its words, the banner stays; a refusal in words (a page git was told not to look at): Not saved, the banner stays, the text in the editor; the left text put back first (refused: nothing sent); no text:
    Not saved."""
    got = editsync_run("""
      const out = {};
      const section = { start: '0', end: '9', idx: '3', heading: '## S' };
      const e = editsyncEditor({ section, text: '## S\\nx\\n' });
      e.surf.type('## S\\ny\\n');
      e.answers.push(answer(409, { error: 'file_changed', by: 'bob' }));
      await e.s.finish('/page/main/q');
      await settle();
      e.answers.push(answer(200, { file_hash: 'h5', start_char: 0, end_char: 8 }), editsyncDone());
      await e.s.keepMine();
      await settle();
      out.fromDone = { sent: e.sent[1].save, then: e.sent[2].save, removed: e.ui.removed, went: e.ui.went, hash: e.ui.hash,
                       dot: e.ui.dot, saved: e.s.saved() };
      const g = editsyncEditor({ section });
      g.s.leftDraft({});
      g.answers.push(answer(409, { error: 'section_gone', file_hash: 'h3' }));
      await g.s.keepMine();
      out.gone = { said: g.ui.said, removed: g.ui.removed, went: g.ui.went };
      const c = editsyncEditor();
      c.s.leftDraft({});
      c.answers.push(answer(409, { error: 'file_changed', file_hash: 'h3' }));
      await c.s.keepMine();
      out.changed = { said: c.ui.said, removed: c.ui.removed, went: c.ui.went, failed: c.ui.failed };
      const k = editsyncEditor({ text: 'mine\\n' });
      k.s.leftDraft({});
      k.answers.push(answer(409, 'Nothing was changed: git …', 'text/plain'));
      await k.s.keepMine();
      out.marked = { said: k.ui.said, removed: k.ui.removed, went: k.ui.went, failed: k.ui.failed, text: k.surf.text };
      const l = editsyncEditor();
      l.s.leftDraft({ left: { content: 'left\\n', at: 'then' } });
      l.answers.push(answer(200, { file_hash: 'h4' }));
      await l.s.keepMine();
      out.left = { content: l.sent[0].save[0], text: l.surf.text, removed: l.ui.removed, went: l.ui.went };
      const r = editsyncEditor();
      r.s.leftDraft({ left: { content: 'left\\n', at: 'then' } });
      r.ui.refuse = true;
      await r.s.keepMine();
      out.refused = { sent: r.sent.length, removed: r.ui.removed };
      const n = editsyncEditor();
      n.s.leftDraft({});
      n.surf.text = null;
      await n.s.keepMine();
      out.noText = { sent: n.sent.length, failed: n.ui.failed };
      return out;
    """)
    assert got["fromDone"] == {"sent": [["content", "## S\ny\n"], ["overwrite", "1"], ["force_section", "3"],
                                        ["section_heading", "## S"]],
                               "then": [["content", "## S\ny\n"], ["file_hash", "h5"], ["start_char", "0"], ["end_char", "8"],
                                        ["merge", "1"], ["done", "1"]],
                               "removed": 1, "went": ["/page/main/q"], "hash": "h2", "dot": False, "saved": True}
    assert got["gone"] == {"said": ["sectionGone"], "removed": 0, "went": []}
    assert got["changed"] == {"said": ["changedAgain"], "removed": 0, "went": [], "failed": []}
    assert got["marked"] == {"said": [], "removed": 0, "went": [], "failed": [409], "text": "mine\n"}
    assert got["left"] == {"content": ["content", "left\n"], "text": "left\n", "removed": 1, "went": []}
    assert got["refused"] == {"sent": 0, "removed": 0}
    assert got["noText"] == {"sent": 0, "failed": [None]}


def test_merge_by_hand_asks_until_the_text_held_is_the_one_asked_about():
    """Merge by hand (R11): in markdown, or nothing; the conflict asked
    again (merge=1) and again while typed on meanwhile; then the banner
    gone, the markers in, the caret on the first, the 409's hash held, no
    save while markers are left, then a normal save with that hash. No
    clash now: saved, the banner gone, Done goes on if it raised it. Not
    asked: the banner stays and says so. Changes left here: nothing
    asked, their markers given."""
    got = editsync_run("""
      const out = {};
      const markers = 'top\\n<<<<<<< mine\\na\\n=======\\nb\\n>>>>>>> theirs\\n';
      const m = editsyncEditor();
      m.s.leftDraft({ conflict: 'old' });
      m.ui.markdown = false;
      await m.s.mergeByHand();
      out.notMarkdown = { sent: m.sent.length, removed: m.ui.removed };
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      e.answers.push(answer(409, { error: 'file_changed', file_hash: 'h2', conflict: 'stale' }));
      await e.s.autoSave();
      const d = later();
      e.answers.push(d.promise);
      const merging = e.s.mergeByHand();
      await settle();
      e.surf.type('alice typed\\n');
      d.resolve(answer(409, { error: 'file_changed', file_hash: 'h2', conflict: 'stale' }));
      e.answers.push(answer(409, { error: 'file_changed', file_hash: 'h3', conflict: markers }));
      await merging;
      out.asked = e.sent.slice(1).map(x => [x.save[0][1], x.save.find(([k]) => k === 'merge')[1]]);
      out.merged = { text: e.surf.text, caret: e.surf.caret, hash: e.ui.hash, removed: e.ui.removed };
      await e.s.autoSave();
      out.whileMarkers = e.sent.length;
      e.surf.type('top\\na\\n');
      e.answers.push(answer(200, { file_hash: 'h4' }));
      await e.s.autoSave();
      out.after = e.sent[3].save;
      const c = editsyncEditor();
      c.surf.type('alice\\n');
      c.answers.push(answer(409, { error: 'file_changed', conflict: markers }),
                     answer(200, { file_hash: 'h5' }), editsyncDone());
      await c.s.finish();
      await settle();
      await c.s.mergeByHand();
      await settle();
      out.clean = { removed: c.ui.removed, went: c.ui.went, hash: editsyncHashSent(c), saved: c.s.saved() };
      const f = editsyncEditor();
      f.s.leftDraft({ conflict: 'old' });
      f.answers.push(answer(500, 'boom', 'text/plain'));
      await f.s.mergeByHand();
      out.failed = { said: f.ui.said, removed: f.ui.removed };
      const l = editsyncEditor();
      l.s.leftDraft({ left: { content: 'left\\n', at: 'then' }, conflict: markers });
      await l.s.mergeByHand();
      out.left = { sent: l.sent.length, text: l.surf.text, hash: l.ui.hash, removed: l.ui.removed };
      return out;
    """)
    assert got["notMarkdown"] == {"sent": 0, "removed": 0}
    assert got["asked"] == [["alice\n", "1"], ["alice typed\n", "1"]]
    assert got["merged"] == {"text": "top\n<<<<<<< mine\na\n=======\nb\n>>>>>>> theirs\n", "caret": 4,
                             "hash": "h3", "removed": 1}
    assert got["whileMarkers"] == 3
    assert got["after"] == [["content", "top\na\n"], ["file_hash", "h3"], ["merge", "1"]]
    assert got["clean"] == {"removed": 1, "went": ["/page/main/p"], "hash": "h5", "saved": True}
    assert got["failed"] == {"said": ["unmerged"], "removed": 0}
    assert got["left"] == {"sent": 0, "text": "top\n<<<<<<< mine\na\n=======\nb\n>>>>>>> theirs\n", "hash": "h1",
                           "removed": 1}


def test_done_and_a_link_save_in_the_queue_and_leave_once_saved():
    """Done: the timer goes at once; saved with done=1 in the queue after
    a save in flight, with the text read then (none: Not saved) and the
    hash that save gave; done: gone to the page; refused or no answer: Not
    saved, the editor stays, tried again as an auto-save. A second Done,
    or a link after it, sends nothing. A link: saved, followed; a conflict:
    the banner. A 409 on auto-save (R6): the banner once, its timer
    cleared, polls without the hash. The banner up: Done and a link send
    nothing and scroll to it. Done ends a hand merge, its markers sent."""
    got = editsync_run("""
      const out = {};
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      const d = later();
      e.answers.push(d.promise, editsyncDone());
      e.s.autoSave();
      await settle();
      e.surf.type('alice more\\n');
      const done = e.s.finish();
      e.s.finish();
      e.s.finish('/page/main/q');
      out.timers = e.clock.pending();
      await settle();
      out.queued = e.sent.length;
      d.resolve(answer(200, { file_hash: 'h2' }));
      await done;
      out.posted = { sent: e.sent.slice(1), went: e.ui.went, leaving: e.s.isLeaving() };
      const ask = async (a, setup = () => {}) => {
        const x = editsyncEditor();
        x.surf.type('x\\n');
        setup(x);
        x.answers.push(a);
        await x.s.finish();
        await settle();
        return { went: x.ui.went, failed: x.ui.failed, leaving: x.s.isLeaving(), sent: x.sent.length };
      };
      out.refused = await ask(answer(500, 'boom', 'text/plain'));
      out.threw = await ask('throw');
      out.unwritable = await ask(editsyncDone(), x => { x.surf.text = null; });
      const follow = async (...answers) => {
        const x = editsyncEditor();
        x.surf.type('x\\n');
        x.answers.push(...answers);
        await x.s.finish('/page/main/q');
        await settle();
        return { went: x.ui.went, failed: x.ui.failed, conflicts: x.ui.conflicts, timers: x.clock.pending() };
      };
      out.followSaved = await follow(editsyncDone());
      out.followClash = await follow(answer(409, { error: 'file_changed', by: 'bob' }));
      out.followThrew = await follow('throw');
      const c = editsyncEditor();
      c.surf.type('x\\n');
      c.s.cancelTimer();
      c.answers.push(answer(409, { error: 'file_changed', by: 'bob' }), answer(409, { by: 'carol' }));
      await c.s.autoSave();
      c.surf.type('xy\\n');
      out.timerAfterKey = c.clock.pending();
      await c.s.autoSave();
      c.answers.push(answer(200, { file_hash: 'h1' }));
      await c.s.poll();
      out.clash = { conflicts: c.ui.conflicts, saves: c.sent.filter(s => s.save).length, query: c.sent.at(-1).hash };
      // Done, or a link, with the banner up: nothing sent, the banner shown.
      const b = editsyncEditor({ leftBase: ['left_base', 'b0'] });
      b.s.leftDraft({ left: { content: 'x', at: 'then' } });
      out.underBanner = [];
      for (const go of [() => b.s.finish(), () => b.s.finish('/page/main/q')]) {
        go();
        await settle();
        out.underBanner.push([b.sent.length, b.ui.shown, b.ui.conflicts.length, b.ui.went, b.s.isLeaving()]);
      }
      // Done saving markers anyway ends the hand merge: refused, the next
      // auto-save sends them.
      const h = editsyncEditor();
      await editsyncHandMerge(h, '<<<<<<< a\\n=======\\n>>>>>>> b\\n');
      h.answers.push(answer(500, 'boom', 'text/plain'), editsyncUnchanged(), answer(200, { file_hash: 'h2' }));
      await h.s.finish();
      await h.s.autoSave();
      out.handMergeEnded = h.sent.map(x => Object.keys(x)[0] + (x.save?.some(([k]) => k === 'done') ? ' done' : ''));
      return out;
    """)
    assert got["queued"] == 1 and got["timers"] == [30000]   # the save's time limit, no auto-save
    assert got["posted"] == {"sent": [{"save": [["content", "alice more\n"], ["file_hash", "h2"], ["merge", "1"], ["done", "1"]],
                                       "keepalive": False}], "went": ["/page/main/p"], "leaving": True}
    assert got["refused"] == {"went": [], "failed": [500], "leaving": False, "sent": 1}
    assert got["threw"] == {"went": [], "failed": [[None, "unreachable"]], "leaving": False, "sent": 1}
    assert got["unwritable"] == {"went": [], "failed": [None], "leaving": False, "sent": 0}
    assert got["followSaved"] == {"went": ["/page/main/q"], "failed": [], "conflicts": [], "timers": []}
    assert got["followClash"]["conflicts"] == [{"error": "file_changed", "by": "bob"}]
    assert got["followClash"]["went"] == []
    assert got["followThrew"] == {"went": [], "failed": [[None, "unreachable"]], "conflicts": [], "timers": [2000]}
    assert got["timerAfterKey"] == [2000]
    assert got["clash"] == {"conflicts": [{"error": "file_changed", "by": "bob"}], "saves": 1, "query": {}}
    assert got["underBanner"] == [[0, 1, 1, [], False], [0, 2, 1, [], False]]
    assert got["handMergeEnded"] == ["save done", "hash", "save"]


def test_a_failed_auto_save_is_told_and_tried_again():
    """Saving fails: a save with no answer, a 5xx, the login page (a
    session that ended: its own words) or none in time keeps the dot on,
    shows Not saved once for each reason in a row and is tried again after 2 s, 4 s, 8 s … at
    most 30 s; the next save that succeeds takes the notice away and
    starts the backoff again. A refusal no try can change (400, 403,
    404, 413) is told, not tried again. Nothing is tried once the editor
    holds what was saved."""
    got = editsync_run("""
      const out = {};
      const login = () => answer(200, '<html>Sign in</html>', 'text/html',
                                 { redirected: true, url: 'http://wiki/login?next=%2Fapi%2Fsave%2Fp' });
      const delays = [];
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      e.s.cancelTimer();
      const q = editsyncUnchanged;
      e.answers.push('throw', q(), answer(502, 'bad gateway', 'text/plain'), q(), login(), q(), 'throw', q(), 'throw', q(), 'throw');
      await e.s.autoSave();
      for (let i = 0; i < 5; i++) {
        delays.push(...e.clock.pending());
        e.clock.fire();
        await settle(); await settle();
      }
      delays.push(...e.clock.pending());
      out.failing = { delays, failed: [...e.ui.failed], dot: e.ui.dot, saves: e.sent.filter(x => x.save).length,
                      asked: e.sent.filter(x => x.hash).length };
      e.answers.push(q(), answer(200, { file_hash: 'h2' }));
      e.clock.fire();
      await settle(); await settle();
      out.after = { gone: e.ui.gone, dot: e.ui.dot, timers: e.clock.pending(), hash: e.ui.hash };
      e.surf.type('alice bob\\n');
      e.s.cancelTimer();
      e.answers.push('throw');
      await e.s.autoSave();
      out.again = { failed: e.ui.failed.length, timers: e.clock.pending() };
      for (const status of [400, 403, 404, 413]) {
        const r = editsyncEditor();
        r.surf.type('alice\\n');
        r.s.cancelTimer();
        r.answers.push(answer(status, 'no', 'text/plain'));
        await r.s.autoSave();
        out[status] = { failed: r.ui.failed, timers: r.clock.pending() };
      }
      const l = editsyncEditor();
      l.surf.type('alice\\n');
      l.s.cancelTimer();
      l.answers.push(login());
      await l.s.autoSave();
      out.signedOut = l.ui.failed;
      const b = editsyncEditor();
      b.surf.type('alice\\n');
      b.s.cancelTimer();
      b.answers.push('throw', q());
      await b.s.autoSave();
      b.surf.type('# A\\n\\nalice\\n');
      b.clock.fire();
      await settle();
      out.typedBack = { saves: b.sent.length, gone: b.ui.gone, timers: b.clock.pending() };
      return out;
    """)
    assert got["failing"] == {"delays": [2000, 4000, 8000, 16000, 30000, 30000], "failed": [[None, "unreachable"], 502, [200, "signedOut"], [None, "unreachable"]],
                              "dot": True, "saves": 6, "asked": 5}
    assert got["after"] == {"gone": 1, "dot": False, "timers": [], "hash": "h2"}
    assert got["again"] == {"failed": 5, "timers": [2000]}
    for status in ("400", "403", "404", "413"):
        assert got[status] == {"failed": [int(status)], "timers": []}
    assert got["signedOut"] == [[200, "signedOut"]]
    assert got["typedBack"] == {"saves": 2, "gone": 1, "timers": []}


def test_a_hung_request_ends_at_its_time_limit():
    """A poll's question gets 10 s, a save 30 s: past it the request fails
    (aborted), and its answer, coming later, is dropped. Questions asked
    while one waits in the queue don't pile up before a save."""
    got = editsync_run("""
      const out = {};
      const e = editsyncEditor();
      const d = later();
      e.answers.push(d.promise);
      const p = e.s.poll();
      await settle();
      out.waiting = e.clock.pending();
      e.clock.fire(10000);
      await p;
      d.resolve(answer(200, { file_hash: 'h9', content: 'bob\\n', by: 'bob' }));
      await settle();
      out.after = { sent: e.sent.map(x => Object.keys(x)[0]), hash: e.ui.hash, text: e.surf.text, notes: e.ui.notes };
      const h = editsyncEditor();
      h.surf.type('alice\\n');
      h.s.cancelTimer();
      const saving2 = h.s.autoSave();
      h.s.poll(); h.s.poll(); h.s.poll();
      await settle();
      out.saveTimers = h.clock.pending();
      h.answers.push(answer(200, { file_hash: 'h1' }));
      h.clock.fire(30000);
      await saving2;
      await settle(); await settle();
      out.hungSave = { failed: h.ui.failed, sent: h.sent.map(x => Object.keys(x)[0]), timers: h.clock.pending() };
      return out;
    """)
    assert got["waiting"] == [10000]
    assert got["after"] == {"sent": ["hash"], "hash": "h1", "text": "# A\n\nalice\n", "notes": []}
    assert got["saveTimers"] == [30000]
    assert got["hungSave"] == {"failed": [[None, "unreachable"]], "sent": ["save", "hash"], "timers": [2000]}


def test_a_save_whose_answer_was_lost_is_no_clash_with_itself():
    """A save the server wrote whose answer the editor lost: the next
    save (an auto-save, Done) asks the page's text first, and where it is
    what the failed save sent, takes its hash as saved and saves from it;
    the poll takes it too. The page holding someone else's text: saved
    from the old hash, its clash the banner as before."""
    got = editsync_run("""
      const out = {};
      const lostText = '# A\\n\\nalice\\n\\nmore\\n';
      const clash = () => answer(409, { error: 'file_changed', file_hash: 'h2', conflict: '<<<' });
      const pageNow = content => answer(200, { file_hash: 'h2', content, by: '' });
      const e = editsyncEditor();
      e.surf.type(lostText);
      e.s.cancelTimer();
      e.answers.push('throw');
      await e.s.autoSave();
      e.surf.type(lostText + 'and more\\n');
      e.s.cancelTimer();
      e.answers.push(pageNow(lostText), answer(200, { file_hash: 'h3' }));
      await e.s.autoSave();
      out.autoSave = { sent: e.sent.map(x => x.hash || Object.fromEntries(x.save).file_hash), conflicts: e.ui.conflicts.length,
                       hash: e.ui.hash, dot: e.ui.dot, gone: e.ui.gone, timers: e.clock.pending() };
      const o = editsyncEditor();
      o.surf.type(lostText);
      o.s.cancelTimer();
      o.answers.push('throw', pageNow('bob\\n'), clash());
      await o.s.autoSave();
      o.surf.type(lostText + 'x\\n');
      o.s.cancelTimer();
      await o.s.autoSave();
      out.theirs = { conflicts: o.ui.conflicts.length, hash: o.ui.hash };
      const p = editsyncEditor();
      p.surf.type(lostText);
      p.s.cancelTimer();
      p.answers.push(answer(500, 'boom', 'text/plain'), pageNow(lostText));
      await p.s.autoSave();
      await p.s.poll();
      out.poll = { hash: p.ui.hash, dot: p.ui.dot, notes: p.ui.notes, saved: p.s.saved(), timers: p.clock.pending() };
      const d = editsyncEditor();
      d.surf.type(lostText);
      d.s.cancelTimer();
      d.answers.push('throw');
      await d.s.finish();
      d.surf.type(lostText + 'x\\n');
      d.s.cancelTimer();
      d.answers.push(pageNow(lostText), editsyncDone());
      await d.s.finish();
      await settle(); await settle();
      out.done = { conflicts: d.ui.conflicts.length, went: d.ui.went, hash: d.ui.hash };
      return out;
    """)
    assert got["autoSave"] == {"sent": ["h1", {"hash": "h1"}, "h2"], "conflicts": 0, "hash": "h3", "dot": False,
                               "gone": 1, "timers": []}
    assert got["theirs"] == {"conflicts": 1, "hash": "h1"}
    assert got["poll"] == {"hash": "h2", "dot": False, "notes": [], "saved": True, "timers": [2000]}
    assert got["done"] == {"conflicts": 0, "went": ["/page/main/p"], "hash": "h2"}


def test_a_lost_save_merged_with_another_change_is_no_clash_with_itself():
    """A save the server wrote, merged with someone else's change in other
    lines, whose answer the editor lost: the page holds the lost text's
    changes as sent and the other's apart from them, so the next save's
    clash takes the page as that save's merged answer: the other's lines
    go into the field over the typing, and the save goes again, from the
    page's hash, with the field's text now; the poll takes it too. The
    page without the lost changes, or with the other's change on their
    lines: the banner as before."""
    got = editsync_run("""
      const out = {};
      const clash = () => answer(409, { error: 'file_changed', file_hash: 'h2', conflict: '<<<' });
      const pageNow = content => answer(200, { file_hash: 'h2', content, by: 'bob' });
      const run = async (page, then = answer(200, { file_hash: 'h3' }), typed = 'one AB\\n\\ntwo\\n') => {
        const e = editsyncEditor({ text: 'one\\n\\ntwo\\n' });
        e.surf.type('one A\\n\\ntwo\\n');
        e.s.cancelTimer();
        e.answers.push('throw');
        await e.s.autoSave();
        e.surf.type(typed);
        e.s.cancelTimer();
        e.answers.push(pageNow(page), then);
        await e.s.autoSave();
        const last = e.sent[e.sent.length - 1];
        return { conflicts: e.ui.conflicts.length, text: e.surf.text, hash: e.ui.hash, notes: e.ui.notes,
                 last: last.save ? Object.fromEntries(last.save) : last };
      };
      out.merged = await run('one A\\n\\ntwo bob\\n');
      out.notMine = await run('one\\n\\ntwo bob\\n', clash());
      out.onMine = await run('one A bob\\n\\ntwo\\n', clash());
      const p = editsyncEditor({ text: 'one\\n\\ntwo\\n' });
      p.surf.type('one A\\n\\ntwo\\n');
      p.s.cancelTimer();
      p.answers.push(answer(500, 'boom', 'text/plain'), pageNow('one A\\n\\ntwo bob\\n'));
      await p.s.autoSave();
      await p.s.poll();
      out.poll = { text: p.surf.text, hash: p.ui.hash, dot: p.ui.dot, saved: p.s.saved(), gone: p.ui.gone };
      return out;
    """)
    assert got["merged"] == {"conflicts": 0, "text": "one AB\n\ntwo bob\n", "hash": "h3", "notes": ["bob"],
                             "last": {"content": "one AB\n\ntwo bob\n", "file_hash": "h2", "merge": "1"}}
    assert got["notMine"]["conflicts"] == 1 and got["notMine"]["text"] == "one AB\n\ntwo\n"
    assert got["onMine"]["conflicts"] == 1 and got["onMine"]["text"] == "one AB\n\ntwo\n"
    assert got["poll"] == {"text": "one A\n\ntwo bob\n", "hash": "h2", "dot": False, "saved": True, "gone": 1}


def test_after_a_lost_answer_the_page_is_asked_before_saving_again():
    """A save that failed and may have been written: the next save asks
    the page first (Live changes' question) and sends only once that
    answer settled it: the lost save taken (its hash), or not in the
    page (the old hash). The question failing sends nothing: tried again
    by the backoff. Leaving meanwhile can't ask: its text is kept for the
    next visit (keep_left), never merged from the old hash. A field that
    can't give its text after the question saves nothing."""
    got = editsync_run("""
      const out = {};
      const pageNow = content => answer(200, { file_hash: 'h2', content, by: '' });
      const lostOne = async e => {
        e.surf.type('one\\nmine\\n');
        e.s.cancelTimer();
        e.answers.push('throw');
        await e.s.autoSave();
        e.surf.type('one\\nmine\\nmore\\n');
        e.s.cancelTimer();
      };
      const kinds = e => e.sent.map(x => x.hash ? 'hash' : x.save ? Object.fromEntries(x.save).file_hash || 'save' : Object.keys(x)[0]);
      const e = editsyncEditor({ text: 'one\\n' });
      await lostOne(e);
      e.answers.push('throw');
      await e.s.autoSave();
      out.failed = { sent: kinds(e), timers: e.clock.pending() };
      e.answers.push(pageNow('one\\nmine\\n'), answer(200, { file_hash: 'h3' }));
      await e.s.autoSave();
      out.taken = { sent: kinds(e), hash: e.ui.hash, dot: e.ui.dot };
      const n = editsyncEditor({ text: 'one\\n' });
      await lostOne(n);
      n.answers.push(pageNow('one\\nbob\\n'), answer(200, { file_hash: 'h3' }));
      await n.s.autoSave();
      out.absent = { sent: kinds(n), hash: n.ui.hash };
      const l = editsyncEditor({ text: 'one\\n' });
      await lostOne(l);
      l.s.leave();
      await settle();
      out.left = Object.fromEntries(l.sent[l.sent.length - 1].save).keep_left;
      const z = editsyncEditor({ text: 'one\\n' });
      await lostOne(z);
      z.answers.push(answer(409, { error: 'file_changed', conflict: '<<<' }));
      z.answers.push(pageNow('one\\nmine\\n'));
      const real = z.surf.getText;
      let reads = 0;
      z.surf.getText = function () { return ++reads > 1 ? null : real.call(this); };
      await z.s.autoSave();
      out.unreadable = { sent: kinds(z), conflicts: z.ui.conflicts.length };
      return out;
    """)
    assert got["failed"] == {"sent": ["h1", "hash"], "timers": [4000]}
    assert got["taken"] == {"sent": ["h1", "hash", "hash", "h2"], "hash": "h3", "dot": False}
    assert got["absent"] == {"sent": ["h1", "hash", "h1"], "hash": "h3"}
    assert got["left"] == "1"
    assert got["unreadable"]["sent"].count("save") == 0 and "null" not in str(got)


def test_done_that_fails_or_hangs_stays_and_leaving_meanwhile_saves():
    """Done (or a link) with no answer, or none in 30 s: Not saved, the
    editor stays, the text kept. Leaving while Done's save is out sends
    the save on leaving with a text not confirmed saved; once Done is
    answered (saved), nothing."""
    got = editsync_run("""
      const out = {};
      const h = editsyncEditor();
      h.surf.type('alice\\n');
      const done = h.s.finish();
      await settle();
      h.answers.push(answer(200, { file_hash: 'h2' }));
      h.s.leave();
      await settle();
      out.leftWhileOut = { sent: h.sent.map(x => [x.save.at(-1)[0], x.save[0][1], x.keepalive]),
                           timers: h.clock.pending() };
      h.clock.fire(30000);
      await done;
      out.hung = { failed: h.ui.failed, leaving: h.s.isLeaving(), went: h.ui.went, text: h.surf.text };
      const f = editsyncEditor();
      f.surf.type('alice\\n');
      const following = f.s.finish('/page/main/q');
      await settle();
      f.clock.fire(30000);
      await following;
      out.followHung = { failed: f.ui.failed, went: f.ui.went, leaving: f.s.isLeaving() };
      const s = editsyncEditor();
      s.surf.type('alice\\n');
      s.answers.push(editsyncDone());
      await s.s.finish();
      s.s.leave();
      await settle();
      out.leftAfterDone = s.sent.map(x => Object.keys(x)[0]);
      return out;
    """)
    assert got["leftWhileOut"] == {"sent": [["done", "alice\n", False], ["leaving", "alice\n", True]], "timers": [30000]}
    assert got["hung"] == {"failed": [[None, "unreachable"]], "leaving": False, "went": [], "text": "alice\n"}
    assert got["followHung"] == {"failed": [[None, "unreachable"]], "went": [], "leaving": False}
    assert got["leftAfterDone"] == ["save"]


def test_the_field_is_read_only_while_dones_save_is_out():
    """Done (or a link) pressed: the field read-only until it is answered,
    on the surface shown after a swap too, so nothing is typed its save
    doesn't carry; saved, it stays so as the page goes; failed, writable
    again."""
    got = editsync_run("""
      const out = {};
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      const d = later();
      e.answers.push(d.promise);
      const done = e.s.finish();
      await settle();
      out.out = e.surf.ro;
      const shown = e.swap();
      out.swapped = shown.ro;
      d.resolve(editsyncDone());
      await done;
      out.saved = shown.ro;
      const f = editsyncEditor();
      f.surf.type('alice\\n');
      const l = later();
      f.answers.push(l.promise);
      const following = f.s.finish('/page/main/q');
      await settle();
      out.linkOut = f.surf.ro;
      l.resolve(answer(502, 'bad gateway', 'text/plain'));
      await following;
      out.linkFailed = f.surf.ro;
      return out;
    """)
    assert got == {"out": True, "swapped": True, "saved": True, "linkOut": True, "linkFailed": False}


def test_a_failed_done_is_tried_again_as_a_failed_save():
    """Done's save failed (no answer, a 5xx, the login page): Not saved,
    the editor stays, and the text goes out by the auto-save's retry, as
    any failed save's; a refusal for good is told, not tried again."""
    got = editsync_run("""
      const out = {};
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      e.answers.push('throw', editsyncUnchanged(), answer(200, { file_hash: 'h2' }));
      await e.s.finish();
      out.failed = { failed: e.ui.failed, timers: e.clock.pending(), ro: e.surf.ro };
      e.clock.fire(2000);
      await settle(); await settle();
      out.retried = { sent: e.sent.map(x => Object.keys(x)[0]), hash: e.ui.hash, dot: e.ui.dot, gone: e.ui.gone };
      const r = editsyncEditor();
      r.surf.type('alice\\n');
      r.answers.push(answer(413, 'too large', 'text/plain'));
      await r.s.finish();
      out.refused = { failed: r.ui.failed, timers: r.clock.pending() };
      return out;
    """)
    assert got == {"failed": {"failed": [[None, "unreachable"]], "timers": [2000], "ro": False},
                   "retried": {"sent": ["save", "hash", "save"], "hash": "h2", "dot": False, "gone": 1},
                   "refused": {"failed": [413], "timers": []}}


def test_the_field_is_read_only_while_a_banner_shows():
    """The banner up (a clash, changes left here): the field read-only, on
    the surface shown after a swap too; writable when it goes (Keep mine
    saved, Merge by hand with the merged text in). A choice refused
    leaves it read-only; Keep mine puts the left text in while writable."""
    got = editsync_run("""
      const out = {};
      const markers = '<<<<<<< mine\\na\\n=======\\nb\\n>>>>>>> theirs\\n';
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      e.s.cancelTimer();
      e.answers.push(answer(409, { error: 'file_changed', by: 'bob', file_hash: 'h2', conflict: markers }));
      await e.s.autoSave();
      out.banner = e.surf.ro;
      const shown = e.swap();
      out.swapped = shown.ro;
      e.answers.push(answer(409, { error: 'file_changed', file_hash: 'h2', conflict: markers }));
      await e.s.mergeByHand();
      out.merged = { ro: shown.ro, text: shown.text, roAtApply: shown.roAtApply };
      const k = editsyncEditor();
      k.s.leftDraft({ left: { content: 'left\\n', at: 'then' } });
      k.answers.push(answer(500, 'boom', 'text/plain'));
      await k.s.keepMine();
      out.refused = { ro: k.surf.ro, removed: k.ui.removed };
      k.answers.push(answer(200, { file_hash: 'h3' }));
      await k.s.keepMine();
      out.kept = { ro: k.surf.ro, roAtApply: k.surf.roAtApply, text: k.surf.text };
      const r = editsyncEditor();
      r.s.leftDraft({});
      r.answers.push(answer(409, 'Changed meanwhile.', 'text/plain'));
      await r.s.reloadTheirs();
      out.reloadRefused = r.surf.ro;
      return out;
    """)
    assert got == {"banner": True, "swapped": True,
                   "merged": {"ro": False, "text": "<<<<<<< mine\na\n=======\nb\n>>>>>>> theirs\n",
                              "roAtApply": [False]},
                   "refused": {"ro": True, "removed": 0},
                   "kept": {"ro": False, "roAtApply": [False, False], "text": "left\n"},
                   "reloadRefused": True}


def test_keep_mine_refused_otherwise_says_not_saved():
    """Keep mine refused other than with a 409 (a 500, a 403): Not saved
    with the answer, the banner stays, nothing counts as saved."""
    got = editsync_run("""
      const out = {};
      for (const status of [500, 403]) {
        const k = editsyncEditor();
        k.surf.type('alice\\n');
        k.s.leftDraft({});
        k.answers.push(answer(status, 'no', 'text/plain'));
        await k.s.keepMine();
        out[status] = { failed: k.ui.failed, said: k.ui.said, removed: k.ui.removed, saved: k.s.saved() };
      }
      return out;
    """)
    assert got == {"500": {"failed": [500], "said": [], "removed": 0, "saved": False},
                   "403": {"failed": [403], "said": [], "removed": 0, "saved": False}}


def test_done_waits_for_a_banners_choice_and_never_posts_twice():
    """Done pressed while Keep mine's request is out waits for it: from
    Done's banner, Keep mine goes on with Done and the second Done sends
    nothing; from a banner Done didn't raise, Done saves once Keep mine
    has, with its hash. A second press of a
    choice while one is out is that one. Done or a link that waited behind
    an auto-save answered 409 sends nothing under its banner, and Keep mine
    goes on to where it was going. Done failed with a banner up meanwhile
    (a save on leaving's): the field stays read-only."""
    got = editsync_run("""
      const out = {};
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      e.answers.push(answer(409, { error: 'file_changed', by: 'bob' }));
      await e.s.finish();
      await settle();
      const d = later();
      e.answers.push(d.promise);
      const keeping = e.s.keepMine();
      const again = e.s.keepMine();
      const pressed = e.s.finish();
      await settle();
      e.answers.push(editsyncDone());
      d.resolve(answer(200, { file_hash: 'h5' }));
      await keeping; await again; await pressed;
      await settle();
      out.fromDone = { kinds: e.sent.map(x => Object.keys(x)[0]), went: e.ui.went, same: keeping === again };
      const l = editsyncEditor();
      l.surf.type('alice\\n');
      l.s.leftDraft({ left: { content: 'alice\\n', at: 'then' } });
      const d2 = later();
      l.answers.push(d2.promise, editsyncDone());
      const keeping2 = l.s.keepMine();
      const pressed2 = l.s.finish();
      await settle();
      out.waits = l.sent.length;
      d2.resolve(answer(200, { file_hash: 'h6' }));
      await keeping2; await pressed2;
      await settle();
      out.leftDraft = { kinds: l.sent.map(x => Object.keys(x)[0]), went: l.ui.went, hash: editsyncHashSent(l) };
      const w = editsyncEditor();
      w.surf.type('alice\\n');
      const auto = later();
      w.answers.push(auto.promise, answer(409, {}));
      w.s.autoSave();
      await settle();
      const link = w.s.finish('/page/main/q');
      await settle();
      auto.resolve(answer(409, { error: 'file_changed', by: 'bob' }));
      await link;
      out.behind = { sent: w.sent.length, failed: w.ui.failed, ro: w.surf.ro, conflicts: w.ui.conflicts.length, shown: w.ui.shown };
      w.answers.splice(0, 1, answer(200, { file_hash: 'h3' }), editsyncDone());
      await w.s.keepMine();
      await settle();
      out.behindWent = w.ui.went;
      const b = editsyncEditor();
      b.surf.type('alice\\n');
      const out500 = later();
      b.answers.push(out500.promise, answer(409, {}));
      const failing = b.s.finish();
      await settle();
      b.s.leave();
      await settle();
      out500.resolve(answer(500, 'boom', 'text/plain'));
      await failing;
      out.failedUnder = { ro: b.surf.ro, conflicts: b.ui.conflicts.length };
      return out;
    """)
    assert got["fromDone"] == {"kinds": ["save", "save", "save"], "went": ["/page/main/p"], "same": True}
    assert got["waits"] == 1
    assert got["leftDraft"] == {"kinds": ["save", "save"], "went": ["/page/main/p"], "hash": "h6"}
    assert got["behind"] == {"sent": 1, "failed": [], "ro": True, "conflicts": 1, "shown": 1}
    assert got["behindWent"] == ["/page/main/q"]
    assert got["failedUnder"] == {"ro": True, "conflicts": 1}


def test_the_not_saved_notice_follows_the_reason_now():
    """Saves failing for one reason, then another: the notice says the
    reason of the failure now (no answer, then the session ended: log in
    again), once per reason, and the retries go on, so a save after
    logging in again goes through."""
    got = editsync_run("""
      const login = () => answer(200, '<html>Sign in</html>', 'text/html',
                                 { redirected: true, url: 'http://wiki/login?next=%2Fapi%2Fsave%2Fp' });
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      e.s.cancelTimer();
      const q = editsyncUnchanged;
      e.answers.push('throw', q(), login(), q(), login(), q(), answer(200, { file_hash: 'h2' }));
      await e.s.autoSave();
      for (let i = 0; i < 3; i++) { e.clock.fire(); await settle(); await settle(); }
      return { failed: e.ui.failed, gone: e.ui.gone, hash: e.ui.hash, saves: e.sent.filter(x => x.save).length };
    """)
    assert got == {"failed": [[None, "unreachable"], [200, "signedOut"]], "gone": 1, "hash": "h2", "saves": 4}


def test_a_409_whose_body_never_comes_is_a_failed_save():
    """A 409 whose body hangs: past the save's time limit it is a failed
    save, told and tried again, and the queue goes on (a poll); Done's the
    same."""
    got = editsync_run("""
      const out = {};
      const hung = () => ({ ...answer(409, null), json: () => new Promise(() => {}), text: () => new Promise(() => {}) });
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      e.s.cancelTimer();
      e.answers.push(hung());
      const saving = e.s.autoSave();
      await settle(); await settle();
      e.clock.fire(30000);
      await saving;
      out.autoSave = { failed: e.ui.failed, timers: e.clock.pending(), conflicts: e.ui.conflicts };
      e.answers.push(answer(200, { file_hash: 'h1', editing: [] }));
      await e.s.poll();
      out.polled = e.sent.map(x => Object.keys(x)[0]);
      const c = editsyncEditor();
      c.surf.type('alice\\n');
      c.answers.push(hung());
      const done = c.s.finish();
      for (let i = 0; i < 4; i++) await settle();
      c.clock.fire(30000);
      await done;
      for (let i = 0; i < 4; i++) await settle();
      out.done = { conflicts: c.ui.conflicts, failed: c.ui.failed, went: c.ui.went };
      return out;
    """)
    assert got["autoSave"] == {"failed": [[None, "unreachable"]], "timers": [2000], "conflicts": []}
    assert got["polled"] == ["save", "hash"]
    assert got["done"] == {"conflicts": [], "failed": [[None, "unreachable"]], "went": []}


def test_a_save_passes_a_poll_out_and_its_late_answer_is_dropped():
    """A poll's question out (hanging) when a save is due: the question is
    dropped and the save goes at once; the question's answer, coming after
    the save, takes nothing: it is asked again, with the save's hash."""
    got = editsync_run("""
      const e = editsyncEditor();
      const d = later();
      e.answers.push(d.promise);
      const p = e.s.poll();
      await settle();
      e.surf.type('alice\\n');
      e.s.cancelTimer();
      e.answers.push(answer(200, { file_hash: 'h2' }), answer(200, { file_hash: 'h2' }));
      await e.s.autoSave();
      await p;
      d.resolve(answer(200, { file_hash: 'h9', content: 'bob\\n', by: 'bob' }));
      await settle(); await settle();
      return { sent: e.sent.map(x => Object.keys(x)[0]), again: e.sent.at(-1).hash, hash: e.ui.hash,
               text: e.surf.text, notes: e.ui.notes, timers: e.clock.pending() };
    """)
    assert got == {"sent": ["hash", "save", "hash"], "again": {"hash": "h2"}, "hash": "h2", "text": "alice\n", "notes": [], "timers": []}


def test_a_question_an_auto_save_dropped_is_asked_again_after_it():
    """A poll's question out when the auto-save's timer fires, which drops
    it: asked again once that save is over, as no later one may come (the
    poll asks only after a key or the pointer). box: alice's save merged
    with bob's change under an open box, the box then applied, and the
    save has nothing to send: bob's change comes in; the dropped answer,
    coming last, takes nothing. failed: the save fails: none, as its
    retries would each ask; left: the editor has gone; hangs: the question
    asked again hangs too, and past its limit there is no third;
    recovered: a kept copy's save that failed at opening goes this time;
    renamed: the page is left (Rename's submit) before the answer, which
    takes nothing."""
    got = editsync_run("""
      const out = {};
      const theirs = () => answer(200, { file_hash: 'h3', content: 'alice more\\n\\nbob\\n', by: 'bob' });
      const run = async (name, { before = () => {}, answers, after = () => {} }) => {
        const e = editsyncEditor({ text: 'alice\\n' });
        e.surf.comp = true;
        e.surf.type('alice more\\n');
        e.answers.push(answer(200, { file_hash: 'h3', sent_hash: 'hs', content: 'alice more\\n\\nbob\\n',
                                     merged: true, by: 'bob' }));
        e.clock.fire(SAVE_AFTER);
        await settle(); await settle();
        // Applied: a new revision of the same text, and the input.
        e.surf.comp = false;
        e.surf.type('alice more\\n');
        const first = later();
        e.answers.push(first.promise);
        e.s.poll();
        await settle();
        before(e);
        e.answers.push(...answers);
        e.clock.fire(SAVE_AFTER);
        await settle(); await settle();
        after(e);
        first.resolve(answer(200, { file_hash: 'h9', content: 'late\\n', by: 'carol' }));
        await settle(); await settle();
        out[name] = { sent: e.sent.map(x => Object.keys(x)[0]).slice(1), text: e.surf.text, hash: e.ui.hash };
      };
      await run('box', { answers: [theirs()] });
      await run('failed', { before: e => e.surf.type('alice most\\n'), answers: ['throw', theirs()] });
      await run('left', { before: e => e.s.leave(), answers: [theirs()] });
      await run('hangs', { answers: [], after: e => e.clock.fire(10000) });
      const slow = later();
      await run('renamed', { answers: [slow.promise], after: e => { e.s.leaving(true); slow.resolve(theirs()); } });
      const r = copyEditor({ text: 'a\\n' }, { left: [{ id: 'c1', text: 'a x\\n', base: 'a\\n', fields: [['file_hash', 'h1'], ['leaving', '1']] }] });
      r.answers.push('throw');
      await settle(); await settle();
      r.s.poll();
      await settle();
      r.answers.push(answer(200, { file_hash: 'h1' }), answer(200, { file_hash: 'h2', content: 'a\\n\\nbob\\n', by: 'bob' }));
      r.clock.fire(2000);
      await settle(); await settle(); await settle();
      out.recovered = { sent: r.sent.map(x => Object.keys(x)[0]), text: r.surf.text, hash: r.ui.hash };
      return out;
    """)
    still = {"text": "alice more\n", "hash": "hs"}
    assert got == {
        "box": {"sent": ["hash", "hash"], "text": "alice more\n\nbob\n", "hash": "h3"},
        "failed": {"sent": ["hash", "save"], "text": "alice most\n", "hash": "hs"},
        "left": {"sent": ["hash", "leaving"], **still},
        "hangs": {"sent": ["hash", "hash"], **still},
        "renamed": {"sent": ["hash", "hash"], **still},
        "recovered": {"sent": ["save", "hash", "save", "hash"], "text": "a\n\nbob\n", "hash": "h2"},
    }


def test_no_retry_is_sent_once_done_has_saved():
    """An auto-save that fails while Done waits behind it sets its retry;
    Done saves: the retry sends nothing."""
    got = editsync_run("""
      const e = editsyncEditor();
      e.surf.type('alice\\n');
      e.s.cancelTimer();
      const d = later();
      e.answers.push(d.promise, editsyncUnchanged(), editsyncDone());
      const saving = e.s.autoSave();
      await settle();
      const done = e.s.finish();
      d.resolve(answer(502, 'bad gateway', 'text/plain'));
      await saving; await done;
      e.clock.fire(2000);
      await settle(); await settle();
      return { sent: e.sent.map(x => Object.keys(x)[0]), went: e.ui.went };
    """)
    assert got == {"sent": ["save", "hash", "save"], "went": ["/page/main/p"]}


# Where the others are (docs/spec/editor.md, Who else is editing): a
# surface that tells its caret's line (caretLine: optional, the others'
# fake surface has none), the places shown on it (showPlaces) by shown().
EDITSYNC_PLACES = """
  const placed = (e, line) => {
    e.surf.caret = line;
    e.surf.caretLine = function () { return this.caret; };
    return e;
  };
  const asked = async (e, a) => {
    e.answers.push(a);
    await e.s.poll();
    return e.sent.at(-1).hash;
  };
  const shown = e => (e.surf || e).shown?.at(-1);
"""


def test_the_caret_line_goes_up_as_a_line_of_the_saved_text():
    """at: the caret's line in the text of the hash sent (the last saved):
    exact in a line not typed in; in a run typed in, by position in the
    lines it replaced; in lines added, where they were added, clamped to
    the saved text's lines. None without hash (under the banner), and the
    poll with leaving=1 carries none."""
    got = editsync_run(EDITSYNC_PLACES + """
      const out = {};
      const ask = async (text, caret, base = '# A\\n\\nalice\\n') => {
        const e = placed(editsyncEditor({ text: base }), caret);
        if (text !== base) e.surf.type(text);
        return asked(e, answer(200, { file_hash: 'h1', editing: [] }));
      };
      out.unchanged = await ask('# A\\n\\nalice\\n', 2);
      out.below = await ask('# A\\nnew\\nnewer\\n\\nalice\\n', 4);
      out.changed = await ask('# A\\n\\nalice bob\\n', 2);
      out.replaced = await ask('# A\\nx\\ny\\nz\\nalice\\n', 3);
      out.atStart = await ask('x\\ny\\n# A\\n\\nalice\\n', 1);
      out.atEnd = await ask('a\\nb\\nc\\nd', 3, 'a\\nb');
      out.none = await ask('# A\\n\\nalice\\n', null);
      const c = placed(editsyncEditor(), 2);
      c.s.leftDraft({ left: { content: 'x', at: 'then' } });
      out.banner = await asked(c, answer(200, { file_hash: 'h1', editing: [] }));
      const l = placed(editsyncEditor(), 2);
      l.s.leave();
      await settle();
      out.leaving = l.sent;
      return out;
    """)
    assert got["unchanged"] == {"hash": "h1", "at": 2}
    assert got["below"] == {"hash": "h1", "at": 2}
    assert got["changed"] == {"hash": "h1", "at": 2}
    # Three lines typed over one: each at that one.
    assert got["replaced"] == {"hash": "h1", "at": 1}
    assert got["atStart"] == {"hash": "h1", "at": 0}
    assert got["atEnd"] == {"hash": "h1", "at": 1}
    assert got["none"] == {"hash": "h1"}
    assert got["banner"] == {}
    assert got["leaving"] == [{"leaving": True}]


def test_the_others_lines_come_down_into_the_text_held():
    """The answer's lines are shown where the editor holds its file_hash:
    mapped through what was typed since, sorted by line; a line in lines
    typed over or taken out, past the text's end, or none, is no place.
    At a hash not held, nobody new is shown, and who was keeps their place,
    followed through the typing, while the answer gives them a line; named
    without one, or no longer, gone at once. A poll that throws or meets a
    server in trouble (5xx) keeps them;
    a refused answer, the banner and leaving clear all."""
    got = editsync_run(EDITSYNC_PLACES + """
      const out = {};
      const e = placed(editsyncEditor({ text: 'a\\nb\\nc\\nd' }), 0);
      const at = (h, editing) => answer(200, { file_hash: h, editing });
      await asked(e, at('h1', [{ name: 'bob', line: 2 }, { name: 'carol', line: 0 }, { name: 'dan' },
                               { name: 'erin', line: 4 }]));
      out.held = shown(e);
      e.surf.type('a\\nnew\\nb\\nc\\nd');
      await asked(e, at('h1', [{ name: 'bob', line: 2 }, { name: 'carol', line: 1 }]));
      out.typedAbove = shown(e);
      e.surf.type('a\\nnew\\nb\\nC!\\nd');
      await asked(e, at('h1', [{ name: 'bob', line: 2 }, { name: 'carol', line: 1 }]));
      out.inMyRun = shown(e);
      e.surf.type('a\\nnew\\nC!\\nd');
      await asked(e, at('h1', [{ name: 'bob', line: 3 }, { name: 'carol', line: 1 }]));
      out.deleted = shown(e);
      await asked(e, at('h1', [{ name: 'bob', line: 3 }, { name: 'carol', line: 0 }]));
      e.ui.refuse = true;
      e.surf.type('top\\na\\nnew\\nC!\\nd');
      const stale = editing => answer(200, { file_hash: 'h2', content: 'a\\nb\\nc\\nd\\ne', editing });
      await asked(e, stale([{ name: 'bob', line: 4 }, { name: 'carol', line: 1 }, { name: 'eve', line: 0 }]));
      out.stale = shown(e);
      await asked(e, 'throw');
      out.threw = shown(e);
      await asked(e, answer(502, 'bad gateway', 'text/plain'));
      out.down = shown(e);
      await asked(e, stale([{ name: 'bob', line: 4 }, { name: 'carol' }]));
      out.noLine = shown(e);
      await asked(e, stale([]));
      out.gone = shown(e);
      await asked(e, stale([{ name: 'bob', line: 4 }]));
      await asked(e, answer(403, 'no', 'text/plain'));
      out.refused = shown(e);
      const c = placed(editsyncEditor(), 0);
      await asked(c, at('h1', [{ name: 'bob', line: 2 }]));
      c.s.leftDraft({ left: { content: 'x', at: 'then' } });
      out.banner = shown(c);
      const l = placed(editsyncEditor(), 0);
      await asked(l, at('h1', [{ name: 'bob', line: 2 }]));
      const d = later();
      l.answers.push(d.promise);
      const p = l.s.poll();
      await settle();
      l.s.leave();
      d.resolve(at('h1', [{ name: 'bob', line: 2 }]));
      await p;
      out.leaving = shown(l);
      const w = placed(editsyncEditor({ text: 'a\\nb\\nc\\nd' }), 0);
      await asked(w, at('h1', [{ name: 'bob', line: 2 }, { name: 'carol', line: 3 }]));
      w.surf.text = 'a\\nb\\nC\\nd';
      out.swapped = shown(w.swap());
      return out;
    """)
    assert got["held"] == [{"name": "carol", "line": 0}, {"name": "bob", "line": 2}]
    assert got["typedAbove"] == [{"name": "carol", "line": 2}, {"name": "bob", "line": 3}]
    # bob's line typed over (c to C!): no pill for him, not one beside it.
    assert got["inMyRun"] == [{"name": "carol", "line": 2}]
    # carol's line taken out: no pill for her.
    assert got["deleted"] == [{"name": "bob", "line": 3}]
    # h2 not held (its text not taken): eve isn't shown, bob and carol stay
    # where they were, a line further down for the line typed at the top.
    assert got["stale"] == [{"name": "carol", "line": 1}, {"name": "bob", "line": 4}]
    assert got["threw"] == got["stale"]
    # A server in trouble (5xx) is a failed question too, not a refusal.
    assert got["down"] == got["stale"]
    assert got["noLine"] == [{"name": "bob", "line": 4}]
    assert got["gone"] == []
    assert got["refused"] == []
    assert got["banner"] == []
    assert got["leaving"] == []
    # The other surface's text has bob's line otherwise (c to C): gone.
    assert got["swapped"] == [{"name": "carol", "line": 3}]


def test_no_caret_line_goes_up_where_it_cant_be_right():
    """After Merge by hand, until a save gives the text a hash again, the
    text held is no hash's: no at, no lines (a failed save keeps it so).
    A surface whose caretLine throws asks all the same, without at. Merge
    by hand clears the places at once."""
    got = editsync_run(EDITSYNC_PLACES + """
      const out = {};
      const at = (h, editing) => answer(200, { file_hash: h, editing });
      const e = placed(editsyncEditor(), 0);
      await asked(e, at('h1', [{ name: 'bob', line: 2 }]));
      e.surf.focused = false;
      await editsyncHandMerge(e, '<<<<<<< a\\nx\\n=======\\ny\\n>>>>>>> b\\n');
      out.handMerge = shown(e);
      e.surf.type('x\\ny\\n');
      e.answers.push('throw');
      await e.s.autoSave();
      out.query = await asked(e, at('h1', [{ name: 'bob', line: 0 }]));
      out.shown = shown(e);
      const t = placed(editsyncEditor(), 0);
      t.surf.caretLine = () => { throw new Error('no caret'); };
      out.threw = await asked(t, at('h1', []));
      return out;
    """)
    assert got == {"handMerge": [], "query": {"hash": "h1"}, "shown": [], "threw": {"hash": "h1"}}


def test_a_section_editors_places_are_lines_of_its_section():
    """A section's editor sends its caret's line in the section's text,
    with h, and shows the lines told in that frame."""
    got = editsync_run(EDITSYNC_PLACES + """
      const e = placed(editsyncEditor({ text: '## S\\none\\ntwo', section: { start: '9', end: '20', idx: '1',
                                                                          heading: '## S' } }), 2);
      e.surf.type('## S\\nzero\\none\\ntwo');
      e.surf.caret = 3;
      const q = await asked(e, answer(200, { file_hash: 'h1', editing: [{ name: 'bob', section: 'S', line: 1 }] }));
      return { q, shown: shown(e) };
    """)
    assert got == {"q": {"hash": "h1", "h": "## S", "at": 2}, "shown": [{"name": "bob", "line": 2}]}


def test_a_copy_is_kept_at_a_failed_save_and_before_leaving():
    """A copy kept in the browser: written at every failed save with a
    text and before the save on leaving goes out, with the fields that
    save would post: keep_left under the banner; a failed save that may
    have been written, leaving=1 without merge; else leaving=1 and merge.
    The base only for a whole page's editor. Nothing to save on leaving,
    nothing kept."""
    got = editsync_run("""
      const out = {};
      const a = copyEditor();
      a.surf.type('# A\\n\\nalice\\nbob\\n');
      a.s.cancelTimer();
      a.answers.push('throw');
      await a.s.autoSave();
      out.lost = a.copies();
      const r = copyEditor();
      r.surf.type('x\\n');
      r.s.cancelTimer();
      r.answers.push(answer(403, 'no', 'text/plain'));
      await r.s.autoSave();
      out.refused = r.copies();
      const l = copyEditor({ section: { start: '0', end: '9', idx: '3', heading: '## S' } });
      l.surf.type('## S\\nx\\n');
      l.s.leave();
      const raw = JSON.parse([...l.storage.items.values()][0]).fields;
      out.leaving = { copies: l.copies(), sent: l.sent.length,
                      asPosted: JSON.stringify(raw) === JSON.stringify(l.sent[0].save.slice(1)) };
      const c = copyEditor();
      c.s.leftDraft({});
      c.s.leave();
      out.conflict = c.copies();
      const n = copyEditor();
      n.s.leave();
      out.nothing = n.copies();
      return out;
    """)
    base = "# A\n\nalice\n"
    assert got["lost"] == [{"text": "# A\n\nalice\nbob\n", "base": base,
                            "fields": {"file_hash": "h1", "leaving": "1"}}]
    assert got["refused"] == [{"text": "x\n", "base": base,
                               "fields": {"file_hash": "h1", "merge": "1", "leaving": "1"}}]
    assert got["leaving"] == {"copies": [{"text": "## S\nx\n", "base": None, "fields": {
        "file_hash": "h1", "start_char": "0", "end_char": "9", "merge": "1", "leaving": "1",
        "section_idx": "3", "section_heading": "## S"}}], "sent": 1, "asPosted": True}
    assert got["conflict"] == [{"text": base, "base": base,
                                "fields": {"file_hash": "h1", "merge": "1", "leaving": "1", "keep_left": "1"}}]
    assert got["nothing"] == []


def test_a_copy_goes_only_once_the_page_has_its_text():
    """The copy is removed by a save confirmed that was taken at or after
    it (an auto-save, the unchanged text, Keep mine, Done, Reload theirs'
    setting aside) or the editor taking the page's text as its own; not by
    an earlier save's answer, nor a poll that takes nothing."""
    got = editsync_run("""
      const out = {};
      const e = copyEditor();
      e.surf.type('one\\n');
      e.s.cancelTimer();
      const first = later();
      e.answers.push(first.promise);
      const saving = e.s.autoSave();
      await settle();
      e.surf.type('two\\n');
      e.s.leave();
      first.resolve(answer(200, { file_hash: 'h2' }));
      await saving; await settle();
      out.earlierAnswer = e.copies().map(c => c.text);
      // A copy from a failed auto-save, then what follows.
      const failedOnce = async () => {
        const f = copyEditor();
        f.surf.type('# A\\n\\nalice\\nbob\\n');
        f.s.cancelTimer();
        f.answers.push('throw');
        await f.s.autoSave();
        f.s.cancelTimer();
        return f;
      };
      const run = async (name, then, start = failedOnce) => {
        const f = await start();
        const before = f.copies().length;
        await then(f);
        await settle(); await settle();
        out[name] = [before, f.copies().length];
      };
      await run('saved', async f => {
        f.answers.push(editsyncUnchanged(), answer(200, { file_hash: 'h2' }));
        await f.s.autoSave();
      });
      await run('unchanged', async f => {
        f.surf.type('# A\\n\\nalice\\n');
        f.s.cancelTimer();
        f.answers.push(editsyncUnchanged());
        await f.s.autoSave();
      });
      const clashed = async f => {
        f.answers.push(editsyncUnchanged(), answer(409, {}));
        await f.s.autoSave();
      };
      await run('keepMine', async f => {
        await clashed(f);
        f.answers.push(answer(200, { file_hash: 'h3' }));
        await f.s.keepMine();
      });
      await run('reloadTheirs', async f => {
        await clashed(f);
        f.answers.push(answer(200, { set_aside: true }));
        await f.s.reloadTheirs();
      });
      // A clash keeps one as a failed save does, taken as a save on leaving
      // under the banner; it goes with the choice that saves its text.
      const clashedOnce = async () => {
        const f = copyEditor();
        f.surf.type('# A\\n\\nalice\\nbob\\n');
        f.s.cancelTimer();
        f.answers.push(answer(409, {}));
        await f.s.autoSave();
        out.clashKept = f.copies();
        return f;
      };
      await run('clashDone', async f => {
        f.surf.type('mine\\n');
        f.answers.push(answer(409, {}));
        await f.s.finish();
        out.clashDoneKept = f.copies().map(c => [c.text, c.fields.keep_left]);
      }, async () => copyEditor());
      await run('clashKeepMine', async f => {
        f.answers.push(answer(200, { file_hash: 'h3' }));
        await f.s.keepMine();
      }, clashedOnce);
      await run('clashKeepMineRefused', async f => {
        f.answers.push(answer(500, 'boom', 'text/plain'));
        await f.s.keepMine();
      }, clashedOnce);
      await run('clashReloadTheirs', async f => {
        f.answers.push(answer(200, { set_aside: true }));
        await f.s.reloadTheirs();
        f.s.leave();
      }, clashedOnce);
      await run('clashMerged', async f => {
        f.answers.push(answer(200, { file_hash: 'h3' }));
        await f.s.mergeByHand();
      }, clashedOnce);
      await run('clashByHand', async f => {
        f.answers.push(answer(409, { file_hash: 'h2', conflict: '<<<<<<< yours\\nx\\n>>>>>>> bob\\n' }));
        await f.s.mergeByHand();
        out.byHandKept = f.copies().length;
        f.surf.type('resolved\\n');
        f.s.cancelTimer();
        f.answers.push(answer(200, { file_hash: 'h3' }));
        await f.s.autoSave();
      }, clashedOnce);
      await run('done', async f => {
        f.answers.push(editsyncUnchanged(), editsyncDone());
        await f.s.finish();
      });
      await run('follow', async f => {
        f.answers.push(editsyncUnchanged(), editsyncDone());
        await f.s.finish('/page/main/q');
      });
      // Theirs taken over the typing, then the tab closed (no leave): the
      // typing is in no save, so the copy stays.
      await run('pollMergesOverTyping', async f => {
        f.answers.push(answer(200, { file_hash: 'h2', content: '# B\\n\\nalice\\n', by: 'bob' }));
        await f.s.poll();
        out.taken = f.surf.text;
      });
      // The failed save found in the page, merged there with theirs: the
      // field takes the page's text, nothing of the user's left unsaved.
      await run('pollTakes', async f => {
        f.answers.push(answer(200, { file_hash: 'h3', content: '# B\\n\\nalice\\nbob\\n', by: 'bob' }));
        await f.s.poll();
        out.takenWhole = f.surf.text;
      });
      // Typed and taken back to the failed save's text: the page has it,
      // merged with theirs, and the field takes the page's text whole.
      await run('pollTakesOverUndo', async f => {
        f.surf.type('# A\\n\\nalice\\nbob\\nx\\n');
        f.surf.type('# A\\n\\nalice\\nbob\\n');
        f.s.cancelTimer();
        f.answers.push(answer(200, { file_hash: 'h3', content: '# B\\n\\nalice\\nbob\\n', by: 'bob' }));
        await f.s.poll();
        out.takenOverUndo = f.surf.text;
      });
      // The failed save's line deleted again, the editor swapped (it holds
      // the text last saved): the poll takes the page's text whole.
      await run('pollTakesAfterSwap', async f => {
        f.surf.type('# A\\n\\nalice\\n');
        f.swap();
        f.s.cancelTimer();
        f.answers.push(answer(200, { file_hash: 'h3', content: '# B\\n\\nalice\\n', by: 'bob' }));
        await f.s.poll();
      });
      await run('pollTakesNothing', async f => {
        f.answers.push(answer(200, { file_hash: 'h1', content: '# A\\n\\nalice\\n', by: '' }));
        await f.s.poll();
      });
      return out;
    """)
    assert got.pop("earlierAnswer") == ["two\n"]
    assert got.pop("taken") == "# B\n\nalice\nbob\n"
    assert got.pop("takenWhole") == "# B\n\nalice\nbob\n"
    assert got.pop("takenOverUndo") == "# B\n\nalice\nbob\n"
    assert got.pop("clashKept") == [{"text": "# A\n\nalice\nbob\n", "base": "# A\n\nalice\n", "fields": {
        "file_hash": "h1", "merge": "1", "leaving": "1", "keep_left": "1"}}]
    assert got.pop("clashDoneKept") == [["mine\n", "1"]] and got.pop("byHandKept") == 1
    assert {k: got.pop(k) for k in list(got) if k.startswith("clash")} == {
        "clashDone": [0, 1], "clashKeepMine": [1, 0], "clashKeepMineRefused": [1, 1],
        "clashReloadTheirs": [1, 0], "clashMerged": [1, 0], "clashByHand": [1, 0]}
    assert got == {"saved": [1, 0], "unchanged": [1, 0], "keepMine": [1, 0], "reloadTheirs": [1, 0],
                   "done": [1, 0], "follow": [1, 0], "pollMergesOverTyping": [1, 1], "pollTakes": [1, 0],
                   "pollTakesOverUndo": [1, 0], "pollTakesAfterSwap": [1, 0], "pollTakesNothing": [1, 1]}


@pytest.mark.parametrize("throws", ["all", "set", "get", "key", "length", "remove"])
def test_storage_that_throws_breaks_no_save(throws):
    """Every storage call caught: a storage turned off or full changes no
    request, answer or retry of the saves."""
    script = """
      const e = THROWS === null ? editsyncEditor() : copyEditor({}, { throws: THROWS });
      e.surf.type('# A\\n\\nalice\\nbob\\n');
      e.s.cancelTimer();
      e.answers.push('throw', editsyncUnchanged(), answer(200, { file_hash: 'h2' }));
      await e.s.autoSave();
      const timers = e.clock.pending();
      e.s.cancelTimer();
      await e.s.autoSave();
      e.surf.type('# A\\n\\nalice\\nbob\\ncarol\\n');
      e.answers.push(answer(200, { file_hash: 'h3' }));
      e.s.leave();
      await settle(); await settle();
      return { timers, sent: e.sent.map(x => Object.keys(x)[0]), hash: e.ui.hash, failed: e.ui.failed };
    """
    want = editsync_run(script.replace("THROWS", "null"))
    assert want["hash"] == "h3"
    assert editsync_run(script.replace("THROWS", json.dumps(throws))) == want


def test_copies_are_bounded_by_size_and_age():
    """All copies together at most COPY_CHARS: over that, or the browser
    refusing, written without the base, else not at all, and the earlier
    copy stays (nobody's evicted). A copy older than COPY_DAYS goes when
    an editor opens, whoever's it is; one that can't be read, the user's."""
    got = editsync_run("""
      const out = {};
      const texts = st => [...st.items.values()].map(v => { const c = JSON.parse(v); return [c.text.length, (c.base || '').length]; });
      const st = fakeStorage();
      const store = copyStore({ storage: () => st, user: 'alice', now: () => 1 });
      copyStore({ storage: () => st, user: 'bob', now: () => 1 }).editor('p').keep({ text: 'b'.repeat(1000), fields: [] });
      const ed = store.editor('p');
      ed.keep({ text: 'a', base: 'b', fields: [] });
      out.both = texts(st);
      ed.keep({ text: 'aa', base: 'x'.repeat(COPY_CHARS - 1000), fields: [] });
      out.noBase = texts(st);
      ed.keep({ text: 'x'.repeat(COPY_CHARS - 1000), fields: [] });
      out.tooLong = texts(st);
      const q = fakeStorage();
      const set = q.setItem;
      q.setItem = (k, v) => { if (v.length > 300) throw new Error('quota'); set(k, v); };
      const qe = copyStore({ storage: () => q, user: 'alice', now: () => 1 }).editor('p');
      qe.keep({ text: 'a', base: 'y'.repeat(400), fields: [] });
      out.refusedBase = texts(q);
      const day = 24 * 3600 * 1000;
      const old = fakeStorage();
      let t = 0;
      for (const [user, at] of [['bob', 0], ['alice', 0], ['alice', 10]]) {
        t = at;
        copyStore({ storage: () => old, user, now: () => t }).editor('p').keep({ text: user + at, fields: [] });
      }
      old.items.set('zone-copy|carol|p|junk', '{not json');
      old.items.set('other', 'kept');
      t = COPY_DAYS * day + 5;
      copyStore({ storage: () => old, user: 'carol', now: () => t }).editor('q');
      out.aged = [...old.items.values()].map(v => v.startsWith('{') ? JSON.parse(v).text : v);
      return out;
    """)
    assert got == {"both": [[1000, 0], [1, 1]], "noBase": [[1000, 0], [2, 0]], "tooLong": [[1000, 0], [2, 0]],
                   "refusedBase": [[1, 0]], "aged": ["alice10", "kept"]}


def test_another_users_copies_go_and_a_visitor_keeps_none():
    """Whose a copy is, is the user in its key: a page with another
    signed in removes them; the list is this user's copies of the slug,
    oldest first, and remove takes one. A visitor, or no one signed in,
    has no store: the storage isn't even opened."""
    got = editsync_run("""
      const out = {};
      const st = fakeStorage();
      let t = 0;
      const as = user => copyStore({ storage: () => st, user, now: () => t });
      const keep = (store, slug, text, at) => { t = at; store.editor(slug).keep({ text, fields: [['new', '1']] }); };
      const alice = as('alice'), bob = as('bob');
      keep(alice, 'p', 'second', 3);
      keep(bob, 'p', 'bobs', 1);
      keep(alice, 'p', 'first', 2);
      keep(alice, 'q', 'other page', 1);
      keep(as('alice|p'), 'p', 'not alice', 1);
      const listed = alice.list('p');
      out.listed = listed.map(c => [c.text, c.at, c.fields]);
      alice.remove(listed[0].key);
      out.afterRemove = alice.list('p').map(c => c.text);
      alice.purgeOthers();
      out.left = [...st.items.values()].map(v => JSON.parse(v).text).sort();
      let opened = 0;
      const open = () => { opened++; return st; };
      out.visitor = copyStore({ storage: open, user: 'alice', visitor: true, now: () => 0 });
      out.noOne = copyStore({ storage: open, user: '', now: () => 0 });
      out.opened = opened;
      return out;
    """)
    assert got == {"listed": [["first", 2, [["new", "1"]]], ["second", 3, [["new", "1"]]]],
                   "afterRemove": ["second"], "left": ["other page", "second"],
                   "visitor": None, "noOne": None, "opened": 0}


def test_a_copy_follows_the_text_retried_offline():
    """Offline after a lost save, every retry first asks the page for the
    lost text and gets no answer either: the copy follows the field's text
    each time (without merge: a lost save may have been written). So too
    while the answer, merged with another's change, waits for a box typed
    in or a composition: the notice says so, once, not that the server
    couldn't be reached; Done pressed meanwhile says the same, and the
    editor stays. Done whose question gets no answer says that."""
    got = editsync_run("""
      const e = copyEditor();
      e.surf.type('# A\\n\\nalice\\nbob\\n');
      e.s.cancelTimer();
      e.answers.push('throw');
      await e.s.autoSave();
      e.surf.type('# A\\n\\nalice\\nbob\\ncarol\\n');
      e.s.cancelTimer();
      e.answers.push('throw');
      await e.s.autoSave();
      const out = { copies: e.copies(), sent: e.sent.map(x => Object.keys(x)[0]), timers: e.clock.pending().length };
      e.surf.comp = true;
      e.surf.type('# A\\n\\nalice\\nbob\\ndave\\n');
      e.s.cancelTimer();
      e.answers.push(editsyncUnchanged('# B\\n\\nalice\\nbob\\n'));
      await e.s.autoSave();
      e.answers.push(editsyncUnchanged('# B\\n\\nalice\\nbob\\n'));
      await e.s.autoSave();
      out.waits = e.copies().map(c => c.text);
      out.told = e.ui.failed;
      const d = copyEditor();
      d.surf.type('# A\\n\\nalice\\nbob\\n');
      d.s.cancelTimer();
      d.answers.push('throw');
      await d.s.autoSave();
      d.surf.comp = true;
      d.surf.type('# A\\n\\nalice\\nbob\\ndave\\n');
      d.answers.push(editsyncUnchanged('# B\\n\\nalice\\nbob\\n'));
      await d.s.finish();
      out.done = { told: d.ui.failed, went: d.ui.went, ro: d.surf.ro, leaving: d.s.isLeaving(),
                   copies: d.copies().map(c => c.text), timers: d.clock.pending() };
      const u = copyEditor();
      u.surf.type('# A\\n\\nalice\\nbob\\n');
      u.s.cancelTimer();
      u.answers.push('throw');
      await u.s.autoSave();
      u.answers.push('throw');
      await u.s.finish();
      out.unasked = { told: u.ui.failed, went: u.ui.went, ro: u.surf.ro };
      return out;
    """)
    assert got.pop("unasked") == {"told": [[None, "unreachable"]], "went": [], "ro": False}
    assert got.pop("done") == {"told": [[None, "unreachable"], [None, "waiting"]], "went": [], "ro": False,
                               "leaving": False, "copies": ["# A\n\nalice\nbob\ndave\n"], "timers": [2000]}
    assert got.pop("waits") == ["# A\n\nalice\nbob\ndave\n"]
    assert got.pop("told") == [[None, "unreachable"], [None, "waiting"]]
    assert got == {"copies": [{"text": "# A\n\nalice\nbob\ncarol\n", "base": "# A\n\nalice\n",
                               "fields": {"file_hash": "h1", "leaving": "1"}}],
                   "sent": ["save", "hash"], "timers": 1}


def test_a_copy_goes_with_its_text_saved_and_stays_when_its_write_is_refused():
    """An earlier save that sent the copy's very text clears it (the save
    on leaving copied the same text while that save was out). A copy whose
    write was refused leaves the one before it, which a save of that
    earlier text still clears. A merged answer taken whole clears it."""
    got = editsync_run("""
      const out = {};
      const e = copyEditor();
      e.surf.type('one\\n');
      e.s.cancelTimer();
      const first = later();
      e.answers.push(first.promise, later().promise);
      const saving = e.s.autoSave();
      await settle();
      e.s.leave();
      out.kept = e.copies().map(c => c.text);
      first.resolve(answer(200, { file_hash: 'h2' }));
      await saving; await settle();
      out.sameText = e.copies().length;
      // A copy of a refused save; a save of more typing out, then the
      // save on leaving's copy too large to write: that save's answer
      // clears the refused save's copy, older than its text.
      const r = copyEditor();
      r.surf.type('# A\\n\\nalice\\nbob\\n');
      r.s.cancelTimer();
      r.answers.push(answer(403, 'no', 'text/plain'));
      await r.s.autoSave();
      r.surf.type('# A\\n\\nalice\\nbob\\ncarol\\n');
      r.s.cancelTimer();
      const second = later();
      r.answers.push(second.promise, later().promise);
      const savingMore = r.s.autoSave();
      await settle();
      r.surf.type('x'.repeat(COPY_CHARS));
      r.s.leave();
      out.refused = r.copies().map(c => c.text.length);
      second.resolve(answer(200, { file_hash: 'h2' }));
      await savingMore; await settle();
      out.savedAfter = r.copies().length;
      // The save on leaving copied more typing while a save was out; the
      // typing taken back and the editor swapped (it holds that save's
      // text again): that save's merged answer is taken whole, and the
      // copy of typing no longer in the field goes.
      const m = copyEditor();
      m.surf.type('# A\\n\\nalice\\nbob\\n');
      m.s.cancelTimer();
      const out1 = later();
      m.answers.push(out1.promise, later().promise);
      const savingM = m.s.autoSave();
      await settle();
      m.surf.type('# A\\n\\nalice\\nbob\\nx\\n');
      m.s.leave();
      m.surf.type('# A\\n\\nalice\\nbob\\n');
      const now = m.swap();
      m.s.cancelTimer();
      out.leftCopy = m.copies().map(c => c.text);
      out1.resolve(answer(200, { merged: true, by: 'bob', file_hash: 'hm', sent_hash: 'hs', content: '# B\\n\\nalice\\nbob\\n' }));
      await savingM; await settle();
      out.mergedTaken = [now.text, m.copies().length];
      return out;
    """)
    assert got == {"kept": ["one\n"], "sameText": 0, "refused": [15], "savedAfter": 0,
                   "leftCopy": ["# A\n\nalice\nbob\nx\n"], "mergedTaken": ["# B\n\nalice\nbob\n", 0]}


def test_signing_out_removes_every_copy_and_keeps_any_from_being_written():
    """Sign out removes every copy in the browser, whoever's, and no copy
    is written after it: not in that page (its save on leaving), nor by
    the user's other tabs (another instance of the module) until a page
    with the user signed in comes. Without a user (the setup page's Sign
    out) the copies go too."""
    got = editsync_run("""
      const out = {};
      const st = fakeStorage();
      const as = (mod, user) => mod.copyStore({ storage: () => st, user, now: () => 1 });
      const mine = { copyStore };
      const ed = as(mine, 'alice').editor('p');
      ed.keep({ text: 'a', fields: [] });
      as(mine, 'bob').editor('p').keep({ text: 'b', fields: [] });
      st.items.set('other', 'kept');
      signOut(() => st, 'alice');
      out.after = [...st.items.keys()].sort();
      out.keptHere = ed.keep({ text: 'a2', fields: [] });
      const tab = await import(COPY_URI + '?tab');
      const there = as(tab, 'alice').editor('p');
      out.keptThere = there.keep({ text: 'a3', fields: [] });
      as(tab, 'alice').signedIn();
      out.keptAfterSignIn = there.keep({ text: 'a4', fields: [] });
      const setup = await import(COPY_URI + '?setup');
      setup.signOut(() => st, undefined);
      out.setup = [...st.items.keys()].sort();
      return out;
    """)
    assert got == {"after": ["other", "zone-copy-signedout|alice"], "keptHere": False, "keptThere": False,
                   "keptAfterSignIn": True, "setup": ["other"]}


def test_expiry_leaves_copies_it_cant_read_of_others_and_ages_those_dated_ahead():
    """At an editor's opening: a copy not JSON goes only if it is this
    user's; another version's stays, whoever's; one dated more than a day
    ahead (the clock set back) goes as one too old. The list's key is the
    real key, whatever the copy holds."""
    got = editsync_run("""
      const st = fakeStorage();
      const day = 24 * 3600 * 1000;
      const t = 100 * day;
      const put = (k, v) => st.items.set(k, typeof v === 'string' ? v : JSON.stringify(v));
      put('zone-copy|alice|p|junk', '{not json');
      put('zone-copy|bob|p|junk', '{not json');
      put('zone-copy|bob|p|v2', { v: 2, at: 0 });
      put('zone-copy|alice|p|v2', { v: 2, at: 0 });
      put('zone-copy|alice|p|ahead', { v: 1, at: t + 2 * day, text: 'ahead', fields: [] });
      put('zone-copy|alice|p|soon', { v: 1, at: t + day / 2, text: 'soon', fields: [] });
      put('zone-copy|alice|p|now', { v: 1, at: t, text: 'now', fields: [], key: 'zone-copy|alice|p|soon' });
      const store = copyStore({ storage: () => st, user: 'alice', now: () => t });
      store.editor('q');
      return { left: [...st.items.keys()].sort(), listed: store.list('p').map(c => c.key) };
    """)
    assert got == {"left": ["zone-copy|alice|p|now", "zone-copy|alice|p|soon", "zone-copy|alice|p|v2",
                            "zone-copy|bob|p|junk", "zone-copy|bob|p|v2"],
                   "listed": ["zone-copy|alice|p|now", "zone-copy|alice|p|soon"]}


def test_a_failed_save_keeps_no_older_text_over_a_later_copy():
    """A save out, more typing, the save on leaving copies it (the page
    then shown again from the back/forward cache); the earlier save then
    fails: its text is older than the copy's, so the copy stays."""
    got = editsync_run("""
      const e = copyEditor();
      e.surf.type('one\\n');
      e.s.cancelTimer();
      const first = later();
      e.answers.push(first.promise, later().promise);
      const saving = e.s.autoSave();
      await settle();
      e.surf.type('one\\ntwo\\n');
      e.s.cancelTimer();
      e.s.leave();
      const kept = e.copies().map(c => c.text);
      first.resolve(answer(403, 'no', 'text/plain'));
      await saving; await settle();
      return { kept, after: e.copies().map(c => c.text) };
    """)
    assert got == {"kept": ["one\ntwo\n"], "after": ["one\ntwo\n"]}


# A page of user's loaded over the browser's two storages (local, session),
# as zonewiki.js wires editcopy.js: its handlers in h, press() its Sign out.
SEEN_PAGE = """
      let loads = 0;
      async function seenPage(local, session, user) {
        const h = {};
        const on = (t, f) => { h[t] = f; };
        globalThis.window = { localStorage: local, sessionStorage: session, addEventListener: on, dispatchEvent: () => true };
        globalThis.document = { body: { dataset: { user } }, addEventListener: on };
        await import(COPY_URI + '?seen' + loads++);
        const press = () => h.submit({ defaultPrevented: false, target: { getAttribute: () => '/logout' }, preventDefault() {} });
        return { h, press };
      }
      const put = (st, ...keys) => { for (const k of keys) st.items.set(k, 'x'); };
      const has = st => [...st.items.keys()].sort();
"""


def test_signing_out_removes_what_the_browser_kept_of_what_was_seen():
    """Sign out leaves nothing of Zonewiki's in either storage but what is
    named as staying (the search dialog's sort, the marks of who signed
    out), a key no one thought of too; another program's keys stay. The
    user's other tabs, whose sessionStorage that page can't reach, drop
    theirs as they hear of it, and of nothing else."""
    got = editsync_run(SEEN_PAGE + """
      const local = fakeStorage(), session = fakeStorage(), other = fakeStorage();
      const tab = await seenPage(local, other, 'alice');
      const page = await seenPage(local, session, 'alice');
      const seen = ['zone_lists_seen', 'zone-tasks-folded:list:garden', 'zone-made-later'];
      put(local, ...seen, 'zone-search-sort', 'zone-copy-signedout|bob', 'other');
      put(session, 'zoneHistory', 'zone_place', 'zone_pres', 'other');
      put(other, 'zoneHistory');
      globalThis.window.sessionStorage = other;
      tab.h.storage({ key: 'zone_lists_seen', newValue: null });
      tab.h.storage({ key: 'zone-user', newValue: 'alice' });
      const before = has(other).includes('zoneHistory');
      globalThis.window.sessionStorage = session;
      page.press();
      globalThis.window.sessionStorage = other;
      tab.h.storage({ key: 'zone-user', newValue: null });
      return { local: has(local), session: has(session), before, other: has(other) };
    """)
    assert got == {"local": ["other", "zone-copy-signedout|alice", "zone-copy-signedout|bob", "zone-search-sort"],
                   "session": ["other"], "before": True, "other": []}


def test_what_a_page_keeps_on_leaving_after_its_sign_out_goes_too():
    """The editor keeps the reader's place as the page goes (pagehide),
    after Sign out emptied the storage: that is removed as well."""
    got = editsync_run(SEEN_PAGE + """
      const local = fakeStorage(), session = fakeStorage();
      const page = await seenPage(local, session, 'alice');
      page.press();
      put(session, 'zone_place', 'other');
      page.h.pagehide?.();
      return has(session);
    """)
    assert got == ["other"]


def test_the_sign_in_page_takes_only_what_no_one_is_named_for():
    """A page with no one signed in (the sign-in page): what an ended session
    left waits for its user's return; what was written after a Sign out goes."""
    got = editsync_run(SEEN_PAGE + """
      const local = fakeStorage(), session = fakeStorage();
      const out = {};
      await seenPage(local, session, 'alice');
      put(local, 'zone_lists_seen');
      put(session, 'zoneHistory');
      await seenPage(local, session, undefined);
      await seenPage(local, session, 'alice');
      out.ended = [has(local), has(session)];
      (await seenPage(local, session, 'alice')).press();
      put(local, 'zone_lists_seen');
      put(session, 'zoneHistory');
      await seenPage(local, session, undefined);
      out.signedOut = [has(local), has(session)];
      return out;
    """)
    assert got == {"ended": [["zone-user", "zone_lists_seen"], ["zone-user", "zoneHistory"]],
                   "signedOut": [["zone-copy-signedout|alice", "zone-user"], ["zone-user"]]}


def test_the_next_user_gets_nothing_the_browser_kept_of_the_one_before():
    """A session that ended without Sign out: its user, back, has all that
    was kept; another user's first page removes it, from both storages, as
    it does what no one is known to have left (a tab that wrote after a
    Sign out). The copies of unsaved text go by their own rule."""
    got = editsync_run(SEEN_PAGE + """
      const local = fakeStorage(), session = fakeStorage();
      const copy = 'zone-copy|alice|p|a';
      const out = {};
      put(local, 'zone_lists_seen', 'zone-search-sort');
      put(session, 'zoneHistory');
      local.items.set(copy, JSON.stringify({ v: 1, at: 1, text: 'a', fields: [] }));
      await seenPage(local, session, 'alice');
      out.unknown = [has(local), has(session)];
      put(local, 'zone_lists_seen');
      put(session, 'zoneHistory');
      await seenPage(local, session, 'alice');
      out.back = [has(local), has(session)];
      await seenPage(local, session, 'bob');
      out.next = [has(local), has(session)];
      return out;
    """)
    assert got == {
        "unknown": [["zone-copy|alice|p|a", "zone-search-sort", "zone-user"], ["zone-user"]],
        "back": [["zone-copy|alice|p|a", "zone-search-sort", "zone-user", "zone_lists_seen"], ["zone-user", "zoneHistory"]],
        "next": [["zone-search-sort", "zone-user"], ["zone-user"]]}


@pytest.mark.parametrize("fails", ["key", "remove"])
def test_storage_that_cant_be_emptied_is_not_taken_for_the_next_users(fails):
    """What is kept can't be listed, or not removed: the storage isn't
    marked as the next user's, whose next page tries again."""
    got = editsync_run(SEEN_PAGE + f"const fails = '{fails}';" + """
      const local = fakeStorage({ throws: fails }), session = fakeStorage();
      put(local, 'zone_lists_seen');
      local.items.set('zone-user', 'alice');
      await seenPage(local, session, 'bob');
      return local.items.get('zone-user');
    """)
    assert got == "alice"


def test_signing_out_sets_the_mark_before_it_removes_the_copies():
    """Sign out writes the mark first, so a tab of the user's writing
    between it and the removals finds the mark."""
    got = editsync_run("""
      const st = fakeStorage();
      copyStore({ storage: () => st, user: 'alice', now: () => 1 }).editor('p').keep({ text: 'a', fields: [] });
      const from = st.calls.length;
      signOut(() => st, 'alice');
      const calls = st.calls.slice(from).filter(c => c === 'set' || c === 'remove');
      return { calls, left: [...st.items.keys()] };
    """)
    assert got == {"calls": ["set", "remove"], "left": ["zone-copy-signedout|alice"]}


def test_a_page_signed_out_from_whose_mark_failed_keeps_copies_again_once_restored():
    """The browser refusing the mark at Sign out: the page signed out from
    writes no copy (its save on leaving); shown again from the back/forward
    cache (the user may have signed in again meanwhile), it writes again.
    With the mark written, the page holds no state of its own: the mark
    decides, and goes at the next page with the user signed in."""
    got = editsync_run("""
      const h = {};
      const st = fakeStorage();
      const set = st.setItem.bind(st);
      let refuse = true;
      st.setItem = (k, v) => { if (refuse && k.startsWith('zone-copy-signedout|')) throw new Error('full'); set(k, v); };
      const on = (t, f) => { h[t] = f; };
      globalThis.window = { localStorage: st, addEventListener: on, dispatchEvent: () => true };
      globalThis.document = { body: { dataset: { user: 'alice' } }, addEventListener: on };
      const mod = await import(COPY_URI + '?wired');
      const ed = mod.pageCopies().editor('p');
      globalThis.fetch = () => Promise.reject(new TypeError('Failed to fetch'));
      globalThis.HTMLFormElement = { prototype: { submit() {} } };
      const logout = { defaultPrevented: false, target: { getAttribute: () => '/logout' }, preventDefault() {} };
      const out = {};
      h.submit(logout);
      out.refusedMark = ed.keep({ text: 'a', fields: [] });
      h.pageshow({ persisted: false });
      out.notRestored = ed.keep({ text: 'a', fields: [] });
      h.pageshow({ persisted: true });
      out.restored = ed.keep({ text: 'a', fields: [] });
      refuse = false;
      h.submit(logout);
      await settle();
      out.marked = ed.keep({ text: 'b', fields: [] });
      mod.pageCopies().signedIn();
      out.signedIn = ed.keep({ text: 'b', fields: [] });
      return out;
    """)
    assert got == {"refusedMark": False, "notRestored": False, "restored": True, "marked": False, "signedIn": True}


# A copy left by an editor closed before its save was confirmed: a whole
# page's, with its base, as a save on leaving that merges.
REPLAY_COPY = """{ id: 'old', text: '# A\\n\\nalice\\nmine\\n', base: '# A\\n\\nalice\\n',
  fields: [['file_hash', 'h0'], ['merge', '1'], ['leaving', '1']] }"""


def test_a_copy_left_is_posted_again_before_the_first_auto_save():
    """An editor opening with copies of its page left (this user's, oldest
    first) posts each first in the save queue, as its save on leaving with
    its base, replay=1 and the copy's user, not keepalive; another user's and another
    page's stay unsent; the editor's own save waits for the answers."""
    got = editsync_run(f"""
      const first = later();
      const e = copyEditor({{}}, {{ left: [
        {{ ...{REPLAY_COPY}, id: 'newer', at: 950, text: 'newer\\n' }},
        {REPLAY_COPY},
      ] }});
      e.storage.items.set('zone-copy|bob|p|x', JSON.stringify({{ v: 1, at: 1, text: 'bob', fields: [] }}));
      e.storage.items.set('zone-copy|alice|q|x', JSON.stringify({{ v: 1, at: 1, text: 'q', fields: [] }}));
      e.answers.push(first.promise, answer(200, {{ file_hash: 'h3' }}), answer(200, {{ file_hash: 'h4' }}));
      e.surf.type('# A\\n\\nalice\\ntyped\\n');
      e.s.cancelTimer();
      const saving = e.s.autoSave();
      await settle();
      const before = e.sent.length;
      first.resolve(answer(200, {{ file_hash: 'h2' }}));
      await saving; await settle();
      return {{ before, sent: e.sent.map(r => ({{ text: r.save[0][1], keepalive: r.keepalive,
                                               fields: Object.fromEntries(r.save.slice(1)) }})),
               left: e.left(), others: [...e.storage.items.keys()].filter(k => k.endsWith('|x')).sort() }};
    """)
    assert got["before"] == 1
    assert got["sent"] == [
        {"text": "# A\n\nalice\nmine\n", "keepalive": False, "fields": {
            "base": "# A\n\nalice\n", "file_hash": "h0", "merge": "1", "leaving": "1", "replay": "1"}},
        {"text": "newer\n", "keepalive": False, "fields": {
            "base": "# A\n\nalice\n", "file_hash": "h0", "merge": "1", "leaving": "1", "replay": "1"}},
        {"text": "# A\n\nalice\ntyped\n", "keepalive": False, "fields": {"file_hash": "h1", "merge": "1"}},
    ]
    assert got["left"] == []
    assert got["others"] == ["zone-copy|alice|q|x", "zone-copy|bob|p|x"]


@pytest.mark.parametrize("reply, keep_left, kept, again, told", [
    ("answer(200, { file_hash: 'h2' })", False, False, False, False),
    ("answer(200, { taken: true, file_hash: 'h1' })", False, False, False, False),
    ("answer(200, { taken: true })", False, False, False, False),
    ("answer(204, null, '')", True, False, False, False),
    ("answer(409, { error: 'file_changed', left: true })", False, False, False, False),
    ("answer(204, null, '')", False, True, True, True),
    ("answer(200, { ok: true })", False, True, True, True),
    ("answer(409, { error: 'file_changed', file_hash: 'h2' })", False, True, True, True),
    ("answer(500, 'boom', 'text/plain')", False, True, True, True),
    ("answer(200, '<html>', 'text/html', { redirected: true, url: 'http://wiki/login' })", False, True, True, True),
    ("answer(401, 'Not saved: you’re no longer signed in.', 'text/plain')", False, True, True, True),
    ("'throw'", False, True, True, True),
    ("answer(400, 'bad', 'text/plain')", False, True, False, False),
    ("answer(403, 'no', 'text/plain')", False, True, False, False),
    ("answer(404, 'gone', 'text/plain')", False, True, False, False),
    ("answer(413, 'big', 'text/plain')", False, True, False, False),
])
def test_a_copy_posted_again_goes_only_on_an_answer_that_says_the_server_has_it(reply, keep_left, kept, again, told):
    """Replay 4: the copy goes on 200 with the save API's JSON (taken
    too), 204 to its keep_left, 409 whose draft was kept (left: true).
    Any other answer, or none, leaves it: told as a failed save and posted
    again by the backoff's auto-save; 400/403/404/413 leave it unseen and
    unsent again by this editor."""
    got = editsync_run(f"""
      const c = {REPLAY_COPY};
      if ({json.dumps(keep_left)}) c.fields = [...c.fields, ['keep_left', '1']];
      const e = copyEditor({{}}, {{ left: [c] }});
      e.answers.push({reply});
      await settle(); await settle();
      const out = {{ kept: e.left().length > 0, told: e.ui.failed.length > 0 }};
      e.answers.push(answer(200, {{ file_hash: 'h9' }}));
      e.clock.fire();
      await settle(); await settle();
      out.again = e.sent.length > 1;
      return out;
    """)
    assert got == {"kept": kept, "again": again, "told": told}


def test_a_copy_refused_as_another_users_stays_for_its_own_user():
    """alice's session ended without Sign out and bob signed in: her stale
    editor's replay names her (sendWrite), so the server refuses it under
    bob's session (403). Replay 4: the copy stays, not posted again by
    that editor, and alice's next editor of the page finds it."""
    got = editsync_run(f"""
      const e = copyEditor({{}}, {{ left: [{REPLAY_COPY}] }});
      e.answers.push(answer(403, 'someone else is signed in in this browser now.', 'text/plain'));
      await settle(); await settle();
      e.answers.push(answer(200, {{ file_hash: 'h9' }}));
      e.clock.fire();
      await settle(); await settle();
      const next = copyStore({{ storage: () => e.storage, user: 'alice', now: () => 1000 }}).editor('p');
      return {{ posts: e.sent.filter(r => r.save && Object.fromEntries(r.save).replay).length,
               left: e.left(), next: next.waiting().map(c => c.key) }};
    """)
    assert got == {"posts": 1, "left": ["old"], "next": ["zone-copy|alice|p|old"]}


def test_a_copy_of_the_text_loaded_goes_unsent_and_a_new_page_takes_only_new_pages_copies():
    """Replay 1-2: a copy of the editor's kind (whole page, or the same
    section heading) holding the text loaded goes with no request; one of
    another kind is posted. A new page's editor posts only copies with
    new and leaves the others."""
    got = editsync_run("""
      const out = {};
      const loaded = '# A\\n\\nalice\\n';
      const w = copyEditor({}, { left: [
        { id: 'same', text: loaded, fields: [['file_hash', 'h0'], ['leaving', '1']] },
        { id: 'sect', text: loaded, fields: [['file_hash', 'h0'], ['leaving', '1'], ['section_heading', '# A']] },
      ] });
      w.answers.push(answer(200, { file_hash: 'h2' }));
      await settle(); await settle();
      out.whole = { sent: w.sent.map(r => Object.fromEntries(r.save).section_heading ?? null), left: w.left() };
      const s = copyEditor({ text: '## S\\nx\\n', section: { start: '0', end: '7', idx: '1', heading: '## S' } }, { left: [
        { id: 'mine', text: '## S\\nx\\n', fields: [['leaving', '1'], ['section_heading', '## S']] },
        { id: 'other', text: '## S\\nx\\n', fields: [['leaving', '1'], ['section_heading', '## T']] },
      ] });
      s.answers.push(answer(200, { file_hash: 'h2' }));
      await settle(); await settle();
      out.section = { sent: s.sent.length, left: s.left() };
      const n = copyEditor({ text: '', hash: '', isNew: true }, { left: [
        { id: 'old', text: 'old\\n', fields: [['file_hash', 'h0'], ['leaving', '1']] },
        { id: 'new', text: 'new\\n', fields: [['new', '1'], ['leaving', '1']] },
      ] });
      n.answers.push(answer(200, { file_hash: 'h2' }));
      await settle(); await settle();
      out.isNew = { sent: n.sent.map(r => r.save[0][1]), left: n.left() };
      return out;
    """)
    assert got == {"whole": {"sent": ["# A"], "left": []},
                   "section": {"sent": 1, "left": []},
                   "isNew": {"sent": ["new\n"], "left": ["old"]}}


@pytest.mark.parametrize("reply, typed, reload", [
    ("answer(200, { taken: true, file_hash: 'h1' })", False, False),
    ("answer(200, { file_hash: 'h2' })", False, True),
    ("answer(200, { taken: true, file_hash: 'h2' })", False, True),
    ("answer(409, { error: 'file_changed', left: true })", False, True),
    ("answer(409, { error: 'file_changed', left: true })", True, False),
    ("answer(500, 'boom', 'text/plain')", False, False),
])
def test_a_copy_taken_in_reloads_the_editor_unless_typed_meanwhile(reply, typed, reload):
    """Replay 5: after the last answer, a copy gone on anything but 200
    with the hash the editor loaded reloads it (the page with the text,
    or the left draft's banner, now), while it still holds what it loaded;
    typed meanwhile, nothing is reloaded."""
    got = editsync_run(f"""
      const e = copyEditor({{}}, {{ left: [{REPLAY_COPY}] }});
      const res = later();
      e.answers.push(res.promise);
      await settle();
      if ({json.dumps(typed)}) {{ e.surf.type('# A\\n\\nalice\\ntyped\\n'); e.s.cancelTimer(); }}
      res.resolve({reply});
      await settle(); await settle(); await settle();
      return e.ui.went;
    """)
    assert got == (["reload"] if reload else [])


def test_signing_out_posts_the_copies_first_then_removes_them_all():
    """Sign out with copies of this user's waiting: the form held, each
    posted again to its page's save door (the slug as the key has it,
    encoded), all at once, with 5 s in all to answer, the button busy;
    those answered as Replay 4 says go, then every copy and the form
    submitted. No answer, or none in time, still signs out; a second press
    signs out at once. Nothing waiting: the form goes at once. Back from
    the back/forward cache, the button is as it was."""
    got = editsync_run("""
      const h = {};
      const st = fakeStorage();
      const on = (t, f) => { h[t] = f; };
      const timers = [];
      globalThis.setTimeout = (fn, ms) => { timers.push({ fn, ms }); return timers.length; };
      globalThis.clearTimeout = id => { if (timers[id - 1]) timers[id - 1].fn = null; };
      const posts = [];
      const replies = [];
      globalThis.fetch = (url, { body, headers, signal }) => {
        posts.push({ url, user: headers['Zone-Page-User'], data: [...body.entries()] });
        const r = replies.shift();
        if (r === 'hang') return new Promise((_, reject) => signal.addEventListener('abort', () => reject(new Error('aborted'))));
        return r === 'throw' ? Promise.reject(new TypeError('Failed to fetch')) : Promise.resolve(r);
      };
      const submitted = [];
      globalThis.HTMLFormElement = { prototype: { submit() { submitted.push([...st.items.keys()].sort()); } } };
      globalThis.window = { localStorage: st, addEventListener: on, dispatchEvent: () => true };
      globalThis.document = { body: { dataset: { user: 'alice' } }, addEventListener: on };
      const mod = await import(COPY_URI + '?signout');
      const put = (slug, id, at, text) => st.items.set(`zone-copy|alice|${encodeURIComponent(slug)}|${id}`,
        JSON.stringify({ v: 1, at, text, fields: [['leaving', '1']] }));
      const button = { textContent: 'Sign out', attrs: {}, setAttribute(k, v) { this.attrs[k] = v; },
                       removeAttribute(k) { delete this.attrs[k]; } };
      const form = { getAttribute: () => '/logout', querySelector: () => button };
      const logout = () => { const ev = { defaultPrevented: false, target: form,
                                          preventDefault() { this.defaultPrevented = true; } }; h.submit(ev); return ev.defaultPrevented; };
      const out = {};
      put('main/caf%C3%A9', 'b', 20, 'second');
      put('main/p', 'a', 10, 'first');
      put('main/q', 'c', 30, 'third');
      // Every post hangs: all three are out before any limit fires, under
      // one limit for all, not one per copy in turn.
      replies.push('hang', 'hang', 'hang');
      out.held = logout();
      await settle(); await settle();
      out.beforeLimit = submitted.length;
      out.busy = [button.textContent, button.attrs['aria-busy']];
      out.postedAtOnce = posts.length;
      out.limit = timers.filter(t => t.fn).map(t => t.ms);
      timers.filter(t => t.fn).forEach(t => t.fn());
      await settle(); await settle();
      out.posts = posts.map(p => [p.url, p.data.find(([n]) => n === 'content')[1], p.data.some(([n, v]) => n === 'replay' && v === '1'),
                                  p.user]);
      out.submitted = submitted.slice();
      // Back from the back/forward cache: the button as it was.
      h.pageshow({ persisted: true });
      out.restored = [button.textContent, button.attrs['aria-busy'] ?? null];
      submitted.length = 0;
      out.empty = logout();
      out.emptySubmitted = submitted.length;
      // A second press while the copies are out signs out at once, once.
      submitted.length = 0;
      h.pageshow({ persisted: true });
      put('main/p', 'd', 40, 'fourth');
      replies.push('hang');
      out.second = [logout(), logout(), submitted.slice()];
      timers.filter(t => t.fn).forEach(t => t.fn());
      await settle(); await settle();
      out.secondAfter = submitted.length;
      return out;
    """)
    assert got["held"] is True
    assert got["beforeLimit"] == 0 and got["limit"] == [5000] and got["postedAtOnce"] == 3
    assert got["busy"] == ["Signing out…", "true"]
    assert got["restored"] == ["Sign out", None]
    assert got["second"] == [True, True, [["zone-copy-signedout|alice"]]] and got["secondAfter"] == 1
    assert got["posts"] == [["/api/save/main/p", "first", True, "alice"], ["/api/save/main/caf%C3%A9", "second", True, "alice"],
                            ["/api/save/main/q", "third", True, "alice"]]
    assert got["submitted"] == [["zone-copy-signedout|alice"]]
    assert got["empty"] is False and got["emptySubmitted"] == 0


@pytest.mark.parametrize("ends", ["the limit", "a second press"])
def test_staying_after_the_copies_wait_changes_nothing(ends):
    """Something typed while Sign out waits for the copies' answers is asked
    about once the wait ends, by its limit or by a second press. Stay: the
    copy kept, no mark, copies still written, the button as it was, and the
    wait's own end signs no one out after. The next press asks before
    anything is sent; told to leave, it asks no second time, and the
    browser's own question is held off for that one leaving. Shown again
    after it, the page asks at each Sign out."""
    got = editsync_run("""
      const h = {};
      const st = fakeStorage();
      const timers = [];
      globalThis.setTimeout = (fn, ms) => { timers.push({ fn, ms }); return timers.length; };
      globalThis.clearTimeout = id => { if (timers[id - 1]) timers[id - 1].fn = null; };
      const limit = async () => { timers.filter(t => t.fn).forEach(t => t.fn()); await settle(); await settle(); };
      let posts = 0, submitted = 0, unsaved = false, answer = false, asked = 0;
      globalThis.fetch = () => { posts++; return new Promise(() => {}); };
      globalThis.HTMLFormElement = { prototype: { submit() { submitted++; } } };
      globalThis.window = new EventTarget();
      window.localStorage = st;
      window.confirm = () => { asked++; return answer; };
      const leaving = () => !window.dispatchEvent(new Event('beforeunload', { cancelable: true }));
      globalThis.document = { body: { dataset: { user: 'alice' } }, addEventListener: (t, f) => { h[t] = f; } };
      const mod = await import(COPY_URI + '?stay');
      window.addEventListener('beforeunload', e => { if (unsaved) e.preventDefault(); });
      const key = 'zone-copy|alice|main%2Fp|a';
      st.items.set(key, JSON.stringify({ v: 1, at: Date.now(), text: 'first', fields: [] }));
      const button = { textContent: 'Sign out', attrs: {}, setAttribute(k, v) { this.attrs[k] = v; },
                       removeAttribute(k) { delete this.attrs[k]; } };
      const form = { getAttribute: () => '/logout', querySelector: () => button };
      const press = () => h.submit({ defaultPrevented: false, target: form, preventDefault() {} });
      const state = () => ({ keys: [...st.items.keys()].filter(k => k !== 'zone-user'), button: [button.textContent, { ...button.attrs }], posts, submitted, asked });
      const out = {};
      press();
      await settle();
      unsaved = true;
      if (ENDS === 'the limit') await limit(); else press();
      out.stayed = state();
      await limit();
      out.after = state();
      const ed = mod.pageCopies().editor('q');
      out.keeps = ed.keep({ text: 'b', fields: [] });
      ed.clear();
      press();
      out.again = state();
      answer = true;
      press();
      await limit();
      out.left = state();
      out.browserAsks = [leaving(), leaving()];
      // A browser that sends no beforeunload (iOS), the page shown again after.
      const shown = () => window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }));
      shown(); press(); shown(); press();
      out.shownAgain = asked;
      return out;
    """.replace("ENDS", repr(ends)))
    copy = "zone-copy|alice|main%2Fp|a"
    stayed = {"keys": [copy], "button": ["Sign out", {}], "posts": 1, "submitted": 0, "asked": 1}
    assert got["stayed"] == stayed and got["after"] == stayed
    assert got["keeps"] is True
    assert got["again"] == {**stayed, "asked": 2}
    assert got["left"]["keys"] == ["zone-copy-signedout|alice"]
    assert (got["left"]["posts"], got["left"]["submitted"], got["left"]["asked"]) == (2, 1, 3)
    assert got["browserAsks"] == [False, True]
    assert got["shownAgain"] == 5


def test_a_press_after_the_sign_outs_post_submits_it_again():
    """The page still there after the form was submitted (its post stopped,
    or answered 204): each further press submits it again. What was typed
    isn't saved is asked about each time, whatever was agreed to before, in
    words of its own; Stay stops the post under way. The copies' late
    answers submit nothing more."""
    got = editsync_run("""
      const h = {};
      const st = fakeStorage();
      const timers = [];
      globalThis.setTimeout = (fn, ms) => { timers.push({ fn, ms }); return timers.length; };
      globalThis.clearTimeout = id => { if (timers[id - 1]) timers[id - 1].fn = null; };
      let submitted = 0, unsaved = false, answer = false, asked = 0;
      globalThis.fetch = () => new Promise(() => {});
      globalThis.HTMLFormElement = { prototype: { submit() { submitted++; } } };
      globalThis.window = new EventTarget();
      window.localStorage = st;
      const said = [];
      let stops = 0;
      window.stop = () => { stops++; };
      window.confirm = text => { asked++; said.push(text.includes('may have gone through')); return answer; };
      const browserAsks = () => !window.dispatchEvent(new Event('beforeunload', { cancelable: true }));
      globalThis.document = { body: { dataset: { user: 'alice' } }, addEventListener: (t, f) => { h[t] = f; } };
      await import(COPY_URI + '?again');
      window.addEventListener('beforeunload', e => { if (unsaved) e.preventDefault(); });
      st.items.set('zone-copy|alice|p|a', JSON.stringify({ v: 1, at: Date.now(), text: 'first', fields: [] }));
      const button = { textContent: 'Sign out', setAttribute() {}, removeAttribute() {} };
      const form = { getAttribute: () => '/logout', querySelector: () => button };
      let held;
      const press = () => { held = false; h.submit({ defaultPrevented: false, target: form, preventDefault() { held = true; } }); };
      const state = () => [submitted, asked, held, button.textContent];
      const out = {};
      press(); press();
      out.posted = state();
      timers.filter(t => t.fn).forEach(t => t.fn());
      await settle(); await settle();
      out.copiesAnswered = state();
      press();
      out.again = state();
      browserAsks();
      unsaved = true;
      press();
      out.typedStay = state();
      answer = true;
      st.items.set('zone-copy|alice|p|b', JSON.stringify({ v: 1, at: Date.now(), text: 'second', fields: [] }));
      press();
      press();
      out.typedLeave = state();
      out.browserAsks = browserAsks();
      browserAsks();
      press();
      out.askedEach = state();
      out.browserAsksAfter = browserAsks();
      out.said = said;
      out.stops = stops;
      out.keys = [...st.items.keys()];
      return out;
    """)
    assert got["posted"] == got["copiesAnswered"] == [1, 0, True, "Signing out…"]
    assert got["again"] == [2, 0, True, "Signing out…"]
    assert got["typedStay"] == [2, 1, True, "Sign out"]
    assert got["typedLeave"] == [3, 2, True, "Signing out…"]
    assert got["askedEach"] == [4, 3, True, "Signing out…"]
    # Asked: after the post, at the press begun anew, after its post.
    assert got["said"] == [True, False, True] and got["stops"] == 2
    assert got["browserAsks"] is False and got["browserAsksAfter"] is False
    assert got["keys"] == ["zone-copy-signedout|alice"]


def test_a_visitors_page_sends_nothing_at_sign_out_and_touches_no_storage():
    """A visitor's page: no store, so nothing is listed, posted or removed."""
    got = editsync_run("""
      const st = fakeStorage();
      st.items.set('zone-copy|alice|p|a', JSON.stringify({ v: 1, at: 1, text: 'a', fields: [] }));
      const store = copyStore({ storage: () => st, user: 'alice', visitor: true, now: () => 1 });
      return { store, calls: st.calls.length };
    """)
    assert got == {"store": None, "calls": 0}


def test_a_copy_gone_from_storage_or_signed_out_from_is_not_posted_again():
    """A copy whose first post failed is read again from storage before
    each try: removed since (Sign out, another tab), or its user signed
    out from this browser, it is not posted (no text of theirs under the
    next user's session). The mark alone, the copy still there (its
    removal refused, or written again by a stale tab), or a mark that
    can't be read, is enough."""
    got = editsync_run(f"""
      const out = {{}};
      for (const how of ['signOut', 'removed', 'markOnly', 'markThrows']) {{
        const e = copyEditor({{}}, {{ left: [{REPLAY_COPY}] }});
        e.answers.push(answer(500, 'boom', 'text/plain'), answer(200, {{ file_hash: 'h2' }}));
        await settle(); await settle();
        if (how === 'signOut') signOut(() => e.storage, 'alice');
        else if (how === 'removed') e.storage.items.delete('zone-copy|alice|p|old');
        else if (how === 'markOnly') e.storage.items.set('zone-copy-signedout|alice', '1');
        else {{
          const get = e.storage.getItem;
          e.storage.getItem = k => {{ if (k.startsWith('zone-copy-signedout')) throw new Error('storage: get'); return get.call(e.storage, k); }};
        }}
        e.clock.fire();
        await settle(); await settle();
        out[how] = e.sent.length;
      }}
      return out;
    """)
    assert got == {"signOut": 1, "removed": 1, "markOnly": 1, "markThrows": 1}


def test_typing_while_the_replay_reloads_is_saved_on_leaving_and_a_copy_not_removed_reloads_nothing():
    """The reload after a replay leaves the save on leaving on, so text
    typed before the page goes is saved. A copy whose removal didn't take
    (storage refusing removeItem) reloads nothing, so no reload loop."""
    got = editsync_run(f"""
      const e = copyEditor({{}}, {{ left: [{REPLAY_COPY}] }});
      e.answers.push(answer(409, {{ error: 'file_changed', left: true }}), answer(200, {{ file_hash: 'h2' }}));
      await settle(); await settle();
      const went = e.ui.went.slice();
      e.surf.type('# A\\n\\nalice\\nlate\\n');
      e.s.leave();
      await settle();
      const r = copyEditor({{}}, {{ left: [{REPLAY_COPY}], throws: 'remove' }});
      r.answers.push(answer(409, {{ error: 'file_changed', left: true }}));
      await settle(); await settle();
      return {{ went, leftSave: e.sent.slice(1).map(x => x.save && x.save[0][1]), stuck: r.ui.went }};
    """)
    assert got == {"went": ["reload"], "leftSave": ["# A\n\nalice\nlate\n"], "stuck": []}


def test_a_copy_with_fields_this_code_cant_read_stops_no_auto_save():
    """A copy whose fields aren't pairs of strings is no copy this code
    reads: not posted, and the editor's own save goes."""
    got = editsync_run("""
      const e = copyEditor({}, { left: [{ id: 'bad', text: 'x', fields: [null, ['leaving', '1']] }] });
      e.answers.push(answer(200, { file_hash: 'h2' }));
      e.surf.type('# A\\n\\nalice\\nmine\\n');
      e.s.cancelTimer();
      await e.s.autoSave();
      return e.sent.map(x => x.save[0][1]);
    """)
    assert got == ["# A\n\nalice\nmine\n"]


def test_the_calls_that_post_no_form_name_the_user_too():
    """Make task's tasks, their delete, the question whether the page
    changed and the last word on leaving name whom the page was opened for
    in a header (js/pagewrite.js; a visitor empty), and js/editor.js makes
    them there only. A refusal's words are told, any other answer's or
    none's not."""
    calls = SYNC_MJS.parent / "editorcalls.mjs"
    calls.write_text((SYNC.parent / "editorcalls.js").read_text(encoding="utf-8").replace("./pagewrite.js", "./pagewrite.mjs"), encoding="utf-8")
    got = editsync_run(f"""
      const {{ editorCalls, notAllowed }} = await import({json.dumps(calls.as_uri())});
      const sent = [];
      globalThis.fetch = async (url, opts) => {{ sent.push([opts.method, url, opts.headers['Zone-Page-User'] ?? null, opts.body ?? null]); return answer(204, ''); }};
      const c = editorCalls('/api/page-hash/main/p');
      for (const user of ['alice', '']) {{
        globalThis.document = {{ body: {{ dataset: user ? {{ user }} : {{}} }} }};
        await c.makeTask({{ title: 'T' }}); await c.deleteTasks(['a']);
        await c.hash({{ hash: 'h1' }}, {{}}); await c.leaving();
      }}
      const said = [];
      for (const res of [answer(403, {{ error: 'Not yours' }}), answer(403, null), answer(401, 'Signed out', 'text/plain'), answer(404, {{ error: 'gone' }}), answer(204, ''), null]) said.push(await notAllowed(res));
      return {{ sent, said }};
    """)
    assert got["sent"] == [["POST", url, user, body] for user in ("alice", "") for url, body in (
        ("/api/tasks", '{"title":"T"}'), ("/api/tasks/batch-delete", '{"ids":["a"]}'),
        ("/api/page-hash/main/p?hash=h1", None), ("/api/page-hash/main/p?leaving=1", None))]
    assert got["said"] == ["Not yours", "Not allowed", "Signed out", "", "", ""]
    editor = (SYNC.parent / "editor.js").read_text(encoding="utf-8")
    assert "'/api/tasks" not in editor and "fetch(`${pageHashUrl}" not in editor


def test_a_save_after_a_lost_one_is_refused_as_another_users_not_retried():
    """A save without an answer (the network), then another user signed in:
    the question before the next save is refused (403), so the save goes
    and its own refusal is told, once, with no try again; Done the same,
    never the unreachable server's words."""
    got = editsync_run("""
      const refused = () => answer(403, 'no longer signed in as alice', 'text/plain');
      const lost = async () => {
        const e = editsyncEditor();
        e.surf.type('mine\\n'); e.s.cancelTimer();
        e.answers.push('throw');
        await e.s.autoSave(); await settle(); e.s.cancelTimer();
        e.answers.push(refused(), refused());
        return e;
      };
      const seen = e => ({ told: e.ui.failed.slice(1).map(r => r?.status ?? r), timers: e.clock.pending(), text: e.surf.text });
      const a = await lost(); await a.s.autoSave(); await settle();
      const d = await lost(); await d.s.finish(); await settle();
      return { save: seen(a), done: seen(d) };
    """)
    once = {"told": [403], "timers": [], "text": "mine\n"}
    assert got == {"save": once, "done": once}


def test_a_refused_question_takes_nothing_and_leaves_the_text():
    """The question whether the page changed refused (403, another user
    signed in): nothing taken, no one shown as editing, no notice of its
    own and no try again set; what is typed after it is told by its save's
    refusal, once, and kept."""
    got = editsync_run("""
      const e = editsyncEditor();
      e.answers.push(answer(403, 'you’re no longer signed in as alice', 'text/plain'));
      await e.s.poll(); await settle();
      const asked = { text: e.surf.text, failed: e.ui.failed.length, timers: e.clock.pending(), editing: e.ui.editing };
      e.surf.type('typed\\n');
      const refused = () => answer(403, 'you’re no longer signed in as alice', 'text/plain');
      e.answers.push(refused(), refused(), refused());
      e.s.cancelTimer();
      await e.s.autoSave(); await e.s.poll(); await e.s.autoSave(); await settle();
      return { asked, text: e.surf.text, failed: e.ui.failed.length, timers: e.clock.pending() };
    """)
    assert got == {"asked": {"text": "# A\n\nalice\n", "failed": 0, "timers": [], "editing": []},
                   "text": "typed\n", "failed": 1, "timers": []}


def test_a_save_refused_as_another_users_keeps_its_copy_and_is_not_tried_again():
    """alice's session ended and bob signed in in this browser: her open
    editor's save is refused (403, the server's words for it the Not saved
    reason). It is failed for good: told once, not tried again by the
    backoff, its text kept as her copy, which her next editor of the page
    finds."""
    got = editsync_run("""
      const e = copyEditor();
      e.surf.type('# A\\n\\nalice\\ntyped\\n');
      e.s.cancelTimer();
      e.answers.push(answer(403, 'someone else is signed in in this browser now.', 'text/plain'));
      await e.s.autoSave(); await settle();
      e.answers.push(answer(200, { file_hash: 'h9' }));
      e.clock.fire(); await settle(); await settle();
      const next = copyStore({ storage: () => e.storage, user: 'alice', now: () => 1000 }).editor('p');
      return { saves: e.sent.filter(r => r.save).length, failed: e.ui.failed, timers: e.clock.pending(),
               next: next.waiting().map(c => c.text) };
    """)
    assert got == {"saves": 1, "failed": [403], "timers": [], "next": ["# A\n\nalice\ntyped\n"]}


def test_a_new_pages_done_is_one_save_and_a_refusal_keeps_the_copy():
    """A new page's Done before any save gave it a hash is one save, with
    new=1, also with only the title: refused (403, another user signed
    in), it is told and failed for good, the editor stays and the text is
    kept as the copy, which never holds done; the page made by someone
    else meanwhile: the banner, the text in the field."""
    got = editsync_run("""
      const out = {};
      const r = copyEditor({ text: '', hash: '', isNew: true });
      r.surf.type('# New\\n\\nmine\\n');
      r.answers.push(answer(403, 'no longer signed in.', 'text/plain'));
      await r.s.finish();
      out.refused = { sent: r.sent.length, went: r.ui.went, failed: r.ui.failed,
                      leaving: r.s.isLeaving(), copies: r.copies().map(c => [c.text, Object.keys(c.fields)]), timers: r.clock.pending() };
      const u = editsyncEditor({ text: '# New\\n', hash: '', isNew: true });
      u.answers.push(editsyncDone());
      await u.s.finish();
      out.unchanged = { sent: u.sent.map(x => x.save), went: u.ui.went };
      const t = editsyncEditor({ text: '# New\\n', hash: '', isNew: true });
      t.answers.push(answer(409, { error: 'file_changed', file_hash: 'h7' }));
      await t.s.finish();
      out.taken = { conflicts: t.ui.conflicts.length, went: t.ui.went, text: t.surf.text };
      return out;
    """)
    assert got["refused"] == {"sent": 1, "went": [], "failed": [403], "leaving": False,
                              "copies": [["# New\n\nmine\n", ["new", "merge", "leaving"]]], "timers": []}
    assert got["unchanged"] == {"sent": [[["content", "# New\n"], ["new", "1"], ["merge", "1"], ["done", "1"]]],
                                "went": ["/page/main/p"]}
    assert got["taken"] == {"conflicts": 1, "went": [], "text": "# New\n"}


def test_close_warn_asks_while_the_text_isnt_confirmed_saved():
    """unconfirmed (the beforeunload prompt): nothing typed, quiet; typed,
    asks until the save is answered; a clash, Merge by hand, and a poll
    taking theirs over typing ask; while Done's or a link's save is out it
    asks, once it saved quiet; Reload theirs and a page with no saving are
    quiet."""
    got = editsync_run("""
      const out = {};
      const a = editsyncEditor();
      out.opened = a.s.unconfirmed();
      a.surf.type('alice\\n');
      out.typed = a.s.unconfirmed();
      a.answers.push(answer(200, { file_hash: 'h2' }));
      await a.s.autoSave();
      out.saved = a.s.unconfirmed();
      const c = editsyncEditor();
      c.surf.type('alice\\n');
      c.answers.push(answer(409, { error: 'file_changed', file_hash: 'h2', conflict: 'x' }));
      await c.s.autoSave();
      out.clash = c.s.unconfirmed();
      const m = editsyncEditor();
      out.leftDraft = (m.s.leftDraft({ left: { content: 'left', at: 'then' } }), m.s.unconfirmed());
      const hm = editsyncEditor();
      await editsyncHandMerge(hm, 'top\\n<<<<<<< mine\\na\\n=======\\nb\\n>>>>>>> theirs\\n');
      out.handMerge = hm.s.unconfirmed();
      const p = editsyncEditor({ text: 'a\\nb\\nc\\nd\\n' });
      p.surf.type('new\\na\\nb\\nc\\nd\\n');
      p.answers.push(answer(200, { file_hash: 'h2', content: 'a\\nb\\nc\\nd!\\n', by: 'bob' }));
      await p.s.poll();
      out.pollOverTyping = p.s.unconfirmed();
      for (const how of ['done', 'follow']) {
        const d = editsyncEditor();
        d.surf.type('alice\\n');
        const answered = later();
        d.answers.push(answered.promise);
        const going = d.s.finish(how === 'done' ? undefined : '/page/main/q');
        await settle();
        const whileOut = d.s.unconfirmed();
        answered.resolve(editsyncDone());
        await going;
        out[how] = { whileOut, after: d.s.unconfirmed(), went: d.ui.went.length };
      }
      const r = editsyncEditor();
      r.s.leftDraft({});
      r.surf.type('alice\\n');
      r.answers.push(answer(200, { set_aside: true }));
      await r.s.reloadTheirs();
      out.reloadTheirs = r.s.unconfirmed();
      const ro = editsyncEditor({ canSave: false });
      ro.surf.type('alice\\n');
      out.cantSave = ro.s.unconfirmed();
      return out;
    """)
    assert got == {"opened": False, "typed": True, "saved": False, "clash": True, "leftDraft": False,
                   "handMerge": True, "pollOverTyping": True,
                   "done": {"whileOut": True, "after": False, "went": 1},
                   "follow": {"whileOut": True, "after": False, "went": 1},
                   "reloadTheirs": False, "cantSave": False}
